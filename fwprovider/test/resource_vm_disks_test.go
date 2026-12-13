//go:build acceptance || all

//testacc:tier=heavy
//testacc:resource=vm

/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package test

import (
	"context"
	"errors"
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

	"github.com/bpg/terraform-provider-proxmox/proxmox/access"
	"github.com/bpg/terraform-provider-proxmox/proxmox/nodes/vms"
	proxmoxtypes "github.com/bpg/terraform-provider-proxmox/proxmox/types"
	"github.com/bpg/terraform-provider-proxmox/utils"
)

func TestAccResourceVMDisks(t *testing.T) {
	t.Parallel()

	te := InitEnvironment(t)
	imageFileID := te.DownloadCloudImage()
	te.AddTemplateVars(map[string]any{"ImageFileID": imageFileID})

	ownVolumeVMID := 100000 + rand.Intn(99999)
	emptyPathVMID := 100000 + rand.Intn(99999)
	pinnedMoveVMID := 100000 + rand.Intn(99999)

	tests := []struct {
		name   string
		steps  []resource.TestStep
		skipIf func() (bool, string)
	}{
		{"create disk with default parameters, then update it", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_disk" {
					node_name = "{{.NodeName}}"
					started   = false
					name 	  = "test-disk"
					
					disk {
						datastore_id = "local-lvm"
						interface    = "virtio0"
						size         = 8
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_disk", map[string]string{
						"disk.0.aio":               "io_uring",
						"disk.0.backup":            "true",
						"disk.0.cache":             "none",
						"disk.0.discard":           "ignore",
						"disk.0.file_id":           "",
						"disk.0.datastore_id":      "local-lvm",
						"disk.0.file_format":       "raw",
						"disk.0.interface":         "virtio0",
						"disk.0.iothread":          "false",
						"disk.0.path_in_datastore": `vm-\d+-disk-\d+`,
						"disk.0.replicate":         "true",
						"disk.0.size":              "8",
						"disk.0.ssd":               "false",
					}),
				),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_disk" {
					node_name = "{{.NodeName}}"
					started   = false
					name 	  = "test-disk"

					disk {
						datastore_id = "local-lvm"
						interface    = "virtio0"
						serial	     = "-dead_beef-"
						size         = 8
						replicate    = false
						aio          = "native"
						backup       = "false"
						speed {
						  iops_read = 100
						  iops_read_burstable = 1000
						  iops_write = 400
						  iops_write_burstable = 800
						}
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_disk", map[string]string{
						"disk.0.aio":                          "native",
						"disk.0.backup":                       "false",
						"disk.0.cache":                        "none",
						"disk.0.discard":                      "ignore",
						"disk.0.file_id":                      "",
						"disk.0.datastore_id":                 "local-lvm",
						"disk.0.file_format":                  "raw",
						"disk.0.interface":                    "virtio0",
						"disk.0.iothread":                     "false",
						"disk.0.path_in_datastore":            `vm-\d+-disk-\d+`,
						"disk.0.replicate":                    "false",
						"disk.0.serial":                       "-dead_beef-",
						"disk.0.size":                         "8",
						"disk.0.ssd":                          "false",
						"disk.0.speed.0.iops_read":            "100",
						"disk.0.speed.0.iops_read_burstable":  "1000",
						"disk.0.speed.0.iops_write":           "400",
						"disk.0.speed.0.iops_write_burstable": "800",
					}),
				),
			},
		}, nil},
		{"create disk from an image", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_disk" {
					node_name = "{{.NodeName}}"
					started   = false
					name 	  = "test-disk"
					disk {
						datastore_id = "local-lvm"
						file_id      = "{{.ImageFileID}}"
						interface    = "virtio0"
						iothread     = true
						discard      = "on"
						serial       = "dead_beef"
						size         = 20
					}
				}`),
			Check: resource.ComposeTestCheckFunc(
				ResourceAttributes("proxmox_virtual_environment_vm.test_disk", map[string]string{
					"disk.0.cache":             "none",
					"disk.0.datastore_id":      "local-lvm",
					"disk.0.discard":           "on",
					"disk.0.file_format":       "raw",
					"disk.0.interface":         "virtio0",
					"disk.0.iothread":          "true",
					"disk.0.path_in_datastore": `vm-\d+-disk-\d+`,
					"disk.0.serial":            "dead_beef",
					"disk.0.size":              "20",
					"disk.0.ssd":               "false",
				}),
			),
		}}, nil},
		{"import disk from an image", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_download_file" "test_disk_image" {
					content_type = "import"
					datastore_id = "local"
					node_name    = "{{.NodeName}}"
					url          = "{{.CloudImagesServer}}/minimal/releases/noble/release/ubuntu-24.04-minimal-cloudimg-amd64.img"
					file_name    = "{{.TestName}}-disk-image.img.raw"
					overwrite_unmanaged = true
				}
				resource "proxmox_virtual_environment_vm" "test_disk" {
					node_name = "{{.NodeName}}"
					started   = false
					name 	  = "test-disk"	
					disk {
						datastore_id = "local-lvm"
						import_from  = proxmox_virtual_environment_download_file.test_disk_image.id
						interface    = "virtio0"
						iothread     = true
						discard      = "on"
						serial       = "dead_beef"
						size         = 20
					}
				}`),
			Check: resource.ComposeTestCheckFunc(
				ResourceAttributes("proxmox_virtual_environment_vm.test_disk", map[string]string{
					"disk.0.cache":             "none",
					"disk.0.datastore_id":      "local-lvm",
					"disk.0.discard":           "on",
					"disk.0.file_format":       "raw",
					"disk.0.interface":         "virtio0",
					"disk.0.iothread":          "true",
					"disk.0.path_in_datastore": `vm-\d+-disk-\d+`,
					"disk.0.serial":            "dead_beef",
					"disk.0.size":              "20",
					"disk.0.ssd":               "false",
				}),
			),
		}}, nil},
		{"clone default disk without overrides", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_disk_template" {
					node_name = "{{.NodeName}}"
					started   = false
					name 	  = "test-disk-template"
					template  = "true"
					
					disk {
						datastore_id = "local-lvm"
						interface    = "virtio0"
						size         = 8
					}
				}
				resource "proxmox_virtual_environment_vm" "test_disk" {
					node_name = "{{.NodeName}}"
					started   = false
					name 	  = "test-disk"

					clone {
						vm_id = proxmox_virtual_environment_vm.test_disk_template.id
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					// fully cloned disk, does not have any attributes in state
					resource.TestCheckNoResourceAttr("proxmox_virtual_environment_vm.test_disk", "disk.0"),
					ResourceAttributes("proxmox_virtual_environment_vm.test_disk", map[string]string{}),
				),
			},
			{
				RefreshState: true,
			},
		}, nil},
		{"multiple disks", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_disk" {
					node_name = "{{.NodeName}}"
					started   = false
					name 	  = "test-disk"
					template  = "true"
					
					disk {
						datastore_id = "local-lvm"
						interface    = "virtio0"
						size         = 8
					}
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi0"
						size         = 8
					}
				}`),
				Check: ResourceAttributes("proxmox_virtual_environment_vm.test_disk", map[string]string{
					"disk.0.interface":         "virtio0",
					"disk.0.path_in_datastore": `base-\d+-disk-1`,
					"disk.1.interface":         "scsi0",
					"disk.1.path_in_datastore": `base-\d+-disk-0`,
				}),
			},
			{
				RefreshState: true,
			},
		}, nil},
		{"disk ordering consistency", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_disk_ordering" {
					node_name = "{{.NodeName}}"
					started   = false
					name 	  = "test-disk-ordering"
					
					disk {
						datastore_id = "local-lvm"
						interface    = "virtio2"
						size         = 8
					}
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi1"
						size         = 15
					}
					disk {
						datastore_id = "local-lvm"
						interface    = "sata0"
						size         = 12
					}
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi0"
						size         = 10
					}
					disk {
						datastore_id = "local-lvm"
						interface    = "virtio0"
						size         = 20
					}
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi3"
						size         = 5
					}
					disk {
						datastore_id = "local-lvm"
						interface    = "virtio1"
						size         = 18
					}
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi2"
						size         = 25
					}
				}`),
				Check: ResourceAttributes("proxmox_virtual_environment_vm.test_disk_ordering", map[string]string{
					"disk.0.interface": "virtio2",
					"disk.0.size":      "8",
					"disk.1.interface": "scsi1",
					"disk.1.size":      "15",
					"disk.2.interface": "sata0",
					"disk.2.size":      "12",
					"disk.3.interface": "scsi0",
					"disk.3.size":      "10",
					"disk.4.interface": "virtio0",
					"disk.4.size":      "20",
					"disk.5.interface": "scsi3",
					"disk.5.size":      "5",
					"disk.6.interface": "virtio1",
					"disk.6.size":      "18",
					"disk.7.interface": "scsi2",
					"disk.7.size":      "25",
				}),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_disk_ordering" {
					node_name = "{{.NodeName}}"
					started   = false
					name 	  = "test-disk-ordering"
					
					disk {
						datastore_id = "local-lvm"
						interface    = "virtio2"
						size         = 8
					}
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi1"
						size         = 15
					}
					disk {
						datastore_id = "local-lvm"
						interface    = "sata0"
						size         = 12
					}
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi0"
						size         = 10
					}
					disk {
						datastore_id = "local-lvm"
						interface    = "virtio0"
						size         = 20
					}
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi3"
						size         = 5
					}
					disk {
						datastore_id = "local-lvm"
						interface    = "virtio1"
						size         = 18
					}
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi2"
						size         = 25
					}
				}`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
				Check: ResourceAttributes("proxmox_virtual_environment_vm.test_disk_ordering", map[string]string{
					"disk.0.interface": "virtio2",
					"disk.0.size":      "8",
					"disk.1.interface": "scsi1",
					"disk.1.size":      "15",
					"disk.2.interface": "sata0",
					"disk.2.size":      "12",
					"disk.3.interface": "scsi0",
					"disk.3.size":      "10",
					"disk.4.interface": "virtio0",
					"disk.4.size":      "20",
					"disk.5.interface": "scsi3",
					"disk.5.size":      "5",
					"disk.6.interface": "virtio1",
					"disk.6.size":      "18",
					"disk.7.interface": "scsi2",
					"disk.7.size":      "25",
				}),
			},
			{
				// Third apply to ensure consistency across multiple applies
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_disk_ordering" {
					node_name = "{{.NodeName}}"
					started   = false
					name 	  = "test-disk-ordering"
					
					disk {
						datastore_id = "local-lvm"
						interface    = "virtio2"
						size         = 8
					}
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi1"
						size         = 15
					}
					disk {
						datastore_id = "local-lvm"
						interface    = "sata0"
						size         = 12
					}
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi0"
						size         = 10
					}
					disk {
						datastore_id = "local-lvm"
						interface    = "virtio0"
						size         = 20
					}
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi3"
						size         = 5
					}
					disk {
						datastore_id = "local-lvm"
						interface    = "virtio1"
						size         = 18
					}
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi2"
						size         = 25
					}
				}`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
		}, nil},
		{"adding disks", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_disk" {
					node_name = "{{.NodeName}}"
					started   = false
					name 	  = "test-disk"
					
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi0"
						size         = 8
					}
				}`),
				Check: ResourceAttributes("proxmox_virtual_environment_vm.test_disk", map[string]string{
					"disk.0.interface":         "scsi0",
					"disk.0.path_in_datastore": `vm-\d+-disk-0`,
				}),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_disk" {
					node_name = "{{.NodeName}}"
					started   = false
					name 	  = "test-disk"
					
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi0"
						size         = 8
					}

					disk {
						datastore_id = "local-lvm"
						interface    = "scsi1"
						size         = 8
					}
				}`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("proxmox_virtual_environment_vm.test_disk", plancheck.ResourceActionUpdate),
					},
				},
				Check: ResourceAttributes("proxmox_virtual_environment_vm.test_disk", map[string]string{
					"disk.0.interface":         "scsi0",
					"disk.0.path_in_datastore": `vm-\d+-disk-0`,
					"disk.1.interface":         "scsi1",
					"disk.1.path_in_datastore": `vm-\d+-disk-1`,
				}),
			},
			{
				RefreshState: true,
			},
		}, nil},
		{"removing disks", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_disk" {
					node_name = "{{.NodeName}}"
					started   = false
					name 	  = "test-disk"
					
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi0"
						size         = 8
					}

					disk {
						datastore_id = "local-lvm"
						interface    = "scsi1"
						size         = 8
					}
				}`),
				Check: ResourceAttributes("proxmox_virtual_environment_vm.test_disk", map[string]string{
					"disk.0.interface":         "scsi0",
					"disk.0.path_in_datastore": `vm-\d+-disk-0`,
					"disk.1.interface":         "scsi1",
					"disk.1.path_in_datastore": `vm-\d+-disk-1`,
				}),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_disk" {
					node_name = "{{.NodeName}}"
					started   = false
					name 	  = "test-disk"
					
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi0"
						size         = 8
					}
				}`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("proxmox_virtual_environment_vm.test_disk", plancheck.ResourceActionUpdate),
					},
				},
				Check: ResourceAttributes("proxmox_virtual_environment_vm.test_disk", map[string]string{
					"disk.0.interface":         "scsi0",
					"disk.0.path_in_datastore": `vm-\d+-disk-0`,
					"disk.#":                   "1", // Verify only one disk remains
				}),
			},
			{
				RefreshState: true,
			},
		}, nil},
		{"boot disk deletion protection", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_boot_protection" {
					node_name = "{{.NodeName}}"
					started   = false
					name 	  = "test-boot-protection"
					
					boot_order = ["scsi0", "net0"]
					
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi0"
						size         = 8
					}

					disk {
						datastore_id = "local-lvm"
						interface    = "scsi1"
						size         = 8
					}
				}`),
				Check: ResourceAttributes("proxmox_virtual_environment_vm.test_boot_protection", map[string]string{
					"disk.0.interface": "scsi0",
					"disk.1.interface": "scsi1",
					"boot_order.0":     "scsi0",
					"boot_order.1":     "net0",
				}),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_boot_protection" {
					node_name = "{{.NodeName}}"
					started   = false
					name 	  = "test-boot-protection"
					
					boot_order = ["scsi0", "net0"]
					
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi1"
						size         = 8
					}
				}`),
				ExpectError: regexp.MustCompile(`cannot delete boot disk "scsi0"`),
			},
		}, nil},
		{"non-boot disk deletion works", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_non_boot_deletion" {
					node_name = "{{.NodeName}}"
					started   = false
					name 	  = "test-non-boot-deletion"
					
					boot_order = ["scsi0", "net0"]
					
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi0"
						size         = 8
					}

					disk {
						datastore_id = "local-lvm"
						interface    = "scsi1"
						size         = 8
					}
				}`),
				Check: ResourceAttributes("proxmox_virtual_environment_vm.test_non_boot_deletion", map[string]string{
					"disk.0.interface": "scsi0",
					"disk.1.interface": "scsi1",
					"boot_order.0":     "scsi0",
					"boot_order.1":     "net0",
				}),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_non_boot_deletion" {
					node_name = "{{.NodeName}}"
					started   = false
					name 	  = "test-non-boot-deletion"
					
					boot_order = ["scsi0", "net0"]
					
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi0"
						size         = 8
					}
				}`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("proxmox_virtual_environment_vm.test_non_boot_deletion", plancheck.ResourceActionUpdate),
					},
				},
				Check: ResourceAttributes("proxmox_virtual_environment_vm.test_non_boot_deletion", map[string]string{
					"disk.0.interface": "scsi0",
					"disk.#":           "1", // Verify only boot disk remains
				}),
			},
			{
				RefreshState: true,
			},
		}, nil},
		{"disk resize with cdrom in boot order", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_resize_with_cdrom" {
					node_name = "{{.NodeName}}"
					started   = false
					name 	  = "test-resize-cdrom"
					
					boot_order = ["scsi0", "ide2"]
					
					cdrom {
						file_id   = "none"
						interface = "ide2"
					}
					
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi0"
						size         = 8
					}

					disk {
						datastore_id = "local-lvm"
						interface    = "scsi1"
						size         = 8
					}
				}`),
				Check: ResourceAttributes("proxmox_virtual_environment_vm.test_resize_with_cdrom", map[string]string{
					"disk.0.interface":  "scsi0",
					"disk.0.size":       "8",
					"disk.1.interface":  "scsi1",
					"disk.1.size":       "8",
					"cdrom.0.interface": "ide2",
					"boot_order.0":      "scsi0",
					"boot_order.1":      "ide2",
				}),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_resize_with_cdrom" {
					node_name = "{{.NodeName}}"
					started   = false
					name 	  = "test-resize-cdrom"
					
					boot_order = ["scsi0", "ide2"]
					
					cdrom {
						file_id   = "none"
						interface = "ide2"
					}
					
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi0"
						size         = 8
					}

					disk {
						datastore_id = "local-lvm"
						interface    = "scsi1"
						size         = 16
					}
				}`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("proxmox_virtual_environment_vm.test_resize_with_cdrom", plancheck.ResourceActionUpdate),
					},
				},
				Check: ResourceAttributes("proxmox_virtual_environment_vm.test_resize_with_cdrom", map[string]string{
					"disk.0.interface":  "scsi0",
					"disk.0.size":       "8",
					"disk.1.interface":  "scsi1",
					"disk.1.size":       "16",
					"cdrom.0.interface": "ide2",
				}),
			},
			{
				RefreshState: true,
			},
		}, nil},
		{"issue #2172 exact bug scenario", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "debian_git01" {
					node_name = "{{.NodeName}}"
					started   = false
					name      = "git01"
					
					boot_order = ["scsi0", "net0"]
					
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi0"
						size         = 32
					}

					disk {
						datastore_id = "local-lvm"
						interface    = "scsi1"
						size         = 20
					}
					
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi2"
						size         = 1
					}
					
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi3"
						size         = 50
					}
					
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi4"
						size         = 1
					}
					
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi5"
						size         = 50
					}
					
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi6"
						size         = 1
					}
					
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi7"
						size         = 4
					}
				}`),
				Check: ResourceAttributes("proxmox_virtual_environment_vm.debian_git01", map[string]string{
					"disk.#":           "8", // All 8 disks present
					"disk.0.interface": "scsi0",
					"disk.0.size":      "32",
					"disk.1.interface": "scsi1",
					"disk.1.size":      "20",
					"disk.2.interface": "scsi2",
					"disk.2.size":      "1",
					"disk.3.interface": "scsi3",
					"disk.3.size":      "50",
					"disk.4.interface": "scsi4",
					"disk.4.size":      "1",
					"disk.5.interface": "scsi5",
					"disk.5.size":      "50",
					"disk.6.interface": "scsi6",
					"disk.6.size":      "1",
					"disk.7.interface": "scsi7",
					"disk.7.size":      "4",
					"boot_order.0":     "scsi0",
					"boot_order.1":     "net0",
				}),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "debian_git01" {
					node_name = "{{.NodeName}}"
					started   = false
					name      = "git01"
					
					boot_order = ["scsi0", "net0"]
					
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi0"
						size         = 32
					}

					disk {
						datastore_id = "local-lvm"
						interface    = "scsi1"
						size         = 20
					}
					
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi2"
						size         = 1
					}
					
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi3"
						size         = 50
					}
					
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi4"
						size         = 1
					}
					
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi5"
						size         = 50
					}
					
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi6"
						size         = 1
					}
				}`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("proxmox_virtual_environment_vm.debian_git01", plancheck.ResourceActionUpdate),
						plancheck.ExpectNonEmptyPlan(),
					},
				},
				Check: ResourceAttributes("proxmox_virtual_environment_vm.debian_git01", map[string]string{
					"disk.#":           "7",
					"disk.0.interface": "scsi0",
					"disk.0.size":      "32",
					"disk.1.interface": "scsi1",
					"disk.1.size":      "20",
					"disk.2.interface": "scsi2",
					"disk.2.size":      "1",
					"disk.3.interface": "scsi3",
					"disk.3.size":      "50",
					"disk.4.interface": "scsi4",
					"disk.4.size":      "1",
					"disk.5.interface": "scsi5",
					"disk.5.size":      "50",
					"disk.6.interface": "scsi6",
					"disk.6.size":      "1",
					"boot_order.0":     "scsi0",
					"boot_order.1":     "net0",
				}),
			},
			{
				RefreshState: true,
			},
		}, nil},
		{"efi disk", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_efi_disk" {
					node_name = "{{.NodeName}}"
					started   = false
					name 	  = "test-efi-disk"

					efi_disk {
						datastore_id = "local-lvm"
						type = "4m"
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_efi_disk", map[string]string{
						"efi_disk.0.datastore_id": "local-lvm",
						"efi_disk.0.type":         "4m",
					}),
				),
			},
			{
				RefreshState: true,
			},
		}, nil},
		{"efi disk parameter change issue 1515", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_efi_disk_change" {
					node_name = "{{.NodeName}}"
					started   = false
					name 	  = "test-efi-disk-change-1515"

					efi_disk {
						datastore_id = "local-lvm"
						type = "4m"
						pre_enrolled_keys = false
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_efi_disk_change", map[string]string{
						"efi_disk.0.datastore_id":      "local-lvm",
						"efi_disk.0.type":              "4m",
						"efi_disk.0.pre_enrolled_keys": "false",
					}),
				),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_efi_disk_change" {
					node_name = "{{.NodeName}}"
					started   = false
					name 	  = "test-efi-disk-change-1515"

					efi_disk {
						datastore_id = "local-lvm"
						type = "4m"
						pre_enrolled_keys = true
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_efi_disk_change", map[string]string{
						"efi_disk.0.pre_enrolled_keys": "true",
					}),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("proxmox_virtual_environment_vm.test_efi_disk_change", plancheck.ResourceActionUpdate),
					},
				},
			},
		}, nil},
		{"add efi disk to existing vm without replacement", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_efi_disk_add" {
					node_name = "{{.NodeName}}"
					started   = false
					name      = "test-efi-disk-add"

					bios = "ovmf"
				}`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr("proxmox_virtual_environment_vm.test_efi_disk_add", "efi_disk.0.type"),
				),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_efi_disk_add" {
					node_name = "{{.NodeName}}"
					started   = false
					name      = "test-efi-disk-add"

					bios = "ovmf"

					efi_disk {
						datastore_id = "local-lvm"
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_efi_disk_add", map[string]string{
						"efi_disk.0.datastore_id": "local-lvm",
						"efi_disk.0.type":         "2m",
					}),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("proxmox_virtual_environment_vm.test_efi_disk_add", plancheck.ResourceActionUpdate),
					},
				},
			},
		}, nil},
		{"ide disks", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_disks" {
					node_name = "{{.NodeName}}"
					started   = false
					name 	  = "test-disks-ide"
					
					disk {
						datastore_id = "local-lvm"
						interface    = "ide0"
						size         = 8
					}
				}`),
				Check: ResourceAttributes("proxmox_virtual_environment_vm.test_disks", map[string]string{
					"disk.0.interface":         "ide0",
					"disk.0.path_in_datastore": `vm-\d+-disk-0`,
				}),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_disks" {
					node_name = "{{.NodeName}}"
					started   = false
					name 	  = "test-disks-ide"
					
					disk {
						datastore_id = "local-lvm"
						interface    = "ide0"
						size         = 8
					}
					disk {
						datastore_id = "local-lvm"
						interface    = "ide1"
						size         = 8
					}
				}`),
				Check: ResourceAttributes("proxmox_virtual_environment_vm.test_disks", map[string]string{
					"disk.#": "2",
				}),
			},
			{
				RefreshState: true,
			},
		}, nil},
		{"clone disk with overrides", []resource.TestStep{
			{
				SkipFunc: func() (bool, error) {
					// this test is failing because of https://github.com/bpg/terraform-provider-proxmox/issues/873
					return true, nil
				},
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_disk3_template" {
					node_name = "{{.NodeName}}"
					started   = false
					name 	  = "test-disk-template"
					template  = "true"
		
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi0"
						size         = 8
						discard      = "on"
						iothread     = true
						ssd          = true
					}
				}
				resource "proxmox_virtual_environment_vm" "test_disk" {
					node_name = "{{.NodeName}}"
					started   = false
					name 	  = "test-disk"
		
					clone {
						vm_id = proxmox_virtual_environment_vm.test_disk_template.id
					}
		
					disk {
						interface    = "scsi0"
						size = 10
					}
				}`),
				Check: ResourceAttributes("proxmox_virtual_environment_vm.test_disk", map[string]string{
					"disk.0.datastore_id":      "local-lvm",
					"disk.0.discard":           "on",
					"disk.0.file_format":       "raw",
					"disk.0.interface":         "scsi0",
					"disk.0.iothread":          "true",
					"disk.0.path_in_datastore": `base-\d+-disk-\d+`,
					"disk.0.size":              "10",
					"disk.0.ssd":               "true",
				}),
			},
			{
				RefreshState: true,
				Destroy:      false,
			},
		}, nil},
		{"clone with disk resize", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_disk_template" {
					node_name = "{{.NodeName}}"
					started   = false
					name 	  = "test-disk-template"
					template  = "true"
					
					disk {
						datastore_id = "local-lvm"
						interface    = "virtio0"
						size         = 8
					}
				}
				resource "proxmox_virtual_environment_vm" "test_disk" {
					node_name = "{{.NodeName}}"
					started   = false
					name 	  = "test-disk"

					clone {
						vm_id = proxmox_virtual_environment_vm.test_disk_template.id
					}

					disk {
						datastore_id = "local-lvm"
						interface    = "virtio0"
						size         = 10
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_disk", map[string]string{
						"disk.0.datastore_id": "local-lvm",
						"disk.0.interface":    "virtio0",
						"disk.0.size":         "10",
					}),
				),
			},
			{
				RefreshState: true,
			},
		}, nil},
		{"clone with adding disk", []resource.TestStep{
			{
				SkipFunc: func() (bool, error) {
					// this test is failing because of "Attribute 'disk.1.size' expected to be set"
					return true, nil
				},
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_disk_template" {
					node_name = "{{.NodeName}}"
					started   = false
					name 	  = "test-disk-template"
					template  = "true"
					
					disk {
						datastore_id = "local-lvm"
						interface    = "virtio0"
						size         = 8
					}
				}
				resource "proxmox_virtual_environment_vm" "test_disk" {
					node_name = "{{.NodeName}}"
					started   = false
					name 	  = "test-disk"

					clone {
						vm_id = proxmox_virtual_environment_vm.test_disk_template.id
					}

					disk {
						datastore_id = "local-lvm"
						interface    = "scsi0"
						size         = 10
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_disk", map[string]string{
						"disk.1.datastore_id": "local-lvm",
						"disk.1.interface":    "virtio0",
						"disk.1.size":         "8",
						"disk.0.datastore_id": "local-lvm",
						"disk.0.interface":    "scsi0",
						"disk.0.size":         "10",
					}),
				),
			},
			{
				RefreshState: true,
			},
		}, nil},
		{"clone with updating disk attributes", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "template" {
					node_name = "{{.NodeName}}"
					started   = false
					disk {
						datastore_id = "local-lvm"
						interface    = "virtio0"
						size         = 20
					}
				}
				resource "proxmox_virtual_environment_vm" "clone" {
					node_name = "{{.NodeName}}"
					started   = false
					clone {
						vm_id = proxmox_virtual_environment_vm.template.vm_id
					}
					disk {
						datastore_id = "local-lvm"
						interface    = "virtio0"
						iothread     = true
						discard      = "on"
						size         = 30
						speed {
						  iops_read = 100
						  iops_read_burstable = 1000
						  iops_write = 400
						  iops_write_burstable = 800
						}
					}
				}`),
			Check: resource.ComposeTestCheckFunc(
				ResourceAttributes("proxmox_virtual_environment_vm.clone", map[string]string{
					"disk.0.iothread":                     "true",
					"disk.0.discard":                      "on",
					"disk.0.size":                         "30",
					"disk.0.speed.0.iops_read":            "100",
					"disk.0.speed.0.iops_read_burstable":  "1000",
					"disk.0.speed.0.iops_write":           "400",
					"disk.0.speed.0.iops_write_burstable": "800",
				}),
			),
		}}, nil},
		{"clone with moving disk to ZFS storage", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "template" {
					node_name = "{{.NodeName}}"
					started   = false
					efi_disk {
						datastore_id = "local-lvm"
						type = "4m"
					}
					disk {
						datastore_id = "local-lvm"
						interface    = "virtio0"
						size         = 20
					}
				}
				resource "proxmox_virtual_environment_vm" "clone" {
					node_name = "{{.NodeName}}"
					started   = false
					clone {
						vm_id = proxmox_virtual_environment_vm.template.vm_id
					}
					disk {
						datastore_id = "{{.ZfsDatastoreID}}"
						interface    = "virtio0"
						size         = 20
					}
				}`),
			Check: resource.ComposeTestCheckFunc(
				ResourceAttributes("proxmox_virtual_environment_vm.clone", map[string]string{
					"disk.0.datastore_id": te.ZfsDatastoreID,
				}),
			),
		}}, func() (bool, string) {
			return te.ZfsDatastoreID == "", "skipping: PROXMOX_VE_ACC_ZFS_DATASTORE_ID is not set"
		}},
		{"update single disk without affecting boot disk with import_from", []resource.TestStep{
			{
				// Create VM with boot disk that has import_from and a second disk
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_download_file" "test_boot_image" {
					content_type = "import"
					datastore_id = "local"
					node_name    = "{{.NodeName}}"
					url          = "{{.CloudImagesServer}}/minimal/releases/noble/release/ubuntu-24.04-minimal-cloudimg-amd64.img"
					file_name    = "{{.TestName}}-bootdisk-bug-image.img.raw"
					overwrite_unmanaged = true
				}
				resource "proxmox_virtual_environment_vm" "test_bootdisk_bug" {
					node_name = "{{.NodeName}}"
					started   = false
					name 	  = "test-bootdisk-bug"
					
					disk {
						datastore_id = "local-lvm"
						import_from  = proxmox_virtual_environment_download_file.test_boot_image.id
						interface    = "scsi0"
						size         = 6
					}
					
					disk {
						datastore_id = "local-lvm" 
						interface    = "scsi1"
						size         = 1
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("proxmox_virtual_environment_vm.test_bootdisk_bug", "disk.0.interface", "scsi0"),
					resource.TestCheckResourceAttr("proxmox_virtual_environment_vm.test_bootdisk_bug", "disk.1.interface", "scsi1"),
					resource.TestCheckResourceAttr("proxmox_virtual_environment_vm.test_bootdisk_bug", "disk.1.size", "1"),
				),
			},
			{
				// Update only scsi1 size from 1 to 2
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_download_file" "test_boot_image" {
					content_type = "import"
					datastore_id = "local"
					node_name    = "{{.NodeName}}"
					url          = "{{.CloudImagesServer}}/minimal/releases/noble/release/ubuntu-24.04-minimal-cloudimg-amd64.img"
					file_name    = "{{.TestName}}-bootdisk-bug-image.img.raw"
					overwrite_unmanaged = true
				}
				resource "proxmox_virtual_environment_vm" "test_bootdisk_bug" {
					node_name = "{{.NodeName}}"
					started   = false
					name 	  = "test-bootdisk-bug"
					
					disk {
						datastore_id = "local-lvm"
						import_from  = proxmox_virtual_environment_download_file.test_boot_image.id
						interface    = "scsi0"
						size         = 6  // UNCHANGED - should not be sent to API
					}
					
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi1"
						size         = 2  // CHANGED - only this should be sent to API
					}
				}`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("proxmox_virtual_environment_vm.test_bootdisk_bug", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("proxmox_virtual_environment_vm.test_bootdisk_bug", "disk.1.size", "2"),
				),
			},
		}, nil},
		{"resize boot disk with import_from should not trigger re-import", []resource.TestStep{
			{
				// Create VM with boot disk using import_from
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_download_file" "test_boot_resize" {
					content_type = "import"
					datastore_id = "local"
					node_name    = "{{.NodeName}}"
					url          = "{{.CloudImagesServer}}/minimal/releases/noble/release/ubuntu-24.04-minimal-cloudimg-amd64.img"
					file_name    = "{{.TestName}}-boot-resize-image.img.raw"
					overwrite_unmanaged = true
				}
				resource "proxmox_virtual_environment_vm" "test_boot_resize" {
					node_name = "{{.NodeName}}"
					started   = false
					name 	  = "test-boot-resize"
					
					disk {
						datastore_id = "local-lvm"
						import_from  = proxmox_virtual_environment_download_file.test_boot_resize.id
						interface    = "scsi0"
						size         = 8
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("proxmox_virtual_environment_vm.test_boot_resize", "disk.0.interface", "scsi0"),
					resource.TestCheckResourceAttrSet("proxmox_virtual_environment_vm.test_boot_resize", "disk.0.path_in_datastore"),
				),
			},
			{
				// Resize the boot disk itself
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_download_file" "test_boot_resize" {
					content_type = "import"
					datastore_id = "local"
					node_name    = "{{.NodeName}}"
					url          = "{{.CloudImagesServer}}/minimal/releases/noble/release/ubuntu-24.04-minimal-cloudimg-amd64.img"
					file_name    = "{{.TestName}}-boot-resize-image.img.raw"
					overwrite_unmanaged = true
				}
				resource "proxmox_virtual_environment_vm" "test_boot_resize" {
					node_name = "{{.NodeName}}"
					started   = false
					name 	  = "test-boot-resize"
					
					disk {
						datastore_id = "local-lvm"
						import_from  = proxmox_virtual_environment_download_file.test_boot_resize.id
						interface    = "scsi0"
						size         = 12  // Resize from 8 to 12 - should work now
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("proxmox_virtual_environment_vm.test_boot_resize", "disk.0.size", "12"),
				),
			},
		}, nil},
		{"create scsi disk with queues, then change and remove it", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_disk" {
					node_name     = "{{.NodeName}}"
					started       = false
					name          = "test-disk"
					scsi_hardware = "virtio-scsi-single"

					disk {
						datastore_id = "local-lvm"
						interface    = "scsi0"
						size         = 8
						queues       = 4
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_disk", map[string]string{
						"disk.0.interface": "scsi0",
						"disk.0.queues":    "4",
					}),
				),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_disk" {
					node_name     = "{{.NodeName}}"
					started       = false
					name          = "test-disk"
					scsi_hardware = "virtio-scsi-single"

					disk {
						datastore_id = "local-lvm"
						interface    = "scsi0"
						size         = 8
						queues       = 8
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_disk", map[string]string{
						"disk.0.queues": "8",
					}),
				),
			},
			{
				// Removing queues falls back to the default 0, i.e. not set on the disk.
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_disk" {
					node_name     = "{{.NodeName}}"
					started       = false
					name          = "test-disk"
					scsi_hardware = "virtio-scsi-single"

					disk {
						datastore_id = "local-lvm"
						interface    = "scsi0"
						size         = 8
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_disk", map[string]string{
						"disk.0.queues": "0",
					}),
				),
			},
		}, nil},
		{"queues on a non-scsi disk is rejected", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_disk" {
					node_name = "{{.NodeName}}"
					started   = false
					name      = "test-disk"

					disk {
						datastore_id = "local-lvm"
						interface    = "virtio0"
						size         = 8
						queues       = 4
					}
				}`),
				ExpectError: regexp.MustCompile(`queues are only supported for SCSI disks`),
			},
		}, nil},
		{"change path_in_datastore to another existing volume", []resource.TestStep{
			{
				Config: te.RenderConfig(diskRepointConfig(0)),
				Check:  checkDiskRepointVolume(te, 0),
			},
			{
				Config: te.RenderConfig(diskRepointConfig(1)),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("proxmox_virtual_environment_vm.test_disk_repoint", plancheck.ResourceActionUpdate),
					},
				},
				Check: checkDiskRepointVolume(te, 1),
			},
			{
				Config: te.RenderConfig(diskRepointConfig(1)),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
		}, nil},
		{"change path_in_datastore to a smaller volume of the same VM", []resource.TestStep{
			{
				Config: te.RenderConfig(diskOwnVolumeConfig(ownVolumeVMID, 2, "")),
			},
			{
				// Size follows the new volume: the old volume's size must not be compared with it (no shrink error).
				PreConfig: func() {
					te.ExecuteNodeCommands([]string{
						fmt.Sprintf("pvesm alloc local-lvm %[1]d vm-%[1]d-disk-7 1G", ownVolumeVMID),
					})
				},
				Config: te.RenderConfig(diskOwnVolumeConfig(ownVolumeVMID, 1, fmt.Sprintf("vm-%d-disk-7", ownVolumeVMID))),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("proxmox_virtual_environment_vm.test_disk_own_volume", plancheck.ResourceActionUpdate),
					},
				},
				Check: checkRawDiskVolumes(te, ownVolumeVMID, map[string]string{
					"scsi0":   fmt.Sprintf("local-lvm:vm-%d-disk-7", ownVolumeVMID),
					"unused0": fmt.Sprintf("local-lvm:vm-%d-disk-0", ownVolumeVMID),
				}),
			},
			{
				Config: te.RenderConfig(diskOwnVolumeConfig(ownVolumeVMID, 1, fmt.Sprintf("vm-%d-disk-7", ownVolumeVMID))),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
		}, nil},
		{"reorder disks with an empty path_in_datastore", []resource.TestStep{
			{
				Config: te.RenderConfig(diskEmptyPathConfig(emptyPathVMID, "scsi0", "scsi1")),
			},
			{
				Config: te.RenderConfig(diskEmptyPathConfig(emptyPathVMID, "scsi1", "scsi0")),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
				Check: checkRawDiskVolumes(te, emptyPathVMID, map[string]string{
					"scsi0": fmt.Sprintf("local-lvm:vm-%d-disk-0", emptyPathVMID),
					"scsi1": fmt.Sprintf("local-lvm:vm-%d-disk-1", emptyPathVMID),
				}),
			},
		}, nil},
		{"move a disk with path_in_datastore set to its volume", []resource.TestStep{
			{
				Config: te.RenderConfig(diskPinnedMoveConfig(pinnedMoveVMID, "local-lvm", false)),
			},
			{
				Config: te.RenderConfig(diskPinnedMoveConfig(pinnedMoveVMID, "local-lvm", true)),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
			{
				Config: te.RenderConfig(diskPinnedMoveConfig(pinnedMoveVMID, te.ZfsDatastoreID, true)),
				Check: checkRawDiskVolumes(te, pinnedMoveVMID, map[string]string{
					"scsi0": fmt.Sprintf("%s:vm-%d-disk-0", te.ZfsDatastoreID, pinnedMoveVMID),
				}),
			},
			{
				Config: te.RenderConfig(diskPinnedMoveConfig(pinnedMoveVMID, te.ZfsDatastoreID, true)),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
		}, func() (bool, string) {
			return te.ZfsDatastoreID == "", "skipping: PROXMOX_VE_ACC_ZFS_DATASTORE_ID is not set"
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.skipIf != nil {
				if skip, msg := tt.skipIf(); skip {
					t.Skip(msg)
				}
			}

			t.Parallel()

			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: te.AccProviders,
				Steps:                    tt.steps,
			})
		})
	}
}

// diskRepointConfig attaches disk dataDisk of a stopped holder VM as scsi1 of the test VM.
func diskRepointConfig(dataDisk int) string {
	return fmt.Sprintf(`
	resource "proxmox_virtual_environment_vm" "test_disk_repoint_data" {
		node_name = "{{.NodeName}}"
		started   = false
		name      = "test-disk-repoint-data"

		disk {
			datastore_id = "local-lvm"
			interface    = "scsi0"
			size         = 1
		}

		disk {
			datastore_id = "local-lvm"
			interface    = "scsi1"
			size         = 1
		}
	}

	resource "proxmox_virtual_environment_vm" "test_disk_repoint" {
		node_name = "{{.NodeName}}"
		started   = false
		name      = "test-disk-repoint"

		disk {
			datastore_id = "local-lvm"
			interface    = "scsi0"
			size         = 8
		}

		disk {
			datastore_id      = "local-lvm"
			interface         = "scsi1"
			size              = 1
			path_in_datastore = proxmox_virtual_environment_vm.test_disk_repoint_data.disk[%d].path_in_datastore
		}
	}`, dataDisk)
}

// diskOwnVolumeConfig is a stopped VM with one disk, attached to path when path is set.
func diskOwnVolumeConfig(vmID, size int, path string) string {
	pathLine := ""
	if path != "" {
		pathLine = fmt.Sprintf("path_in_datastore = %q", path)
	}

	return fmt.Sprintf(`
	resource "proxmox_virtual_environment_vm" "test_disk_own_volume" {
		node_name = "{{.NodeName}}"
		vm_id     = %d
		started   = false
		name      = "test-disk-own-volume"

		disk {
			datastore_id = "local-lvm"
			interface    = "scsi0"
			size         = %d
			%s
		}
	}`, vmID, size, pathLine)
}

// diskEmptyPathConfig is a stopped VM with two disks that set path_in_datastore to an empty string, in the given order.
func diskEmptyPathConfig(vmID int, first, second string) string {
	block := func(iface string) string {
		return fmt.Sprintf(`
		disk {
			datastore_id      = "local-lvm"
			interface         = "%s"
			size              = 1
			path_in_datastore = ""
		}`, iface)
	}

	return fmt.Sprintf(`
	resource "proxmox_virtual_environment_vm" "test_disk_empty_path" {
		node_name = "{{.NodeName}}"
		vm_id     = %d
		started   = false
		name      = "test-disk-empty-path"
		%s
		%s
	}`, vmID, block(first), block(second))
}

// diskPinnedMoveConfig is a stopped VM with one disk on datastoreID, with path_in_datastore set to its volume if pinned.
func diskPinnedMoveConfig(vmID int, datastoreID string, pinned bool) string {
	pathLine := ""
	if pinned {
		pathLine = fmt.Sprintf(`path_in_datastore = "vm-%d-disk-0"`, vmID)
	}

	return fmt.Sprintf(`
	resource "proxmox_virtual_environment_vm" "test_disk_pinned_move" {
		node_name = "{{.NodeName}}"
		vm_id     = %d
		started   = false
		name      = "test-disk-pinned-move"

		disk {
			datastore_id = "%s"
			interface    = "scsi0"
			size         = 1
			%s
		}
	}`, vmID, datastoreID, pathLine)
}

// checkRawDiskVolumes verifies that each config key of the VM, as PVE stores it, holds the expected volume.
func checkRawDiskVolumes(te *Environment, vmID int, want map[string]string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		vm := te.NodeClient().VM(vmID)

		var resBody struct {
			Data map[string]any `json:"data,omitempty"`
		}

		if err := vm.DoRequest(context.Background(), http.MethodGet, vm.ExpandPath("config"), nil, &resBody); err != nil {
			return fmt.Errorf("failed to get VM config: %w", err)
		}

		for key, volume := range want {
			value, _ := resBody.Data[key].(string)
			if got, _, _ := strings.Cut(value, ","); got != volume {
				return fmt.Errorf("expected %s to be %s, got %q", key, volume, value)
			}
		}

		return nil
	}
}

// checkDiskRepointVolume verifies via the API that scsi1 of the test VM is disk dataDisk of the holder VM.
func checkDiskRepointVolume(te *Environment, dataDisk int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		data, ok := s.RootModule().Resources["proxmox_virtual_environment_vm.test_disk_repoint_data"]
		if !ok {
			return errors.New("holder VM not found in state")
		}

		rs, ok := s.RootModule().Resources["proxmox_virtual_environment_vm.test_disk_repoint"]
		if !ok {
			return errors.New("test VM not found in state")
		}

		want := "local-lvm:" + data.Primary.Attributes[fmt.Sprintf("disk.%d.path_in_datastore", dataDisk)]

		vmID, err := strconv.Atoi(rs.Primary.Attributes["vm_id"])
		if err != nil {
			return fmt.Errorf("failed to parse vm_id: %w", err)
		}

		vmConfig, err := te.NodeClient().VM(vmID).GetVM(context.Background())
		if err != nil {
			return fmt.Errorf("failed to get VM config: %w", err)
		}

		disk, ok := vmConfig.StorageDevices["scsi1"]
		if !ok || disk == nil {
			return errors.New("scsi1 not found in the VM config")
		}

		if disk.FileVolume != want {
			return fmt.Errorf("expected scsi1 to be %s, got %s", want, disk.FileVolume)
		}

		return nil
	}
}

// TestAccResourceVMDiskCloneNFSResize tests cloning a VM with disk resize to NFS storage.
// This is a regression test for https://github.com/bpg/terraform-provider-proxmox/issues/1599
// where disk resize fails on NFS storage with "volume does not exist" error due to
// NFS storage sync timing issues after disk move.
func TestAccResourceVMDiskCloneNFSResize(t *testing.T) {
	nfsDatastoreID := utils.GetAnyStringEnv("PROXMOX_VE_ACC_NFS_DATASTORE_ID")
	if nfsDatastoreID == "" {
		t.Skip("NFS storage is not available")
	}

	te := InitEnvironment(t)
	te.AddTemplateVars(map[string]any{
		"NFSDatastoreID": nfsDatastoreID,
	})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "template_nfs_resize" {
					node_name = "{{.NodeName}}"
					started   = false
					name      = "test-template-nfs-resize"
					template  = true
					
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi0"
						size         = 8
					}
				}
				resource "proxmox_virtual_environment_vm" "clone_nfs_resize" {
					node_name = "{{.NodeName}}"
					started   = false
					name      = "test-clone-nfs-resize"

					clone {
						vm_id = proxmox_virtual_environment_vm.template_nfs_resize.vm_id
						full  = true
					}

					# Clone to NFS storage with disk resize - this is the scenario from issue #1599
					# The disk needs to be moved from local-lvm to NFS storage and resized.
					# On NFS storage, there can be a timing issue where the volume is not
					# immediately available for resize after the move operation completes.
					disk {
						datastore_id = "{{.NFSDatastoreID}}"
						interface    = "scsi0"
						size         = 10
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.clone_nfs_resize", map[string]string{
						"disk.0.datastore_id": nfsDatastoreID,
						"disk.0.interface":    "scsi0",
						"disk.0.size":         "10",
					}),
				),
			},
		},
	})
}

// TestAccResourceVMDiskAddDoesNotMutateImportedDisks is a regression test for
// https://github.com/bpg/terraform-provider-proxmox/issues/2813. When a new
// disk is added to a VM that already has an `import_from` disk on file-based
// storage, the existing disk's stored config must not be silently rewritten.
//
// The bug: CustomStorageDevice.Equals() compared ImportFrom, but PVE never
// echoes import-from back in its config response. After the initial create the
// freshly-read disk has ImportFrom=nil while the plan disk still has it set,
// so Equals returned false and Update routed the unchanged imported disk
// through the update path, re-emitting `format=qcow2` derived from the .qcow2
// file extension. PVE then persisted the qualifier on the existing volume,
// even though the Terraform plan only mentioned the new disk.
//
// Requires NFS (or any file-based) storage so the imported volume has a
// `.qcow2` extension, which is what makes the bug observable in the raw config.
func TestAccResourceVMDiskAddDoesNotMutateImportedDisks(t *testing.T) {
	nfsDatastoreID := utils.GetAnyStringEnv("PROXMOX_VE_ACC_NFS_DATASTORE_ID")
	if nfsDatastoreID == "" {
		t.Skip("NFS storage is not available")
	}

	t.Parallel()

	te := InitEnvironment(t)
	te.AddTemplateVars(map[string]any{"NFSDatastoreID": nfsDatastoreID})

	var beforeScsi0 string

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				// Step 1: Create VM with one import_from disk on NFS.
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_download_file" "test_image_2813" {
					content_type        = "import"
					datastore_id        = "local"
					node_name           = "{{.NodeName}}"
					url                 = "{{.CloudImagesServer}}/minimal/releases/noble/release/ubuntu-24.04-minimal-cloudimg-amd64.img"
					file_name           = "{{.TestName}}-2813-image.img.raw"
					overwrite_unmanaged = true
				}
				resource "proxmox_virtual_environment_vm" "test_2813" {
					node_name = "{{.NodeName}}"
					started   = false
					name      = "test-disk-add-2813"

					disk {
						datastore_id = "{{.NFSDatastoreID}}"
						import_from  = proxmox_virtual_environment_download_file.test_image_2813.id
						interface    = "scsi0"
						file_format  = "qcow2"
						size         = 6
					}
				}`),
				Check: func(s *terraform.State) error {
					vmID, err := vmIDFromState(s, "proxmox_virtual_environment_vm.test_2813")
					if err != nil {
						return err
					}

					raw, err := fetchRawStorageDevices(t.Context(), te, vmID)
					if err != nil {
						return fmt.Errorf("fetching raw config (before): %w", err)
					}

					beforeScsi0 = raw["scsi0"]
					if beforeScsi0 == "" {
						return fmt.Errorf("scsi0 missing from raw config: %v", raw)
					}

					return nil
				},
			},
			{
				// Step 2: Add scsi1. The plan must show scsi1 added; the
				// stored config of scsi0 must remain byte-identical.
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_download_file" "test_image_2813" {
					content_type        = "import"
					datastore_id        = "local"
					node_name           = "{{.NodeName}}"
					url                 = "{{.CloudImagesServer}}/minimal/releases/noble/release/ubuntu-24.04-minimal-cloudimg-amd64.img"
					file_name           = "{{.TestName}}-2813-image.img.raw"
					overwrite_unmanaged = true
				}
				resource "proxmox_virtual_environment_vm" "test_2813" {
					node_name = "{{.NodeName}}"
					started   = false
					name      = "test-disk-add-2813"

					disk {
						datastore_id = "{{.NFSDatastoreID}}"
						import_from  = proxmox_virtual_environment_download_file.test_image_2813.id
						interface    = "scsi0"
						file_format  = "qcow2"
						size         = 6
					}

					disk {
						datastore_id = "{{.NFSDatastoreID}}"
						interface    = "scsi1"
						file_format  = "qcow2"
						size         = 1
					}
				}`),
				Check: func(s *terraform.State) error {
					vmID, err := vmIDFromState(s, "proxmox_virtual_environment_vm.test_2813")
					if err != nil {
						return err
					}

					raw, err := fetchRawStorageDevices(t.Context(), te, vmID)
					if err != nil {
						return fmt.Errorf("fetching raw config (after): %w", err)
					}

					if afterScsi0 := raw["scsi0"]; afterScsi0 != beforeScsi0 {
						return fmt.Errorf(
							"scsi0 stored config was mutated by adding sibling scsi1\n  before: %q\n  after:  %q",
							beforeScsi0, afterScsi0,
						)
					}

					return nil
				},
			},
		},
	})
}

func vmIDFromState(s *terraform.State, name string) (int, error) {
	rs, ok := s.RootModule().Resources[name]
	if !ok {
		return 0, fmt.Errorf("resource %s not found in state", name)
	}

	vmID, err := strconv.Atoi(rs.Primary.Attributes["vm_id"])
	if err != nil {
		return 0, fmt.Errorf("parsing vm_id: %w", err)
	}

	return vmID, nil
}

func TestAccResourceVMDiskUpdateKeepsUnchangedDisks(t *testing.T) {
	tests := []struct {
		name      string
		changed   string
		unchanged string
	}{
		{"change scsi0, keep scsi1", "scsi0", "scsi1"},
		{"change scsi1, keep scsi0", "scsi1", "scsi0"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			te := InitEnvironment(t)

			vmID := 100000 + rand.Intn(99999)
			te.AddTemplateVars(map[string]any{"TestVMID": vmID})

			config := func(changeDisk bool) string {
				return te.RenderConfig(fmt.Sprintf(`
				resource "proxmox_virtual_environment_vm" "test_disk_keep" {
					node_name = "{{.NodeName}}"
					vm_id     = {{.TestVMID}}
					started   = false
					name      = "test-disk-update-keeps-unchanged"

					disk {
						datastore_id = "local-lvm"
						interface    = "scsi0"
						size         = 1
						iothread     = %t
					}
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi1"
						size         = 1
						iothread     = %t
					}
				}`, changeDisk && tt.changed == "scsi0", changeDisk && tt.changed == "scsi1"))
			}

			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: te.AccProviders,
				Steps: []resource.TestStep{
					{
						Config: config(false),
					},
					{
						// shared=1 isn't modeled by the provider, so it survives only if the disk isn't re-sent
						PreConfig: func() {
							te.ExecuteNodeCommands([]string{fmt.Sprintf(
								`qm set %[1]d --%[2]s "$(qm config %[1]d | sed -n 's/^%[2]s: //p'),shared=1"`,
								vmID, tt.unchanged,
							)})
						},
						Config: config(true),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{
								plancheck.ExpectResourceAction("proxmox_virtual_environment_vm.test_disk_keep", plancheck.ResourceActionUpdate),
							},
						},
						Check: func(*terraform.State) error {
							raw, err := fetchRawStorageDevices(context.Background(), te, vmID)
							if err != nil {
								return err
							}

							if !strings.Contains(raw[tt.changed], "iothread=1") {
								return fmt.Errorf("%s wasn't updated: %q", tt.changed, raw[tt.changed])
							}

							if !strings.Contains(raw[tt.unchanged], "shared=1") {
								return fmt.Errorf("%s was re-sent and lost shared=1: %q", tt.unchanged, raw[tt.unchanged])
							}

							return nil
						},
					},
				},
			})
		})
	}
}

// fetchRawStorageDevices issues a low-level GET against
// /nodes/{node}/qemu/{vmid}/config and returns the raw scsi*/virtio*/sata*/ide*
// strings as PVE persists them, bypassing the provider's CustomStorageDevices
// parsing. This is the only way to detect the issue #2813 symptom — the
// parsed struct's Format field is `"qcow2"` regardless of whether the
// qualifier was explicit (`format=qcow2`) or merely derived from the
// `.qcow2` file extension.
func fetchRawStorageDevices(ctx context.Context, te *Environment, vmID int) (map[string]string, error) {
	vm := te.NodeClient().VM(vmID)

	var resBody struct {
		Data map[string]any `json:"data,omitempty"`
	}

	if err := vm.DoRequest(ctx, http.MethodGet, vm.ExpandPath("config"), nil, &resBody); err != nil {
		return nil, err
	}

	raw := map[string]string{}

	for k, v := range resBody.Data {
		s, ok := v.(string)
		if !ok {
			continue
		}

		if strings.HasPrefix(k, "scsi") || strings.HasPrefix(k, "virtio") ||
			strings.HasPrefix(k, "sata") || strings.HasPrefix(k, "ide") {
			raw[k] = s
		}
	}

	return raw, nil
}

func TestAccResourceVMDiskRemovalReuseIssue2218(t *testing.T) {
	te := InitEnvironment(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_disk_removal" {
					node_name = "{{.NodeName}}"
					started   = false
					name      = "test-disk-removal-2218"
					
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi0"
						size         = 1
						serial       = "os_disk"
					}
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi1"
						size         = 1
						serial       = "test_disk"
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_disk_removal", map[string]string{
						"disk.0.interface": "scsi0",
						"disk.0.size":      "1",
						"disk.0.serial":    "os_disk",
						"disk.1.interface": "scsi1",
						"disk.1.size":      "1",
						"disk.1.serial":    "test_disk",
					}),
				),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_disk_removal" {
					node_name = "{{.NodeName}}"
					started   = false
					name      = "test-disk-removal-2218"
					
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi0"
						size         = 1
						serial       = "os_disk"
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_disk_removal", map[string]string{
						"disk.0.interface": "scsi0",
						"disk.0.size":      "1",
						"disk.0.serial":    "os_disk",
						"disk.#":           "1",
					}),
				),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_disk_removal" {
					node_name = "{{.NodeName}}"
					started   = false
					name      = "test-disk-removal-2218"
					
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi0"
						size         = 1
						serial       = "os_disk"
					}
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi1"
						size         = 5
						serial       = "different_disk"
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_disk_removal", map[string]string{
						"disk.0.interface": "scsi0",
						"disk.0.size":      "1",
						"disk.0.serial":    "os_disk",
						"disk.1.interface": "scsi1",
						"disk.1.size":      "5",
						"disk.1.serial":    "different_disk",
						"disk.#":           "2",
					}),
				),
			},
			{
				RefreshState: true,
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_disk_removal" {
					node_name = "{{.NodeName}}"
					started   = false
					name      = "test-disk-removal-2218"
					
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi0"
						size         = 1
						serial       = "os_disk"
					}
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi1"
						size         = 5
						serial       = "different_disk"
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_disk_removal", map[string]string{
						"disk.1.size": "5",
					}),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
		},
	})
}

// TestAccResourceVMDiskSpeedPerDisk tests that each disk gets its own speed settings.
// This validates that speed settings are correctly applied per-disk during creation,
// not incorrectly copied from the first disk to all subsequent disks.
func TestAccResourceVMDiskSpeedPerDisk(t *testing.T) {
	te := InitEnvironment(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				// Step 1: Create VM with two disks, each with different speed settings
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_disk_speed" {
					node_name = "{{.NodeName}}"
					started   = false
					name      = "test-disk-speed"
					
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi0"
						size         = 8
						speed {
							iops_read           = 100
							iops_write          = 200
							iops_read_burstable = 1000
							iops_write_burstable = 2000
							read                = 10
							write               = 20
							read_burstable      = 100
							write_burstable     = 200
						}
					}
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi1"
						size         = 8
						speed {
							iops_read           = 300
							iops_write          = 400
							iops_read_burstable = 3000
							iops_write_burstable = 4000
							read                = 30
							write               = 40
							read_burstable      = 300
							write_burstable     = 400
						}
					}
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi2"
						size         = 8
						# no speed settings
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					// Verify scsi0 has its speed settings
					ResourceAttributes("proxmox_virtual_environment_vm.test_disk_speed", map[string]string{
						"disk.0.interface":                    "scsi0",
						"disk.0.speed.0.iops_read":            "100",
						"disk.0.speed.0.iops_write":           "200",
						"disk.0.speed.0.iops_read_burstable":  "1000",
						"disk.0.speed.0.iops_write_burstable": "2000",
						"disk.0.speed.0.read":                 "10",
						"disk.0.speed.0.write":                "20",
						"disk.0.speed.0.read_burstable":       "100",
						"disk.0.speed.0.write_burstable":      "200",
					}),
					// Verify scsi1 has DIFFERENT speed settings (not scsi0's)
					ResourceAttributes("proxmox_virtual_environment_vm.test_disk_speed", map[string]string{
						"disk.1.interface":                    "scsi1",
						"disk.1.speed.0.iops_read":            "300",
						"disk.1.speed.0.iops_write":           "400",
						"disk.1.speed.0.iops_read_burstable":  "3000",
						"disk.1.speed.0.iops_write_burstable": "4000",
						"disk.1.speed.0.read":                 "30",
						"disk.1.speed.0.write":                "40",
						"disk.1.speed.0.read_burstable":       "300",
						"disk.1.speed.0.write_burstable":      "400",
					}),
					// Verify scsi2 has no speed settings
					ResourceAttributes("proxmox_virtual_environment_vm.test_disk_speed", map[string]string{
						"disk.2.interface": "scsi2",
						"disk.2.speed.#":   "0",
					}),
				),
			},
		},
	})
}

// TestAccResourceVMDiskSpeedUpdate tests that disk speed changes are detected and applied.
func TestAccResourceVMDiskSpeedUpdate(t *testing.T) {
	te := InitEnvironment(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				// Step 1: Create VM with disk speed settings
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_disk_speed_update" {
					node_name = "{{.NodeName}}"
					started   = false
					name      = "test-disk-speed-update"
					
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi0"
						size         = 8
						speed {
							iops_read = 100
						}
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_disk_speed_update", map[string]string{
						"disk.0.speed.0.iops_read": "100",
					}),
				),
			},
			{
				// Step 2: Update speed settings - this should detect a change
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_disk_speed_update" {
					node_name = "{{.NodeName}}"
					started   = false
					name      = "test-disk-speed-update"
					
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi0"
						size         = 8
						speed {
							iops_read = 500
						}
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_disk_speed_update", map[string]string{
						"disk.0.speed.0.iops_read": "500",
					}),
				),
			},
		},
	})
}

// TestAccResourceVMDiskResizeWithOptionChange tests that resizing a disk while also changing
// disk options (cache, aio) does not revert the resize via pending changes.
// The VM must be started with reboot_after_update=true to reproduce the bug: when running,
// option changes create "pending" entries in Proxmox that include the old disk size,
// and on reboot the pending change would revert the resize.
// Regression test for https://github.com/bpg/terraform-provider-proxmox/issues/1909
func TestAccResourceVMDiskResizeWithOptionChange(t *testing.T) {
	te := InitEnvironment(t)

	imageFileID := te.DownloadCloudImage()
	te.AddTemplateVars(map[string]any{"ImageFileID": imageFileID})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				// Step 1: Create a running VM with disk using default cache/aio
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_disk_resize_options" {
					node_name           = "{{.NodeName}}"
					started             = true
					stop_on_destroy     = true
					reboot_after_update = true
					name                = "test-disk-resize-opts"

					disk {
						datastore_id = "local-lvm"
						file_id      = "{{.ImageFileID}}"
						interface    = "scsi0"
						size         = 8
					}
					initialization {
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
					network_device {
						bridge = "vmbr0"
					}
				}`),
				Check: ResourceAttributes("proxmox_virtual_environment_vm.test_disk_resize_options", map[string]string{
					"disk.0.size":  "8",
					"disk.0.cache": "none",
					"disk.0.aio":   "io_uring",
				}),
			},
			{
				// Step 2: Resize the disk AND change cache/aio at the same time.
				// Before the fix, the UpdateVM call would create a pending change with
				// the old size (8), and after reboot the resize would be reverted.
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_disk_resize_options" {
					node_name           = "{{.NodeName}}"
					started             = true
					stop_on_destroy     = true
					reboot_after_update = true
					name                = "test-disk-resize-opts"

					disk {
						datastore_id = "local-lvm"
						file_id      = "{{.ImageFileID}}"
						interface    = "scsi0"
						size         = 16
						cache        = "writeback"
						aio          = "threads"
					}
					initialization {
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
					network_device {
						bridge = "vmbr0"
					}
				}`),
				Check: ResourceAttributes("proxmox_virtual_environment_vm.test_disk_resize_options", map[string]string{
					"disk.0.size":  "16",
					"disk.0.cache": "writeback",
					"disk.0.aio":   "threads",
				}),
			},
			{
				// Step 3: Refresh state to verify size persists after reboot
				RefreshState: true,
			},
		},
	})
}

// TestAccResourceVMDiskRemoval verifies that removing a secondary disk from
// a VM config actually deletes it in Proxmox, not just from the Terraform state.
func TestAccResourceVMDiskRemoval(t *testing.T) {
	te := InitEnvironment(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				// Step 1: Create VM with two disks
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_disk_removal" {
					node_name = "{{.NodeName}}"
					started   = false
					name      = "test-disk-removal"

					disk {
						datastore_id = "local-lvm"
						interface    = "scsi0"
						size         = 1
					}
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi1"
						size         = 1
					}
				}`),
				Check: ResourceAttributes("proxmox_virtual_environment_vm.test_disk_removal", map[string]string{
					"disk.#":           "2",
					"disk.0.interface": "scsi0",
					"disk.1.interface": "scsi1",
				}),
			},
			{
				// Step 2: Remove the second disk and verify it's gone from Proxmox
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_disk_removal" {
					node_name = "{{.NodeName}}"
					started   = false
					name      = "test-disk-removal"

					disk {
						datastore_id = "local-lvm"
						interface    = "scsi0"
						size         = 1
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_disk_removal", map[string]string{
						"disk.#": "1",
					}),
					// Verify via API that scsi1 is actually gone from Proxmox
					func(s *terraform.State) error {
						rs, ok := s.RootModule().Resources["proxmox_virtual_environment_vm.test_disk_removal"]
						if !ok {
							return fmt.Errorf("resource not found")
						}

						vmID, err := strconv.Atoi(rs.Primary.Attributes["vm_id"])
						if err != nil {
							return fmt.Errorf("failed to parse vm_id: %w", err)
						}

						vmConfig, err := te.NodeClient().VM(vmID).GetVM(context.Background())
						if err != nil {
							return fmt.Errorf("failed to get VM config: %w", err)
						}

						if _, exists := vmConfig.StorageDevices["scsi1"]; exists {
							return fmt.Errorf("scsi1 still exists in Proxmox after removal")
						}

						return nil
					},
				),
			},
			{
				// Step 3: Re-apply same config and verify no changes needed
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_disk_removal" {
					node_name = "{{.NodeName}}"
					started   = false
					name      = "test-disk-removal"

					disk {
						datastore_id = "local-lvm"
						interface    = "scsi0"
						size         = 1
					}
				}`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
		},
	})
}

func TestAccResourceVMDiskRemovedOutsideTerraform(t *testing.T) {
	te := InitEnvironment(t)

	vmID := 100000 + rand.Intn(99999)
	te.AddTemplateVars(map[string]any{"TestVMID": vmID})

	config := func(description string) string {
		return te.RenderConfig(fmt.Sprintf(`
		resource "proxmox_virtual_environment_vm" "test_disk_removed_outside" {
			node_name   = "{{.NodeName}}"
			vm_id       = {{.TestVMID}}
			started     = false
			name        = "test-disk-removed-outside"
			description = %q

			disk {
				datastore_id = "local-lvm"
				interface    = "scsi0"
				size         = 1
			}
			disk {
				datastore_id = "local-lvm"
				interface    = "scsi1"
				size         = 1
			}

			lifecycle {
				ignore_changes = [disk]
			}
		}`, description))
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				// Step 1: create the VM with two disks
				Config: config("step 1"),
				Check: ResourceAttributes("proxmox_virtual_environment_vm.test_disk_removed_outside", map[string]string{
					"disk.#":           "2",
					"disk.0.interface": "scsi0",
					"disk.1.interface": "scsi1",
				}),
			},
			{
				// Step 2: remove scsi1 outside of Terraform and refresh
				PreConfig: func() {
					body := &vms.UpdateRequestBody{}
					body.AppendDelete("scsi1")
					require.NoError(t, te.NodeClient().VM(vmID).UpdateVM(context.Background(), body))
				},
				RefreshState: true,
				Check: ResourceAttributes("proxmox_virtual_environment_vm.test_disk_removed_outside", map[string]string{
					"disk.#":           "1",
					"disk.0.interface": "scsi0",
				}),
			},
			{
				// Step 3: an unrelated in-place update succeeds
				Config: config("step 3"),
				Check: ResourceAttributes("proxmox_virtual_environment_vm.test_disk_removed_outside", map[string]string{
					"description": "step 3",
					"disk.#":      "1",
				}),
			},
			{
				// Step 4: re-apply, nothing to change
				Config: config("step 3"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
		},
	})
}

func TestAccResourceVMDiskMiddleRemovedOutsideTerraform(t *testing.T) {
	te := InitEnvironment(t)

	vmID := 100000 + rand.Intn(99999)
	te.AddTemplateVars(map[string]any{"TestVMID": vmID})

	config := te.RenderConfig(`
	resource "proxmox_virtual_environment_vm" "test_disk_middle_removed" {
		node_name = "{{.NodeName}}"
		vm_id     = {{.TestVMID}}
		started   = false
		name      = "test-disk-middle-removed"

		disk {
			datastore_id = "local-lvm"
			interface    = "scsi0"
			size         = 1
		}
		disk {
			datastore_id = "local-lvm"
			interface    = "scsi1"
			size         = 2
		}
		disk {
			datastore_id = "local-lvm"
			interface    = "scsi2"
			size         = 3
		}
	}`)

	var scsi2Volume string

	vmDisks := func() vms.CustomStorageDevices {
		vmConfig, err := te.NodeClient().VM(vmID).GetVM(context.Background())
		require.NoError(t, err)

		return vmConfig.StorageDevices
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				// Step 1: create the VM with three disks and remember scsi2's volume
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_disk_middle_removed", map[string]string{
						"disk.#": "3",
					}),
					func(*terraform.State) error {
						disk := vmDisks()["scsi2"]
						if disk == nil {
							return fmt.Errorf("scsi2 is missing from the VM")
						}

						scsi2Volume = disk.FileVolume

						return nil
					},
				),
			},
			{
				// Step 2: remove scsi1 outside of Terraform, then apply the same configuration
				PreConfig: func() {
					body := &vms.UpdateRequestBody{}
					body.AppendDelete("scsi1")
					require.NoError(t, te.NodeClient().VM(vmID).UpdateVM(context.Background(), body))
				},
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_disk_middle_removed", map[string]string{
						"disk.#":           "3",
						"disk.0.interface": "scsi0",
						"disk.1.interface": "scsi1",
						"disk.1.size":      "2",
						"disk.2.interface": "scsi2",
						"disk.2.size":      "3",
					}),
					func(*terraform.State) error {
						disks := vmDisks()

						for _, iface := range []string{"scsi0", "scsi1", "scsi2"} {
							if disks[iface] == nil {
								return fmt.Errorf("%s is missing from the VM", iface)
							}
						}

						if disks["scsi2"].FileVolume != scsi2Volume {
							return fmt.Errorf("scsi2 moved from %s to %s", scsi2Volume, disks["scsi2"].FileVolume)
						}

						if disks["scsi1"].FileVolume == disks["scsi2"].FileVolume {
							return fmt.Errorf("scsi1 and scsi2 share volume %s", disks["scsi1"].FileVolume)
						}

						return nil
					},
				),
			},
			{
				// Step 3: re-apply, nothing to change
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
		},
	})
}

func TestAccResourceVMDiskInsertedKeepsOtherVolumes(t *testing.T) {
	te := InitEnvironment(t)

	vmID := 100000 + rand.Intn(99999)
	te.AddTemplateVars(map[string]any{"TestVMID": vmID})

	const before = `
	disk {
		datastore_id = "local-lvm"
		interface    = "scsi0"
		size         = 1
	}
	disk {
		datastore_id = "local-lvm"
		interface    = "scsi1"
		size         = 2
	}`

	const after = `
	disk {
		datastore_id = "local-lvm"
		interface    = "scsi0"
		size         = 1
	}
	disk {
		datastore_id = "local-lvm"
		interface    = "scsi2"
		size         = 3
	}
	disk {
		datastore_id = "local-lvm"
		interface    = "scsi1"
		size         = 2
	}`

	config := func(disks string) string {
		return te.RenderConfig(`
		resource "proxmox_virtual_environment_vm" "test_disk_inserted" {
			node_name = "{{.NodeName}}"
			vm_id     = {{.TestVMID}}
			started   = false
			name      = "test-disk-inserted"
			` + disks + `
		}`)
	}

	var scsi1Volume string

	vmDisks := func() vms.CustomStorageDevices {
		vmConfig, err := te.NodeClient().VM(vmID).GetVM(context.Background())
		require.NoError(t, err)

		return vmConfig.StorageDevices
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: config(before),
				Check: func(*terraform.State) error {
					disk := vmDisks()["scsi1"]
					if disk == nil {
						return fmt.Errorf("scsi1 is missing from the VM")
					}

					scsi1Volume = disk.FileVolume

					return nil
				},
			},
			{
				Config: config(after),
				Check: func(*terraform.State) error {
					disks := vmDisks()

					if disks["scsi1"] == nil || disks["scsi2"] == nil {
						return fmt.Errorf("scsi1 or scsi2 is missing from the VM")
					}

					if disks["scsi1"].FileVolume != scsi1Volume {
						return fmt.Errorf("scsi1 moved from %s to %s", scsi1Volume, disks["scsi1"].FileVolume)
					}

					if disks["scsi2"].FileVolume == scsi1Volume {
						return fmt.Errorf("scsi1 and scsi2 share volume %s", scsi1Volume)
					}

					if disks["scsi2"].Size.InGigabytes() != 3 {
						return fmt.Errorf("scsi2 is %s, expected 3G", disks["scsi2"].Size)
					}

					return nil
				},
			},
			{
				Config: config(after),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
		},
	})
}

func TestAccResourceVMDiskInterfaceChangeKeepsVolume(t *testing.T) {
	tests := []struct {
		name            string
		secondDatastore func(te *Environment) string
	}{
		{"same datastore", func(*Environment) string { return "local-lvm" }},
		{"second disk on another datastore", func(te *Environment) string { return te.ZfsDatastoreID }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			te := InitEnvironment(t)

			secondDatastore := tt.secondDatastore(te)
			if secondDatastore == "" {
				t.Skip("skipping: PROXMOX_VE_ACC_ZFS_DATASTORE_ID is not set")
			}

			vmID := 100000 + rand.Intn(99999)
			te.AddTemplateVars(map[string]any{"TestVMID": vmID, "SecondDatastore": secondDatastore})

			config := func(secondInterface string) string {
				return te.RenderConfig(fmt.Sprintf(`
				resource "proxmox_virtual_environment_vm" "test_disk_interface_change" {
					node_name = "{{.NodeName}}"
					vm_id     = {{.TestVMID}}
					started   = false
					name      = "test-disk-interface-change"

					disk {
						datastore_id = "local-lvm"
						interface    = "scsi0"
						size         = 1
					}
					disk {
						datastore_id = "{{.SecondDatastore}}"
						interface    = %q
						size         = 2
					}
				}`, secondInterface))
			}

			var volume string

			vmDisks := func() vms.CustomStorageDevices {
				vmConfig, err := te.NodeClient().VM(vmID).GetVM(context.Background())
				require.NoError(t, err)

				return vmConfig.StorageDevices
			}

			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: te.AccProviders,
				Steps: []resource.TestStep{
					{
						Config: config("scsi1"),
						Check: func(*terraform.State) error {
							disk := vmDisks()["scsi1"]
							if disk == nil {
								return fmt.Errorf("scsi1 is missing from the VM")
							}

							volume = disk.FileVolume

							return nil
						},
					},
					{
						Config: config("sata1"),
						Check: resource.ComposeTestCheckFunc(
							ResourceAttributes("proxmox_virtual_environment_vm.test_disk_interface_change", map[string]string{
								"disk.#":           "2",
								"disk.1.interface": "sata1",
								"disk.1.size":      "2",
							}),
							func(*terraform.State) error {
								disks := vmDisks()

								if disks["scsi1"] != nil {
									return fmt.Errorf("scsi1 is still on the VM")
								}

								if disks["sata1"] == nil {
									return fmt.Errorf("sata1 is missing from the VM")
								}

								if disks["sata1"].FileVolume != volume {
									return fmt.Errorf("sata1 is on %s, expected the moved volume %s", disks["sata1"].FileVolume, volume)
								}

								return nil
							},
						),
					},
					{
						Config: config("sata1"),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{
								plancheck.ExpectEmptyPlan(),
							},
						},
					},
				},
			})
		})
	}
}

// TestAccResourceVMDiskCDROMNotInDiskBlock verifies that CDROM devices (media=cdrom)
// are not read back into the disk block during import. This is a regression test
// for https://github.com/bpg/terraform-provider-proxmox/issues/2550.
func TestAccResourceVMDiskCDROMNotInDiskBlock(t *testing.T) {
	t.Parallel()

	te := InitEnvironment(t)

	testVMID := 100000 + rand.Intn(99999) //nolint:gosec

	te.AddTemplateVars(map[string]any{
		"TestVMID": testVMID,
	})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				// Step 1: Create a VM with a disk and a physical cdrom drive.
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_cdrom_not_in_disk" {
					node_name = "{{.NodeName}}"
					started   = false
					vm_id     = {{.TestVMID}}
					name      = "test-cdrom-not-in-disk"

					cdrom {
						file_id   = "cdrom"
						interface = "ide2"
					}

					disk {
						datastore_id = "local-lvm"
						interface    = "scsi0"
						size         = 8
					}
				}`),
				Check: ResourceAttributes("proxmox_virtual_environment_vm.test_cdrom_not_in_disk", map[string]string{
					"disk.#":            "1",
					"disk.0.interface":  "scsi0",
					"cdrom.0.interface": "ide2",
				}),
			},
			{
				// Step 2: Import the VM. During import, currentDiskList is
				// empty so disk.Read() uses all storage devices from the API.
				// Without the fix, the cdrom device (media=cdrom) leaks into
				// the disk block in state.
				ResourceName:      "proxmox_virtual_environment_vm.test_cdrom_not_in_disk",
				ImportState:       true,
				ImportStateVerify: false,
				ImportStateId:     fmt.Sprintf("%s/%d", te.NodeName, testVMID),
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if len(states) != 1 {
						return fmt.Errorf("expected 1 instance state, got %d", len(states))
					}

					attrs := states[0].Attributes
					diskCount := attrs["disk.#"]

					if diskCount != "1" {
						var diskAttrs []string
						for k, v := range attrs {
							if len(k) >= 5 && k[:5] == "disk." {
								diskAttrs = append(diskAttrs, fmt.Sprintf("%s=%s", k, v))
							}
						}

						return fmt.Errorf(
							"expected disk.# = 1 after import (cdrom should not be in disk block), got %s; disk attrs: %v",
							diskCount, diskAttrs,
						)
					}

					iface := attrs["disk.0.interface"]
					if iface != "scsi0" {
						return fmt.Errorf("expected disk.0.interface = scsi0, got %s", iface)
					}

					return nil
				},
			},
		},
	})
}

// TestAccResourceVMDiskResizeNonHotpluggable tests that resizing a disk on a running VM
// triggers a reboot when disk is excluded from the hotplug setting.
// Also tests the double-reboot scenario (AIO change + resize with non-hotpluggable disk).
// Regression test for https://github.com/bpg/terraform-provider-proxmox/issues/2684
func TestAccResourceVMDiskResizeNonHotpluggable(t *testing.T) {
	te := InitEnvironment(t)

	imageFileID := te.DownloadCloudImage()
	te.AddTemplateVars(map[string]any{"ImageFileID": imageFileID})

	var capturedUptime int

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				// Step 1: Create a running VM with disk excluded from hotplug
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_disk_resize_no_hotplug" {
					node_name           = "{{.NodeName}}"
					started             = true
					stop_on_destroy     = true
					reboot_after_update = true
					name                = "test-disk-resize-nohp"
					hotplug             = "network,usb"

					disk {
						datastore_id = "local-lvm"
						file_id      = "{{.ImageFileID}}"
						interface    = "scsi0"
						size         = 8
					}
					initialization {
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
					network_device {
						bridge = "vmbr0"
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_disk_resize_no_hotplug", map[string]string{
						"disk.0.size": "8",
						"hotplug":     "network,usb",
					}),
					func(s *terraform.State) error {
						rs, ok := s.RootModule().Resources["proxmox_virtual_environment_vm.test_disk_resize_no_hotplug"]
						if !ok {
							return fmt.Errorf("resource not found")
						}

						vmID, err := strconv.Atoi(rs.Primary.Attributes["vm_id"])
						if err != nil {
							return fmt.Errorf("failed to parse vm_id: %w", err)
						}

						// wait for uptime to accumulate
						time.Sleep(5 * time.Second)

						ctx := context.Background()

						status, err := te.NodeClient().VM(vmID).GetVMStatus(ctx)
						if err != nil {
							return fmt.Errorf("failed to get VM status: %w", err)
						}

						if status.Uptime == nil || *status.Uptime < 3 {
							return fmt.Errorf("VM uptime too low, expected >= 3 seconds, got %v", status.Uptime)
						}

						capturedUptime = *status.Uptime

						return nil
					},
				),
			},
			{
				// Step 2: Resize only — provider should reboot because disk is not hotpluggable.
				// This is the primary bug scenario from issue #2684.
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_disk_resize_no_hotplug" {
					node_name           = "{{.NodeName}}"
					started             = true
					stop_on_destroy     = true
					reboot_after_update = true
					name                = "test-disk-resize-nohp"
					hotplug             = "network,usb"

					disk {
						datastore_id = "local-lvm"
						file_id      = "{{.ImageFileID}}"
						interface    = "scsi0"
						size         = 16
					}
					initialization {
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
					network_device {
						bridge = "vmbr0"
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_disk_resize_no_hotplug", map[string]string{
						"disk.0.size": "16",
					}),
					func(s *terraform.State) error {
						rs, ok := s.RootModule().Resources["proxmox_virtual_environment_vm.test_disk_resize_no_hotplug"]
						if !ok {
							return fmt.Errorf("resource not found")
						}

						vmID, err := strconv.Atoi(rs.Primary.Attributes["vm_id"])
						if err != nil {
							return fmt.Errorf("failed to parse vm_id: %w", err)
						}

						ctx := context.Background()

						status, err := te.NodeClient().VM(vmID).GetVMStatus(ctx)
						if err != nil {
							return fmt.Errorf("failed to get VM status: %w", err)
						}

						if status.Uptime == nil {
							return fmt.Errorf("VM uptime is nil")
						}

						// Uptime should be reset (reboot happened) — new uptime should be less than captured.
						if *status.Uptime >= capturedUptime {
							return fmt.Errorf(
								"VM was NOT rebooted after disk resize: uptime before=%d, after=%d (expected reboot)",
								capturedUptime, *status.Uptime,
							)
						}

						return nil
					},
				),
			},
			{
				// Step 3: Change AIO + resize — triggers double reboot:
				// 1. Pre-resize reboot for AIO pending change
				// 2. Post-resize reboot because disk is not hotpluggable
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_disk_resize_no_hotplug" {
					node_name           = "{{.NodeName}}"
					started             = true
					stop_on_destroy     = true
					reboot_after_update = true
					name                = "test-disk-resize-nohp"
					hotplug             = "network,usb"

					disk {
						datastore_id = "local-lvm"
						file_id      = "{{.ImageFileID}}"
						interface    = "scsi0"
						size         = 24
						aio          = "threads"
					}
					initialization {
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
					network_device {
						bridge = "vmbr0"
					}
				}`),
				Check: ResourceAttributes("proxmox_virtual_environment_vm.test_disk_resize_no_hotplug", map[string]string{
					"disk.0.size": "24",
					"disk.0.aio":  "threads",
				}),
			},
			{
				// Step 4: Refresh state to verify everything persists
				RefreshState: true,
			},
		},
	})
}

// TestAccResourceVMDiskResizeDefaultHotplug tests that resizing a disk on a running VM
// does NOT trigger an unnecessary reboot when hotplug is not explicitly configured.
// PVE defaults to "network,disk,usb", so disk is hotpluggable by default.
// This protects against the isHotpluggable default change causing regressions.
func TestAccResourceVMDiskResizeDefaultHotplug(t *testing.T) {
	te := InitEnvironment(t)

	imageFileID := te.DownloadCloudImage()
	te.AddTemplateVars(map[string]any{"ImageFileID": imageFileID})

	var capturedUptime int

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				// Step 1: Create a running VM without setting hotplug (PVE default)
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_disk_resize_default_hp" {
					node_name           = "{{.NodeName}}"
					started             = true
					stop_on_destroy     = true
					reboot_after_update = true
					name                = "test-disk-resize-defhp"

					disk {
						datastore_id = "local-lvm"
						file_id      = "{{.ImageFileID}}"
						interface    = "scsi0"
						size         = 8
					}
					initialization {
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
					network_device {
						bridge = "vmbr0"
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_disk_resize_default_hp", map[string]string{
						"disk.0.size": "8",
					}),
					func(s *terraform.State) error {
						rs, ok := s.RootModule().Resources["proxmox_virtual_environment_vm.test_disk_resize_default_hp"]
						if !ok {
							return fmt.Errorf("resource not found")
						}

						vmID, err := strconv.Atoi(rs.Primary.Attributes["vm_id"])
						if err != nil {
							return fmt.Errorf("failed to parse vm_id: %w", err)
						}

						// wait for uptime to accumulate
						time.Sleep(5 * time.Second)

						ctx := context.Background()

						status, err := te.NodeClient().VM(vmID).GetVMStatus(ctx)
						if err != nil {
							return fmt.Errorf("failed to get VM status: %w", err)
						}

						if status.Uptime == nil || *status.Uptime < 3 {
							return fmt.Errorf("VM uptime too low, expected >= 3 seconds, got %v", status.Uptime)
						}

						capturedUptime = *status.Uptime

						return nil
					},
				),
			},
			{
				// Step 2: Resize — should succeed WITHOUT reboot since disk is
				// hotpluggable by default. Uptime should keep increasing.
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_disk_resize_default_hp" {
					node_name           = "{{.NodeName}}"
					started             = true
					stop_on_destroy     = true
					reboot_after_update = true
					name                = "test-disk-resize-defhp"

					disk {
						datastore_id = "local-lvm"
						file_id      = "{{.ImageFileID}}"
						interface    = "scsi0"
						size         = 16
					}
					initialization {
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
					network_device {
						bridge = "vmbr0"
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_disk_resize_default_hp", map[string]string{
						"disk.0.size": "16",
					}),
					func(s *terraform.State) error {
						rs, ok := s.RootModule().Resources["proxmox_virtual_environment_vm.test_disk_resize_default_hp"]
						if !ok {
							return fmt.Errorf("resource not found")
						}

						vmID, err := strconv.Atoi(rs.Primary.Attributes["vm_id"])
						if err != nil {
							return fmt.Errorf("failed to parse vm_id: %w", err)
						}

						ctx := context.Background()

						status, err := te.NodeClient().VM(vmID).GetVMStatus(ctx)
						if err != nil {
							return fmt.Errorf("failed to get VM status: %w", err)
						}

						if status.Uptime == nil {
							return fmt.Errorf("VM uptime is nil")
						}

						// Uptime should NOT be reset — no reboot should have occurred.
						if *status.Uptime < capturedUptime {
							return fmt.Errorf(
								"VM was unexpectedly rebooted after disk resize with default hotplug: "+
									"uptime before=%d, after=%d (expected no reboot)",
								capturedUptime, *status.Uptime,
							)
						}

						return nil
					},
				),
			},
			{
				// Step 3: Refresh state to verify size persists
				RefreshState: true,
			},
		},
	})
}

func TestAccResourceVMEFIDiskStorageMigration(t *testing.T) {
	nfsDatastoreID := utils.GetAnyStringEnv("PROXMOX_VE_ACC_NFS_DATASTORE_ID")
	if nfsDatastoreID == "" {
		t.Skip("NFS storage is not available")
	}

	te := InitEnvironment(t)
	te.AddTemplateVars(map[string]any{
		"NFSDatastoreID": nfsDatastoreID,
	})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_efi_disk_move" {
					node_name = "{{.NodeName}}"
					started   = false
					name      = "test-efi-disk-move"

					efi_disk {
						datastore_id = "local-lvm"
						type = "4m"
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_efi_disk_move", map[string]string{
						"efi_disk.0.datastore_id": "local-lvm",
						"efi_disk.0.type":         "4m",
					}),
				),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_efi_disk_move" {
					node_name = "{{.NodeName}}"
					started   = false
					name      = "test-efi-disk-move"

					efi_disk {
						datastore_id = "{{.NFSDatastoreID}}"
						type = "4m"
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_efi_disk_move", map[string]string{
						"efi_disk.0.datastore_id": nfsDatastoreID,
						"efi_disk.0.type":         "4m",
					}),
					// Verify the disk was moved (not recreated) by checking
					// via the API that no orphaned unused disk was left behind.
					func(s *terraform.State) error {
						rs, ok := s.RootModule().Resources["proxmox_virtual_environment_vm.test_efi_disk_move"]
						if !ok {
							return fmt.Errorf("resource not found")
						}

						vmID, err := strconv.Atoi(rs.Primary.Attributes["vm_id"])
						if err != nil {
							return fmt.Errorf("failed to parse vm_id: %w", err)
						}

						vmConfig, err := te.NodeClient().VM(vmID).GetVM(context.Background())
						if err != nil {
							return fmt.Errorf("failed to get VM config: %w", err)
						}

						if vmConfig.EFIDisk == nil {
							return fmt.Errorf("EFI disk not found after move")
						}

						if !strings.HasPrefix(vmConfig.EFIDisk.FileVolume, nfsDatastoreID+":") {
							return fmt.Errorf("EFI disk not on expected datastore: %s", vmConfig.EFIDisk.FileVolume)
						}

						// Verify the disk file name contains the VM ID, proving it was
						// moved (preserving data) rather than recreated as a new empty disk.
						expectedPrefix := fmt.Sprintf("vm-%d-", vmID)
						if !strings.Contains(vmConfig.EFIDisk.FileVolume, expectedPrefix) {
							return fmt.Errorf("EFI disk does not contain VM ID pattern %q: %s",
								expectedPrefix, vmConfig.EFIDisk.FileVolume)
						}

						return nil
					},
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("proxmox_virtual_environment_vm.test_efi_disk_move", plancheck.ResourceActionUpdate),
					},
				},
			},
		},
	})
}

// TestAccResourceVMDiskMoveOnline verifies that changing datastore_id of a running VM's disks and EFI disk moves them
// without a reboot, and that a move combined with a non-hotpluggable option change still takes the offline path.
//
// The disks are blank, so the test needs no SSH access: a running QEMU process is all the live move requires.
func TestAccResourceVMDiskMoveOnline(t *testing.T) {
	te := InitEnvironment(t)
	if te.ZfsDatastoreID == "" {
		t.Skip("skipping: PROXMOX_VE_ACC_ZFS_DATASTORE_ID is not set")
	}

	const (
		resourceName      = "proxmox_virtual_environment_vm.test_disk_move_online"
		sourceDatastoreID = "local-lvm"
	)

	targetDatastoreID := te.ZfsDatastoreID

	config := func(datastoreID, cache string, dataDiskSize int, rebootAfterUpdate bool) string {
		return te.RenderConfig(fmt.Sprintf(`
		resource "proxmox_virtual_environment_vm" "test_disk_move_online" {
			node_name           = "{{.NodeName}}"
			started             = true
			stop_on_destroy     = true
			reboot_after_update = %[1]t
			name                = "test-disk-move-online"
			tags                = ["tfacc", "disk-move-online"]
			bios                = "ovmf"

			efi_disk {
				datastore_id = "%[2]s"
				type         = "4m"
			}
			disk {
				datastore_id = "%[2]s"
				interface    = "scsi0"
				size         = 8
				cache        = "%[3]s"
			}
			disk {
				datastore_id = "%[2]s"
				interface    = "scsi1"
				size         = %[4]d
				aio          = "io_uring"
			}
		}`, rebootAfterUpdate, datastoreID, cache, dataDiskSize))
	}

	uptime := &vmUptimeTracker{t: t, te: te, resourceName: resourceName}

	checkVolumes := func(datastoreID string, dataDiskSize int64) resource.TestCheckFunc {
		return func(s *terraform.State) error {
			id, err := vmIDFromState(s, resourceName)
			if err != nil {
				return err
			}

			vmConfig, err := te.NodeClient().VM(id).GetVM(context.Background())
			if err != nil {
				return fmt.Errorf("failed to get VM config: %w", err)
			}

			for _, iface := range []string{"scsi0", "scsi1"} {
				dev := vmConfig.StorageDevices[iface]
				if dev == nil || !strings.HasPrefix(dev.FileVolume, datastoreID+":") {
					return fmt.Errorf("%s not on datastore %s: %+v", iface, datastoreID, dev)
				}
			}

			scsi1 := vmConfig.StorageDevices["scsi1"]
			if scsi1.AIO == nil || *scsi1.AIO != "io_uring" {
				return fmt.Errorf("scsi1 lost aio=io_uring: %+v", scsi1)
			}

			if scsi1.Size == nil || scsi1.Size.InGigabytes() != dataDiskSize {
				return fmt.Errorf("scsi1 is not %dG: %+v", dataDiskSize, scsi1.Size)
			}

			if vmConfig.EFIDisk == nil || !strings.HasPrefix(vmConfig.EFIDisk.FileVolume, datastoreID+":") {
				return fmt.Errorf("efidisk0 not on datastore %s: %+v", datastoreID, vmConfig.EFIDisk)
			}

			for iface := range vmConfig.StorageDevices {
				if strings.HasPrefix(iface, "unused") {
					return fmt.Errorf("source volume left behind as %s", iface)
				}
			}

			return nil
		}
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: config(sourceDatastoreID, "none", 1, false),
				Check: resource.ComposeTestCheckFunc(
					checkVolumes(sourceDatastoreID, 1),
					uptime.capture,
				),
			},
			{
				// reboot_after_update = false: an offline move would fail with a policy error.
				Config: config(targetDatastoreID, "none", 1, false),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(resourceName, map[string]string{
						"disk.0.datastore_id":     targetDatastoreID,
						"disk.1.datastore_id":     targetDatastoreID,
						"disk.1.aio":              "io_uring",
						"efi_disk.0.datastore_id": targetDatastoreID,
					}),
					checkVolumes(targetDatastoreID, 1),
					uptime.checkNotRestarted,
					uptime.capture,
				),
			},
			{
				// reboot_after_update = true: the provider is allowed to reboot, and must not. scsi1 also grows.
				Config: config(sourceDatastoreID, "none", 2, true),
				Check: resource.ComposeTestCheckFunc(
					checkVolumes(sourceDatastoreID, 2),
					uptime.checkNotRestarted,
					uptime.capture,
				),
			},
			{
				// A cache change is a pending change on a running VM, so the move goes offline.
				Config: config(targetDatastoreID, "writeback", 2, true),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(resourceName, map[string]string{
						"disk.0.datastore_id": targetDatastoreID,
						"disk.0.cache":        "writeback",
					}),
					checkVolumes(targetDatastoreID, 2),
					uptime.checkRestarted,
				),
			},
			{
				RefreshState: true,
			},
		},
	})
}

// TestAccResourceVMDiskMovePendingChange verifies that a disk with a pending change from an earlier apply is not
// moved live: move_disk would leave the pending change pointing at the source volume it deletes.
func TestAccResourceVMDiskMovePendingChange(t *testing.T) {
	te := InitEnvironment(t)
	if te.ZfsDatastoreID == "" {
		t.Skip("skipping: PROXMOX_VE_ACC_ZFS_DATASTORE_ID is not set")
	}

	const resourceName = "proxmox_virtual_environment_vm.test_disk_move_pending"

	config := func(datastoreID, cache string, rebootAfterUpdate bool) string {
		return te.RenderConfig(fmt.Sprintf(`
		resource "proxmox_virtual_environment_vm" "test_disk_move_pending" {
			node_name           = "{{.NodeName}}"
			started             = true
			stop_on_destroy     = true
			reboot_after_update = %[1]t
			name                = "test-disk-move-pending"

			disk {
				datastore_id = "%[2]s"
				interface    = "scsi0"
				size         = 1
				cache        = "%[3]s"
			}
		}`, rebootAfterUpdate, datastoreID, cache))
	}

	pendingDiskChange := func(s *terraform.State) (any, error) {
		id, err := vmIDFromState(s, resourceName)
		if err != nil {
			return nil, err
		}

		pending, err := te.NodeClient().VM(id).GetVMPendingConfig(context.Background())
		if err != nil {
			return nil, fmt.Errorf("failed to get pending VM config: %w", err)
		}

		for _, item := range pending {
			if item.Key == "scsi0" {
				return item.Pending, nil
			}
		}

		return nil, errors.New("scsi0 not found in the VM config")
	}

	uptime := &vmUptimeTracker{t: t, te: te, resourceName: resourceName}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: config("local-lvm", "none", false),
			},
			{
				// The VM is not rebooted, so the cache change stays pending.
				Config: config("local-lvm", "writeback", false),
				Check: resource.ComposeTestCheckFunc(
					func(s *terraform.State) error {
						change, err := pendingDiskChange(s)
						if err != nil {
							return err
						}

						if change == nil {
							return errors.New("expected a pending change on scsi0")
						}

						return nil
					},
					uptime.capture,
				),
			},
			{
				Config:      config(te.ZfsDatastoreID, "writeback", false),
				ExpectError: regexp.MustCompile(`cannot move disks between datastores`),
			},
			{
				Config: config(te.ZfsDatastoreID, "writeback", true),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(resourceName, map[string]string{
						"disk.0.datastore_id": te.ZfsDatastoreID,
						"disk.0.cache":        "writeback",
					}),
					func(s *terraform.State) error {
						change, err := pendingDiskChange(s)
						if err != nil {
							return err
						}

						if change != nil {
							return fmt.Errorf("pending change left on scsi0 after the move: %v", change)
						}

						return nil
					},
					uptime.checkRestarted,
				),
			},
		},
	})
}

// TestAccResourceVMDiskMoveLiveRefused verifies the offline fallback for a target storage that PVE refuses to mirror
// an aio=io_uring disk to while the VM is running. The LVM storage is defined on the volume group behind local-lvm.
func TestAccResourceVMDiskMoveLiveRefused(t *testing.T) {
	te := InitEnvironment(t)

	const resourceName = "proxmox_virtual_environment_vm.test_disk_move_refused"

	config := func(onLVM, rebootAfterUpdate bool) string {
		datastoreID := `"local-lvm"`
		if onLVM {
			datastoreID = "proxmox_storage_lvm.test_disk_move_refused.id"
		}

		return te.RenderConfig(fmt.Sprintf(`
		resource "proxmox_storage_lvm" "test_disk_move_refused" {
			id           = "tfacc-disk-move-lvm"
			nodes        = ["{{.NodeName}}"]
			volume_group = "pve"
			content      = ["images"]
		}

		resource "proxmox_virtual_environment_vm" "test_disk_move_refused" {
			node_name           = "{{.NodeName}}"
			started             = true
			stop_on_destroy     = true
			reboot_after_update = %[1]t
			name                = "test-disk-move-refused"

			disk {
				datastore_id = %[2]s
				interface    = "scsi0"
				size         = 1
			}
		}`, rebootAfterUpdate, datastoreID))
	}

	uptime := &vmUptimeTracker{t: t, te: te, resourceName: resourceName}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: config(false, false),
				Check:  uptime.capture,
			},
			{
				Config:      config(true, false),
				ExpectError: regexp.MustCompile(`cannot move disks between datastores`),
			},
			{
				Config: config(true, true),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(resourceName, map[string]string{
						"disk.0.datastore_id": "tfacc-disk-move-lvm",
						"disk.0.aio":          "io_uring",
					}),
					uptime.checkRestarted,
				),
			},
		},
	})
}

// vmUptimeTracker detects whether a VM was restarted between two test steps.
type vmUptimeTracker struct {
	t            *testing.T
	te           *Environment
	resourceName string
	captured     int
}

func (u *vmUptimeTracker) current(s *terraform.State) (int, error) {
	id, err := vmIDFromState(s, u.resourceName)
	if err != nil {
		return 0, err
	}

	status, err := u.te.NodeClient().VM(id).GetVMStatus(context.Background())
	if err != nil {
		return 0, fmt.Errorf("failed to get VM status: %w", err)
	}

	if status.Uptime == nil {
		return 0, errors.New("VM uptime is nil")
	}

	return *status.Uptime, nil
}

func (u *vmUptimeTracker) capture(s *terraform.State) error {
	// wait for uptime to accumulate
	time.Sleep(5 * time.Second)

	current, err := u.current(s)
	if err != nil {
		return err
	}

	u.captured = current

	return nil
}

func (u *vmUptimeTracker) checkNotRestarted(s *terraform.State) error {
	current, err := u.current(s)
	if err != nil {
		return err
	}

	u.t.Logf("uptime before=%d, after=%d", u.captured, current)

	if current < u.captured {
		return fmt.Errorf("VM was restarted: uptime before=%d, after=%d", u.captured, current)
	}

	return nil
}

func (u *vmUptimeTracker) checkRestarted(s *terraform.State) error {
	current, err := u.current(s)
	if err != nil {
		return err
	}

	u.t.Logf("uptime before=%d, after=%d", u.captured, current)

	if current >= u.captured {
		return fmt.Errorf("expected a VM restart: uptime before=%d, after=%d", u.captured, current)
	}

	return nil
}

func TestAccResourceVMDiskLinkedCloneResizeAndMove(t *testing.T) {
	t.Parallel()

	te := InitEnvironment(t)

	checkCloneDisk := func(wantSize int64, wantVolume *regexp.Regexp) resource.TestCheckFunc {
		return func(s *terraform.State) error {
			rs, ok := s.RootModule().Resources["proxmox_virtual_environment_vm.test_linked_clone"]
			if !ok {
				return fmt.Errorf("resource not found")
			}

			vmID, err := strconv.Atoi(rs.Primary.Attributes["vm_id"])
			if err != nil {
				return fmt.Errorf("failed to parse vm_id: %w", err)
			}

			vmConfig, err := te.NodeClient().VM(vmID).GetVM(context.Background())
			if err != nil {
				return fmt.Errorf("failed to get VM config: %w", err)
			}

			disk := vmConfig.StorageDevices["scsi0"]
			if disk == nil || disk.Size == nil {
				return fmt.Errorf("scsi0 not found in VM %d config", vmID)
			}

			if got := disk.Size.InGigabytes(); got != wantSize {
				return fmt.Errorf("scsi0 size is %dG, want %dG", got, wantSize)
			}

			if !wantVolume.MatchString(disk.FileVolume) {
				return fmt.Errorf("scsi0 volume %q does not match %q", disk.FileVolume, wantVolume)
			}

			return nil
		}
	}

	config := func(datastoreID string, size int) string {
		return te.RenderConfig(fmt.Sprintf(`
		resource "proxmox_virtual_environment_vm" "test_linked_clone_template" {
			node_name = "{{.NodeName}}"
			started   = false
			template  = true
			name      = "test-linked-clone-template"

			disk {
				datastore_id = "local"
				file_format  = "qcow2"
				interface    = "scsi0"
				size         = 1
			}
		}

		resource "proxmox_virtual_environment_vm" "test_linked_clone" {
			node_name = "{{.NodeName}}"
			started   = false
			name      = "test-linked-clone"

			clone {
				vm_id = proxmox_virtual_environment_vm.test_linked_clone_template.vm_id
				full  = false
			}

			disk {
				datastore_id = %q
				interface    = "scsi0"
				size         = %d
			}
		}`, datastoreID, size))
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: config("local", 1),
				Check:  checkCloneDisk(1, regexp.MustCompile(`^local:\d+/base-\d+-disk-0\.qcow2/\d+/vm-\d+-disk-0\.qcow2$`)),
			},
			{
				Config: config("local", 2),
				Check:  checkCloneDisk(2, regexp.MustCompile(`^local:\d+/base-\d+-disk-0\.qcow2/\d+/vm-\d+-disk-0\.qcow2$`)),
			},
			{
				Config: config("local-lvm", 2),
				Check:  checkCloneDisk(2, regexp.MustCompile(`^local-lvm:vm-\d+-disk-0$`)),
			},
		},
	})
}

func TestAccResourceVMDiskFormatReadOnlyToken(t *testing.T) {
	t.Parallel()

	te := InitEnvironment(t)
	ctx := context.Background()

	userID := SafeResourceName("disk-ro") + "@pve"
	tokenName := "readonly"

	require.NoError(t, te.AccessClient().CreateUser(ctx, &access.UserCreateRequestBody{ID: userID}))

	t.Cleanup(func() {
		_ = te.AccessClient().DeleteUserToken(context.Background(), userID, tokenName)
		_ = te.AccessClient().DeleteUser(context.Background(), userID)
	})

	token, err := te.AccessClient().CreateUserToken(ctx, userID, tokenName, &access.UserTokenCreateRequestBody{
		PrivSeparate: proxmoxtypes.CustomBool(true).Pointer(),
	})
	require.NoError(t, err)

	tokenID := userID + "!" + tokenName
	require.NoError(t, te.AccessClient().UpdateACL(ctx, &access.ACLUpdateRequestBody{
		Path:   "/",
		Roles:  []string{"PVEAuditor"},
		Tokens: []string{tokenID},
		Users:  []string{userID},
	}))

	vmID := 100000 + rand.Intn(99999)
	te.AddTemplateVars(map[string]any{"VMID": vmID})

	t.Cleanup(func() {
		_ = te.NodeClient().VM(vmID).DeleteVM(context.Background(), true, true).Err()
	})

	config := `
	resource "proxmox_virtual_environment_vm" "test_disk_format" {
		node_name = "{{.NodeName}}"
		vm_id     = {{.VMID}}
		started   = false
		name      = "test-disk-format-ro-token"
		bios      = "ovmf"

		efi_disk {
			datastore_id = "local-lvm"
		}

		disk {
			datastore_id = "local-lvm"
			interface    = "scsi0"
			size         = 8
		}
	}`

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(config),
				Check: ResourceAttributes("proxmox_virtual_environment_vm.test_disk_format", map[string]string{
					"disk.0.file_format":     "raw",
					"efi_disk.0.file_format": "raw",
				}),
			},
			{
				Config:   te.RenderConfig(config, WithAPITokenValue(token)),
				PlanOnly: true,
			},
			{
				Config:   te.RenderConfig(config),
				PlanOnly: true,
			},
		},
	})
}
