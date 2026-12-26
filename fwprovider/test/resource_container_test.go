//go:build acceptance || all

//testacc:tier=heavy
//testacc:resource=container

/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package test

import (
	"context"
	"fmt"
	"math/rand"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/stretchr/testify/require"

	haresources "github.com/bpg/terraform-provider-proxmox/proxmox/cluster/ha/resources"
	"github.com/bpg/terraform-provider-proxmox/proxmox/helpers/ptr"
	"github.com/bpg/terraform-provider-proxmox/proxmox/nodes/containers"
	"github.com/bpg/terraform-provider-proxmox/proxmox/nodes/storage"
	proxmoxtypes "github.com/bpg/terraform-provider-proxmox/proxmox/types"
	"github.com/bpg/terraform-provider-proxmox/utils"
)

const (
	accTestContainerName      = "proxmox_virtual_environment_container.test_container"
	alpineTemplateRelativeURL = "images/system/alpine-3.22-default_20250617_amd64.tar.xz"
	// From aplinfo.dat in pve-manager.
	alpineTemplateSHA512 = "1900ccb1b092b5563c0430ff9d9ede63c23bf2fa4a872b8816d2b03d711c76c1" +
		"d2ea2241796ebaa58292caee75a01e325b7a9c86f63e36d9f9425b45e0115469"
)

func getTemplateURL(t *testing.T, templateServerURL string) string {
	t.Helper()
	return fmt.Sprintf("%s/%s", templateServerURL, alpineTemplateRelativeURL)
}

func TestAccResourceContainer(t *testing.T) {
	te := InitEnvironment(t)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())
	testAccDownloadContainerTemplate(t, te, imageFileName)

	accTestContainerID := 100000 + rand.Intn(99999)

	te.AddTemplateVars(map[string]interface{}{
		"ImageFileName":   imageFileName,
		"TestContainerID": accTestContainerID,
		"TimeoutDelete":   300,
	})

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
					node_name = "{{.NodeName}}"
					vm_id     = {{.TestContainerID}}
					timeout_delete = {{ .TimeoutDelete }}
					unprivileged = true
					cpu {
						limit = 1.5
					}
					disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 4
					}
					mount_point {
						volume = "{{.ContainerDatastoreID}}"
						size   = "4G"
						path   = "mnt/local"
					}
					device_passthrough {
						path = "/dev/zero"
					}
					device_passthrough {
						path = "/dev/null"
					}
					description = <<-EOT
						my
						description
						value
					EOT
					initialization {
						hostname = "test"
						ip_config {
							ipv4 {
							  address = "dhcp"
							}
						}
					}
					network_interface {
						name = "vmbr0"
					}
					operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
					}
				}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"unprivileged":              "true",
						"cpu.0.limit":               "1.5",
						"description":               "my\ndescription\nvalue\n",
						"device_passthrough.#":      "2",
						"device_passthrough.0.mode": "0660",
						"initialization.0.dns.#":    "0",
					}),
					//nolint:godox
					// TODO: depends on DHCP, which may not work in some environments
					// ResourceAttributesSet(accTestContainerName, []string{
					// 	"ipv4.vmbr0",
					// }),
					func(*terraform.State) error {
						ct := te.NodeClient().Container(accTestContainerID)

						ctInfo, err := ct.GetContainer(t.Context())
						require.NoError(te.t, err, "failed to get container")

						dev0, ok := ctInfo.PassthroughDevices["dev0"]
						require.True(te.t, ok, `"dev0" passthrough device not found`)
						require.NotNil(te.t, dev0, `"dev0" passthrough device is <nil>`)
						require.Equal(te.t, "/dev/zero", dev0.Path)

						dev1, ok := ctInfo.PassthroughDevices["dev1"]
						require.True(te.t, ok, `"dev1" passthrough device not found`)
						require.Equal(te.t, "/dev/null", dev1.Path)

						return nil
					},
				),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
					node_name = "{{.NodeName}}"
					vm_id     = {{.TestContainerID}}
					timeout_delete = {{ .TimeoutDelete }}
					unprivileged = true
					cpu {
						limit = 2
					}
					disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 4
						mount_options = ["discard"]
					}
					mount_point {
						volume = "{{.ContainerDatastoreID}}"
						size   = "4G"
						path   = "mnt/local"
					}
					device_passthrough {
						path = "/dev/zero"
					}
					device_passthrough {
						path = "/dev/null"
					}
					description = <<-EOT
						my
						description
						value
					EOT
					initialization {
						hostname = "test"
						ip_config {
							ipv4 {
								address = "172.16.10.10/15"
								gateway = "172.16.0.1"
							}
						}
					}
					network_interface {
						name = "vmbr0"
					}
					operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
					}
				}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"cpu.0.limit":            "2",
						"description":            "my\ndescription\nvalue\n",
						"device_passthrough.#":   "2",
						"initialization.0.dns.#": "0",
						"disk.0.mount_options.#": "1",
					}),
				),
			},
			{
				// remove disk options and the first device passthrough entry
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
					node_name = "{{.NodeName}}"
					vm_id     = {{.TestContainerID}}
					timeout_delete = {{ .TimeoutDelete }}
					unprivileged = true
					disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 4
						mount_options = []
					}
					mount_point {
						volume = "{{.ContainerDatastoreID}}"
						size   = "4G"
						path   = "mnt/local"
					}
					device_passthrough {
						path = "/dev/null"
					}
					description = <<-EOT
						my
						description
						value
					EOT
					initialization {
						hostname = "test"
						ip_config {
							ipv4 {
								address = "172.16.10.10/15"
								gateway = "172.16.0.1"
							}
						}
					}
					network_interface {
						name = "vmbr0"
					}
					operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
					}
				}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"disk.0.mount_options.#":    "0",
						"device_passthrough.#":      "1",
						"device_passthrough.0.path": "/dev/null",
					}),
					func(*terraform.State) error {
						ct := te.NodeClient().Container(accTestContainerID)

						ctInfo, err := ct.GetContainer(t.Context())
						require.NoError(te.t, err, "failed to get container")
						require.Len(te.t, ctInfo.PassthroughDevices, 1, "the dropped passthrough device should have been removed")
						require.Contains(te.t, ctInfo.PassthroughDevices, "dev0")
						require.Equal(te.t, "/dev/null", ctInfo.PassthroughDevices["dev0"].Path)

						return nil
					},
				),
			},
			{
				// remove the only device passthrough entry
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
					node_name = "{{.NodeName}}"
					vm_id     = {{.TestContainerID}}
					timeout_delete = {{ .TimeoutDelete }}
					unprivileged = true
					disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 4
						mount_options = []
					}
					mount_point {
						volume = "{{.ContainerDatastoreID}}"
						size   = "4G"
						path   = "mnt/local"
					}
					description = <<-EOT
						my
						description
						value
					EOT
					initialization {
						hostname = "test"
						ip_config {
							ipv4 {
								address = "172.16.10.10/15"
								gateway = "172.16.0.1"
							}
						}
					}
					network_interface {
						name = "vmbr0"
					}
					operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
					}
				}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"device_passthrough.#": "0",
					}),
					func(*terraform.State) error {
						ct := te.NodeClient().Container(accTestContainerID)

						ctInfo, err := ct.GetContainer(t.Context())
						require.NoError(te.t, err, "failed to get container")
						require.Empty(te.t, ctInfo.PassthroughDevices, "passthrough devices should have been removed")

						return nil
					},
				),
			},
		},
	})
}

func TestAccResourceContainerMountOptions(t *testing.T) {
	te := InitEnvironment(t)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())
	testAccDownloadContainerTemplate(t, te, imageFileName)

	accTestContainerID := 100000 + rand.Intn(99999)

	te.AddTemplateVars(map[string]interface{}{
		"ImageFileName":   imageFileName,
		"TestContainerID": accTestContainerID,
		"TimeoutDelete":   300,
	})

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
					node_name = "{{.NodeName}}"
					vm_id     = {{.TestContainerID}}
					timeout_delete = {{ .TimeoutDelete }}
					unprivileged = true
					disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 4
						mount_options = ["lazytime"]
					}
					initialization {
						hostname = "test-mount-options"
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
					network_interface {
						name = "vmbr0"
					}
					operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
					}
				}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"disk.0.mount_options.#": "1",
						"disk.0.mount_options.0": "lazytime",
					}),
					func(*terraform.State) error {
						ct := te.NodeClient().Container(accTestContainerID)

						ctInfo, err := ct.GetContainer(t.Context())
						require.NoError(te.t, err, "failed to get container")

						require.NotNil(te.t, ctInfo.RootFS, "rootfs should not be nil")
						require.NotNil(te.t, ctInfo.RootFS.MountOptions, "mount_options should not be nil on initial creation")
						require.Len(te.t, *ctInfo.RootFS.MountOptions, 1, "mount_options should have 1 element on initial creation")
						require.Equal(te.t, "lazytime", (*ctInfo.RootFS.MountOptions)[0], "mount_options should contain 'lazytime'")

						te.t.Logf("Container created with rootFS volume: %s", ctInfo.RootFS.Volume)

						return nil
					},
				),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
					node_name = "{{.NodeName}}"
					vm_id     = {{.TestContainerID}}
					timeout_delete = {{ .TimeoutDelete }}
					unprivileged = true
					disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 4
						mount_options = ["lazytime", "noatime"]
					}
					initialization {
						hostname = "test-mount-options"
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
					network_interface {
						name = "vmbr0"
					}
					operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
					}
				}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"disk.0.mount_options.#": "2",
					}),
					func(*terraform.State) error {
						ct := te.NodeClient().Container(accTestContainerID)

						ctInfo, err := ct.GetContainer(t.Context())
						require.NoError(te.t, err, "failed to get container")

						require.NotNil(te.t, ctInfo.RootFS, "rootfs should not be nil")
						require.NotNil(te.t, ctInfo.RootFS.MountOptions, "mount_options should not be nil after update")
						require.Len(te.t, *ctInfo.RootFS.MountOptions, 2, "mount_options should have 2 elements after update")

						te.t.Logf("After update, rootFS volume: %s", ctInfo.RootFS.Volume)

						return nil
					},
				),
			},
		},
	})
}

func TestAccResourceContainerDiskResize(t *testing.T) {
	te := InitEnvironment(t)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())
	testAccDownloadContainerTemplate(t, te, imageFileName)

	accTestContainerID := 100000 + rand.Intn(99999)

	te.AddTemplateVars(map[string]any{
		"ImageFileName":   imageFileName,
		"TestContainerID": accTestContainerID,
		"TimeoutDelete":   300,
	})

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				// Create container with 4GB disk
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
					node_name = "{{.NodeName}}"
					vm_id     = {{.TestContainerID}}
					timeout_delete = {{ .TimeoutDelete }}
					unprivileged = true
					disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 4
					}
					initialization {
						hostname = "test-disk-resize"
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
					network_interface {
						name = "vmbr0"
					}
					operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
					}
				}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"disk.0.size": "4",
					}),
					func(*terraform.State) error {
						ct := te.NodeClient().Container(accTestContainerID)

						ctInfo, err := ct.GetContainer(t.Context())
						require.NoError(te.t, err, "failed to get container")
						require.NotNil(te.t, ctInfo.RootFS, "rootfs should not be nil")
						require.NotNil(te.t, ctInfo.RootFS.Size, "rootfs size should not be nil")
						require.Equal(te.t, int64(4), ctInfo.RootFS.Size.InGigabytes(), "disk size should be 4GB")

						te.t.Logf("Container created with rootFS volume: %s, size: %s", ctInfo.RootFS.Volume, ctInfo.RootFS.Size)

						return nil
					},
				),
			},
			{
				// Resize disk to 6GB (should update in-place, not recreate)
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
					node_name = "{{.NodeName}}"
					vm_id     = {{.TestContainerID}}
					timeout_delete = {{ .TimeoutDelete }}
					unprivileged = true
					disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 6
					}
					initialization {
						hostname = "test-disk-resize"
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
					network_interface {
						name = "vmbr0"
					}
					operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
					}
				}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"disk.0.size": "6",
					}),
					func(*terraform.State) error {
						ct := te.NodeClient().Container(accTestContainerID)

						ctInfo, err := ct.GetContainer(t.Context())
						require.NoError(te.t, err, "failed to get container")
						require.NotNil(te.t, ctInfo.RootFS, "rootfs should not be nil")
						require.NotNil(te.t, ctInfo.RootFS.Size, "rootfs size should not be nil")
						require.Equal(te.t, int64(6), ctInfo.RootFS.Size.InGigabytes(), "disk size should be 6GB after resize")

						te.t.Logf("After resize, rootFS volume: %s, size: %s", ctInfo.RootFS.Volume, ctInfo.RootFS.Size)

						return nil
					},
				),
			},
		},
	})
}

func TestAccResourceContainerClone(t *testing.T) {
	te := InitEnvironment(t)
	accTestContainerID := 100000 + rand.Intn(99999)
	accTestContainerIDClone := 100000 + rand.Intn(99999)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())

	testAccDownloadContainerTemplate(t, te, imageFileName)

	te.AddTemplateVars(map[string]interface{}{
		"ImageFileName":        imageFileName,
		"TestContainerID":      accTestContainerID,
		"TestContainerIDClone": accTestContainerIDClone,
	})

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`
			resource "proxmox_virtual_environment_container" "test_container" {
				node_name = "{{.NodeName}}"
				vm_id     = {{.TestContainerID}}
				template  = true
				disk {
					datastore_id = "{{.ContainerDatastoreID}}"
					size         = 4
				}
				mount_point {
					volume = "{{.ContainerDatastoreID}}"
					size   = "4G"
					path   = "mnt/local"
				}
				device_passthrough {
					path = "/dev/zero"
				}
				initialization {
					hostname = "test"
					ip_config {
						ipv4 {
						  address = "dhcp"
						}
					}
				}
				network_interface {
					name = "vmbr0"
				}
				operating_system {
					template_file_id = "local:vztmpl/{{.ImageFileName}}"
					type             = "alpine"
				}
			}
			resource "proxmox_virtual_environment_container" "test_container_clone" {
				depends_on = [proxmox_virtual_environment_container.test_container]
				node_name  = "{{.NodeName}}"
				vm_id      = {{.TestContainerIDClone}}
				
				clone {
					vm_id = proxmox_virtual_environment_container.test_container.id
				}
				
				initialization {
					hostname = "test-clone"
					dns {
					  servers = ["1.1.1.1"]
					}
				}
			}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					func(*terraform.State) error {
						ct := te.NodeClient().Container(accTestContainerIDClone)

						ctInfo, err := ct.GetContainer(t.Context())
						require.NoError(te.t, err, "failed to get container")

						dev0, ok := ctInfo.PassthroughDevices["dev0"]
						require.True(te.t, ok, `"dev0" passthrough device not found`)
						require.NotNil(te.t, dev0, `"dev0" passthrough device is <nil>`)
						require.Equal(te.t, "/dev/zero", dev0.Path)

						return nil
					},
				),
			},
		},
	})
}

func TestAccResourceContainerCloneCPU(t *testing.T) {
	te := InitEnvironment(t)
	accTestContainerID := 100000 + rand.Intn(99999)
	accTestContainerIDCloneA := 100000 + rand.Intn(99999)
	accTestContainerIDCloneB := 100000 + rand.Intn(99999)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())

	testAccDownloadContainerTemplate(t, te, imageFileName)

	te.AddTemplateVars(map[string]any{
		"ImageFileName":         imageFileName,
		"TestContainerID":       accTestContainerID,
		"TestContainerIDCloneA": accTestContainerIDCloneA,
		"TestContainerIDCloneB": accTestContainerIDCloneB,
	})

	config := func(cpuA, cpuB string) string {
		return te.RenderConfig(`
		resource "proxmox_virtual_environment_container" "test_container" {
			node_name = "{{.NodeName}}"
			vm_id     = {{.TestContainerID}}
			template  = true
			cpu {
				cores = 4
				units = 2048
			}
			disk {
				datastore_id = "{{.ContainerDatastoreID}}"
				size         = 4
			}
			initialization {
				hostname = "test-clone-cpu"
			}
			operating_system {
				template_file_id = "local:vztmpl/{{.ImageFileName}}"
				type             = "alpine"
			}
		}
		resource "proxmox_virtual_environment_container" "test_container_clone_a" {
			node_name = "{{.NodeName}}"
			vm_id     = {{.TestContainerIDCloneA}}
			started   = false
			` + cpuA + `
			clone {
				vm_id = proxmox_virtual_environment_container.test_container.id
			}
			initialization {
				hostname = "test-clone-cpu-a"
			}
		}
		resource "proxmox_virtual_environment_container" "test_container_clone_b" {
			node_name = "{{.NodeName}}"
			vm_id     = {{.TestContainerIDCloneB}}
			started   = false
			` + cpuB + `
			clone {
				vm_id = proxmox_virtual_environment_container.test_container.id
			}
			initialization {
				hostname = "test-clone-cpu-b"
			}
		}`)
	}

	// 0 stands for "not in the container config"
	checkCPU := func(vmID, cores, units int) resource.TestCheckFunc {
		return func(*terraform.State) error {
			cfg, err := te.NodeClient().Container(vmID).GetContainer(t.Context())
			if err != nil {
				return fmt.Errorf("failed to get container %d: %w", vmID, err)
			}

			gotCores, gotUnits := ptr.Or(cfg.CPUCores, 0), ptr.Or(cfg.CPUUnits, 0)
			if gotCores != cores || gotUnits != units {
				return fmt.Errorf("container %d: expected cores %d and cpuunits %d, got %d and %d",
					vmID, cores, units, gotCores, gotUnits)
			}

			return nil
		}
	}

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: config("", `cpu {
					limit = 2
				}`),
				Check: resource.ComposeTestCheckFunc(
					checkCPU(accTestContainerIDCloneA, 4, 2048),
					checkCPU(accTestContainerIDCloneB, 4, 2048),
				),
			},
			{
				Config: config(`cpu {
					limit = 2
				}`, `cpu {
					cores = 2
					limit = 2
				}`),
				Check: resource.ComposeTestCheckFunc(
					checkCPU(accTestContainerIDCloneA, 4, 2048),
					checkCPU(accTestContainerIDCloneB, 2, 2048),
				),
			},
			{
				Config: config(`cpu {
					limit = 2
				}`, `cpu {
					cores = 0
					limit = 2
				}`),
				Check: resource.ComposeTestCheckFunc(
					checkCPU(accTestContainerIDCloneA, 4, 2048),
					checkCPU(accTestContainerIDCloneB, 0, 2048),
				),
			},
		},
	})
}

// TestAccResourceContainerCloneUserAccount verifies that cloning a container with
// `initialization.user_account` configured does not fail. PVE only accepts `ssh-public-keys`
// and `password` when a container is created, not on the post-clone config update.
func TestAccResourceContainerCloneUserAccount(t *testing.T) {
	te := InitEnvironment(t)
	accTestContainerID := 100000 + rand.Intn(99999)
	accTestContainerIDClone := 100000 + rand.Intn(99999)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())

	testAccDownloadContainerTemplate(t, te, imageFileName)

	te.AddTemplateVars(map[string]any{
		"ImageFileName":        imageFileName,
		"TestContainerID":      accTestContainerID,
		"TestContainerIDClone": accTestContainerIDClone,
	})

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`
			resource "proxmox_virtual_environment_container" "test_container" {
				node_name = "{{.NodeName}}"
				vm_id     = {{.TestContainerID}}
				template  = true
				disk {
					datastore_id = "{{.ContainerDatastoreID}}"
					size         = 4
				}
				initialization {
					hostname = "test"
					user_account {
						keys = ["ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIGqBd4Zt0epWwHwL7z6UU8FZOAOLJb8ycaHWRkEDkhrN testkey"]
					}
				}
				network_interface {
					name = "vmbr0"
				}
				operating_system {
					template_file_id = "local:vztmpl/{{.ImageFileName}}"
					type             = "alpine"
				}
			}
			resource "proxmox_virtual_environment_container" "test_container_clone" {
				depends_on = [proxmox_virtual_environment_container.test_container]
				node_name  = "{{.NodeName}}"
				vm_id      = {{.TestContainerIDClone}}

				clone {
					vm_id = proxmox_virtual_environment_container.test_container.id
				}

				initialization {
					hostname = "test-clone"
					user_account {
						keys = ["ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIGqBd4Zt0epWwHwL7z6UU8FZOAOLJb8ycaHWRkEDkhrN testkey"]
					}
				}
			}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"proxmox_virtual_environment_container.test_container_clone", "initialization.0.hostname", "test-clone"),
				),
			},
		},
	})
}

// TestAccResourceContainerCloneFullFlag tests the `full` flag in the clone block.
// It verifies that full=true creates a full clone, and that full=false (linked clone)
// is correctly sent to the API (which rejects it when storage doesn't support COW).
func TestAccResourceContainerCloneFullFlag(t *testing.T) {
	te := InitEnvironment(t)
	accTestContainerID := 100000 + rand.Intn(99999)
	accTestContainerIDFullClone := 100000 + rand.Intn(99999)
	accTestContainerIDLinkedClone := 100000 + rand.Intn(99999)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())

	testAccDownloadContainerTemplate(t, te, imageFileName)

	te.AddTemplateVars(map[string]interface{}{
		"ImageFileName":              imageFileName,
		"TestContainerID":            accTestContainerID,
		"TestContainerIDFullClone":   accTestContainerIDFullClone,
		"TestContainerIDLinkedClone": accTestContainerIDLinkedClone,
	})

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			// Step 1: full=true creates a full clone successfully
			{
				Config: te.RenderConfig(`
			resource "proxmox_virtual_environment_container" "test_container" {
				node_name = "{{.NodeName}}"
				vm_id     = {{.TestContainerID}}
				template  = true
				disk {
					datastore_id = "{{.ContainerDatastoreID}}"
					size         = 4
				}
				initialization {
					hostname = "test"
					ip_config {
						ipv4 {
						  address = "dhcp"
						}
					}
				}
				network_interface {
					name = "vmbr0"
				}
				operating_system {
					template_file_id = "local:vztmpl/{{.ImageFileName}}"
					type             = "alpine"
				}
			}

			resource "proxmox_virtual_environment_container" "test_full_clone" {
				depends_on = [proxmox_virtual_environment_container.test_container]
				node_name  = "{{.NodeName}}"
				vm_id      = {{.TestContainerIDFullClone}}

				clone {
					vm_id = proxmox_virtual_environment_container.test_container.id
					full  = true
				}

				initialization {
					hostname = "test-full-clone"
				}
			}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_container.test_full_clone", map[string]string{
						"clone.0.full": "true",
					}),
					func(*terraform.State) error {
						ct := te.NodeClient().Container(accTestContainerIDFullClone)

						ctInfo, err := ct.GetContainer(t.Context())
						require.NoError(te.t, err, "failed to get full clone container")
						require.NotNil(te.t, ctInfo, "full clone container info should not be nil")

						return nil
					},
				),
			},
			// Step 2: full=false sends linked clone request to the API. On storage that doesn't
			// support COW (like local-lvm), Proxmox rejects with "Linked clone feature ... is not available".
			// This proves full=false is correctly passed through to the API.
			{
				Config: te.RenderConfig(`
			resource "proxmox_virtual_environment_container" "test_container" {
				node_name = "{{.NodeName}}"
				vm_id     = {{.TestContainerID}}
				template  = true
				disk {
					datastore_id = "{{.ContainerDatastoreID}}"
					size         = 4
				}
				initialization {
					hostname = "test"
					ip_config {
						ipv4 {
						  address = "dhcp"
						}
					}
				}
				network_interface {
					name = "vmbr0"
				}
				operating_system {
					template_file_id = "local:vztmpl/{{.ImageFileName}}"
					type             = "alpine"
				}
			}

			resource "proxmox_virtual_environment_container" "test_linked_clone" {
				depends_on = [proxmox_virtual_environment_container.test_container]
				node_name  = "{{.NodeName}}"
				vm_id      = {{.TestContainerIDLinkedClone}}

				clone {
					vm_id = proxmox_virtual_environment_container.test_container.id
					full  = false
				}

				initialization {
					hostname = "test-linked-clone"
				}
			}`, WithRootPAMAuth()),
				ExpectError: regexp.MustCompile(`(?s)Linked\s+clone feature .* is not available`),
			},
		},
	})
}

// Test that mount_point blocks specified in clone config are provisioned
// See https://github.com/bpg/terraform-provider-proxmox/issues/2518
func TestAccResourceContainerCloneMountPoint(t *testing.T) {
	te := InitEnvironment(t)
	accTestContainerID := 100000 + rand.Intn(99999)
	accTestContainerIDClone := 100000 + rand.Intn(99999)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())

	testAccDownloadContainerTemplate(t, te, imageFileName)

	te.AddTemplateVars(map[string]interface{}{
		"ImageFileName":        imageFileName,
		"TestContainerID":      accTestContainerID,
		"TestContainerIDClone": accTestContainerIDClone,
	})

	config := te.RenderConfig(`
		resource "proxmox_virtual_environment_container" "test_container_mp" {
			node_name = "{{.NodeName}}"
			vm_id     = {{.TestContainerID}}
			template  = true
			disk {
				datastore_id = "{{.ContainerDatastoreID}}"
				size         = 4
			}
			initialization {
				hostname = "test"
				ip_config {
					ipv4 {
					  address = "dhcp"
					}
				}
			}
			network_interface {
				name = "vmbr0"
			}
			operating_system {
				template_file_id = "local:vztmpl/{{.ImageFileName}}"
				type             = "alpine"
			}
		}
		resource "proxmox_virtual_environment_container" "test_container_clone_mp" {
			depends_on = [proxmox_virtual_environment_container.test_container_mp]
			node_name  = "{{.NodeName}}"
			vm_id      = {{.TestContainerIDClone}}

			clone {
				vm_id = proxmox_virtual_environment_container.test_container_mp.id
			}

			mount_point {
				volume = "{{.ContainerDatastoreID}}"
				size   = "4G"
				path   = "/mnt/data"
			}

			initialization {
				hostname = "test-clone"
			}
		}`, WithRootPAMAuth())

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					func(*terraform.State) error {
						ct := te.NodeClient().Container(accTestContainerIDClone)

						ctInfo, err := ct.GetContainer(t.Context())
						require.NoError(te.t, err, "failed to get container")

						mp0, ok := ctInfo.MountPoints["mp0"]
						require.True(te.t, ok, `"mp0" mount point not found`)
						require.NotNil(te.t, mp0, `"mp0" mount point is <nil>`)
						require.Equal(te.t, "/mnt/data", mp0.MountPoint)

						return nil
					},
				),
			},
			// Step 2: Re-apply same config - verifies no replacement triggered (#2507)
			{
				Config:   config,
				PlanOnly: true,
			},
		},
	})
}

func TestAccResourceContainerDnsBlock(t *testing.T) {
	te := InitEnvironment(t)
	accTestContainerID := 100000 + rand.Intn(99999)

	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())
	testAccDownloadContainerTemplate(t, te, imageFileName)

	te.AddTemplateVars(map[string]interface{}{
		"ImageFileName":   imageFileName,
		"TestContainerID": accTestContainerID,
	})

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
					node_name = "{{.NodeName}}"
					vm_id     = {{.TestContainerID}}
					unprivileged = true
					disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 4
					}
					initialization {
						hostname = "test-dns-issue"
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
					network_interface {
						name = "vmbr0"
					}
					operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
					}
				}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"initialization.0.hostname": "test-dns-issue",
						"initialization.0.dns.#":    "0",
					}),
				),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
					node_name = "{{.NodeName}}"
					vm_id     = {{.TestContainerID}}
					unprivileged = true
					disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 4
					}
					initialization {
						hostname = "test-dns-issue"
						dns {}
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
					network_interface {
						name = "vmbr0"
					}
					operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
					}
				}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"initialization.0.hostname": "test-dns-issue",
						"initialization.0.dns.#":    "0",
					}),
				),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
					node_name = "{{.NodeName}}"
					vm_id     = {{.TestContainerID}}
					unprivileged = true
					disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 4
					}
					initialization {
						hostname = "test-dns-create"
						dns {}
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
					network_interface {
						name = "vmbr0"
					}
					operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
					}
				}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"initialization.0.hostname": "test-dns-create",
						"initialization.0.dns.#":    "0",
					}),
				),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
					node_name = "{{.NodeName}}"
					vm_id     = {{.TestContainerID}}
					unprivileged = true
					disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 4
					}
					initialization {
						hostname = "test-dns-create"
						dns {
							domain = null
							server = ""
							servers = null
						}
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
					network_interface {
						name = "vmbr0"
					}
					operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
					}
				}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"initialization.0.hostname": "test-dns-create",
						"initialization.0.dns.#":    "0",
					}),
				),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
					node_name = "{{.NodeName}}"
					vm_id     = {{.TestContainerID}}
					unprivileged = true
					disk {
					datastore_id = "{{.ContainerDatastoreID}}"
					size         = 4
				}
				initialization {
					hostname = "test-dns-update"
					dns {
						domain = "example.com"
						servers = ["8.8.8.8", "8.8.4.4"]
					}
					ip_config {
						ipv4 {
							address = "dhcp"
						}
					}
				}
				network_interface {
					name = "vmbr0"
				}
				operating_system {
					template_file_id = "local:vztmpl/{{.ImageFileName}}"
					type             = "alpine"
				}
			}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"initialization.0.hostname":        "test-dns-update",
						"initialization.0.dns.#":           "1",
						"initialization.0.dns.0.domain":    "example.com",
						"initialization.0.dns.0.servers.#": "2",
						"initialization.0.dns.0.servers.0": "8.8.8.8",
						"initialization.0.dns.0.servers.1": "8.8.4.4",
					}),
				),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
					node_name = "{{.NodeName}}"
					vm_id     = {{.TestContainerID}}
					unprivileged = true
					disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 4
					}
					initialization {
						hostname = "test-dns-update"
						dns {
							domain = ""
							servers = null
						}
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
					network_interface {
						name = "vmbr0"
					}
					operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
					}
				}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"initialization.0.hostname": "test-dns-update",
						"initialization.0.dns.#":    "0",
					}),
				),
			},
		},
	})
}

func TestAccResourceContainerHostname(t *testing.T) {
	te := InitEnvironment(t)
	accTestContainerID := 100000 + rand.Intn(99999)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())

	testAccDownloadContainerTemplate(t, te, imageFileName)

	te.AddTemplateVars(map[string]interface{}{
		"ImageFileName":   imageFileName,
		"TestContainerID": accTestContainerID,
	})

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`
					resource "proxmox_virtual_environment_container" "test_container" {
					    node_name = "pve"
					    initialization {
					      hostname = ".world"
					    }
					}
				`),
				ExpectError: regexp.MustCompile(`invalid value for hostname \(must be a valid DNS name\)`),
				PlanOnly:    true,
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
					node_name = "{{.NodeName}}"
					vm_id     = {{.TestContainerID}}
					unprivileged = true
					disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 4
					}
					initialization {
						hostname = "test-hostname-1"
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
					network_interface {
						name = "vmbr0"
					}
					operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
					}
				}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"initialization.0.hostname": "test-hostname-1",
					}),
				),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
					node_name = "{{.NodeName}}"
					vm_id     = {{.TestContainerID}}
					unprivileged = true
					disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 4
					}
					initialization {
						hostname = "test-hostname-2"
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
					network_interface {
						name = "vmbr0"
					}
					operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
					}
				}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"initialization.0.hostname": "test-hostname-2",
					}),
					func(*terraform.State) error {
						ct := te.NodeClient().Container(accTestContainerID)
						// Verify the hostname was actually updated in the container config
						ctInfo, err := ct.GetContainer(t.Context())
						require.NoError(te.t, err, "failed to get container")
						require.NotNil(te.t, ctInfo.Hostname, "hostname should not be nil")
						require.Equal(te.t, "test-hostname-2", *ctInfo.Hostname, "hostname should be updated")

						return nil
					},
				),
			},
		},
	})
}

func TestAccResourceContainerMountPoint(t *testing.T) {
	te := InitEnvironment(t)
	accTestContainerID := 100000 + rand.Intn(99999)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())

	testAccDownloadContainerTemplate(t, te, imageFileName)

	te.AddTemplateVars(map[string]interface{}{
		"ImageFileName":   imageFileName,
		"TestContainerID": accTestContainerID,
	})

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
				    node_name = "{{.NodeName}}"
					vm_id = {{ .TestContainerID }}
				  	started   = false
				    disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 4
					}
				    mount_point {
						volume = "{{.ContainerDatastoreID}}"
						size   = "4G"
						path   = "mnt/local1"
				    }
				    initialization {
				  		hostname = "test"
						ip_config {
						  	ipv4 {
								address = "dhcp"
						  	}
						}
				    }
				    network_interface {
				  	    name = "vmbr0"
				    }
				    operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
				    }
				}`),
				Check: ResourceAttributes("proxmox_virtual_environment_container.test_container", map[string]string{
					"mount_point.#": "1",
				}),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
				    node_name = "{{.NodeName}}"
					vm_id = {{ .TestContainerID }}
				  	started   = false
				    disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 4
					}
				    mount_point {
						volume = "{{.ContainerDatastoreID}}"
						size   = "4G"
						path   = "mnt/local1"
				    }
					// add a new mount point
				    mount_point {
						volume = "{{.ContainerDatastoreID}}"
						size   = "4G"
						path   = "mnt/local2"
				    }
				    initialization {
				  		hostname = "test"
						ip_config {
						  	ipv4 {
								address = "dhcp"
						  	}
						}
				    }
				    network_interface {
				  	    name = "vmbr0"
				    }
				    operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
				    }
				}`),
				// Adding a mount point must be applied in place, not by recreating the container.
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(accTestContainerName, plancheck.ResourceActionUpdate),
					},
				},
				Check: ResourceAttributes("proxmox_virtual_environment_container.test_container", map[string]string{
					"mount_point.#": "2",
				}),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
				    node_name = "{{.NodeName}}"
					vm_id = {{ .TestContainerID }}
				  	started   = false
				    disk {
						datastore_id = "local-lvm"
						size         = 4
					}
					// drop the second mount point again
				    mount_point {
						volume = "local-lvm"
						size   = "4G"
						path   = "mnt/local1"
				    }
				    initialization {
				  		hostname = "test"
						ip_config {
						  	ipv4 {
								address = "dhcp"
						  	}
						}
				    }
				    network_interface {
				  	    name = "vmbr0"
				    }
				    operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
				    }
				}`),
				// Removing a mount point must also be applied in place.
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(accTestContainerName, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_container.test_container", map[string]string{
						"mount_point.#": "1",
					}),
					func(*terraform.State) error {
						ct := te.NodeClient().Container(accTestContainerID)

						ctInfo, err := ct.GetContainer(t.Context())
						require.NoError(te.t, err, "failed to get container")

						_, ok := ctInfo.MountPoints["mp1"]
						require.False(te.t, ok, `"mp1" should have been detached from the container`)

						return nil
					},
				),
			},
		},
	})
}

// TestAccResourceContainerMountPointOmittedSize checks that a mount point without size settles after apply, both when
// the volume is allocated with "<datastore>:<size>" and when size is removed from the configuration.
//
// See https://github.com/bpg/terraform-provider-proxmox/issues/3300.
func TestAccResourceContainerMountPointOmittedSize(t *testing.T) {
	te := InitEnvironment(t)
	accTestContainerID := 100000 + rand.Intn(99999)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())

	testAccDownloadContainerTemplate(t, te, imageFileName)

	te.AddTemplateVars(map[string]any{
		"ImageFileName":   imageFileName,
		"TestContainerID": accTestContainerID,
	})

	config := func(mountPoints string) string {
		return te.RenderConfig(`
		resource "proxmox_virtual_environment_container" "test_container" {
		    node_name = "{{.NodeName}}"
			vm_id     = {{ .TestContainerID }}
			started   = false
		    disk {
				datastore_id = "{{.ContainerDatastoreID}}"
				size         = 1
			}` + mountPoints + `
		    initialization {
		  		hostname = "test-mp-size"
		    }
		    operating_system {
				template_file_id = "local:vztmpl/{{.ImageFileName}}"
				type             = "alpine"
		    }
		}`)
	}

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: config(`
				    mount_point {
						volume = "{{.ContainerDatastoreID}}:1"
						path   = "/mnt/a"
				    }
				    mount_point {
						volume = "{{.ContainerDatastoreID}}"
						size   = "1G"
						path   = "/mnt/b"
				    }`),
				Check: ResourceAttributes("proxmox_virtual_environment_container.test_container", map[string]string{
					"mount_point.0.size": "1G",
					"mount_point.1.size": "1G",
				}),
			},
			{
				Config: config(`
				    mount_point {
						volume = "{{.ContainerDatastoreID}}:1"
						path   = "/mnt/a"
				    }
				    mount_point {
						volume = "{{.ContainerDatastoreID}}"
						path   = "/mnt/b"
				    }`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("proxmox_virtual_environment_container.test_container",
							plancheck.ResourceActionNoop),
					},
				},
			},
		},
	})
}

func TestAccResourceContainerMountPointRunning(t *testing.T) {
	te := InitEnvironment(t)
	accTestContainerID := 100000 + rand.Intn(99999)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())

	testAccDownloadContainerTemplate(t, te, imageFileName)

	te.AddTemplateVars(map[string]interface{}{
		"ImageFileName":   imageFileName,
		"TestContainerID": accTestContainerID,
	})

	config := func(paths ...string) string {
		var mountPoints strings.Builder

		for _, path := range paths {
			fmt.Fprintf(&mountPoints, `
				    mount_point {
						volume = "{{.ContainerDatastoreID}}"
						size   = "1G"
						path   = %q
				    }`, path)
		}

		return te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
				    node_name = "{{.NodeName}}"
					vm_id = {{ .TestContainerID }}
				    disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 4
					}` + mountPoints.String() + `
				    initialization {
				  		hostname = "test"
						ip_config {
						  	ipv4 {
								address = "dhcp"
						  	}
						}
				    }
				    network_interface {
				  	    name = "vmbr0"
				    }
				    operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
				    }
				}`)
	}

	volumes := map[string]string{}

	checkMountPoints := func(paths ...string) resource.TestCheckFunc {
		return func(*terraform.State) error {
			ct := te.NodeClient().Container(accTestContainerID)

			ctInfo, err := ct.GetContainer(t.Context())
			require.NoError(te.t, err, "failed to get container")
			require.Len(te.t, ctInfo.MountPoints, len(paths))

			for i, path := range paths {
				mp := ctInfo.MountPoints[fmt.Sprintf("mp%d", i)]
				require.NotNil(te.t, mp, "mp%d is missing", i)
				require.Equal(te.t, path, mp.MountPoint)

				if volume, ok := volumes[path]; ok {
					require.Equal(te.t, volume, mp.Volume, "%s is backed by a different volume", path)
				}

				volumes[path] = mp.Volume
			}

			status, err := ct.GetContainerStatus(t.Context())
			require.NoError(te.t, err, "failed to get container status")
			require.Equal(te.t, "running", status.Status)

			return nil
		}
	}

	expectAction := func(action plancheck.ResourceActionType) resource.ConfigPlanChecks {
		return resource.ConfigPlanChecks{
			PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(accTestContainerName, action)},
		}
	}

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: config("/mnt/a"),
				Check:  checkMountPoints("/mnt/a"),
			},
			{
				Config:           config("/mnt/a", "/mnt/b", "/mnt/c"),
				ConfigPlanChecks: expectAction(plancheck.ResourceActionUpdate),
				Check:            checkMountPoints("/mnt/a", "/mnt/b", "/mnt/c"),
			},
			{
				Config:           config("/mnt/a", "/mnt/b"),
				ConfigPlanChecks: expectAction(plancheck.ResourceActionUpdate),
				Check:            checkMountPoints("/mnt/a", "/mnt/b"),
			},
			{
				PreConfig:        func() { clear(volumes) },
				Config:           config("/mnt/b"),
				ConfigPlanChecks: expectAction(plancheck.ResourceActionDestroyBeforeCreate),
				Check:            checkMountPoints("/mnt/b"),
			},
		},
	})
}

// TestAccResourceContainerMountPointPendingUpdate checks that a mount point keeps its volume while a change to it is
// still pending: PVE returns a pending mount point exactly as it was sent, until the container starts again.
func TestAccResourceContainerMountPointPendingUpdate(t *testing.T) {
	te := InitEnvironment(t)
	accTestContainerID := 100000 + rand.Intn(99999)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())

	testAccDownloadContainerTemplate(t, te, imageFileName)

	te.AddTemplateVars(map[string]interface{}{
		"ImageFileName":   imageFileName,
		"TestContainerID": accTestContainerID,
	})

	config := func(backup bool) string {
		return te.RenderConfig(fmt.Sprintf(`
				resource "proxmox_virtual_environment_container" "test_container" {
				    node_name = "{{.NodeName}}"
					vm_id = {{ .TestContainerID }}
				    disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 4
					}
				    mount_point {
						volume = "{{.ContainerDatastoreID}}"
						size   = "1G"
						path   = "/mnt/data"
						backup = %t
				    }
				    initialization {
				  		hostname = "test"
						ip_config {
						  	ipv4 {
								address = "dhcp"
						  	}
						}
				    }
				    network_interface {
				  	    name = "vmbr0"
				    }
				    operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
				    }
				}`, backup))
	}

	var volume string

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: config(false),
				Check: func(s *terraform.State) error {
					volume = s.RootModule().Resources[accTestContainerName].Primary.Attributes["mount_point.0.volume"]
					require.NotEmpty(te.t, volume)

					return nil
				},
			},
			{
				// the change the provider sends on update, left pending as the container is not rebooted
				PreConfig: func() {
					size := "1G"

					err := te.NodeClient().Container(accTestContainerID).UpdateContainer(t.Context(), &containers.UpdateRequestBody{
						MountPoints: containers.CustomMountPoints{
							"mp0": &containers.CustomMountPoint{
								Backup:     proxmoxtypes.CustomBool(true).Pointer(),
								DiskSize:   &size,
								MountPoint: "/mnt/data",
								Volume:     volume,
							},
						},
					})
					require.NoError(te.t, err)
				},
				Config: config(true),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: func(s *terraform.State) error {
					attrs := s.RootModule().Resources[accTestContainerName].Primary.Attributes
					require.Equal(te.t, volume, attrs["mount_point.0.volume"])
					require.Equal(te.t, "true", attrs["mount_point.0.backup"])

					return nil
				},
			},
		},
	})
}

func TestAccResourceContainerMountPointVolumeRepoint(t *testing.T) {
	te := InitEnvironment(t)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())

	testAccDownloadContainerTemplate(t, te, imageFileName)

	te.AddTemplateVars(map[string]any{"ImageFileName": imageFileName})

	const ownVolume = -1

	type mount struct {
		holderVolume int
		path         string
	}

	initial := []mount{{0, "/mnt/a"}, {1, "/mnt/b"}}

	tests := []struct {
		name        string
		initial     []mount
		changed     []mount
		changedSize string
		planAfter   plancheck.ResourceActionType
	}{
		{"volumes changed at the same paths", initial, []mount{{1, "/mnt/a"}, {0, "/mnt/b"}}, "1G", plancheck.ResourceActionNoop},
		{"volumes changed and paths swapped", initial, []mount{{1, "/mnt/b"}, {0, "/mnt/a"}}, "1G", plancheck.ResourceActionNoop},
		{"other volumes at swapped paths", initial, []mount{{2, "/mnt/b"}, {3, "/mnt/a"}}, "1G", plancheck.ResourceActionNoop},
		{
			"own volume changed to another volume",
			[]mount{{ownVolume, "/mnt/a"}},
			[]mount{{0, "/mnt/a"}},
			"1G",
			plancheck.ResourceActionNoop,
		},
		{"volumes changed with another size", initial, []mount{{1, "/mnt/a"}, {0, "/mnt/b"}}, "2G", plancheck.ResourceActionUpdate},
	}

	var holderMountPoints strings.Builder

	for i := range 4 {
		fmt.Fprintf(&holderMountPoints, `
				    mount_point {
						volume = "{{.ContainerDatastoreID}}"
						size   = "1G"
						path   = "/mnt/%d"
				    }`, i)
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			holderID := 100000 + rand.Intn(99999)
			containerID := holderID + 1

			config := func(mounts []mount, size string) string {
				var mountPoints strings.Builder

				for _, m := range mounts {
					volume := fmt.Sprintf("proxmox_virtual_environment_container.holder.mount_point[%d].path_in_datastore", m.holderVolume)
					if m.holderVolume == ownVolume {
						volume = `"{{.ContainerDatastoreID}}"`
					}

					fmt.Fprintf(&mountPoints, `
					    mount_point {
							volume = %s
							size   = %q
							path   = %q
					    }`, volume, size, m.path)
				}

				return te.RenderConfig(fmt.Sprintf(`
				resource "proxmox_virtual_environment_container" "holder" {
				    node_name = "{{.NodeName}}"
					vm_id     = %d
					started   = false
				    disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 1
					}`+holderMountPoints.String()+`
				    initialization {
				  		hostname = "test-holder"
				    }
				    operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
				    }
				}

				resource "proxmox_virtual_environment_container" "test_container" {
				    node_name = "{{.NodeName}}"
					vm_id     = %d
					started   = false
				    disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 1
					}`+mountPoints.String()+`
				    initialization {
				  		hostname = "test-repoint"
				    }
				    operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
				    }
				}`, holderID, containerID))
			}

			var ownVolumes []string

			checkMountPoints := func(mounts []mount) resource.TestCheckFunc {
				return func(s *terraform.State) error {
					holder := s.RootModule().Resources["proxmox_virtual_environment_container.holder"]
					require.NotNil(t, holder, "holder is missing from state")

					ct := te.NodeClient().Container(containerID)

					ctInfo, err := ct.GetContainer(t.Context())
					require.NoError(t, err, "failed to get container")
					require.Len(t, ctInfo.MountPoints, len(mounts))

					mounted := map[string]bool{}

					for i, m := range mounts {
						mp := ctInfo.MountPoints[fmt.Sprintf("mp%d", i)]
						require.NotNil(t, mp, "mp%d is missing", i)
						require.Equal(t, m.path, mp.MountPoint, "mp%d is mounted at a different path", i)

						mounted[mp.Volume] = true

						if m.holderVolume == ownVolume {
							ownVolumes = append(ownVolumes, mp.Volume)

							continue
						}

						volume := holder.Primary.Attributes[fmt.Sprintf("mount_point.%d.path_in_datastore", m.holderVolume)]
						require.NotEmpty(t, volume)
						require.Equal(t, volume, mp.Volume, "mp%d is backed by a different volume", i)
					}

					var rawConfig struct {
						Data map[string]any `json:"data"`
					}

					require.NoError(t, ct.DoRequest(t.Context(), http.MethodGet, ct.ExpandPath("config"), nil, &rawConfig))

					var unused []any

					for key, value := range rawConfig.Data {
						if strings.HasPrefix(key, "unused") {
							unused = append(unused, value)
						}
					}

					for _, volume := range ownVolumes {
						if !mounted[volume] {
							require.Contains(t, unused, volume, "detached volume is not kept as unused")
						}
					}

					return nil
				}
			}

			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: te.AccProviders,
				Steps: []resource.TestStep{
					{
						Config: config(tt.initial, "1G"),
						Check:  checkMountPoints(tt.initial),
					},
					{
						Config: config(tt.changed, tt.changedSize),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{
								plancheck.ExpectResourceAction(accTestContainerName, plancheck.ResourceActionUpdate),
							},
							PostApplyPostRefresh: []plancheck.PlanCheck{
								plancheck.ExpectResourceAction(accTestContainerName, tt.planAfter),
							},
						},
						ExpectNonEmptyPlan: tt.planAfter != plancheck.ResourceActionNoop,
						Check:              checkMountPoints(tt.changed),
					},
				},
			})
		})
	}

	t.Run("own volumes swapped on a running container", func(t *testing.T) {
		containerID := 100000 + rand.Intn(99999)

		config := te.RenderConfig(fmt.Sprintf(`
		variable "first" {
			type    = string
			default = "{{.ContainerDatastoreID}}"
		}

		variable "second" {
			type    = string
			default = "{{.ContainerDatastoreID}}"
		}

		resource "proxmox_virtual_environment_container" "test_container" {
		    node_name = "{{.NodeName}}"
			vm_id     = %d
		    disk {
				datastore_id = "{{.ContainerDatastoreID}}"
				size         = 1
			}
		    mount_point {
				volume = var.first
				size   = "1G"
				path   = "/mnt/a"
		    }
		    mount_point {
				volume = var.second
				size   = "1G"
				path   = "/mnt/b"
		    }
		    initialization {
		  		hostname = "test-repoint-own"
				ip_config {
				  	ipv4 {
						address = "dhcp"
				  	}
				}
		    }
		    network_interface {
		  	    name = "vmbr0"
		    }
		    operating_system {
				template_file_id = "local:vztmpl/{{.ImageFileName}}"
				type             = "alpine"
		    }
		}`, containerID))

		var volumes [2]string

		getVolumes := func() [2]string {
			ct := te.NodeClient().Container(containerID)

			ctInfo, err := ct.GetContainer(t.Context())
			require.NoError(t, err, "failed to get container")
			require.Len(t, ctInfo.MountPoints, 2)
			require.Equal(t, "/mnt/a", ctInfo.MountPoints["mp0"].MountPoint)
			require.Equal(t, "/mnt/b", ctInfo.MountPoints["mp1"].MountPoint)

			status, err := ct.GetContainerStatus(t.Context())
			require.NoError(t, err, "failed to get container status")
			require.Equal(t, "running", status.Status)

			return [2]string{ctInfo.MountPoints["mp0"].Volume, ctInfo.MountPoints["mp1"].Volume}
		}

		resource.Test(t, resource.TestCase{
			ProtoV6ProviderFactories: te.AccProviders,
			Steps: []resource.TestStep{
				{
					Config: config,
					Check: func(*terraform.State) error {
						volumes = getVolumes()
						require.NotEqual(t, volumes[0], volumes[1])

						return nil
					},
				},
				{
					PreConfig: func() {
						t.Setenv("TF_VAR_first", volumes[1])
						t.Setenv("TF_VAR_second", volumes[0])
					},
					Config: config,
					ConfigPlanChecks: resource.ConfigPlanChecks{
						PreApply: []plancheck.PlanCheck{
							plancheck.ExpectResourceAction(accTestContainerName, plancheck.ResourceActionUpdate),
						},
					},
					Check: func(*terraform.State) error {
						require.Equal(t, [2]string{volumes[1], volumes[0]}, getVolumes())

						return nil
					},
				},
			},
		})
	})
}

// TestAccResourceContainerMountPointBindMount verifies that mount_point.volume accepts an
// absolute host path to bind-mount a host directory into the container. Bind mounts take a
// different code path than volume mounts: the API stores the host path verbatim in the
// "volume" token and requires root@pam authentication.
func TestAccResourceContainerMountPointBindMount(t *testing.T) {
	te := InitEnvironment(t)
	accTestContainerID := 100000 + rand.Intn(99999)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())

	testAccDownloadContainerTemplate(t, te, imageFileName)

	te.AddTemplateVars(map[string]interface{}{
		"ImageFileName":   imageFileName,
		"TestContainerID": accTestContainerID,
	})

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
					node_name = "{{.NodeName}}"
					vm_id     = {{ .TestContainerID }}
					started   = false
					disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 4
					}
					mount_point {
						# bind mount: absolute host path is mounted into the container
						volume = "/var/log"
						path   = "/mnt/host_logs"
					}
					initialization {
						hostname = "test-bind-mount"
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
					network_interface {
						name = "vmbr0"
					}
					operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
					}
				}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_container.test_container", map[string]string{
						"mount_point.#":        "1",
						"mount_point.0.volume": "/var/log",
						"mount_point.0.path":   "/mnt/host_logs",
					}),
					func(*terraform.State) error {
						ct := te.NodeClient().Container(accTestContainerID)

						ctInfo, err := ct.GetContainer(t.Context())
						require.NoError(te.t, err, "failed to get container")

						mp0, ok := ctInfo.MountPoints["mp0"]
						require.True(te.t, ok, `"mp0" mount point not found`)
						require.NotNil(te.t, mp0, `"mp0" mount point is <nil>`)
						// for bind mounts the API stores the host path in Volume (no "storage:" prefix)
						require.Equal(te.t, "/var/log", mp0.Volume, "bind-mount volume should be the host path")
						require.Equal(te.t, "/mnt/host_logs", mp0.MountPoint)

						return nil
					},
				),
			},
		},
	})
}

func TestAccResourceContainerIpv4Ipv6(t *testing.T) {
	te := InitEnvironment(t)
	accTestContainerID := 100000 + rand.Intn(99999)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())

	testAccDownloadContainerTemplate(t, te, imageFileName)

	te.AddTemplateVars(map[string]interface{}{
		"ImageFileName":   imageFileName,
		"TestContainerID": accTestContainerID,
	})

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_network_linux_bridge" "vmbr1" {
					node_name = "{{ .NodeName }}"
					name = "vmbr1"
				}
				
				resource "proxmox_virtual_environment_container" "test_container" {
					node_name = "{{.NodeName}}"
					vm_id     = {{.TestContainerID}}
					unprivileged = true
					started   = false
					disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 4
					}
					initialization {
						hostname = "test-hostname-1"
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
					network_interface {
						name = "vmbr0"
					}
					operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
					}
				}
				`),
			},
			{
				Config: te.RenderConfig(`
			resource "proxmox_virtual_environment_network_linux_bridge" "vmbr1" {
				node_name = "{{ .NodeName }}"
				name = "vmbr1"
			}
			resource "proxmox_virtual_environment_container" "test_container" {
				node_name = "{{.NodeName}}"
				vm_id     = {{.TestContainerID}}
				unprivileged = true
				started   = false
				disk {
					datastore_id = "{{.ContainerDatastoreID}}"
					size         = 4
				}
				initialization {
					hostname = "test-hostname-1"
					ip_config {
						ipv4 {
							address = "dhcp"
						}
					}
				}
				network_interface {
					name = "vmbr0"
					bridge = "vmbr0"
				}
				network_interface {
					name = "vmbr1"
					bridge = "vmbr1"
				}

				operating_system {
					template_file_id = "local:vztmpl/{{.ImageFileName}}"
					type             = "alpine"
				}
			}`),
			},
		},
	})
}

func TestAccResourceContainerWaitForIPFilter(t *testing.T) {
	te := InitEnvironment(t)
	accTestContainerID := 100000 + rand.Intn(99999)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())

	testAccDownloadContainerTemplate(t, te, imageFileName)

	te.AddTemplateVars(map[string]interface{}{
		"ImageFileName":   imageFileName,
		"TestContainerID": accTestContainerID,
	})

	// DHCP isn't reliable in every test environment, so this relies on the link-local IPv6 address
	// the kernel always assigns to eth0. Default waiting rejects it; an explicit fe80::/10 opts in.
	// eth1 carries a static global address that default waiting would accept, like docker0 does.
	containerConfig := func(waitForIP string) string {
		return te.RenderConfig(`
		resource "proxmox_virtual_environment_container" "test_container" {
			node_name = "{{.NodeName}}"
			vm_id     = {{.TestContainerID}}
			unprivileged = true
			disk {
				datastore_id = "{{.ContainerDatastoreID}}"
				size         = 4
			}
			initialization {
				hostname = "test-wait-filter"
				ip_config {
					ipv4 {
						address = "dhcp"
					}
				}
				ip_config {
					ipv4 {
						address = "192.0.2.10/24"
					}
				}
			}
			network_interface {
				name = "eth0"
			}
			network_interface {
				name = "eth1"
			}
			operating_system {
				template_file_id = "local:vztmpl/{{.ImageFileName}}"
				type             = "alpine"
			}
			wait_for_ip {
				` + waitForIP + `
			}
		}`)
	}

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: containerConfig(`
				ipv4  = true
				cidrs = ["fe80::/10"]`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`ipv4 = true requires at least one IPv4 entry in cidrs`),
			},
			{
				Config: containerConfig(`
				ipv6  = true
				cidrs = ["10.0.0.0/8"]`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`ipv6 = true requires at least one IPv6 entry in cidrs`),
			},
			{
				Config:      containerConfig(`cidrs = ["10.0.0.0/08"]`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`to be a valid CIDR Value`),
			},
			{
				Config:      containerConfig(`interfaces = ["eth("]`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`error parsing regexp`),
			},
			{
				Config: containerConfig(`
				ipv6       = true
				interfaces = ["eth0"]
				cidrs      = ["fe80::/10"]`),
				Check: ResourceAttributesSet(accTestContainerName, []string{"ipv6.eth0"}),
			},
			{
				Config: containerConfig(`
				ipv4  = true
				cidrs = ["192.0.2.0/24"]`),
				Check: ResourceAttributes(accTestContainerName, map[string]string{"ipv4.eth1": "^192.0.2.10$"}),
			},
			{
				Config: containerConfig(`
				ipv4       = true
				interfaces = ["eth1"]`),
				Check: ResourceAttributes(accTestContainerName, map[string]string{"ipv4.eth1": "^192.0.2.10$"}),
			},
			{
				// Same running container (wait_for_ip changes are provider-local), so empty maps prove the filter
				// rejected eth1's global address.
				Config: containerConfig(`
				interfaces = ["eth0"]
				cidrs      = ["192.0.2.0/24"]`),
				Check: ResourceAttributes(accTestContainerName, map[string]string{
					"ipv4.%": "0",
					"ipv6.%": "0",
				}),
			},
		},
	})
}

func TestAccResourceContainerWaitForIPTimeout(t *testing.T) {
	te := InitEnvironment(t)
	accTestContainerID := 100000 + rand.Intn(99999)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())

	testAccDownloadContainerTemplate(t, te, imageFileName)

	te.AddTemplateVars(map[string]interface{}{
		"ImageFileName":   imageFileName,
		"TestContainerID": accTestContainerID,
	})

	containerConfig := func(started bool, hostname string) string {
		return te.RenderConfig(fmt.Sprintf(`
		resource "proxmox_virtual_environment_container" "test_container" {
			node_name    = "{{.NodeName}}"
			vm_id        = {{.TestContainerID}}
			unprivileged = true
			started      = %t
			disk {
				datastore_id = "{{.ContainerDatastoreID}}"
				size         = 4
			}
			initialization {
				hostname = "%s"
			}
			network_interface {
				name = "eth0"
			}
			network_interface {
				name = "eth1"
			}
			operating_system {
				template_file_id = "local:vztmpl/{{.ImageFileName}}"
				type             = "alpine"
			}
			wait_for_ip {
				cidrs   = ["192.0.2.0/24"]
				timeout = "2m"
			}
		}`, started, hostname))
	}

	// eth1 gets its address well after the container starts, past the old fixed 10s wait
	var lateAddress chan error

	addAddressLate := func() {
		lateAddress = make(chan error, 1)

		go func() {
			_, err := te.ExecuteNodeCommandsContext(context.Background(), []string{fmt.Sprintf(
				"for i in $(seq 1 300); do pct status %[1]d | grep -q running && break; sleep 1; done; sleep 20; "+
					"pct exec %[1]d -- ip link set eth1 up && pct exec %[1]d -- ip addr add 192.0.2.10/24 dev eth1",
				accTestContainerID,
			)})
			lateAddress <- err
		}()
	}

	addressAdded := func(*terraform.State) error {
		return <-lateAddress
	}

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				PreConfig: addAddressLate,
				Config:    containerConfig(true, "test-wait-timeout"),
				Check: resource.ComposeTestCheckFunc(
					addressAdded,
					ResourceAttributes(accTestContainerName, map[string]string{"ipv4.eth1": "^192.0.2.10$"}),
				),
			},
			{
				Config: containerConfig(false, "test-wait-timeout"),
			},
			{
				PreConfig: addAddressLate,
				Config:    containerConfig(true, "test-wait-timeout"),
				Check: resource.ComposeTestCheckFunc(
					addressAdded,
					ResourceAttributes(accTestContainerName, map[string]string{"ipv4.eth1": "^192.0.2.10$"}),
				),
			},
			{
				// hostname changes need a reboot, which drops the address again
				PreConfig: addAddressLate,
				Config:    containerConfig(true, "test-wait-timeout-reboot"),
				Check: resource.ComposeTestCheckFunc(
					addressAdded,
					ResourceAttributes(accTestContainerName, map[string]string{"ipv4.eth1": "^192.0.2.10$"}),
				),
			},
		},
	})
}

func TestAccResourceContainerEnvironmentVariables(t *testing.T) {
	te := InitEnvironment(t)
	accTestContainerID := 100000 + rand.Intn(99999)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())

	testAccDownloadContainerTemplate(t, te, imageFileName)

	te.AddTemplateVars(map[string]interface{}{
		"ImageFileName":   imageFileName,
		"TestContainerID": accTestContainerID,
	})

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
					node_name = "{{.NodeName}}"
					vm_id     = {{.TestContainerID}}
					unprivileged = true
					disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 4
					}
					initialization {
						hostname = "test-env-vars"
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
					network_interface {
						name = "vmbr0"
					}
					operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
					}
					environment_variables = {
						FOO = "bar"
						BAZ = "qux"
					}
				}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"initialization.0.hostname": "test-env-vars",
						"environment_variables.FOO": "bar",
						"environment_variables.BAZ": "qux",
						"environment_variables.%":   "2",
					}),
					func(*terraform.State) error {
						ct := te.NodeClient().Container(accTestContainerID)
						ctInfo, err := ct.GetContainer(t.Context())
						require.NoError(te.t, err, "failed to get container")
						require.NotNil(te.t, ctInfo.EnvironmentVariables, "environment_variables should not be nil")
						require.Equal(te.t, "bar", (*ctInfo.EnvironmentVariables)["FOO"])
						require.Equal(te.t, "qux", (*ctInfo.EnvironmentVariables)["BAZ"])

						return nil
					},
				),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
					node_name = "{{.NodeName}}"
					vm_id     = {{.TestContainerID}}
					unprivileged = true
					disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 4
					}
					initialization {
						hostname = "test-env-vars"
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
					network_interface {
						name = "vmbr0"
					}
					operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
					}
					environment_variables = {
						FOO = "updated"
						NEW_VAR = "new_value"
					}
				}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"environment_variables.FOO":     "updated",
						"environment_variables.NEW_VAR": "new_value",
						"environment_variables.%":       "2",
					}),
					func(*terraform.State) error {
						ct := te.NodeClient().Container(accTestContainerID)
						ctInfo, err := ct.GetContainer(t.Context())
						require.NoError(te.t, err, "failed to get container")
						require.NotNil(te.t, ctInfo.EnvironmentVariables, "environment_variables should not be nil")
						require.Equal(te.t, "updated", (*ctInfo.EnvironmentVariables)["FOO"])
						require.Equal(te.t, "new_value", (*ctInfo.EnvironmentVariables)["NEW_VAR"])
						_, hasBaz := (*ctInfo.EnvironmentVariables)["BAZ"]
						require.False(te.t, hasBaz, "BAZ should be removed")

						return nil
					},
				),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
					node_name = "{{.NodeName}}"
					vm_id     = {{.TestContainerID}}
					unprivileged = true
					disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 4
					}
					initialization {
						hostname = "test-env-vars"
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
					network_interface {
						name = "vmbr0"
					}
					operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
					}
				}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"environment_variables.%": "0",
					}),
					func(*terraform.State) error {
						ct := te.NodeClient().Container(accTestContainerID)
						ctInfo, err := ct.GetContainer(t.Context())
						require.NoError(te.t, err, "failed to get container")
						if ctInfo.EnvironmentVariables != nil {
							require.Empty(te.t, *ctInfo.EnvironmentVariables, "environment_variables should be empty")
						}

						return nil
					},
				),
			},
		},
	})
}

// TestAccResourceContainerMountExistingVolumeWithSize verifies that mounting an existing
// subvolume with an explicit size works correctly (issue #2490). The size parameter should
// be sent as a separate `size=` parameter in the mount point config, not appended to the
// volume name.
//
// This test creates a container with a mount point, then in step 2 updates it specifying
// the existing volume explicitly along with size. This exercises the update code path fix.
func TestAccResourceContainerMountExistingVolumeWithSize(t *testing.T) {
	te := InitEnvironment(t)
	accTestContainerID := 100000 + rand.Intn(99999)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())

	testAccDownloadContainerTemplate(t, te, imageFileName)

	te.AddTemplateVars(map[string]interface{}{
		"ImageFileName":   imageFileName,
		"TestContainerID": accTestContainerID,
	})

	var createdVolumeName string

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				// step 1: create container with a new mount point (creates volume)
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
				    node_name = "{{.NodeName}}"
					vm_id     = {{ .TestContainerID }}
				  	started   = false
				    disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 4
					}
				    mount_point {
						volume = "{{.ContainerDatastoreID}}"
						size   = "4G"
						path   = "/mnt/data"
				    }
				    initialization {
				  		hostname = "test-mount-existing"
						ip_config {
						  	ipv4 {
								address = "dhcp"
						  	}
						}
				    }
				    network_interface {
				  	    name = "vmbr0"
				    }
				    operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
				    }
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_container.test_container", map[string]string{
						"mount_point.#":      "1",
						"mount_point.0.size": "4G",
						"mount_point.0.path": "/mnt/data",
					}),
					func(s *terraform.State) error {
						rs, ok := s.RootModule().Resources["proxmox_virtual_environment_container.test_container"]
						if !ok {
							return fmt.Errorf("test_container not found")
						}
						createdVolumeName = rs.Primary.Attributes["mount_point.0.volume"]
						t.Logf("Created volume: %s", createdVolumeName)
						// verify volume name has the expected format (datastore:volume-id)
						if !strings.Contains(createdVolumeName, ":") {
							return fmt.Errorf("volume name should contain colon: %s", createdVolumeName)
						}
						return nil
					},
				),
			},
			{
				// step 2: add a second mount point while keeping the first one
				// this tests that existing mount points with size are handled correctly during update
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
				    node_name = "{{.NodeName}}"
					vm_id     = {{ .TestContainerID }}
				  	started   = false
				    disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 4
					}
				    mount_point {
						volume = "{{.ContainerDatastoreID}}"
						size   = "4G"
						path   = "/mnt/data"
				    }
				    mount_point {
						volume = "{{.ContainerDatastoreID}}"
						size   = "2G"
						path   = "/mnt/data2"
				    }
				    initialization {
				  		hostname = "test-mount-existing"
						ip_config {
						  	ipv4 {
								address = "dhcp"
						  	}
						}
				    }
				    network_interface {
				  	    name = "vmbr0"
				    }
				    operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
				    }
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_container.test_container", map[string]string{
						"mount_point.#": "2",
					}),
					func(s *terraform.State) error {
						rs, ok := s.RootModule().Resources["proxmox_virtual_environment_container.test_container"]
						if !ok {
							return fmt.Errorf("test_container not found")
						}

						// verify both mount points exist and have correct attributes
						mp0Volume := rs.Primary.Attributes["mount_point.0.volume"]
						mp0Size := rs.Primary.Attributes["mount_point.0.size"]
						mp1Volume := rs.Primary.Attributes["mount_point.1.volume"]
						mp1Size := rs.Primary.Attributes["mount_point.1.size"]

						t.Logf("MP0: volume=%s, size=%s", mp0Volume, mp0Size)
						t.Logf("MP1: volume=%s, size=%s", mp1Volume, mp1Size)

						// verify volumes have proper format (not mangled)
						if !strings.Contains(mp0Volume, ":") || !strings.Contains(mp1Volume, ":") {
							return fmt.Errorf("volume names should contain colon: mp0=%s, mp1=%s", mp0Volume, mp1Volume)
						}

						return nil
					},
				),
			},
		},
	})
}

// TestAccResourceContainerMountPointVolumeReference verifies that the mount_point.volume
// attribute can be referenced by another resource without causing "inconsistent final plan"
// errors. This requires mount_point.volume to be marked as Computed in the schema.
func TestAccResourceContainerMountPointVolumeReference(t *testing.T) {
	te := InitEnvironment(t)
	accTestContainerID1 := 100000 + rand.Intn(99999)
	accTestContainerID2 := accTestContainerID1 + 1
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())

	testAccDownloadContainerTemplate(t, te, imageFileName)

	te.AddTemplateVars(map[string]interface{}{
		"ImageFileName":    imageFileName,
		"TestContainerID1": accTestContainerID1,
		"TestContainerID2": accTestContainerID2,
	})

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				// create two containers where the second references the first's mount_point volume
				// this tests that mount_point.volume is properly marked as Computed
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "source" {
				    node_name = "{{.NodeName}}"
					vm_id     = {{ .TestContainerID1 }}
				  	started   = false
				    disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 4
					}
				    mount_point {
						volume = "{{.ContainerDatastoreID}}"
						size   = "4G"
						path   = "/mnt/data"
				    }
				    initialization {
				  		hostname = "source"
						ip_config {
						  	ipv4 {
								address = "dhcp"
						  	}
						}
				    }
				    network_interface {
				  	    name = "vmbr0"
				    }
				    operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
				    }
				}

				resource "proxmox_virtual_environment_container" "target" {
				    node_name  = "{{.NodeName}}"
					vm_id      = {{ .TestContainerID2 }}
				  	started    = false
					depends_on = [proxmox_virtual_environment_container.source]
				    disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 4
					}
					# reference the path_in_datastore from source container (computed attribute for cross-resource refs)
				    mount_point {
						volume = proxmox_virtual_environment_container.source.mount_point[0].path_in_datastore
						size   = "4G"
						path   = "/mnt/shared"
				    }
				    initialization {
				  		hostname = "target"
						ip_config {
						  	ipv4 {
								address = "dhcp"
						  	}
						}
				    }
				    network_interface {
				  	    name = "vmbr0"
				    }
				    operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
				    }
				}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_container.source", map[string]string{
						"mount_point.#": "1",
					}),
					ResourceAttributes("proxmox_virtual_environment_container.target", map[string]string{
						"mount_point.#": "1",
					}),
					func(s *terraform.State) error {
						rs1, ok := s.RootModule().Resources["proxmox_virtual_environment_container.source"]
						if !ok {
							return fmt.Errorf("source container not found")
						}
						rs2, ok := s.RootModule().Resources["proxmox_virtual_environment_container.target"]
						if !ok {
							return fmt.Errorf("target container not found")
						}

						sourcePath := rs1.Primary.Attributes["mount_point.0.path_in_datastore"]
						targetPath := rs2.Primary.Attributes["mount_point.0.path_in_datastore"]

						t.Logf("Source path_in_datastore: %s", sourcePath)
						t.Logf("Target path_in_datastore: %s", targetPath)

						// verify both containers reference the same volume
						if sourcePath != targetPath {
							return fmt.Errorf("path_in_datastore don't match: source=%s, target=%s", sourcePath, targetPath)
						}

						// verify the path_in_datastore has the expected format (datastore:volume-id)
						if !strings.Contains(sourcePath, ":") {
							return fmt.Errorf("source path_in_datastore should have format datastore:id, got: %s", sourcePath)
						}

						return nil
					},
				),
			},
		},
	})
}

// Test that start_on_boot and features are applied on cloned containers and can be updated.
// See https://github.com/bpg/terraform-provider-proxmox/issues/794
func TestAccResourceContainerCloneStartOnBoot(t *testing.T) {
	te := InitEnvironment(t)
	accTestContainerID := 100000 + rand.Intn(99999)
	accTestContainerIDClone := 100000 + rand.Intn(99999)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())

	testAccDownloadContainerTemplate(t, te, imageFileName)

	te.AddTemplateVars(map[string]interface{}{
		"ImageFileName":        imageFileName,
		"TestContainerID":      accTestContainerID,
		"TestContainerIDClone": accTestContainerIDClone,
	})

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				// Step 1: Create a template and clone it with start_on_boot=true and features.nesting=true
				Config: te.RenderConfig(`
			resource "proxmox_virtual_environment_container" "test_container" {
				node_name = "{{.NodeName}}"
				vm_id     = {{.TestContainerID}}
				template  = true
				disk {
					datastore_id = "{{.ContainerDatastoreID}}"
					size         = 4
				}
				initialization {
					hostname = "test"
					ip_config {
						ipv4 {
						  address = "dhcp"
						}
					}
				}
				network_interface {
					name = "vmbr0"
				}
				operating_system {
					template_file_id = "local:vztmpl/{{.ImageFileName}}"
					type             = "alpine"
				}
			}
			resource "proxmox_virtual_environment_container" "test_container_clone" {
				depends_on = [proxmox_virtual_environment_container.test_container]
				node_name  = "{{.NodeName}}"
				vm_id      = {{.TestContainerIDClone}}
				start_on_boot = true

				features {
					nesting = true
				}

				clone {
					vm_id = proxmox_virtual_environment_container.test_container.id
				}

				initialization {
					hostname = "test-clone"
				}
			}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_container.test_container_clone", map[string]string{
						"start_on_boot":      "true",
						"features.0.nesting": "true",
					}),
					func(*terraform.State) error {
						ct := te.NodeClient().Container(accTestContainerIDClone)

						ctInfo, err := ct.GetContainer(t.Context())
						require.NoError(te.t, err, "failed to get container")

						require.NotNil(te.t, ctInfo.StartOnBoot, "start_on_boot should not be nil")
						require.True(te.t, bool(*ctInfo.StartOnBoot), "start_on_boot should be true in Proxmox")

						require.NotNil(te.t, ctInfo.Features, "features should not be nil")
						require.NotNil(te.t, ctInfo.Features.Nesting, "features.nesting should not be nil")
						require.True(te.t, bool(*ctInfo.Features.Nesting), "features.nesting should be true in Proxmox")

						return nil
					},
				),
			},
			{
				// Step 2: Update start_on_boot to false
				Config: te.RenderConfig(`
			resource "proxmox_virtual_environment_container" "test_container" {
				node_name = "{{.NodeName}}"
				vm_id     = {{.TestContainerID}}
				template  = true
				disk {
					datastore_id = "{{.ContainerDatastoreID}}"
					size         = 4
				}
				initialization {
					hostname = "test"
					ip_config {
						ipv4 {
						  address = "dhcp"
						}
					}
				}
				network_interface {
					name = "vmbr0"
				}
				operating_system {
					template_file_id = "local:vztmpl/{{.ImageFileName}}"
					type             = "alpine"
				}
			}
			resource "proxmox_virtual_environment_container" "test_container_clone" {
				depends_on = [proxmox_virtual_environment_container.test_container]
				node_name  = "{{.NodeName}}"
				vm_id      = {{.TestContainerIDClone}}
				start_on_boot = false

				features {
					nesting = true
				}

				clone {
					vm_id = proxmox_virtual_environment_container.test_container.id
				}

				initialization {
					hostname = "test-clone"
				}
			}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_container.test_container_clone", map[string]string{
						"start_on_boot": "false",
					}),
					func(*terraform.State) error {
						ct := te.NodeClient().Container(accTestContainerIDClone)

						ctInfo, err := ct.GetContainer(t.Context())
						require.NoError(te.t, err, "failed to get container")

						// Proxmox may return nil for onboot when it's false (default), or explicitly false
						if ctInfo.StartOnBoot != nil {
							require.False(te.t, bool(*ctInfo.StartOnBoot), "start_on_boot should be false in Proxmox")
						}

						return nil
					},
				),
			},
		},
	})
}

func TestAccResourceContainerIDMap(t *testing.T) {
	te := InitEnvironment(t)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())
	testAccDownloadContainerTemplate(t, te, imageFileName)

	accTestContainerID := 100000 + rand.Intn(99999)

	te.AddTemplateVars(map[string]interface{}{
		"ImageFileName":   imageFileName,
		"TestContainerID": accTestContainerID,
		"TimeoutDelete":   300,
	})

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				// Step 1: Create container with idmap entries
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
					node_name = "{{.NodeName}}"
					vm_id     = {{.TestContainerID}}
					timeout_delete = {{ .TimeoutDelete }}
					unprivileged = true
					started = false
					disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 4
					}
					idmap {
						type         = "uid"
						container_id = 0
						host_id      = 100000
						size         = 65536
					}
					idmap {
						type         = "gid"
						container_id = 0
						host_id      = 100000
						size         = 65536
					}
					initialization {
						hostname = "test-idmap"
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
					network_interface {
						name = "vmbr0"
					}
					operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
					}
				}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"idmap.#":              "2",
						"idmap.0.type":         "uid",
						"idmap.0.container_id": "0",
						"idmap.0.host_id":      "100000",
						"idmap.0.size":         "65536",
						"idmap.1.type":         "gid",
						"idmap.1.container_id": "0",
						"idmap.1.host_id":      "100000",
						"idmap.1.size":         "65536",
					}),
					func(*terraform.State) error {
						ct := te.NodeClient().Container(accTestContainerID)

						ctInfo, err := ct.GetContainer(t.Context())
						require.NoError(te.t, err, "failed to get container")

						require.Len(te.t, ctInfo.LXCConfig.IDMaps, 2)
						require.Equal(te.t, "uid", ctInfo.LXCConfig.IDMaps[0].Type)
						require.Equal(te.t, 0, ctInfo.LXCConfig.IDMaps[0].ContainerID)
						require.Equal(te.t, 100000, ctInfo.LXCConfig.IDMaps[0].HostID)
						require.Equal(te.t, 65536, ctInfo.LXCConfig.IDMaps[0].Size)
						require.Equal(te.t, "gid", ctInfo.LXCConfig.IDMaps[1].Type)
						require.Len(te.t, ctInfo.LXCConfig.Raw, 2, "Raw should preserve all LXC entries")

						return nil
					},
				),
			},
			{
				// Step 2: Update idmap entries
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
					node_name = "{{.NodeName}}"
					vm_id     = {{.TestContainerID}}
					timeout_delete = {{ .TimeoutDelete }}
					unprivileged = true
					started = false
					disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 4
					}
					idmap {
						type         = "uid"
						container_id = 0
						host_id      = 100000
						size         = 65536
					}
					idmap {
						type         = "gid"
						container_id = 0
						host_id      = 100000
						size         = 44
					}
					idmap {
						type         = "gid"
						container_id = 44
						host_id      = 44
						size         = 1
					}
					initialization {
						hostname = "test-idmap"
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
					network_interface {
						name = "vmbr0"
					}
					operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
					}
				}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"idmap.#":              "3",
						"idmap.1.size":         "44",
						"idmap.2.type":         "gid",
						"idmap.2.container_id": "44",
						"idmap.2.host_id":      "44",
						"idmap.2.size":         "1",
					}),
				),
			},
			{
				// Step 3: Remove all idmap entries
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
					node_name = "{{.NodeName}}"
					vm_id     = {{.TestContainerID}}
					timeout_delete = {{ .TimeoutDelete }}
					unprivileged = true
					started = false
					disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 4
					}
					initialization {
						hostname = "test-idmap"
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
					network_interface {
						name = "vmbr0"
					}
					operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
					}
				}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"idmap.#": "0",
					}),
					func(*terraform.State) error {
						ct := te.NodeClient().Container(accTestContainerID)

						ctInfo, err := ct.GetContainer(t.Context())
						require.NoError(te.t, err, "failed to get container")

						require.Empty(te.t, ctInfo.LXCConfig.IDMaps)

						return nil
					},
				),
			},
		},
	})
}

// TestAccResourceContainerIDMapFirstBoot verifies that a configured idmap is active on the
// container's first boot after create, not only after an out-of-band reboot (issue #2895).
// It inspects the running container's /proc/self/uid_map and /proc/self/gid_map via the node,
// since the API config read-back passes regardless of whether the map is actually applied.
func TestAccResourceContainerIDMapFirstBoot(t *testing.T) {
	te := InitEnvironment(t)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())
	testAccDownloadContainerTemplate(t, te, imageFileName)

	accTestContainerID := 100000 + rand.Intn(99999)

	te.AddTemplateVars(map[string]interface{}{
		"ImageFileName":   imageFileName,
		"TestContainerID": accTestContainerID,
		"TimeoutDelete":   300,
	})

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
					node_name      = "{{.NodeName}}"
					vm_id          = {{.TestContainerID}}
					timeout_delete = {{ .TimeoutDelete }}
					unprivileged   = true
					started        = true
					disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 4
					}
					idmap {
						type         = "uid"
						container_id = 0
						host_id      = 100000
						size         = 1000
					}
					idmap {
						type         = "uid"
						container_id = 1000
						host_id      = 101000
						size         = 64536
					}
					idmap {
						type         = "gid"
						container_id = 0
						host_id      = 100000
						size         = 1000
					}
					idmap {
						type         = "gid"
						container_id = 1000
						host_id      = 101000
						size         = 64536
					}
					initialization {
						hostname = "test-idmap-boot"
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
					network_interface {
						name = "vmbr0"
					}
					operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
					}
				}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					assertContainerIDMapActive(te, accTestContainerID, "/proc/self/uid_map"),
					assertContainerIDMapActive(te, accTestContainerID, "/proc/self/gid_map"),
					assertContainerStartedWithoutReboot(te, accTestContainerID),
				),
			},
		},
	})
}

// assertContainerIDMapActive reads the given map file inside the running container and requires the configured
// second range "1000 101000 64536" to be present. Under the default unprivileged mapping (a single
// "0 100000 65536" line) that row cannot appear, so this fails when the idmap is not active. The map stays within
// root's default subuid/subgid range (100000+65536) so the container can actually start on a stock host.
func assertContainerIDMapActive(te *Environment, containerID int, mapFile string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		out := te.ExecuteNodeCommands([]string{
			fmt.Sprintf("/usr/sbin/pct exec %d -- cat %s", containerID, mapFile),
		})

		for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
			if f := strings.Fields(line); len(f) == 3 && f[0] == "1000" && f[1] == "101000" && f[2] == "64536" {
				return nil
			}
		}

		return fmt.Errorf("%s inside running container should contain the configured mapping (1000 101000 64536), got:\n%s", mapFile, out)
	}
}

// assertContainerStartedWithoutReboot requires a vzstart task and no vzreboot task in the node task list for the
// container. A reboot right after a cold start hangs on guests whose PID 1 cannot handle the halt signal yet. The
// vzstart check is the positive control: PVE hides other users' tasks from a caller without Sys.Audit, so an empty
// listing must fail rather than pass.
func assertContainerStartedWithoutReboot(te *Environment, containerID int) resource.TestCheckFunc {
	return func(*terraform.State) error {
		var resBody struct {
			Data []struct {
				Type string `json:"type"`
			} `json:"data,omitempty"`
		}

		nodeClient := te.NodeClient()
		path := nodeClient.ExpandPath(fmt.Sprintf("tasks?vmid=%d", containerID))

		if err := nodeClient.DoRequest(context.Background(), http.MethodGet, path, nil, &resBody); err != nil {
			return fmt.Errorf("listing tasks for container %d: %w", containerID, err)
		}

		counts := map[string]int{}
		for _, task := range resBody.Data {
			counts[task.Type]++
		}

		if counts["vzstart"] == 0 {
			return fmt.Errorf("expected a vzstart task for container %d in the task list, got %v", containerID, counts)
		}

		if counts["vzreboot"] > 0 {
			return fmt.Errorf("expected no vzreboot task for container %d, found %d", containerID, counts["vzreboot"])
		}

		return nil
	}
}

func TestAccResourceContainerIDMapChangeOnStart(t *testing.T) {
	te := InitEnvironment(t)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())
	testAccDownloadContainerTemplate(t, te, imageFileName)

	accTestContainerID := 100000 + rand.Intn(99999)

	te.AddTemplateVars(map[string]interface{}{
		"ImageFileName":   imageFileName,
		"TestContainerID": accTestContainerID,
		"TimeoutDelete":   300,
	})

	containerConfig := func(started bool, idmap string) string {
		return te.RenderConfig(fmt.Sprintf(`
			resource "proxmox_virtual_environment_container" "test_container" {
				node_name      = "{{.NodeName}}"
				vm_id          = {{.TestContainerID}}
				timeout_delete = {{ .TimeoutDelete }}
				unprivileged   = true
				started        = %t
				disk {
					datastore_id = "{{.ContainerDatastoreID}}"
					size         = 4
				}
				%s
				initialization {
					hostname = "test-idmap-change"
					ip_config {
						ipv4 {
							address = "dhcp"
						}
					}
				}
				network_interface {
					name = "vmbr0"
				}
				operating_system {
					template_file_id = "local:vztmpl/{{.ImageFileName}}"
					type             = "alpine"
				}
			}`, started, idmap), WithRootPAMAuth())
	}

	singleRangeIDMap := `
				idmap {
					type         = "uid"
					container_id = 0
					host_id      = 100000
					size         = 65536
				}
				idmap {
					type         = "gid"
					container_id = 0
					host_id      = 100000
					size         = 65536
				}`

	splitRangeIDMap := `
				idmap {
					type         = "uid"
					container_id = 0
					host_id      = 100000
					size         = 1000
				}
				idmap {
					type         = "uid"
					container_id = 1000
					host_id      = 101000
					size         = 64536
				}
				idmap {
					type         = "gid"
					container_id = 0
					host_id      = 100000
					size         = 1000
				}
				idmap {
					type         = "gid"
					container_id = 1000
					host_id      = 101000
					size         = 64536
				}`

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: containerConfig(false, singleRangeIDMap),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"started": "false",
					}),
				),
			},
			{
				// Changing the idmap and starting the container in one apply must be a single cold start with the
				// new mapping, not a start followed by a reboot.
				Config: containerConfig(true, splitRangeIDMap),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"started": "true",
					}),
					assertContainerIDMapActive(te, accTestContainerID, "/proc/self/uid_map"),
					assertContainerIDMapActive(te, accTestContainerID, "/proc/self/gid_map"),
					assertContainerStartedWithoutReboot(te, accTestContainerID),
				),
			},
		},
	})
}

func TestAccResourceContainerEntrypoint(t *testing.T) {
	te := InitEnvironment(t)
	accTestContainerID := 100000 + rand.Intn(99999)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())

	testAccDownloadContainerTemplate(t, te, imageFileName)

	te.AddTemplateVars(map[string]interface{}{
		"ImageFileName":   imageFileName,
		"TestContainerID": accTestContainerID,
	})

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				// Step 1: create without entrypoint — should default to empty string
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
					node_name    = "{{.NodeName}}"
					vm_id        = {{.TestContainerID}}
					unprivileged = true
					disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 4
					}
					initialization {
						hostname = "test-entrypoint"
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
					network_interface {
						name = "vmbr0"
					}
					operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
					}
				}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"initialization.0.entrypoint": "",
					}),
					func(*terraform.State) error {
						ct := te.NodeClient().Container(accTestContainerID)

						ctInfo, err := ct.GetContainer(t.Context())
						require.NoError(te.t, err, "failed to get container")
						require.Nil(te.t, ctInfo.Entrypoint, "entrypoint should be nil in API when not set")

						return nil
					},
				),
			},
			{
				// Step 2: set a custom entrypoint
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
					node_name    = "{{.NodeName}}"
					vm_id        = {{.TestContainerID}}
					unprivileged = true
					disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 4
					}
					initialization {
						hostname   = "test-entrypoint"
						entrypoint = "/sbin/init"
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
					network_interface {
						name = "vmbr0"
					}
					operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
					}
				}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"initialization.0.entrypoint": "/sbin/init",
					}),
					func(*terraform.State) error {
						ct := te.NodeClient().Container(accTestContainerID)

						ctInfo, err := ct.GetContainer(t.Context())
						require.NoError(te.t, err, "failed to get container")
						require.NotNil(te.t, ctInfo.Entrypoint, "entrypoint should be set in API")
						require.Equal(te.t, "/sbin/init", *ctInfo.Entrypoint, "entrypoint value should match")

						return nil
					},
				),
			},
			{
				// Step 3: remove entrypoint — should revert to empty and delete from API
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
					node_name    = "{{.NodeName}}"
					vm_id        = {{.TestContainerID}}
					unprivileged = true
					disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 4
					}
					initialization {
						hostname = "test-entrypoint"
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
					network_interface {
						name = "vmbr0"
					}
					operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
					}
				}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"initialization.0.entrypoint": "",
					}),
					func(*terraform.State) error {
						ct := te.NodeClient().Container(accTestContainerID)

						ctInfo, err := ct.GetContainer(t.Context())
						require.NoError(te.t, err, "failed to get container")
						require.Nil(te.t, ctInfo.Entrypoint, "entrypoint should be nil in API after removal")

						return nil
					},
				),
			},
		},
	})
}

func TestAccResourceContainerCPUUnitsDefault(t *testing.T) {
	te := InitEnvironment(t)
	accTestContainerID := 100000 + rand.Intn(99999)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())

	testAccDownloadContainerTemplate(t, te, imageFileName)

	te.AddTemplateVars(map[string]interface{}{
		"ImageFileName":   imageFileName,
		"TestContainerID": accTestContainerID,
	})

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				// Step 1: create without specifying cpu.units — should use server default (100 on cgroup2),
				// NOT the hardcoded 1024.
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
					node_name    = "{{.NodeName}}"
					vm_id        = {{.TestContainerID}}
					unprivileged = true
					disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 4
					}
					initialization {
						hostname = "test-cpu-units"
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
					network_interface {
						name = "vmbr0"
					}
					operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
					}
				}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					func(*terraform.State) error {
						ct := te.NodeClient().Container(accTestContainerID)

						ctInfo, err := ct.GetContainer(t.Context())
						require.NoError(te.t, err, "failed to get container")

						// When cpu.units is not specified, the provider should NOT send
						// cpuunits=1024 to the API. The API either returns nil (server
						// uses its internal default) or the actual server default (100
						// on cgroup2). Either way, it must NOT be 1024.
						if ctInfo.CPUUnits != nil {
							require.NotEqual(te.t, 1024, *ctInfo.CPUUnits,
								"cpu.units should use server default, not hardcoded 1024")
						}

						return nil
					},
				),
			},
			{
				// Step 2: explicitly set cpu.units — should take effect.
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
					node_name    = "{{.NodeName}}"
					vm_id        = {{.TestContainerID}}
					unprivileged = true
					cpu {
						units = 512
					}
					disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 4
					}
					initialization {
						hostname = "test-cpu-units"
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
					network_interface {
						name = "vmbr0"
					}
					operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
					}
				}`, WithRootPAMAuth()),
				Check: ResourceAttributes(accTestContainerName, map[string]string{
					"cpu.0.units": "512",
				}),
			},
		},
	})
}

func TestAccResourceContainerNetworkInterfacesAboveTen(t *testing.T) {
	te := InitEnvironment(t)
	accTestContainerID := 100000 + rand.Intn(99999)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())

	testAccDownloadContainerTemplate(t, te, imageFileName)

	te.AddTemplateVars(map[string]any{
		"ImageFileName":   imageFileName,
		"TestContainerID": accTestContainerID,
	})

	config := func(count int) string {
		return te.RenderConfig(fmt.Sprintf(`
		resource "proxmox_virtual_environment_container" "test_container" {
			node_name    = "{{.NodeName}}"
			vm_id        = {{.TestContainerID}}
			unprivileged = true
			started      = false
			disk {
				datastore_id = "{{.ContainerDatastoreID}}"
				size         = 4
			}
			initialization {
				hostname = "test-many-nics"
				dynamic "ip_config" {
					for_each = range(%[1]d)
					content {
						ipv4 {
							address = "192.0.2.${ip_config.value + 10}/24"
						}
					}
				}
			}
			dynamic "network_interface" {
				for_each = range(%[1]d)
				content {
					name   = "eth${network_interface.value}"
					bridge = "vmbr0"
				}
			}
			operating_system {
				template_file_id = "local:vztmpl/{{.ImageFileName}}"
				type             = "alpine"
			}
		}`, count), WithRootPAMAuth())
	}

	checkInterfaces := func(count int) resource.TestCheckFunc {
		return resource.ComposeTestCheckFunc(
			ResourceAttributes(accTestContainerName, map[string]string{
				"network_interface.#":          strconv.Itoa(count),
				"initialization.0.ip_config.#": strconv.Itoa(count),
			}),
			func(*terraform.State) error {
				ctInfo, err := te.NodeClient().Container(accTestContainerID).GetContainer(t.Context())
				require.NoError(t, err, "failed to get container")
				require.Len(t, ctInfo.NetworkInterfaces, count)

				last := ctInfo.NetworkInterfaces[fmt.Sprintf("net%d", count-1)]
				require.NotNil(t, last)
				require.Equal(t, fmt.Sprintf("eth%d", count-1), last.Name)
				require.NotNil(t, last.IPv4Address)
				require.Equal(t, fmt.Sprintf("192.0.2.%d/24", count-1+10), *last.IPv4Address)

				return nil
			},
		)
	}

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{Config: config(12), Check: checkInterfaces(12)},
			{Config: config(11), Check: checkInterfaces(11)},
		},
	})
}

// networkInterfaceEnabledRunID marks what the `enabled` tests create, so leftovers can be traced to one run.
//
//nolint:gochecknoglobals
var networkInterfaceEnabledRunID = fmt.Sprintf("%016x", rand.Uint64())

// TestAccResourceContainerNetworkInterfaceEnabled covers `enabled` on create and when toggled on update.
func TestAccResourceContainerNetworkInterfaceEnabled(t *testing.T) {
	if utils.GetAnyStringEnv("TF_ACC") == "" {
		t.Skip("Acceptance tests are disabled")
	}

	te := InitEnvironment(t)
	accTestContainerID := 100000 + rand.Intn(99999)
	hostname := "test-nic-enabled-" + networkInterfaceEnabledRunID
	imageFileName := hostname + "-update-alpine.tar.xz"

	t.Logf("run ID %s: container %d (%s), template file %s", networkInterfaceEnabledRunID, accTestContainerID, hostname, imageFileName)

	testAccDownloadContainerTemplate(t, te, imageFileName)

	te.AddTemplateVars(map[string]any{
		"ImageFileName":   imageFileName,
		"TestContainerID": accTestContainerID,
		"Hostname":        hostname,
	})

	config := func(eth0Enabled, eth1Enabled bool) string {
		return te.RenderConfig(fmt.Sprintf(`
		resource "proxmox_virtual_environment_container" "test_container" {
			node_name     = "{{.NodeName}}"
			vm_id         = {{.TestContainerID}}
			unprivileged  = true
			started       = false
			start_on_boot = false
			disk {
				datastore_id = "{{.ContainerDatastoreID}}"
				size         = 1
			}
			memory {
				dedicated = 16
			}
			initialization {
				hostname = "{{.Hostname}}"
			}
			network_interface {
				name    = "eth0"
				enabled = %t
			}
			network_interface {
				name    = "eth1"
				enabled = %t
			}
			operating_system {
				template_file_id = "local:vztmpl/{{.ImageFileName}}"
				type             = "alpine"
			}
		}`, eth0Enabled, eth1Enabled))
	}

	var macAddresses [2]string

	check := func(eth0Enabled, eth1Enabled bool) resource.TestCheckFunc {
		return resource.ComposeTestCheckFunc(
			ResourceAttributes(accTestContainerName, map[string]string{
				"network_interface.#":         "2",
				"network_interface.0.enabled": strconv.FormatBool(eth0Enabled),
				"network_interface.1.enabled": strconv.FormatBool(eth1Enabled),
			}),
			assertContainerInterfaceLinks(te, accTestContainerID, eth0Enabled, eth1Enabled),
			func(*terraform.State) error {
				ctInfo, err := te.NodeClient().Container(accTestContainerID).GetContainer(t.Context())
				require.NoError(t, err, "failed to get container")

				for i := range macAddresses {
					mac := ctInfo.NetworkInterfaces[fmt.Sprintf("net%d", i)].MACAddress
					require.NotNil(t, mac)

					if macAddresses[i] == "" {
						macAddresses[i] = *mac
					}

					require.Equal(t, macAddresses[i], *mac, "net%d should be updated, not recreated", i)
				}

				return nil
			},
		)
	}

	updateInPlace := resource.ConfigPlanChecks{
		PreApply: []plancheck.PlanCheck{
			plancheck.ExpectResourceAction(accTestContainerName, plancheck.ResourceActionUpdate),
		},
	}

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{Config: config(false, true), Check: check(false, true)},
			{
				Config: config(false, true),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{Config: config(true, true), ConfigPlanChecks: updateInPlace, Check: check(true, true)},
			{Config: config(true, false), ConfigPlanChecks: updateInPlace, Check: check(true, false)},
			{Config: config(false, true), ConfigPlanChecks: updateInPlace, Check: check(false, true)},
		},
	})
}

// TestAccResourceContainerCloneNetworkInterfaceEnabled covers clones that inherit or override disconnected interfaces.
func TestAccResourceContainerCloneNetworkInterfaceEnabled(t *testing.T) {
	if utils.GetAnyStringEnv("TF_ACC") == "" {
		t.Skip("Acceptance tests are disabled")
	}

	te := InitEnvironment(t)
	firstID := 100000 + rand.Intn(99990)
	inheritedID, overriddenID := firstID+1, firstID+2
	hostname := "test-nic-enabled-" + networkInterfaceEnabledRunID
	imageFileName := hostname + "-clone-alpine.tar.xz"

	t.Logf("run ID %s: containers %d (%s-template), %d (%s-inherited), %d (%s-overridden), template file %s",
		networkInterfaceEnabledRunID, firstID, hostname, inheritedID, hostname, overriddenID, hostname, imageFileName)

	testAccDownloadContainerTemplate(t, te, imageFileName)

	te.AddTemplateVars(map[string]any{
		"ImageFileName": imageFileName,
		"TemplateID":    firstID,
		"InheritedID":   inheritedID,
		"OverriddenID":  overriddenID,
		"Hostname":      hostname,
	})

	config := te.RenderConfig(`
	resource "proxmox_virtual_environment_container" "test_container" {
		node_name     = "{{.NodeName}}"
		vm_id         = {{.TemplateID}}
		template      = true
		unprivileged  = true
		started       = false
		start_on_boot = false
		disk {
			datastore_id = "{{.ContainerDatastoreID}}"
			size         = 1
		}
		memory {
			dedicated = 16
		}
		initialization {
			hostname = "{{.Hostname}}-template"
		}
		network_interface {
			name = "eth0"
		}
		network_interface {
			name    = "eth1"
			enabled = false
		}
		operating_system {
			template_file_id = "local:vztmpl/{{.ImageFileName}}"
			type             = "alpine"
		}
	}
	resource "proxmox_virtual_environment_container" "inherited" {
		node_name     = "{{.NodeName}}"
		vm_id         = {{.InheritedID}}
		started       = false
		start_on_boot = false
		clone {
			vm_id = proxmox_virtual_environment_container.test_container.id
		}
		initialization {
			hostname = "{{.Hostname}}-inherited"
		}
	}
	resource "proxmox_virtual_environment_container" "overridden" {
		depends_on    = [proxmox_virtual_environment_container.inherited]
		node_name     = "{{.NodeName}}"
		vm_id         = {{.OverriddenID}}
		started       = false
		start_on_boot = false
		clone {
			vm_id = proxmox_virtual_environment_container.test_container.id
		}
		initialization {
			hostname = "{{.Hostname}}-overridden"
		}
		network_interface {
			name    = "eth0"
			enabled = false
		}
		network_interface {
			name = "eth1"
		}
	}`)

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_container.overridden", map[string]string{
						"network_interface.0.enabled": "false",
						"network_interface.1.enabled": "true",
					}),
					assertContainerInterfaceLinks(te, firstID, true, false),
					assertContainerInterfaceLinks(te, inheritedID, true, false),
					assertContainerInterfaceLinks(te, overriddenID, false, true),
				),
			},
			{
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
		},
	})
}

func assertContainerInterfaceLinks(te *Environment, containerID int, connected ...bool) resource.TestCheckFunc {
	return func(*terraform.State) error {
		ctInfo, err := te.NodeClient().Container(containerID).GetContainer(te.t.Context())
		require.NoError(te.t, err, "failed to get container")
		require.Len(te.t, ctInfo.NetworkInterfaces, len(connected))

		for i, want := range connected {
			key := fmt.Sprintf("net%d", i)
			require.Contains(te.t, ctInfo.NetworkInterfaces, key)

			linkDown := bool(ptr.Or(ctInfo.NetworkInterfaces[key].LinkDown, false))
			require.Equal(te.t, !want, linkDown, "%s link_down on container %d", key, containerID)
		}

		return nil
	}
}

// TestAccResourceContainerCPULimitWithoutCores covers a container whose configuration sets cpulimit but not cores.
// PVE then fills cpus in the status response from cpulimit and returns it as a string, which the read must accept.
func TestAccResourceContainerCPULimitWithoutCores(t *testing.T) {
	te := InitEnvironment(t)
	accTestContainerID := 100000 + rand.Intn(99999)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())

	testAccDownloadContainerTemplate(t, te, imageFileName)

	te.AddTemplateVars(map[string]any{
		"ImageFileName":   imageFileName,
		"TestContainerID": accTestContainerID,
	})

	config := te.RenderConfig(`
	resource "proxmox_virtual_environment_container" "test_container" {
		node_name    = "{{.NodeName}}"
		vm_id        = {{.TestContainerID}}
		started      = false
		unprivileged = true
		cpu {
			limit = 2
		}
		disk {
			datastore_id = "{{.ContainerDatastoreID}}"
			size         = 4
		}
		initialization {
			hostname = "test-cpulimit-without-cores"
		}
		operating_system {
			template_file_id = "local:vztmpl/{{.ImageFileName}}"
			type             = "alpine"
		}
	}`)

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: ResourceAttributes(accTestContainerName, map[string]string{
					"cpu.0.cores": "^0$",
					"cpu.0.limit": "^2$",
				}),
			},
			{
				PreConfig: func() {
					ct := te.NodeClient().Container(accTestContainerID)

					status, err := ct.GetContainerStatus(t.Context())
					require.NoError(t, err, "failed to get container status")
					require.NotNil(t, status.CPUCount)
					require.InDelta(t, 2, float64(*status.CPUCount), 1e-9)
				},
				// The refresh must read the container.
				Config:   config,
				PlanOnly: true,
			},
		},
	})
}

func TestAccResourceContainerCPUCoresUnset(t *testing.T) {
	te := InitEnvironment(t)
	accTestContainerID := 100000 + rand.Intn(99999)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())

	testAccDownloadContainerTemplate(t, te, imageFileName)

	te.AddTemplateVars(map[string]any{
		"ImageFileName":   imageFileName,
		"TestContainerID": accTestContainerID,
	})

	config := func(cpu string) string {
		return te.RenderConfig(`
		resource "proxmox_virtual_environment_container" "test_container" {
			node_name    = "{{.NodeName}}"
			vm_id        = {{.TestContainerID}}
			started      = false
			unprivileged = true
			` + cpu + `
			disk {
				datastore_id = "{{.ContainerDatastoreID}}"
				size         = 4
			}
			initialization {
				hostname = "test-cpu-cores-unset"
			}
			operating_system {
				template_file_id = "local:vztmpl/{{.ImageFileName}}"
				type             = "alpine"
			}
		}`)
	}

	ct := te.NodeClient().Container(accTestContainerID)

	checkCores := func(want *int) resource.TestCheckFunc {
		return func(*terraform.State) error {
			cfg, err := ct.GetContainer(t.Context())
			if err != nil {
				return fmt.Errorf("failed to get container: %w", err)
			}

			switch {
			case want == nil && cfg.CPUCores != nil:
				return fmt.Errorf("expected no cores in the container config, got %d", *cfg.CPUCores)
			case want != nil && cfg.CPUCores == nil:
				return fmt.Errorf("expected cores %d in the container config, got none", *want)
			case want != nil && *cfg.CPUCores != *want:
				return fmt.Errorf("expected cores %d in the container config, got %d", *want, *cfg.CPUCores)
			}

			return nil
		}
	}

	setCores := func(cores int) func() {
		return func() {
			err := ct.UpdateContainer(t.Context(), &containers.UpdateRequestBody{CPUCores: &cores})
			require.NoError(t, err, "failed to set cores")
		}
	}

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: config(`cpu {
					limit = 2
				}`),
				Check: resource.ComposeTestCheckFunc(
					checkCores(nil),
					ResourceAttributes(accTestContainerName, map[string]string{
						"cpu.0.cores": "^0$",
						"cpu.0.limit": "^2$",
					}),
				),
			},
			{
				Config: config(`cpu {
					limit = 3
				}`),
				Check: checkCores(nil),
			},
			{
				ResourceName:  accTestContainerName,
				ImportState:   true,
				ImportStateId: fmt.Sprintf("%s/%d", te.NodeName, accTestContainerID),
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if len(states) != 1 {
						return fmt.Errorf("expected 1 imported state, got %d", len(states))
					}

					attrs := states[0].Attributes
					if attrs["cpu.0.cores"] != "0" || attrs["cpu.0.limit"] != "3" {
						return fmt.Errorf("expected cores=0 limit=3 after import, got cores=%q limit=%q",
							attrs["cpu.0.cores"], attrs["cpu.0.limit"])
					}

					return nil
				},
			},
			{
				Config: config(`cpu {
					cores = 2
					limit = 3
				}`),
				Check: checkCores(new(2)),
			},
			{
				Config: config(`cpu {
					limit = 3
				}`),
				Check: resource.ComposeTestCheckFunc(
					checkCores(new(2)),
					ResourceAttributes(accTestContainerName, map[string]string{
						"cpu.0.cores": "^2$",
					}),
				),
			},
			{
				Config: config(`cpu {
					cores = 256
					limit = 3
				}`),
				Check: checkCores(new(256)),
			},
			{
				Config: config(`cpu {
					cores = 0
					limit = 3
				}`),
				Check: checkCores(nil),
			},
			{
				Config: config(""),
				Check:  checkCores(nil),
			},
			{
				// containers created before cores became optional have cores=1 and no cpu block
				PreConfig: setCores(1),
				Config:    config(""),
				PlanOnly:  true,
			},
			{
				Config: config(`cpu {
					limit = 2
				}`),
				Check: checkCores(new(1)),
			},
			{
				Config: config(""),
				Check:  checkCores(new(1)),
			},
			{
				PreConfig: setCores(4),
				Config:    config(""),
				Check:     checkCores(nil),
			},
		},
	})
}

func TestAccResourceContainerCPUUnitsSetOutsideConfig(t *testing.T) {
	te := InitEnvironment(t)
	accTestContainerID := 100000 + rand.Intn(99999)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())

	testAccDownloadContainerTemplate(t, te, imageFileName)

	te.AddTemplateVars(map[string]any{
		"ImageFileName":   imageFileName,
		"TestContainerID": accTestContainerID,
	})

	config := te.RenderConfig(`
	resource "proxmox_virtual_environment_container" "test_container" {
		node_name    = "{{.NodeName}}"
		vm_id        = {{.TestContainerID}}
		started      = false
		unprivileged = true
		disk {
			datastore_id = "{{.ContainerDatastoreID}}"
			size         = 4
		}
		initialization {
			hostname = "test-cpu-units-outside"
		}
		operating_system {
			template_file_id = "local:vztmpl/{{.ImageFileName}}"
			type             = "alpine"
		}
	}`)

	ct := te.NodeClient().Container(accTestContainerID)

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: config,
			},
			{
				// containers created while units defaulted to 1024 have cores=1, cpuunits=1024 and no cpu block
				PreConfig: func() {
					err := ct.UpdateContainer(t.Context(), &containers.UpdateRequestBody{CPUCores: new(1), CPUUnits: new(1024)})
					require.NoError(t, err, "failed to set cores and cpuunits")
				},
				Config: config,
				Check: func(*terraform.State) error {
					cfg, err := ct.GetContainer(t.Context())
					if err != nil {
						return fmt.Errorf("failed to get container: %w", err)
					}

					if cfg.CPUUnits != nil {
						return fmt.Errorf("expected no cpuunits in the container config, got %d", *cfg.CPUUnits)
					}

					if cfg.CPUCores == nil || *cfg.CPUCores != 1 {
						return fmt.Errorf("expected cores 1 in the container config, got %v", cfg.CPUCores)
					}

					return nil
				},
			},
		},
	})
}

// TestAccResourceContainerHostManaged covers create-with-true and the true→false toggle on update.
// The toggle step is the regression check: it only converges if the provider sends `host-managed=0`.
// Requires Proxmox VE 9.0+.
func TestAccResourceContainerHostManaged(t *testing.T) {
	te := InitEnvironment(t)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())
	testAccDownloadContainerTemplate(t, te, imageFileName)

	accTestContainerID := 100000 + rand.Intn(99999)

	te.AddTemplateVars(map[string]interface{}{
		"ImageFileName":   imageFileName,
		"TestContainerID": accTestContainerID,
	})

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
					node_name    = "{{.NodeName}}"
					vm_id        = {{.TestContainerID}}
					unprivileged = true
					disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 4
					}
					initialization {
						hostname = "test-host-managed"
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
					network_interface {
						name         = "eth0"
						bridge       = "vmbr0"
						host_managed = true
					}
					operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
					}
				}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"network_interface.0.host_managed": "true",
					}),
					func(*terraform.State) error {
						ctInfo, err := te.NodeClient().Container(accTestContainerID).GetContainer(t.Context())
						require.NoError(te.t, err, "failed to get container")

						net0, ok := ctInfo.NetworkInterfaces["net0"]
						require.True(te.t, ok, `"net0" interface not found`)
						require.NotNil(te.t, net0.HostManaged, "host-managed should be present on the API after create")
						require.True(te.t, bool(*net0.HostManaged), "host-managed should be 1 on the API after create")

						return nil
					},
				),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
					node_name    = "{{.NodeName}}"
					vm_id        = {{.TestContainerID}}
					unprivileged = true
					disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 4
					}
					initialization {
						hostname = "test-host-managed"
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
					network_interface {
						name         = "eth0"
						bridge       = "vmbr0"
						host_managed = false
					}
					operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
					}
				}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"network_interface.0.host_managed": "false",
					}),
					func(*terraform.State) error {
						ctInfo, err := te.NodeClient().Container(accTestContainerID).GetContainer(t.Context())
						require.NoError(te.t, err, "failed to get container")

						net0, ok := ctInfo.NetworkInterfaces["net0"]
						require.True(te.t, ok, `"net0" interface not found`)
						// PVE <9 omits the key entirely; only assert when present.
						if net0.HostManaged != nil {
							require.False(te.t, bool(*net0.HostManaged), "host-managed should be 0 on the API after toggle to false")
						}

						return nil
					},
				),
			},
		},
	})
}

// TestAccResourceContainerDiskOptionsAtCreate verifies that `acl`, `quota`, and `replicate`
// from the `disk` block are sent on the initial create, not silently dropped and only repaired
// by a subsequent update. Regression test for issue #2742.
//
// Uses a privileged container because `quota=1` is rejected by PVE on unprivileged containers.
//
//nolint:paralleltest
func TestAccResourceContainerDiskOptionsAtCreate(t *testing.T) {
	te := InitEnvironment(t)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())
	testAccDownloadContainerTemplate(t, te, imageFileName)

	accTestContainerID := 100000 + rand.Intn(99999)

	te.AddTemplateVars(map[string]interface{}{
		"ImageFileName":   imageFileName,
		"TestContainerID": accTestContainerID,
	})

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
					node_name = "{{.NodeName}}"
					vm_id     = {{.TestContainerID}}
					disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 8
						acl          = true
						quota        = true
						replicate    = true
					}
					initialization {
						hostname = "test-disk-options"
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
					network_interface {
						name = "vmbr0"
					}
					operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
					}
				}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"disk.0.acl":       "true",
						"disk.0.quota":     "true",
						"disk.0.replicate": "true",
						"disk.0.size":      "8",
					}),
					func(*terraform.State) error {
						ctInfo, err := te.NodeClient().Container(accTestContainerID).GetContainer(t.Context())
						require.NoError(te.t, err, "failed to get container")
						require.NotNil(te.t, ctInfo.RootFS, "rootfs should not be nil")

						require.NotNil(te.t, ctInfo.RootFS.ACL, "rootfs.acl should be set on the API after create")
						require.True(te.t, bool(*ctInfo.RootFS.ACL), "rootfs.acl should be true on the API after create")

						require.NotNil(te.t, ctInfo.RootFS.Quota, "rootfs.quota should be set on the API after create")
						require.True(te.t, bool(*ctInfo.RootFS.Quota), "rootfs.quota should be true on the API after create")

						require.NotNil(te.t, ctInfo.RootFS.Replicate, "rootfs.replicate should be set on the API after create")
						require.True(te.t, bool(*ctInfo.RootFS.Replicate), "rootfs.replicate should be true on the API after create")

						return nil
					},
				),
			},
		},
	})
}

// TestAccResourceContainerDiskACLOnlyAtCreate verifies that `acl=true` is sent on create
// even when `size` is the schema default and no mount points or mount options are set.
// Catches the gating-condition bug in container.go where rootFS was only constructed when
// `size != default || len(mountPoints) > 0 || len(diskMountOptions) > 0`. Regression test
// for issue #2742.
//
//nolint:paralleltest
func TestAccResourceContainerDiskACLOnlyAtCreate(t *testing.T) {
	te := InitEnvironment(t)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())
	testAccDownloadContainerTemplate(t, te, imageFileName)

	accTestContainerID := 100000 + rand.Intn(99999)

	te.AddTemplateVars(map[string]interface{}{
		"ImageFileName":   imageFileName,
		"TestContainerID": accTestContainerID,
	})

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
					node_name    = "{{.NodeName}}"
					vm_id        = {{.TestContainerID}}
					unprivileged = true
					disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						acl          = true
					}
					initialization {
						hostname = "test-disk-acl-only"
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
					network_interface {
						name = "vmbr0"
					}
					operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
					}
				}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"disk.0.acl":  "true",
						"disk.0.size": "4",
					}),
					func(*terraform.State) error {
						ctInfo, err := te.NodeClient().Container(accTestContainerID).GetContainer(t.Context())
						require.NoError(te.t, err, "failed to get container")
						require.NotNil(te.t, ctInfo.RootFS, "rootfs should not be nil")

						require.NotNil(te.t, ctInfo.RootFS.ACL, "rootfs.acl should be set on the API after create")
						require.True(te.t, bool(*ctInfo.RootFS.ACL), "rootfs.acl should be true on the API after create")

						return nil
					},
				),
			},
		},
	})
}

// TestAccResourceContainerDiskReplicateAtCreate verifies that the rootfs `replicate` value is applied on create:
// `replicate = false` is sent as `replicate=0`, and the default matches the PVE default of replicating.
func TestAccResourceContainerDiskReplicateAtCreate(t *testing.T) {
	te := InitEnvironment(t)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())
	testAccDownloadContainerTemplate(t, te, imageFileName)

	te.AddTemplateVars(map[string]any{
		"ImageFileName": imageFileName,
	})

	tests := []struct {
		name      string
		replicate string
		expected  bool
	}{
		{"explicit false", "replicate = false", false},
		{"default", "", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			containerID := 100000 + rand.Intn(99999)

			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: te.AccProviders,
				Steps: []resource.TestStep{
					{
						Config: te.RenderConfig(fmt.Sprintf(`
						resource "proxmox_virtual_environment_container" "test_container" {
							node_name    = "{{.NodeName}}"
							vm_id        = %d
							unprivileged = true
							started      = false
							disk {
								datastore_id = "{{.ContainerDatastoreID}}"
								%s
							}
							initialization {
								hostname = "test-disk-replicate"
							}
							operating_system {
								template_file_id = "local:vztmpl/{{.ImageFileName}}"
								type             = "alpine"
							}
						}`, containerID, tt.replicate)),
						Check: resource.ComposeTestCheckFunc(
							ResourceAttributes(accTestContainerName, map[string]string{
								"disk.0.replicate": strconv.FormatBool(tt.expected),
							}),
							func(*terraform.State) error {
								ctInfo, err := te.NodeClient().Container(containerID).GetContainer(t.Context())
								require.NoError(t, err, "failed to get container")
								require.NotNil(t, ctInfo.RootFS, "rootfs should not be nil")

								require.Equal(t, tt.expected, bool(ptr.Or(ctInfo.RootFS.Replicate, true)),
									"rootfs replicate on the API after create")

								return nil
							},
						),
					},
				},
			})
		})
	}
}

// TestAccResourceContainerFeaturesRefresh verifies that `containerRead` refreshes the
// `features` block from the API. Without the fix for issue #2850, an out-of-band change
// (e.g. `pct set <vmid> -features nesting=1`) is invisible to `terraform refresh` because
// `containerRead` never calls `d.Set(mkFeatures, ...)`, so state stays at the last apply
// value and `terraform plan` reports no drift.
func TestAccResourceContainerFeaturesRefresh(t *testing.T) {
	te := InitEnvironment(t)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())
	testAccDownloadContainerTemplate(t, te, imageFileName)

	accTestContainerID := 100000 + rand.Intn(99999)

	te.AddTemplateVars(map[string]interface{}{
		"ImageFileName":   imageFileName,
		"TestContainerID": accTestContainerID,
	})

	containerConfig := te.RenderConfig(`
		resource "proxmox_virtual_environment_container" "test_container" {
			node_name    = "{{.NodeName}}"
			vm_id        = {{.TestContainerID}}
			unprivileged = true
			disk {
				datastore_id = "{{.ContainerDatastoreID}}"
				size         = 4
			}
			features {
				nesting = false
			}
			initialization {
				hostname = "test-features-refresh"
				ip_config {
					ipv4 {
						address = "dhcp"
					}
				}
			}
			network_interface {
				name = "vmbr0"
			}
			operating_system {
				template_file_id = "local:vztmpl/{{.ImageFileName}}"
				type             = "alpine"
			}
		}`, WithRootPAMAuth())

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				// Step 1: Create the container with features.nesting = false (the default).
				Config: containerConfig,
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"features.0.nesting": "false",
					}),
				),
			},
			{
				// Step 2: Mutate features.nesting=true out-of-band, then expect refresh
				// to detect drift. Without the fix, containerRead silently keeps the
				// stale state value and PlanOnly reports an empty plan.
				PreConfig: func() {
					nesting := proxmoxtypes.CustomBool(true)
					err := te.NodeClient().Container(accTestContainerID).UpdateContainer(
						t.Context(),
						&containers.UpdateRequestBody{
							Features: &containers.CustomFeatures{
								Nesting: &nesting,
							},
						},
					)
					require.NoError(t, err, "failed to mutate features out-of-band")
				},
				Config:             containerConfig,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

// TestAccResourceContainerFeaturesToggleOff verifies that toggling a `features.*` bool
// from `true` to `false` reaches PVE when features is the only changed attribute.
// Without the fix for #2856, the URL body for such an update is empty and PVE returns
// `HTTP 500 - no options specified`.
func TestAccResourceContainerFeaturesToggleOff(t *testing.T) {
	te := InitEnvironment(t)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())
	testAccDownloadContainerTemplate(t, te, imageFileName)

	accTestContainerID := 100000 + rand.Intn(99999)

	te.AddTemplateVars(map[string]interface{}{
		"ImageFileName":   imageFileName,
		"TestContainerID": accTestContainerID,
	})

	containerConfig := func(nesting bool) string {
		return te.RenderConfig(fmt.Sprintf(`
			resource "proxmox_virtual_environment_container" "test_container" {
				node_name    = "{{.NodeName}}"
				vm_id        = {{.TestContainerID}}
				unprivileged = true
				disk {
					datastore_id = "{{.ContainerDatastoreID}}"
					size         = 4
				}
				features {
					nesting = %t
				}
				initialization {
					hostname = "test-features-toggle"
					ip_config {
						ipv4 {
							address = "dhcp"
						}
					}
				}
				network_interface {
					name = "vmbr0"
				}
				operating_system {
					template_file_id = "local:vztmpl/{{.ImageFileName}}"
					type             = "alpine"
				}
			}`, nesting), WithRootPAMAuth())
	}

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: containerConfig(true),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"features.0.nesting": "true",
					}),
					func(*terraform.State) error {
						ct := te.NodeClient().Container(accTestContainerID)
						ctInfo, err := ct.GetContainer(t.Context())
						require.NoError(te.t, err, "failed to get container")
						require.NotNil(te.t, ctInfo.Features, "features should not be nil")
						require.NotNil(te.t, ctInfo.Features.Nesting, "features.nesting should not be nil")
						require.True(te.t, bool(*ctInfo.Features.Nesting), "features.nesting should be true in Proxmox")

						return nil
					},
				),
			},
			{
				Config: containerConfig(false),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"features.0.nesting": "false",
					}),
					func(*terraform.State) error {
						ct := te.NodeClient().Container(accTestContainerID)
						ctInfo, err := ct.GetContainer(t.Context())
						require.NoError(te.t, err, "failed to get container")
						if ctInfo.Features != nil && ctInfo.Features.Nesting != nil {
							require.False(te.t, bool(*ctInfo.Features.Nesting), "features.nesting should be false in Proxmox")
						}

						return nil
					},
				),
			},
		},
	})
}

// TestAccResourceContainerStartOnBootRefresh verifies that `containerRead` refreshes the
// `start_on_boot` attribute from the API. Like #2850's `features` block, `start_on_boot`
// was only ever sent to PVE on Create/Update — never read back into state — so out-of-band
// changes via `pct set <vmid> -onboot ...` were invisible to `terraform refresh`.
func TestAccResourceContainerStartOnBootRefresh(t *testing.T) {
	te := InitEnvironment(t)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())
	testAccDownloadContainerTemplate(t, te, imageFileName)

	accTestContainerID := 100000 + rand.Intn(99999)

	te.AddTemplateVars(map[string]interface{}{
		"ImageFileName":   imageFileName,
		"TestContainerID": accTestContainerID,
	})

	containerConfig := te.RenderConfig(`
		resource "proxmox_virtual_environment_container" "test_container" {
			node_name     = "{{.NodeName}}"
			vm_id         = {{.TestContainerID}}
			unprivileged  = true
			start_on_boot = false
			disk {
				datastore_id = "{{.ContainerDatastoreID}}"
				size         = 4
			}
			initialization {
				hostname = "test-onboot-refresh"
				ip_config {
					ipv4 {
						address = "dhcp"
					}
				}
			}
			network_interface {
				name = "vmbr0"
			}
			operating_system {
				template_file_id = "local:vztmpl/{{.ImageFileName}}"
				type             = "alpine"
			}
		}`, WithRootPAMAuth())

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: containerConfig,
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"start_on_boot": "false",
					}),
				),
			},
			{
				PreConfig: func() {
					onboot := proxmoxtypes.CustomBool(true)
					err := te.NodeClient().Container(accTestContainerID).UpdateContainer(
						t.Context(),
						&containers.UpdateRequestBody{
							StartOnBoot: &onboot,
						},
					)
					require.NoError(t, err, "failed to mutate start_on_boot out-of-band")
				},
				Config:             containerConfig,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

// TestAccResourceContainerStartedToggle verifies that toggling `started` from `true` to
// `false` (and back) succeeds when no other attribute changes. Without the fix for #2883,
// such an apply sent an empty PUT /config to PVE and failed with
// `HTTP 500 - no options specified`, because the `containerUpdate` gate fired on
// `HasChangesExcept(mkIDMap)` without excluding `mkStarted` — which is applied through
// Start/Shutdown calls, not through the config PUT.
func TestAccResourceContainerStartedToggle(t *testing.T) {
	te := InitEnvironment(t)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())
	testAccDownloadContainerTemplate(t, te, imageFileName)

	accTestContainerID := 100000 + rand.Intn(99999)

	te.AddTemplateVars(map[string]interface{}{
		"ImageFileName":   imageFileName,
		"TestContainerID": accTestContainerID,
	})

	containerConfig := func(started bool) string {
		return te.RenderConfig(fmt.Sprintf(`
			resource "proxmox_virtual_environment_container" "test_container" {
				node_name    = "{{.NodeName}}"
				vm_id        = {{.TestContainerID}}
				unprivileged = true
				started      = %t
				disk {
					datastore_id = "{{.ContainerDatastoreID}}"
					size         = 4
				}
				initialization {
					hostname = "test-started-toggle"
					ip_config {
						ipv4 {
							address = "dhcp"
						}
					}
				}
				network_interface {
					name = "vmbr0"
				}
				operating_system {
					template_file_id = "local:vztmpl/{{.ImageFileName}}"
					type             = "alpine"
				}
			}`, started), WithRootPAMAuth())
	}

	expectStatus := func(want string) func(*terraform.State) error {
		return func(*terraform.State) error {
			st, err := te.NodeClient().Container(accTestContainerID).GetContainerStatus(t.Context())
			require.NoError(te.t, err, "failed to get container status")
			require.Equal(te.t, want, st.Status, "container status mismatch in Proxmox")

			return nil
		}
	}

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: containerConfig(true),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"started": "true",
					}),
					expectStatus("running"),
				),
			},
			{
				Config: containerConfig(false),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"started": "false",
					}),
					expectStatus("stopped"),
				),
			},
			{
				Config: containerConfig(true),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"started": "true",
					}),
					expectStatus("running"),
				),
			},
		},
	})
}

// Regression test for #2893: omitting the `disk { ... }` block must not panic create.
//
//nolint:paralleltest
func TestAccResourceContainerNoDiskBlock(t *testing.T) {
	te := InitEnvironment(t)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())
	testAccDownloadContainerTemplate(t, te, imageFileName)

	accTestContainerID := 100000 + rand.Intn(99999)

	te.AddTemplateVars(map[string]interface{}{
		"ImageFileName":   imageFileName,
		"TestContainerID": accTestContainerID,
	})

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
					node_name    = "{{.NodeName}}"
					vm_id        = {{.TestContainerID}}
					started      = false
					unprivileged = true
					initialization {
						hostname = "test-no-disk-block"
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
					network_interface {
						name = "vmbr0"
					}
					operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
					}
				}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"disk.#":           "1",
						"disk.0.size":      "4",
						"disk.0.acl":       "false",
						"disk.0.quota":     "false",
						"disk.0.replicate": "true",
					}),
				),
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

// Regression test for #2893: removing an explicit `disk { ... }` block must not panic
// containerUpdate. Step 1's `datastore_id = "local"` matches the DefaultFunc so removal
// does not trigger ForceNew and takes the update path.
//
//nolint:paralleltest
func TestAccResourceContainerRemoveDiskBlock(t *testing.T) {
	te := InitEnvironment(t)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())
	testAccDownloadContainerTemplate(t, te, imageFileName)

	accTestContainerID := 100000 + rand.Intn(99999)

	te.AddTemplateVars(map[string]interface{}{
		"ImageFileName":   imageFileName,
		"TestContainerID": accTestContainerID,
	})

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
					node_name    = "{{.NodeName}}"
					vm_id        = {{.TestContainerID}}
					started      = false
					unprivileged = true
					disk {
						datastore_id  = "local"
						size          = 4
						mount_options = ["discard"]
					}
					initialization {
						hostname = "test-remove-disk"
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
					network_interface {
						name = "vmbr0"
					}
					operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
					}
				}`, WithRootPAMAuth()),
				Check: ResourceAttributes(accTestContainerName, map[string]string{
					"disk.0.mount_options.#": "1",
					"disk.0.mount_options.0": "discard",
				}),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
					node_name    = "{{.NodeName}}"
					vm_id        = {{.TestContainerID}}
					started      = false
					unprivileged = true
					initialization {
						hostname = "test-remove-disk"
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
					network_interface {
						name = "vmbr0"
					}
					operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
					}
				}`, WithRootPAMAuth()),
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func testAccDownloadContainerTemplate(t *testing.T, te *Environment, imageFileName string) {
	t.Helper()
	err := te.NodeStorageClient().DownloadFileByURL(context.Background(), &storage.DownloadURLPostRequestBody{
		Content:           new("vztmpl"),
		FileName:          new(imageFileName),
		Node:              new(te.NodeName),
		Storage:           new(te.DatastoreID),
		URL:               new(getTemplateURL(t, te.ContainerImagesServer)),
		Checksum:          new(alpineTemplateSHA512),
		ChecksumAlgorithm: new("sha512"),
	})
	require.NoError(t, err)

	t.Cleanup(func() {
		e := te.NodeStorageClient().DeleteDatastoreFile(context.Background(), fmt.Sprintf("vztmpl/%s", imageFileName)).Err()
		require.NoError(t, e)
	})
}

func TestAccResourceContainerDestroyOptions(t *testing.T) {
	te := InitEnvironment(t)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())
	testAccDownloadContainerTemplate(t, te, imageFileName)

	accTestContainerID := 100000 + rand.Intn(99999)

	te.AddTemplateVars(map[string]interface{}{
		"ImageFileName":   imageFileName,
		"TestContainerID": accTestContainerID,
	})

	containerConfig := func(destroyOptions string) string {
		return te.RenderConfig(fmt.Sprintf(`
			resource "proxmox_virtual_environment_container" "test_container" {
				node_name    = "{{.NodeName}}"
				vm_id        = {{.TestContainerID}}
				started      = false
				unprivileged = true
				%s
				disk {
					datastore_id = "{{.ContainerDatastoreID}}"
					size         = 4
				}
				initialization {
					hostname = "test-destroy-options"
				}
				operating_system {
					template_file_id = "local:vztmpl/{{.ImageFileName}}"
					type             = "alpine"
				}
			}`, destroyOptions))
	}

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: containerConfig(""),
				Check: ResourceAttributes(accTestContainerName, map[string]string{
					"purge_on_destroy":                     "true",
					"delete_unreferenced_disks_on_destroy": "false",
				}),
			},
			{
				ResourceName:  accTestContainerName,
				ImportState:   true,
				ImportStateId: fmt.Sprintf("%s/%d", te.NodeName, accTestContainerID),
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if len(states) != 1 {
						return fmt.Errorf("expected 1 imported state, got %d", len(states))
					}

					attrs := states[0].Attributes
					if attrs["purge_on_destroy"] != "true" {
						return fmt.Errorf("expected purge_on_destroy=true after import, got %q", attrs["purge_on_destroy"])
					}

					if attrs["delete_unreferenced_disks_on_destroy"] != "false" {
						return fmt.Errorf(
							"expected delete_unreferenced_disks_on_destroy=false after import, got %q",
							attrs["delete_unreferenced_disks_on_destroy"],
						)
					}

					return nil
				},
			},
			{
				Config: containerConfig(`
				purge_on_destroy                     = false
				delete_unreferenced_disks_on_destroy = true`),
				Check: ResourceAttributes(accTestContainerName, map[string]string{
					"purge_on_destroy":                     "false",
					"delete_unreferenced_disks_on_destroy": "true",
				}),
			},
			{
				Config: containerConfig(`
				purge_on_destroy                     = true
				delete_unreferenced_disks_on_destroy = false`),
				Check: ResourceAttributes(accTestContainerName, map[string]string{
					"purge_on_destroy":                     "true",
					"delete_unreferenced_disks_on_destroy": "false",
				}),
			},
		},
	})
}

func TestAccResourceContainerImportTimeoutDefaults(t *testing.T) {
	te := InitEnvironment(t)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())
	testAccDownloadContainerTemplate(t, te, imageFileName)

	accTestContainerID := 100000 + rand.Intn(99999)

	te.AddTemplateVars(map[string]interface{}{
		"ImageFileName":   imageFileName,
		"TestContainerID": accTestContainerID,
	})

	containerConfig := te.RenderConfig(`
		resource "proxmox_virtual_environment_container" "test_container" {
			node_name    = "{{.NodeName}}"
			vm_id        = {{.TestContainerID}}
			started      = false
			unprivileged = true
			disk {
				datastore_id = "{{.ContainerDatastoreID}}"
				size         = 4
			}
			initialization {
				hostname = "test-import-timeout"
			}
			operating_system {
				template_file_id = "local:vztmpl/{{.ImageFileName}}"
				type             = "alpine"
			}
		}`)

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: containerConfig,
			},
			{
				// Forget the container without destroying it, so the next step can import it into the same
				// working directory and the final destroy runs from the imported state.
				Config: te.RenderConfig(`
				removed {
					from = proxmox_virtual_environment_container.test_container
					lifecycle {
						destroy = false
					}
				}`),
			},
			{
				Config:             containerConfig,
				ResourceName:       accTestContainerName,
				ImportState:        true,
				ImportStatePersist: true,
				ImportStateId:      fmt.Sprintf("%s/%d", te.NodeName, accTestContainerID),
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if len(states) != 1 {
						return fmt.Errorf("expected 1 imported state, got %d", len(states))
					}

					wantDefaults := map[string]string{
						"timeout_create":  "1800",
						"timeout_clone":   "1800",
						"timeout_update":  "1800",
						"timeout_delete":  "60",
						"timeout_migrate": "1800",
						"migrate":         "false",
					}

					attrs := states[0].Attributes
					for key, want := range wantDefaults {
						if got := attrs[key]; got != want {
							return fmt.Errorf("expected %s=%s after import, got %q", key, want, got)
						}
					}

					return nil
				},
			},
		},
	})
}

func TestAccResourceContainerDestroyPurgesHAResource(t *testing.T) {
	te := InitEnvironment(t)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())
	testAccDownloadContainerTemplate(t, te, imageFileName)

	accTestContainerID := 100000 + rand.Intn(99999)

	haClient := te.ClusterClient().HA().Resources()
	haResourceID := proxmoxtypes.HAResourceID{
		Type: proxmoxtypes.HAResourceTypeContainer,
		Name: strconv.Itoa(accTestContainerID),
	}

	t.Cleanup(func() {
		// Only needed when destroy failed before PVE purged the HA entry.
		_ = haClient.Delete(context.Background(), haResourceID)
	})

	te.AddTemplateVars(map[string]interface{}{
		"ImageFileName":   imageFileName,
		"TestContainerID": accTestContainerID,
	})

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		CheckDestroy: func(*terraform.State) error {
			exists, err := haClient.Exists(context.Background(), haResourceID)
			if err != nil {
				return fmt.Errorf("checking HA resource %s: %w", haResourceID.String(), err)
			}

			if exists {
				return fmt.Errorf("HA resource %s still exists after destroy, purge was not applied", haResourceID.String())
			}

			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_container" "test_container" {
					node_name    = "{{.NodeName}}"
					vm_id        = {{.TestContainerID}}
					started      = false
					unprivileged = true
					disk {
						datastore_id = "{{.ContainerDatastoreID}}"
						size         = 4
					}
					initialization {
						hostname = "test-destroy-ha"
					}
					operating_system {
						template_file_id = "local:vztmpl/{{.ImageFileName}}"
						type             = "alpine"
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"purge_on_destroy": "true",
					}),
					func(*terraform.State) error {
						err := haClient.Create(t.Context(), &haresources.HAResourceCreateRequestBody{
							HAResourceDataBase: haresources.HAResourceDataBase{
								State: proxmoxtypes.HAResourceStateDisabled,
							},
							ID: haResourceID,
						})
						if err != nil {
							return fmt.Errorf("adding container to HA: %w", err)
						}

						exists, err := haClient.Exists(t.Context(), haResourceID)
						if err != nil {
							return fmt.Errorf("checking HA resource %s: %w", haResourceID.String(), err)
						}

						if !exists {
							return fmt.Errorf("HA resource %s was not created", haResourceID.String())
						}

						return nil
					},
				),
			},
		},
	})
}

// TestAccResourceContainerMemoryUpdateWithoutReboot covers memory changes on a running container. PVE applies dedicated
// memory and swap to a running container live, so an update must change the running limits without a reboot.
func TestAccResourceContainerMemoryUpdateWithoutReboot(t *testing.T) {
	te := InitEnvironment(t)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())
	testAccDownloadContainerTemplate(t, te, imageFileName)

	accTestContainerID := 100000 + rand.Intn(99999)

	te.AddTemplateVars(map[string]any{
		"ImageFileName":   imageFileName,
		"TestContainerID": accTestContainerID,
		"TimeoutDelete":   300,
	})

	containerConfig := func(dedicated, swap int) string {
		return te.RenderConfig(fmt.Sprintf(`
			resource "proxmox_virtual_environment_container" "test_container" {
				node_name      = "{{.NodeName}}"
				vm_id          = {{.TestContainerID}}
				timeout_delete = {{ .TimeoutDelete }}
				unprivileged   = true
				started        = true
				disk {
					datastore_id = "{{.ContainerDatastoreID}}"
					size         = 4
				}
				memory {
					dedicated = %d
					swap      = %d
				}
				initialization {
					hostname = "test-memory-update"
					ip_config {
						ipv4 {
							address = "dhcp"
						}
					}
				}
				network_interface {
					name = "vmbr0"
				}
				operating_system {
					template_file_id = "local:vztmpl/{{.ImageFileName}}"
					type             = "alpine"
				}
			}`, dedicated, swap))
	}

	step := func(dedicated, swap int) resource.TestStep {
		return resource.TestStep{
			Config: containerConfig(dedicated, swap),
			Check: resource.ComposeTestCheckFunc(
				ResourceAttributes(accTestContainerName, map[string]string{
					"memory.0.dedicated": strconv.Itoa(dedicated),
					"memory.0.swap":      strconv.Itoa(swap),
				}),
				assertContainerRunningMemory(te, accTestContainerID, dedicated, swap),
				assertContainerStartedWithoutReboot(te, accTestContainerID),
			),
		}
	}

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			step(512, 512),
			step(768, 512), // dedicated only
			step(768, 256), // swap only
			step(640, 384), // both
		},
	})
}

// assertContainerRunningMemory requires the container to be running and maxmem / maxswap from status/current to match
// the given values in MiB. PVE derives both from the active config, which it updates only after the live apply succeeds.
func assertContainerRunningMemory(te *Environment, containerID, dedicatedMiB, swapMiB int) resource.TestCheckFunc {
	return func(*terraform.State) error {
		var resBody struct {
			Data struct {
				Status  string `json:"status"`
				MaxMem  int64  `json:"maxmem"`
				MaxSwap int64  `json:"maxswap"`
			} `json:"data"`
		}

		nodeClient := te.NodeClient()
		path := nodeClient.ExpandPath(fmt.Sprintf("lxc/%d/status/current", containerID))

		if err := nodeClient.DoRequest(context.Background(), http.MethodGet, path, nil, &resBody); err != nil {
			return fmt.Errorf("reading status of container %d: %w", containerID, err)
		}

		if resBody.Data.Status != "running" {
			return fmt.Errorf("expected container %d to be running, got %q", containerID, resBody.Data.Status)
		}

		if want := int64(dedicatedMiB) * 1024 * 1024; resBody.Data.MaxMem != want {
			return fmt.Errorf("expected running container %d maxmem %d, got %d", containerID, want, resBody.Data.MaxMem)
		}

		if want := int64(swapMiB) * 1024 * 1024; resBody.Data.MaxSwap != want {
			return fmt.Errorf("expected running container %d maxswap %d, got %d", containerID, want, resBody.Data.MaxSwap)
		}

		return nil
	}
}

// TestAccResourceContainerMountPointResize covers growing a mount point: the volume is resized in place, whatever the
// spelling of the size, and a smaller size still recreates the container.
func TestAccResourceContainerMountPointResize(t *testing.T) {
	te := InitEnvironment(t)
	imageFileName := fmt.Sprintf("%d-alpine-3.22-default_20250617_amd64.tar.xz", time.Now().UnixMicro())
	testAccDownloadContainerTemplate(t, te, imageFileName)

	accTestContainerID := 100000 + rand.Intn(99999)

	te.AddTemplateVars(map[string]any{
		"ImageFileName":   imageFileName,
		"TestContainerID": accTestContainerID,
		"TimeoutDelete":   300,
	})

	config := func(sizes ...string) string {
		var mountPoints strings.Builder

		for i, size := range sizes {
			fmt.Fprintf(&mountPoints, `
			mount_point {
				volume = "{{.ContainerDatastoreID}}"
				size   = %q
				path   = "mnt/data%d"
			}`, size, i)
		}

		return te.RenderConfig(`
		resource "proxmox_virtual_environment_container" "test_container" {
			node_name      = "{{.NodeName}}"
			vm_id          = {{.TestContainerID}}
			timeout_delete = {{.TimeoutDelete}}
			unprivileged   = true
			initialization {
				hostname = "mp-resize"
			}
			disk {
				datastore_id = "{{.ContainerDatastoreID}}"
				size         = 4
			}` + mountPoints.String() + `
			network_interface {
				name = "vmbr0"
			}
			operating_system {
				template_file_id = "local:vztmpl/{{.ImageFileName}}"
				type             = "alpine"
			}
		}`)
	}

	var volumes []string

	// checkVolumes requires PVE to report the given sizes on the volumes the container was created with.
	checkVolumes := func(sizes ...string) resource.TestCheckFunc {
		return func(_ *terraform.State) error {
			ctInfo, err := te.NodeClient().Container(accTestContainerID).GetContainer(t.Context())
			require.NoError(t, err, "failed to get container")
			require.Len(t, ctInfo.MountPoints, len(sizes))

			created := volumes == nil

			for i, size := range sizes {
				mp := ctInfo.MountPoints[fmt.Sprintf("mp%d", i)]
				require.NotNil(t, mp, "mp%d is missing", i)
				require.NotNil(t, mp.DiskSize, "mp%d has no size", i)
				require.Equal(t, size, *mp.DiskSize, "mp%d has a different size", i)

				if created {
					volumes = append(volumes, mp.Volume)
				}

				require.Equal(t, volumes[i], mp.Volume, "mp%d is another volume", i)
			}

			return nil
		}
	}

	planAction := func(action plancheck.ResourceActionType) resource.ConfigPlanChecks {
		return resource.ConfigPlanChecks{
			PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(accTestContainerName, action)},
		}
	}

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: config("1G", "1G"),
				Check:  checkVolumes("1G", "1G"),
			},
			{
				Config:           config("1G", "2G"),
				ConfigPlanChecks: planAction(plancheck.ResourceActionUpdate),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(accTestContainerName, map[string]string{
						"mount_point.0.size": "1G",
						"mount_point.1.size": "2G",
					}),
					checkVolumes("1G", "2G"),
				),
			},
			{
				Config:           config("1536mb", "3GB"),
				ConfigPlanChecks: planAction(plancheck.ResourceActionUpdate),
				Check:            checkVolumes("1536M", "3G"),
			},
			{
				// shrinking is not possible in place
				Config:           config("1G", "3G"),
				ConfigPlanChecks: planAction(plancheck.ResourceActionDestroyBeforeCreate),
			},
		},
	})
}
