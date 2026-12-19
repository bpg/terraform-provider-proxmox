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
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/brianvoe/gofakeit/v7"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/stretchr/testify/require"

	"github.com/bpg/terraform-provider-proxmox/proxmox/nodes/vms"
	"github.com/bpg/terraform-provider-proxmox/proxmox/types"
	"github.com/bpg/terraform-provider-proxmox/utils"
)

func TestAccResourceVM(t *testing.T) {
	t.Parallel()

	te := InitEnvironment(t)

	tests := []struct {
		name string
		step []resource.TestStep
	}{
		{"multiline description", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm1" {
					node_name = "{{.NodeName}}"
					started   = false
					
					description = <<-EOT
						my
						description
						value
					EOT
				}`),
			Check: resource.ComposeTestCheckFunc(
				ResourceAttributes("proxmox_virtual_environment_vm.test_vm1", map[string]string{
					"description": "my\ndescription\nvalue",
				}),
			),
		}}},
		{"single line description", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm2" {
					node_name = "{{.NodeName}}"
					started   = false
					
					description = "my description value"
				}`),
			Check: resource.ComposeTestCheckFunc(
				ResourceAttributes("proxmox_virtual_environment_vm.test_vm2", map[string]string{
					"description": "my description value",
				}),
			),
		}}},
		{"no description", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm3" {
					node_name = "{{.NodeName}}"
					started   = false
					
					description = ""
				}`),
			Check: resource.ComposeTestCheckFunc(
				ResourceAttributes("proxmox_virtual_environment_vm.test_vm3", map[string]string{
					"description": "",
				}),
			),
		}}},
		{"empty node_name", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_empty_node_name" {
					node_name = ""
					started   = false	
				}`),
			ExpectError: regexp.MustCompile(`expected "node_name" to not be an empty string, got `),
		}}},
		{"name", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "vm" {
				    node_name = "pve"
				    name = ".hello"
				}`),
			ExpectError: regexp.MustCompile(`invalid value for name \(must be a valid DNS name\)`),
			PlanOnly:    true,
		}}},
		{"disk serial with characters PVE rejects", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "vm" {
					node_name = "{{.NodeName}}"
					started   = false

					disk {
						datastore_id = "local-lvm"
						interface    = "scsi0"
						size         = 8
						serial       = "a,discard=on"
					}
				}`),
			ExpectError: regexp.MustCompile(`invalid value for serial \(must contain only`),
			PlanOnly:    true,
		}}},
		{"disk file_id with a comma", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "vm" {
					node_name = "{{.NodeName}}"
					started   = false

					disk {
						datastore_id = "local-lvm"
						interface    = "scsi0"
						file_id      = "local:iso/a,b.img"
					}
				}`),
			ExpectError: regexp.MustCompile(`(?s)expected file_id to be a valid file identifier.*got local:iso/a,b.img`),
			PlanOnly:    true,
		}}},
		{"cdrom file_id with an equals sign", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "vm" {
					node_name = "{{.NodeName}}"
					started   = false

					cdrom {
						file_id = "local:iso/a=b.iso"
					}
				}`),
			ExpectError: regexp.MustCompile(`(?s)expected file_id to be a valid file identifier.*got local:iso/a=b.iso`),
			PlanOnly:    true,
		}}},
		{"file_id and serial with characters PVE accepts", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "vm" {
					node_name = "{{.NodeName}}"
					started   = false

					cdrom {
						file_id = "local:iso/a+b@c~d.iso"
					}

					disk {
						datastore_id = "local-lvm"
						interface    = "scsi0"
						size         = 8
						serial       = "AB-1_2.x%21~*'()"
					}
				}`),
			PlanOnly:           true,
			ExpectNonEmptyPlan: true,
		}}},
		{"initialization interface collides with disk", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "vm" {
					node_name = "pve"

					disk {
						interface = "scsi0"
						size      = 8
					}

					initialization {
						interface = "scsi0"
					}
				}`),
				ExpectError: regexp.MustCompile(`initialization.0.interface "scsi0" collides with disk.0.interface`),
				PlanOnly:    true,
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "vm" {
					node_name = "pve"

					disk {
						interface = "ide2"
						size      = 8
					}

					initialization {
					}
				}`),
				ExpectError: regexp.MustCompile(`initialization.0.interface "ide2" collides with disk.0.interface`),
				PlanOnly:    true,
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "vm" {
					node_name = "pve"

					clone {
						vm_id = 100
					}

					disk {
						interface = "ide2"
						size      = 8
					}

					initialization {
					}
				}`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		}},
		{"protection", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm4" {
					node_name = "{{.NodeName}}"
					started   = false
					
					protection = true
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_vm4", map[string]string{
						"protection": "true",
					}),
				),
			}, {
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm4" {
					node_name = "{{.NodeName}}"
					started   = false
					
					protection = false
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_vm4", map[string]string{
						"protection": "false",
					}),
				),
			},
		}},
		{"update cpu block", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm5" {
					node_name = "{{.NodeName}}"
					started   = false
					
					cpu {
						cores = 2
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_vm5", map[string]string{
						"cpu.0.sockets": "1",
					}),
				),
			}, {
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm5" {
					node_name = "{{.NodeName}}"
					started   = false
					
					cpu {
						cores = 1
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_vm5", map[string]string{
						"cpu.0.sockets": "1",
					}),
				),
			},
		}},
		// regression test for https://github.com/bpg/terraform-provider-proxmox/issues/2353
		{"create VM without cpu.units and verify no drift", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_cpu_units" {
					node_name = "{{.NodeName}}"
					started   = false
					cpu {
						cores = 2
					}
				}`),
			},
			{
				RefreshState: true,
			},
		}},
		{"update memory block", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm6" {
					node_name = "{{.NodeName}}"
					started   = false
					
					memory {
						dedicated = 2048
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_vm6", map[string]string{
						"memory.0.dedicated": "2048",
					}),
				),
			}, {
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm6" {
					node_name = "{{.NodeName}}"
					started   = false
					
					memory {
						dedicated = 1024
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_vm6", map[string]string{
						"memory.0.dedicated": "1024",
					}),
				),
			},
		}},
		{"create vga block", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm" {
					node_name = "{{.NodeName}}"
					started   = false
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_vm", map[string]string{
						"vga.#": "0",
					}),
				),
			}, {
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm" {
					node_name = "{{.NodeName}}"
					started   = false
					vga {
						type = "virtio-gl"
						clipboard = "vnc"
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_vm", map[string]string{
						"vga.#": "1",
					}),
				),
			},
		}},
		{"update vga block", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm" {
					node_name = "{{.NodeName}}"
					started   = false
					
					vga {
						type = "none"
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_vm", map[string]string{
						"vga.0.type":      "none",
						"vga.0.clipboard": "",
					}),
				),
			}, {
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm" {
					node_name = "{{.NodeName}}"
					started   = false
					
					vga {
						type = "virtio-gl"
						clipboard = "vnc"
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_vm", map[string]string{
						"vga.0.type":      "virtio-gl",
						"vga.0.clipboard": "vnc",
					}),
				),
			}, {
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm" {
					node_name = "{{.NodeName}}"
					started   = false
					
					vga {
						type = "virtio-gl"
						clipboard = ""
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_vm", map[string]string{
						"vga.0.type":      "virtio-gl",
						"vga.0.clipboard": "",
					}),
				),
			},
		}},
		{"update watchdog block", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm" {
					node_name = "{{.NodeName}}"
					started   = false
					
					watchdog {
						enabled = "true"
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_vm", map[string]string{
						"watchdog.0.model":  "i6300esb",
						"watchdog.0.action": "none",
					}),
				),
			}, {
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm" {
					node_name = "{{.NodeName}}"
					started   = false
			
					watchdog {
						enabled = "true"
						model   = "ib700"
						action  = "reset"
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_vm", map[string]string{
						"watchdog.0.model":  "ib700",
						"watchdog.0.action": "reset",
					}),
				),
			}, {
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm" {
					node_name = "{{.NodeName}}"
					started   = false
			
					watchdog {
						enabled = "false"
						model   = "ib700"
						action  = "reset"
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_vm", map[string]string{
						"watchdog.0.enabled": "false",
						"watchdog.0.model":   "ib700",
						"watchdog.0.action":  "reset",
					}),
				),
			},
		}},
		{"purge_on_destroy and delete_unreferenced_disks_on_destroy defaults", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_destroy_params" {
					node_name = "{{.NodeName}}"
					started   = false
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_destroy_params", map[string]string{
						"purge_on_destroy":                     "true",
						"delete_unreferenced_disks_on_destroy": "true",
					}),
				),
			},
		}},
		{"purge_on_destroy and delete_unreferenced_disks_on_destroy set to false", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_destroy_params_false" {
					node_name = "{{.NodeName}}"
					started   = false
					
					purge_on_destroy                      = false
					delete_unreferenced_disks_on_destroy = false
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_destroy_params_false", map[string]string{
						"purge_on_destroy":                     "false",
						"delete_unreferenced_disks_on_destroy": "false",
					}),
				),
			},
		}},
		{"purge_on_destroy and delete_unreferenced_disks_on_destroy update", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_destroy_params_update" {
					node_name = "{{.NodeName}}"
					started   = false
					
					purge_on_destroy                      = true
					delete_unreferenced_disks_on_destroy = true
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_destroy_params_update", map[string]string{
						"purge_on_destroy":                     "true",
						"delete_unreferenced_disks_on_destroy": "true",
					}),
				),
			}, {
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_destroy_params_update" {
					node_name = "{{.NodeName}}"
					started   = false
					
					purge_on_destroy                      = false
					delete_unreferenced_disks_on_destroy = false
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_destroy_params_update", map[string]string{
						"purge_on_destroy":                     "false",
						"delete_unreferenced_disks_on_destroy": "false",
					}),
				),
			},
		}},
		{"hotplug", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_hotplug" {
					node_name = "{{.NodeName}}"
					started   = false

					hotplug = "disk,usb"
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_hotplug", map[string]string{
						"hotplug": "disk,usb",
					}),
				),
			}, {
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_hotplug" {
					node_name = "{{.NodeName}}"
					started   = false

					hotplug = "network,disk,usb,memory"
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_hotplug", map[string]string{
						"hotplug": "network,disk,usb,memory",
					}),
				),
			},
		}},
		{"hotplug disabled", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_hotplug_disabled" {
					node_name = "{{.NodeName}}"
					started   = false

					hotplug = "0"
				}`),
			Check: resource.ComposeTestCheckFunc(
				ResourceAttributes("proxmox_virtual_environment_vm.test_hotplug_disabled", map[string]string{
					"hotplug": "0",
				}),
			),
		}}},
		{"hotplug order insensitive", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_hotplug_order" {
					node_name = "{{.NodeName}}"
					started   = false

					hotplug = "disk,usb,network"
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_hotplug_order", map[string]string{
						"hotplug": "disk,usb,network",
					}),
				),
			}, {
				// change order but same values - should not cause update
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_hotplug_order" {
					node_name = "{{.NodeName}}"
					started   = false

					hotplug = "network,disk,usb"
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_hotplug_order", map[string]string{
						"hotplug": "disk,usb,network",
					}),
				),
			},
		}},
		{"hotplug duplicate rejected", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_hotplug_dup" {
					node_name = "{{.NodeName}}"
					started   = false

					hotplug = "cpu,cpu"
				}`),
			ExpectError: regexp.MustCompile(`duplicate hotplug feature "cpu"`),
		}}},
		{"hotplug explicit reset", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_hotplug_reset" {
					node_name = "{{.NodeName}}"
					started   = false

					hotplug = "cpu,disk"
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_hotplug_reset", map[string]string{
						"hotplug": "cpu,disk",
					}),
				),
			}, {
				// explicitly set to different value
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_hotplug_reset" {
					node_name = "{{.NodeName}}"
					started   = false

					hotplug = "network,disk,usb"
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_hotplug_reset", map[string]string{
						"hotplug": "network,disk,usb",
					}),
				),
			},
		}},
		{"timeout persistence across updates", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_timeout" {
					node_name = "{{.NodeName}}"
					started   = false

					cpu {
						cores = 1
					}

					timeout_shutdown_vm = 60
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_timeout", map[string]string{
						"timeout_shutdown_vm": "60",
					}),
				),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_timeout" {
					node_name = "{{.NodeName}}"
					started   = false

					cpu {
						cores = 2
					}

					timeout_shutdown_vm = 60
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_timeout", map[string]string{
						"timeout_shutdown_vm": "60",
						"cpu.0.cores":         "2",
					}),
				),
			},
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: te.AccProviders,
				Steps:                    tt.step,
			})
		})
	}
}

// TestAccResourceVMRootOnlyAttributes covers attributes PVE lets only root@pam set. They live apart from
// TestAccResourceVM because RenderConfig skips the whole test when root credentials are missing.
func TestAccResourceVMRootOnlyAttributes(t *testing.T) {
	t.Parallel()

	te := InitEnvironment(t)
	dirName := fmt.Sprintf("dir_%s", gofakeit.LetterN(8))
	te.AddTemplateVars(map[string]interface{}{
		"DirName": dirName,
	})

	tests := []struct {
		name string
		step []resource.TestStep
	}{
		{"set cpu.architecture as non root is not supported", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_cpu_arch" {
					node_name = "{{.NodeName}}"
					started   = false
					cpu {
						architecture = "x86_64"
					}
				}`, WithAPIToken()),
				ExpectError: regexp.MustCompile(`can only be set by the root account`),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "template" {
					node_name = "{{.NodeName}}"
					started   = false
					cpu {
						architecture = "x86_64"
					}
				}`, WithRootPAMAuth()),
				Destroy: false,
			},
		}},
		{"update rng block", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm" {
					node_name = "{{.NodeName}}"
					started   = false
					
					rng {
						source = "/dev/urandom"
					}
				}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_vm", map[string]string{
						"rng.0.source":    "/dev/urandom",
						"rng.0.max_bytes": "1024",
						"rng.0.period":    "1000",
					}),
				),
			}, {
				Config: te.RenderConfig(`
					resource "proxmox_virtual_environment_vm" "test_vm" {
						node_name = "{{.NodeName}}"
						started   = false
				
						rng {
							source = "/dev/urandom"
							max_bytes = 2048
							period = 500
						}
					}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_vm", map[string]string{
						"rng.0.source":    "/dev/urandom",
						"rng.0.max_bytes": "2048",
						"rng.0.period":    "500",
					}),
				),
			}, {
				Config: te.RenderConfig(`
					resource "proxmox_virtual_environment_vm" "test_vm" {
						node_name = "{{.NodeName}}"
						started   = false
				
						rng {
							source = "/dev/random"
							max_bytes = 512
							period = 200
						}
					}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_vm", map[string]string{
						"rng.0.source":    "/dev/random",
						"rng.0.max_bytes": "512",
						"rng.0.period":    "200",
					}),
				),
			},
		}},
		{"create virtiofs block", []resource.TestStep{
			{
				Config: te.RenderConfig(`
					resource "proxmox_virtual_environment_hardware_mapping_dir" "test" {
						name      = "{{.DirName}}"

						map = [{
							node = "{{.NodeName}}"
							path = "/mnt"
						}]
					}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_hardware_mapping_dir.test", map[string]string{
						"name":       dirName,
						"map.0.node": te.NodeName,
						"map.0.path": "/mnt",
					}),
				),
			},
			{
				Config: te.RenderConfig(`
					resource "proxmox_virtual_environment_vm" "test_vm" {
						node_name = "{{.NodeName}}"
						started   = false

						virtiofs {
							mapping = "{{.DirName}}"
							cache = "always"
							direct_io = true
							expose_acl = false
							expose_xattr = false
						}
					}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_vm", map[string]string{
						"virtiofs.0.mapping":      dirName,
						"virtiofs.0.cache":        "always",
						"virtiofs.0.direct_io":    "true",
						"virtiofs.0.expose_acl":   "false",
						"virtiofs.0.expose_xattr": "false",
					}),
				),
			},
		}},
		{"clone cpu.architecture", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "template" {
					node_name = "{{.NodeName}}"
					started   = false
					template  = true
					cpu {
						architecture = "x86_64"
					}
				}
				resource "proxmox_virtual_environment_vm" "clone" {
					node_name = "{{.NodeName}}"
					started   = false
					clone {
						vm_id = proxmox_virtual_environment_vm.template.vm_id
					}
				}`, WithRootPAMAuth()),
		}}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: te.AccProviders,
				Steps:                    tt.step,
			})
		})
	}
}

func TestAccResourceVMImport(t *testing.T) {
	te := InitEnvironment(t)

	// Generate dynamic VM ID to avoid conflicts
	testVMID := 100000 + rand.Intn(99999)

	te.AddTemplateVars(map[string]interface{}{
		"TestVMID": testVMID,
	})

	tests := []struct {
		name string
		step []resource.TestStep
	}{
		{"vm import", []resource.TestStep{
			{
				Config: te.RenderConfig(`
					resource "proxmox_virtual_environment_vm" "vm_import" {
						node_name = "{{.NodeName}}"

						vm_id = {{.TestVMID}}

						started   = false
						agent {
							enabled = true
						}
						boot_order = ["virtio0", "net0"]
						cpu {
							cores = 2
						}
						memory {
							dedicated = 2048
						}

						disk {
							datastore_id = "local-lvm"
							interface    = "virtio0"
							iothread     = true
							discard      = "on"
							size         = 20
						}

						initialization {
							interface = "scsi1"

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
			},
			{
				ResourceName:      "proxmox_virtual_environment_vm.vm_import",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateId:     fmt.Sprintf("%s/%d", te.NodeName, testVMID),
			},
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: te.AccProviders,
				Steps:                    tt.step,
			})
		})
	}
}

// TestAccResourceVMImportEffectiveDefaults verifies that importing an externally-created VM
// reads back the provider's effective defaults for fields whose schema default is non-empty
// (keyboard_layout, agent.type), instead of "". A "" read-back diffs against the defaulted
// config and, on apply, reboots / stop-starts the VM (issue #2902, continuation of #932).
func TestAccResourceVMImportEffectiveDefaults(t *testing.T) {
	te := InitEnvironment(t)

	vmID := 100000 + rand.Intn(99999)

	// Create a bare VM directly via the API (not via the provider) so PVE has agent enabled
	// without an explicit type and no keyboard set — the state an externally-created VM has.
	ctx := context.Background()
	createResult := te.NodeClient().VM(0).CreateVM(ctx, &vms.CreateRequestBody{
		VMID:  vmID,
		Agent: &vms.CustomAgent{Enabled: types.CustomBool(true).Pointer()},
	})
	require.NoError(t, createResult.Err(), "failed to create bare VM %d", vmID)

	t.Cleanup(func() {
		_ = te.NodeClient().VM(vmID).DeleteVM(context.Background(), true, true).Err()
	})

	te.AddTemplateVars(map[string]any{"TestVMID": vmID})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`
					resource "proxmox_virtual_environment_vm" "vm_defaults" {
						node_name = "{{.NodeName}}"
						vm_id     = {{.TestVMID}}

						agent {
							enabled = true
						}
					}`),
				ResourceName:  "proxmox_virtual_environment_vm.vm_defaults",
				ImportState:   true,
				ImportStateId: fmt.Sprintf("%s/%d", te.NodeName, vmID),
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if len(states) != 1 {
						return fmt.Errorf("expected 1 imported state, got %d", len(states))
					}

					attrs := states[0].Attributes

					if got := attrs["keyboard_layout"]; got != "en-us" {
						return fmt.Errorf("keyboard_layout = %q, want %q (effective default)", got, "en-us")
					}

					if got := attrs["agent.0.type"]; got != "virtio" {
						return fmt.Errorf("agent.0.type = %q, want %q (effective default)", got, "virtio")
					}

					return nil
				},
			},
		},
	})
}

func TestAccResourceVMImportDefaultTPMEFIDiskAndAMDSEV(t *testing.T) {
	te := InitEnvironment(t)

	vmID := 100000 + rand.Intn(99999)

	// amd-sev is root-only, so create the VM with qm over root SSH.
	_, err := te.ExecuteNodeCommandsContext(context.Background(), []string{fmt.Sprintf(
		"qm create %d --bios ovmf --efidisk0 local-lvm:1 --tpmstate0 local-lvm:1,version=v2.0 --amd-sev type=std,allow-smt=1", vmID,
	)})
	require.NoError(t, err, "failed to create bare VM %d", vmID)

	t.Cleanup(func() {
		_ = te.NodeClient().VM(vmID).DeleteVM(context.Background(), true, true).Err()
	})

	te.AddTemplateVars(map[string]any{"TestVMID": vmID})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`
					resource "proxmox_virtual_environment_vm" "vm_tpm_efi" {
						node_name = "{{.NodeName}}"
						vm_id     = {{.TestVMID}}
					}`),
				ResourceName:  "proxmox_virtual_environment_vm.vm_tpm_efi",
				ImportState:   true,
				ImportStateId: fmt.Sprintf("%s/%d", te.NodeName, vmID),
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if len(states) != 1 {
						return fmt.Errorf("expected 1 imported state, got %d", len(states))
					}

					attrs := states[0].Attributes

					want := map[string]string{
						"tpm_state.#":                  "1",
						"tpm_state.0.datastore_id":     "local-lvm",
						"tpm_state.0.version":          "v2.0",
						"efi_disk.#":                   "1",
						"efi_disk.0.datastore_id":      "local-lvm",
						"efi_disk.0.file_format":       "raw",
						"efi_disk.0.type":              "2m",
						"efi_disk.0.pre_enrolled_keys": "false",
						"amd_sev.#":                    "1",
						"amd_sev.0.type":               "std",
					}

					var errs []error

					for k, v := range want {
						if got := attrs[k]; got != v {
							errs = append(errs, fmt.Errorf("%s = %q, want %q", k, got, v))
						}
					}

					return errors.Join(errs...)
				},
			},
		},
	})
}

func TestAccResourceVMImportCDROMOnIDE2(t *testing.T) {
	te := InitEnvironment(t)

	vmID := 100000 + rand.Intn(99999)

	_, err := te.ExecuteNodeCommandsContext(context.Background(), []string{fmt.Sprintf(
		"qm create %d --ide0 local-lvm:cloudinit --ide2 none,media=cdrom", vmID,
	)})
	require.NoError(t, err, "failed to create bare VM %d", vmID)

	t.Cleanup(func() {
		_ = te.NodeClient().VM(vmID).DeleteVM(context.Background(), true, true).Err()
	})

	te.AddTemplateVars(map[string]any{"TestVMID": vmID})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`
					resource "proxmox_virtual_environment_vm" "vm_cdrom" {
						node_name = "{{.NodeName}}"
						vm_id     = {{.TestVMID}}
					}`),
				ResourceName:  "proxmox_virtual_environment_vm.vm_cdrom",
				ImportState:   true,
				ImportStateId: fmt.Sprintf("%s/%d", te.NodeName, vmID),
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if len(states) != 1 {
						return fmt.Errorf("expected 1 imported state, got %d", len(states))
					}

					attrs := states[0].Attributes

					want := map[string]string{
						"cdrom.#":           "1",
						"cdrom.0.interface": "ide2",
						"cdrom.0.file_id":   "none",
					}

					var errs []error

					for k, v := range want {
						if got := attrs[k]; got != v {
							errs = append(errs, fmt.Errorf("%s = %q, want %q", k, got, v))
						}
					}

					return errors.Join(errs...)
				},
			},
		},
	})
}

func TestAccResourceVMUndeclaredDefaultTPMAndEFIDisk(t *testing.T) {
	te := InitEnvironment(t)

	vmID := 100000 + rand.Intn(99999)
	te.AddTemplateVars(map[string]any{"TestVMID": vmID})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`
					resource "proxmox_virtual_environment_vm" "vm_undeclared" {
						node_name = "{{.NodeName}}"
						vm_id     = {{.TestVMID}}
						started   = false
						bios      = "ovmf"
					}`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("proxmox_virtual_environment_vm.vm_undeclared", "tpm_state.#", "0"),
					resource.TestCheckResourceAttr("proxmox_virtual_environment_vm.vm_undeclared", "efi_disk.#", "0"),
				),
			},
			{
				PreConfig: func() {
					err := te.NodeClient().VM(vmID).UpdateVM(context.Background(), &vms.UpdateRequestBody{
						EFIDisk:  &vms.CustomEFIDisk{FileVolume: "local-lvm:1"},
						TPMState: &vms.CustomTPMState{FileVolume: "local-lvm:1", Version: new("v2.0")},
					})
					require.NoError(t, err)
				},
				Config: te.RenderConfig(`
					resource "proxmox_virtual_environment_vm" "vm_undeclared" {
						node_name = "{{.NodeName}}"
						vm_id     = {{.TestVMID}}
						started   = false
						bios      = "ovmf"
					}`),
				PlanOnly: true,
			},
		},
	})
}

func TestAccResourceVMInitialization(t *testing.T) {
	te := InitEnvironment(t)
	imageFileID := te.DownloadCloudImage()
	te.AddTemplateVars(map[string]any{"ImageFileID": imageFileID})

	// PVE only ever returns a mask for cipassword, so the proof that a password reached PVE is the value in the VM
	// config file: plaintext after a create, a crypt hash after a config update. Verify with perl on the node.
	assertCloudInitPassword := func(resourceName, password string) resource.TestCheckFunc {
		return func(s *terraform.State) error {
			rs, ok := s.RootModule().Resources[resourceName]
			if !ok {
				return fmt.Errorf("resource %s not found in state", resourceName)
			}

			vmID := rs.Primary.Attributes["vm_id"]
			out := te.ExecuteNodeCommands([]string{fmt.Sprintf(
				`/usr/bin/perl -e 'my ($h) = map { /^cipassword:\s*(\S+)/ ? $1 : () } `+
					"`cat /etc/pve/qemu-server/%s.conf`"+
					`; print((defined $h && ($h eq %[2]q || crypt(%[2]q, $h) eq $h)) ? "match" : "mismatch: $h"), "\n"'`,
				vmID, password,
			)})

			if strings.TrimSpace(out) != "match" {
				return fmt.Errorf("cipassword hash of VM %s does not verify against the configured password: %s", vmID, out)
			}

			return nil
		}
	}

	tests := []struct {
		name string
		step []resource.TestStep
	}{
		{"custom cloud-init drive file format", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm_cloudinit" {
					node_name = "{{.NodeName}}"
					started = false
					cpu {
						cores = 1
					}
					memory {
						dedicated = 1024
					}

					initialization {
						datastore_id = "local"
						file_format = "raw"
					}
				}`),
			Check: ResourceAttributes("proxmox_virtual_environment_vm.test_vm_cloudinit", map[string]string{
				"initialization.0.datastore_id": "local",
				"initialization.0.file_format":  "raw",
			}),
		}, {
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm_cloudinit" {
					node_name = "{{.NodeName}}"
					started = false
					cpu {
						cores = 1
					}
					memory {
						dedicated = 1024
					}

					initialization {
						datastore_id = "local"
						file_format  = "qcow2"
					}
				}`),
			Check: ResourceAttributes("proxmox_virtual_environment_vm.test_vm_cloudinit", map[string]string{
				"initialization.0.datastore_id": "local",
				"initialization.0.file_format":  "qcow2",
			}),
		}}},
		{"custom cloud-init: use SCSI interface", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_file" "cloud_config" {
					content_type = "snippets"
					datastore_id = "local"
					node_name = "{{.NodeName}}"
					overwrite = true
					source_raw {
						data = <<-EOF
						#cloud-config
						runcmd:
						  - apt update
						  - apt install -y qemu-guest-agent
						  - systemctl enable qemu-guest-agent
						  - systemctl start qemu-guest-agent
						EOF
						file_name = "{{.TestName}}-cloud-config.yaml"
					}
				}

				resource "proxmox_virtual_environment_vm" "test_vm_cloudinit1" {
					node_name = "{{.NodeName}}"
					started   = true
					stop_on_destroy = true
					agent {
						enabled = true
					}
					cpu {
						cores = 2
					}
					memory {
						dedicated = 2048
					}
					disk {
						datastore_id = "local-lvm"
						file_id      = "{{.ImageFileID}}"
						interface    = "virtio0"
						iothread     = true
						discard      = "on"
						size         = 20
					}

					initialization {
						interface = "scsi1"

						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
						user_data_file_id = proxmox_virtual_environment_file.cloud_config.id
					}
					network_device {
						bridge = "vmbr0"
					}
				}`),
		}}},
		{"native cloud-init: username should not change", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm_cloudinit4" {
					node_name = "{{.NodeName}}"
					started   = false
					initialization {
						user_account {
							keys = ["ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOQCHPhOV9XsJa3uq4bmKymklNy6ktgBB/+2umizgnnY"]
						}
					}
				}`),
			Check: NoResourceAttributesSet("proxmox_virtual_environment_vm.test_vm_cloudinit4", []string{
				"initialization.0.username",
				"initialization.0.password",
			}),
		}}},
		{"native cloud-init: username should not change after update", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm_cloudinit4" {
					node_name = "{{.NodeName}}"
					started   = false
					initialization {
						user_account {
							username = "ubuntu"
							password = "password"
						}
					}
				}`),
			Check: ResourceAttributes("proxmox_virtual_environment_vm.test_vm_cloudinit4", map[string]string{
				"initialization.0.user_account.0.username": "ubuntu",
				"initialization.0.user_account.0.password": "^password$",
			}),
		}, {
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm_cloudinit4" {
					node_name = "{{.NodeName}}"
					started   = false
					initialization {
						user_account {
							username = "ubuntu"
							password = "password"
						}
						dns {
							servers = ["172.16.0.15", "172.16.0.16"]
							domain = "example.com"
						}
					}
				}`),
			Check: ResourceAttributes("proxmox_virtual_environment_vm.test_vm_cloudinit4", map[string]string{
				"initialization.0.user_account.0.username": "ubuntu",
				"initialization.0.user_account.0.password": "^password$",
			}),
		}}},
		{"native cloud-init: password update is applied in place", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm_cloudinit_password" {
					node_name = "{{.NodeName}}"
					started   = false
					initialization {
						user_account {
							username = "ubuntu"
							password = "password1"
						}
					}
				}`),
			Check: assertCloudInitPassword("proxmox_virtual_environment_vm.test_vm_cloudinit_password", "password1"),
		}, {
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm_cloudinit_password" {
					node_name = "{{.NodeName}}"
					started   = false
					initialization {
						user_account {
							username = "ubuntu"
							password = "password2"
						}
					}
				}`),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(
						"proxmox_virtual_environment_vm.test_vm_cloudinit_password",
						plancheck.ResourceActionUpdate,
					),
				},
			},
			Check: resource.ComposeTestCheckFunc(
				ResourceAttributes("proxmox_virtual_environment_vm.test_vm_cloudinit_password", map[string]string{
					"initialization.0.user_account.0.password": "^password2$",
				}),
				assertCloudInitPassword("proxmox_virtual_environment_vm.test_vm_cloudinit_password", "password2"),
			),
		}}},
		{"native cloud-init: username update should not cause replacement", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm" {
					node_name = "{{.NodeName}}"
					started   = false
					initialization {
						user_account {
							username = "ubuntu"
							password = "password"
						}
					}
				}`),
		}, {
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm" {
					node_name = "{{.NodeName}}"
					started   = false
					initialization {
						user_account {
							username = "ubuntu-updated"
							password = "password"
						}
					}
				}`),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("proxmox_virtual_environment_vm.test_vm", plancheck.ResourceActionUpdate),
				},
			},
		}}},
		{"native cloud-init: config update on running VM should not fail", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm_cloudinit_running" {
					node_name       = "{{.NodeName}}"
					started         = true
					stop_on_destroy = true
					cpu {
						cores = 1
					}
					memory {
						dedicated = 1024
					}
					disk {
						datastore_id = "local-lvm"
						file_id      = "{{.ImageFileID}}"
						interface    = "virtio0"
						size         = 8
					}
					initialization {
						datastore_id = "local-lvm"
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
			Check: ResourceAttributes("proxmox_virtual_environment_vm.test_vm_cloudinit_running", map[string]string{
				"initialization.0.datastore_id": "local-lvm",
			}),
		}, {
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm_cloudinit_running" {
					node_name       = "{{.NodeName}}"
					started         = true
					stop_on_destroy = true
					cpu {
						cores = 1
					}
					memory {
						dedicated = 1024
					}
					disk {
						datastore_id = "local-lvm"
						file_id      = "{{.ImageFileID}}"
						interface    = "virtio0"
						size         = 8
					}
					initialization {
						datastore_id = "local-lvm"
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
						dns {
							servers = ["1.1.1.1"]
						}
					}
					network_device {
						bridge = "vmbr0"
					}
				}`),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("proxmox_virtual_environment_vm.test_vm_cloudinit_running", plancheck.ResourceActionUpdate),
				},
			},
			Check: ResourceAttributes("proxmox_virtual_environment_vm.test_vm_cloudinit_running", map[string]string{
				"initialization.0.dns.0.servers.0": "1.1.1.1",
			}),
		}}},
		{"cloud-init upgrade disabled", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm_cloudinit_upgrade" {
					node_name = "{{.NodeName}}"
					started   = false
					initialization {
						upgrade = false
					}
				}`),
			Check: ResourceAttributes("proxmox_virtual_environment_vm.test_vm_cloudinit_upgrade", map[string]string{
				"initialization.0.upgrade": "false",
			}),
		}}},
		{"cloud-init upgrade default is true", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm_cloudinit_upgrade_default" {
					node_name = "{{.NodeName}}"
					started   = false
					initialization {}
				}`),
			Check: ResourceAttributes("proxmox_virtual_environment_vm.test_vm_cloudinit_upgrade_default", map[string]string{
				"initialization.0.upgrade": "true",
			}),
		}}},
		{"cloud-init upgrade update", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm_cloudinit_upgrade_update" {
					node_name = "{{.NodeName}}"
					started   = false
					initialization {
						upgrade = true
					}
				}`),
			Check: ResourceAttributes("proxmox_virtual_environment_vm.test_vm_cloudinit_upgrade_update", map[string]string{
				"initialization.0.upgrade": "true",
			}),
		}, {
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm_cloudinit_upgrade_update" {
					node_name = "{{.NodeName}}"
					started   = false
					initialization {
						upgrade = false
					}
				}`),
			Check: ResourceAttributes("proxmox_virtual_environment_vm.test_vm_cloudinit_upgrade_update", map[string]string{
				"initialization.0.upgrade": "false",
			}),
		}, {
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm_cloudinit_upgrade_update" {
					node_name = "{{.NodeName}}"
					started   = false
					initialization {
						upgrade = true
					}
				}`),
			Check: ResourceAttributes("proxmox_virtual_environment_vm.test_vm_cloudinit_upgrade_update", map[string]string{
				"initialization.0.upgrade": "true",
			}),
		}}},
		// Verifies that updating other initialization fields without setting upgrade
		// does not spuriously send ciupgrade to the API (which would cause HTTP 500
		// for non-root users).
		{"cloud-init update other fields without upgrade set", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm_cloudinit_no_upgrade" {
					node_name = "{{.NodeName}}"
					started   = false
					initialization {
						dns {
							servers = ["1.1.1.1"]
						}
					}
				}`),
			Check: ResourceAttributes("proxmox_virtual_environment_vm.test_vm_cloudinit_no_upgrade", map[string]string{
				"initialization.0.upgrade":         "true",
				"initialization.0.dns.0.servers.0": "1.1.1.1",
			}),
		}, {
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm_cloudinit_no_upgrade" {
					node_name = "{{.NodeName}}"
					started   = false
					initialization {
						dns {
							servers = ["8.8.8.8"]
						}
					}
				}`),
			Check: ResourceAttributes("proxmox_virtual_environment_vm.test_vm_cloudinit_no_upgrade", map[string]string{
				"initialization.0.upgrade":         "true",
				"initialization.0.dns.0.servers.0": "8.8.8.8",
			}),
		}}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: te.AccProviders,
				Steps:                    tt.step,
			})
		})
	}
}

func TestAccResourceVMInitializationMaxIPConfigs(t *testing.T) {
	te := InitEnvironment(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm_ip_configs" {
					node_name = "{{.NodeName}}"
					started   = false

					initialization {
						datastore_id = "local-lvm"
						dynamic "ip_config" {
							for_each = range(32)
							content {
								ipv4 {
									address = "dhcp"
								}
							}
						}
					}
					dynamic "network_device" {
						for_each = range(32)
						content {
							bridge = "vmbr0"
						}
					}
				}`),
			Check: ResourceAttributes("proxmox_virtual_environment_vm.test_vm_ip_configs", map[string]string{
				"initialization.0.ip_config.#": "32",
				"network_device.#":             "32",
			}),
		}},
	})
}

// TestAccResourceVMInitializationRemoveIPConfig verifies that removed or emptied ip_config entries are also
// removed from the VM, so there is no perpetual plan diff. The test framework fails a step if the plan after
// apply is not empty. It covers removal from the middle, emptying an entry without shortening the list, and
// removal from the end (together with its network device).
func TestAccResourceVMInitializationRemoveIPConfig(t *testing.T) {
	te := InitEnvironment(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm_remove_ip_config" {
					node_name = "{{.NodeName}}"
					started   = false

					initialization {
						datastore_id = "local-lvm"
						ip_config {
							ipv4 {
								address = "10.0.0.10/24"
							}
						}
						ip_config {
							ipv4 {
								address = "10.0.0.11/24"
							}
						}
						ip_config {
							ipv4 {
								address = "10.0.0.12/24"
							}
						}
					}
					network_device {
						bridge = "vmbr0"
					}
					network_device {
						bridge = "vmbr0"
					}
					network_device {
						bridge = "vmbr0"
					}
				}`),
				Check: ResourceAttributes("proxmox_virtual_environment_vm.test_vm_remove_ip_config", map[string]string{
					"initialization.0.ip_config.#": "3",
					"network_device.#":             "3",
				}),
			},
			// remove the middle entry
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm_remove_ip_config" {
					node_name = "{{.NodeName}}"
					started   = false

					initialization {
						datastore_id = "local-lvm"
						ip_config {
							ipv4 {
								address = "10.0.0.10/24"
							}
						}
						ip_config {
							ipv4 {
								address = "10.0.0.12/24"
							}
						}
					}
					network_device {
						bridge = "vmbr0"
					}
					network_device {
						bridge = "vmbr0"
					}
				}`),
				Check: ResourceAttributes("proxmox_virtual_environment_vm.test_vm_remove_ip_config", map[string]string{
					"initialization.0.ip_config.#": "2",
					"network_device.#":             "2",
				}),
			},
			// empty the first entry without shortening the list
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm_remove_ip_config" {
					node_name = "{{.NodeName}}"
					started   = false

					initialization {
						datastore_id = "local-lvm"
						ip_config {}
						ip_config {
							ipv4 {
								address = "10.0.0.12/24"
							}
						}
					}
					network_device {
						bridge = "vmbr0"
					}
					network_device {
						bridge = "vmbr0"
					}
				}`),
				Check: ResourceAttributes("proxmox_virtual_environment_vm.test_vm_remove_ip_config", map[string]string{
					"initialization.0.ip_config.#": "2",
					"network_device.#":             "2",
				}),
			},
			// shorten the list again
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm_remove_ip_config" {
					node_name = "{{.NodeName}}"
					started   = false

					initialization {
						datastore_id = "local-lvm"
						ip_config {
							ipv4 {
								address = "10.0.0.12/24"
							}
						}
					}
					network_device {
						bridge = "vmbr0"
					}
				}`),
				Check: ResourceAttributes("proxmox_virtual_environment_vm.test_vm_remove_ip_config", map[string]string{
					"initialization.0.ip_config.#": "1",
					"network_device.#":             "1",
				}),
			},
		},
	})
}

// TestAccResourceVMCloneClearUserDataFileID verifies that a clone can clear the template's
// user_data_file_id by setting it to an empty string.
func TestAccResourceVMCloneClearUserDataFileID(t *testing.T) {
	te := InitEnvironment(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_file" "user_config" {
					content_type = "snippets"
					datastore_id = "local"
					node_name    = "{{.NodeName}}"
					overwrite    = true
					source_raw {
						data = <<-EOF
						#cloud-config
						hostname: clear-user-data
						EOF
						file_name = "{{.TestName}}-clear-user-data.yaml"
					}
				}
				resource "proxmox_virtual_environment_vm" "test_vm_template" {
					node_name = "{{.NodeName}}"
					started   = false
					template  = true

					initialization {
						datastore_id      = "local-lvm"
						user_data_file_id = proxmox_virtual_environment_file.user_config.id
					}
				}
				resource "proxmox_virtual_environment_vm" "test_vm_clone" {
					node_name = "{{.NodeName}}"
					started   = false

					clone {
						vm_id = proxmox_virtual_environment_vm.test_vm_template.id
					}

					initialization {
						datastore_id      = "local-lvm"
						user_data_file_id = ""
					}
				}`),
			Check: ResourceAttributes("proxmox_virtual_environment_vm.test_vm_clone", map[string]string{
				"initialization.0.user_data_file_id": "",
			}),
		}},
	})
}

func TestAccResourceVMSparseNetworkDevices(t *testing.T) {
	t.Parallel()

	te := InitEnvironment(t)
	const addr = "proxmox_virtual_environment_vm.sparse"

	var net1MAC string

	step := func(enableNet0 bool, queues int) resource.TestStep {
		return resource.TestStep{
			Config: te.RenderConfig(fmt.Sprintf(`
				resource "proxmox_virtual_environment_vm" "sparse" {
					node_name = "{{.NodeName}}"
					name      = "test-sparse-network"
					started   = false
					on_boot   = false
					boot_order = ["net1"]

					network_device {
						enabled      = %t
						disconnected = true
					}

					network_device {
						bridge       = "vmbr0"
						disconnected = true
						queues       = %d
					}
				}`, enableNet0, queues)),
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr(addr, "network_device.0.enabled", strconv.FormatBool(enableNet0)),
				resource.TestCheckResourceAttr(addr, "network_device.1.queues", strconv.Itoa(queues)),
				func(s *terraform.State) error {
					rs, ok := s.RootModule().Resources[addr]
					if !ok {
						return fmt.Errorf("resource %q missing from state", addr)
					}

					id, err := strconv.Atoi(rs.Primary.Attributes["vm_id"])
					if err != nil {
						return fmt.Errorf("parsing VM ID: %w", err)
					}

					cfg, err := te.NodeClient().VM(id).GetVM(t.Context())
					if err != nil {
						return fmt.Errorf("reading VM configuration: %w", err)
					}

					if present := cfg.NetworkDevices["net0"] != nil; present != enableNet0 {
						return fmt.Errorf("net0 present on Proxmox: got %t, want %t", present, enableNet0)
					}

					net1 := cfg.NetworkDevices["net1"]
					if net1 == nil || net1.MACAddress == nil || *net1.MACAddress == "" {
						return errors.New("expected net1 with a MAC address on Proxmox")
					}

					if net1MAC == "" {
						net1MAC = *net1.MACAddress
					} else if *net1.MACAddress != net1MAC {
						return fmt.Errorf("net1 MAC address changed from %s to %s", net1MAC, *net1.MACAddress)
					}

					if queues > 0 && (net1.Queues == nil || *net1.Queues != queues) {
						return fmt.Errorf("expected %d queues on net1", queues)
					}

					return nil
				},
			),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
		}
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			step(false, 0),
			step(false, 2),
			step(true, 2),
			step(false, 2),
		},
	})
}

func TestAccResourceVMNetwork(t *testing.T) {
	te := InitEnvironment(t)
	imageFileID := te.DownloadCloudImage()
	te.AddTemplateVars(map[string]any{"ImageFileID": imageFileID})

	tests := []struct {
		name string
		step []resource.TestStep
	}{
		{"network interfaces", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_file" "cloud_config" {
					content_type = "snippets"
					datastore_id = "local"
					node_name = "{{.NodeName}}"
					overwrite = true
					source_raw {
						data = <<-EOF
						#cloud-config
						runcmd:
						  - apt update
						  - apt install -y qemu-guest-agent
						  - systemctl enable qemu-guest-agent
						  - systemctl start qemu-guest-agent
						EOF
						file_name = "{{.TestName}}-network1-cloud-config.yaml"
					}
				}

				resource "proxmox_virtual_environment_vm" "test_vm_network1" {
					node_name = "{{.NodeName}}"
					started   = true
					stop_on_destroy = true
					agent {
						enabled = true
					}
					cpu {
						cores = 2
					}
					memory {
						dedicated = 2048
					}
					disk {
						datastore_id = "local-lvm"
						file_id      = "{{.ImageFileID}}"
						interface    = "virtio0"
						iothread     = true
						discard      = "on"
						size         = 20
					}
					initialization {
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
						user_data_file_id = proxmox_virtual_environment_file.cloud_config.id
					}
					network_device {
						bridge = "vmbr0"
						trunks = "10;20;30"
					}
				}`),
			Check: resource.ComposeTestCheckFunc(
				ResourceAttributes("proxmox_virtual_environment_vm.test_vm_network1", map[string]string{
					"ipv4_addresses.#":        "2",
					"mac_addresses.#":         "2",
					"network_device.0.bridge": "vmbr0",
					"network_device.0.trunks": "10;20;30",
				}),
			),
		}}},
		{"wait for IPv4 address", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_file" "cloud_config" {
					content_type = "snippets"
					datastore_id = "local"
					node_name = "{{.NodeName}}"
					overwrite = true
					source_raw {
						data = <<-EOF
						#cloud-config
						runcmd:
						  - apt update
						  - apt install -y qemu-guest-agent
						  - systemctl enable qemu-guest-agent
						  - systemctl start qemu-guest-agent
						EOF
						file_name = "{{.TestName}}-wait-ipv4-cloud-config.yaml"
					}
				}

				resource "proxmox_virtual_environment_vm" "test_vm_wait_ipv4" {
					node_name = "{{.NodeName}}"
					started   = true
					stop_on_destroy = true
					agent {
						enabled = true
						wait_for_ip {
							ipv4 = true
						}
					}
					cpu {
						cores = 2
					}
					memory {
						dedicated = 2048
					}
					disk {
						datastore_id = "local-lvm"
						file_id      = "{{.ImageFileID}}"
						interface    = "virtio0"
						iothread     = true
						discard      = "on"
						size         = 20
					}
					initialization {
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
						user_data_file_id = proxmox_virtual_environment_file.cloud_config.id
					}
					network_device {
						bridge = "vmbr0"
					}
				}`),
			Check: resource.ComposeTestCheckFunc(
				ResourceAttributes("proxmox_virtual_environment_vm.test_vm_wait_ipv4", map[string]string{
					"ipv4_addresses.#":           "2",
					"agent.0.wait_for_ip.0.ipv4": "true",
				}),
			),
		}}},
		{"disable agent IP wait", []resource.TestStep{{
			Config: te.RenderConfig(`
			resource "proxmox_virtual_environment_file" "cloud_config" {
				content_type = "snippets"
				datastore_id = "local"
				node_name = "{{.NodeName}}"
				overwrite = true
				source_raw {
					data = <<-EOF
					#cloud-config
					runcmd:
					  - apt update
					  - apt install -y qemu-guest-agent
					  - systemctl enable qemu-guest-agent
					  - systemctl start qemu-guest-agent
					EOF
					file_name = "{{.TestName}}-disable-wait-cloud-config.yaml"
				}
			}

			resource "proxmox_virtual_environment_vm" "test_vm_no_wait" {
				node_name = "{{.NodeName}}"
				started   = true
				stop_on_destroy = true
				agent {
					enabled = true
					wait_for_ip {
						disabled = true
					}
				}
				cpu {
					cores = 2
				}
				memory {
					dedicated = 2048
				}
				disk {
					datastore_id = "local-lvm"
					file_id      = "{{.ImageFileID}}"
					interface    = "virtio0"
					iothread     = true
					discard      = "on"
					size         = 20
				}
				initialization {
					ip_config {
						ipv4 {
							address = "dhcp"
						}
					}
					user_data_file_id = proxmox_virtual_environment_file.cloud_config.id
				}
				network_device {
					bridge = "vmbr0"
				}
			}`),
			Check: resource.ComposeTestCheckFunc(
				// wait_for_ip.disabled = true: the provider skips the agent IP lookup, so the
				// address attributes stay empty even though the guest agent is running.
				ResourceAttributes("proxmox_virtual_environment_vm.test_vm_no_wait", map[string]string{
					"agent.0.wait_for_ip.0.disabled": "true",
					"ipv4_addresses.#":               "0",
					"ipv6_addresses.#":               "0",
					"network_interface_names.#":      "0",
				}),
			),
		}}},
		{"wait for IP with address filter", func() []resource.TestStep {
			vmConfig := func(agentTimeout, waitForIP string) string {
				return te.RenderConfig(`
				resource "proxmox_virtual_environment_file" "cloud_config" {
					content_type = "snippets"
					datastore_id = "local"
					node_name = "{{.NodeName}}"
					overwrite = true
					source_raw {
						data = <<-EOF
						#cloud-config
						runcmd:
						  - apt update
						  - apt install -y qemu-guest-agent
						  - systemctl enable qemu-guest-agent
						  - systemctl start qemu-guest-agent
						EOF
						file_name = "{{.TestName}}-wait-filter-cloud-config.yaml"
					}
				}

				resource "proxmox_virtual_environment_vm" "test_vm_wait_filter" {
					node_name = "{{.NodeName}}"
					started   = true
					stop_on_destroy = true
					reboot_after_update = false
					agent {
						enabled = true
						timeout = "` + agentTimeout + `"
						wait_for_ip {
							` + waitForIP + `
						}
					}
					cpu {
						cores = 2
					}
					memory {
						dedicated = 2048
					}
					disk {
						datastore_id = "local-lvm"
						file_id      = "{{.ImageFileID}}"
						interface    = "virtio0"
						iothread     = true
						discard      = "on"
						size         = 20
					}
					initialization {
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
						user_data_file_id = proxmox_virtual_environment_file.cloud_config.id
					}
					network_device {
						bridge = "vmbr0"
					}
					network_device {
						bridge = "vmbr0"
					}
				}`)
			}

			// The second NIC carries a static global address that default waiting would accept, like docker0 does.
			return []resource.TestStep{
				{
					// Matching interface filter: the wait completes, and outputs stay unfiltered (lo is still listed).
					Config: vmConfig("15m", `
							ipv4       = true
							interfaces = ["e.*"]`),
					Check: resource.ComposeTestCheckFunc(
						ResourceAttributes("proxmox_virtual_environment_vm.test_vm_wait_filter", map[string]string{
							"ipv4_addresses.#": "3",
						}),
						resource.TestCheckTypeSetElemAttr("proxmox_virtual_environment_vm.test_vm_wait_filter",
							"agent.0.wait_for_ip.0.interfaces.*", "e.*"),
					),
				},
				{
					Config: vmConfig("20s", `
							ipv4  = true
							cidrs = ["192.0.2.0/24"]`),
					Check: resource.ComposeTestCheckFunc(
						ResourceAttributes("proxmox_virtual_environment_vm.test_vm_wait_filter", map[string]string{
							"ipv4_addresses.#": "3",
						}),
						resource.TestCheckTypeSetElemAttr("proxmox_virtual_environment_vm.test_vm_wait_filter",
							"agent.0.wait_for_ip.0.cidrs.*", "192.0.2.0/24"),
					),
				},
				{
					// reboot_after_update = false keeps the agent up across these agent changes, so empty addresses
					// prove the filter rejected the second NIC's address.
					Config: vmConfig("20s", `
							interfaces = ["lo"]
							cidrs      = ["192.0.2.0/24"]`),
					Check: ResourceAttributes("proxmox_virtual_environment_vm.test_vm_wait_filter", map[string]string{
						"ipv4_addresses.#": "0",
					}),
				},
			}
		}()},
		{"wait for IP address filter validation", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm_wait_filter_invalid" {
					node_name = "{{.NodeName}}"
					started   = false
					agent {
						enabled = true
						wait_for_ip {
							cidrs = ["not-a-cidr"]
						}
					}
				}`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`to be a valid CIDR Value`),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm_wait_filter_invalid" {
					node_name = "{{.NodeName}}"
					started   = false
					agent {
						enabled = true
						wait_for_ip {
							cidrs = ["10.0.0.0/08"]
						}
					}
				}`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`to be a valid CIDR Value`),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm_wait_filter_invalid" {
					node_name = "{{.NodeName}}"
					started   = false
					agent {
						enabled = true
						wait_for_ip {
							interfaces = ["eth("]
						}
					}
				}`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`error parsing regexp`),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm_wait_filter_invalid" {
					node_name = "{{.NodeName}}"
					started   = false
					agent {
						enabled = true
						wait_for_ip {
							ipv6  = true
							cidrs = ["10.0.0.0/8"]
						}
					}
				}`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`ipv6 = true requires at least one IPv6 entry in cidrs`),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm_wait_filter_invalid" {
					node_name = "{{.NodeName}}"
					started   = false
					agent {
						enabled = true
						wait_for_ip {
							disabled   = true
							interfaces = ["eth0"]
						}
					}
				}`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`cannot be combined with disabled = true`),
			},
		}},
		{"network device disconnected", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm_network2" {
					node_name = "{{.NodeName}}"
					started   = false
					
					network_device {
						bridge = "vmbr0"
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_vm_network2", map[string]string{
						"network_device.0.bridge":       "vmbr0",
						"network_device.0.disconnected": "false",
					}),
				),
			}, {
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm_network2" {
					node_name = "{{.NodeName}}"
					started   = false
					
					network_device {
						bridge = "vmbr0"
						disconnected = true
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_vm_network2", map[string]string{
						"network_device.0.bridge":       "vmbr0",
						"network_device.0.disconnected": "true",
					}),
				),
			},
		}},
		{"remove network device", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm" {
					node_name = "{{.NodeName}}"
					started   = false

					network_device {
						bridge = "vmbr0"
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_vm", map[string]string{
						"network_device.#":        "1",
						"network_device.0.bridge": "vmbr0",
					}),
				),
			},
			{
				// Use network_device = [] to explicitly remove all devices.
				// With ConfigMode: schema.SchemaConfigModeAttr, this distinguishes
				// "remove all" from "not specified" (which preserves inherited/existing).
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm" {
					node_name      = "{{.NodeName}}"
					started        = false
					network_device = []
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_vm", map[string]string{
						"network_device.#": "0",
					}),
				),
			},
		}},
		{"multiple network devices removal", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm" {
					node_name = "{{.NodeName}}"
					started   = false

					network_device {
						bridge = "vmbr0"
						model  = "virtio"
					}

					network_device {
						bridge = "vmbr1"
						model  = "virtio"
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_vm", map[string]string{
						"network_device.#":        "2",
						"network_device.0.bridge": "vmbr0",
						"network_device.1.bridge": "vmbr1",
					}),
				),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm" {
					node_name = "{{.NodeName}}"
					started   = false

					# Only keep the first network device
					network_device {
						bridge = "vmbr0"
						model  = "virtio"
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_vm", map[string]string{
						"network_device.#":        "1",
						"network_device.0.bridge": "vmbr0",
					}),
				),
			},
			{
				// Use network_device = [] to explicitly remove all remaining devices.
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm" {
					node_name      = "{{.NodeName}}"
					started        = false
					network_device = []
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_vm", map[string]string{
						"network_device.#": "0",
					}),
				),
			},
		}},
		{"network device state consistency", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm" {
					node_name = "{{.NodeName}}"
					started   = false

					network_device {
						bridge = "vmbr0"
						model  = "virtio"
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_vm", map[string]string{
						"network_device.#":        "1",
						"network_device.0.bridge": "vmbr0",
						"network_device.0.model":  "virtio",
					}),
				),
			},
			{
				// This step tests that the state is read correctly after network device removal
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm" {
					node_name      = "{{.NodeName}}"
					started        = false
					network_device = []
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_vm", map[string]string{
						"network_device.#": "0",
					}),
				),
			},
			{
				// This step tests that we can add network devices back after removal
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm" {
					node_name = "{{.NodeName}}"
					started   = false

					network_device {
						bridge = "vmbr0"
						model  = "virtio"
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_vm", map[string]string{
						"network_device.#":        "1",
						"network_device.0.bridge": "vmbr0",
						"network_device.0.model":  "virtio",
					}),
				),
			},
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: te.AccProviders,
				Steps:                    tt.step,
			})
		})
	}
}

func TestAccResourceVMClone(t *testing.T) {
	if utils.GetAnyStringEnv("TF_ACC") == "" {
		t.Skip("Acceptance tests are disabled")
	}

	te := InitEnvironment(t)

	hookScriptName := sanitizeTemplateName(t.Name()) + "-hookscript.sh"
	hookScriptID := "local:snippets/" + hookScriptName

	te.AddTemplateVars(map[string]any{"HookScriptID": hookScriptID})
	t.Cleanup(func() {
		// t.Context() is already canceled when cleanups run.
		_, err := te.ExecuteNodeCommandsContext(context.Background(), []string{"rm -f /var/lib/vz/snippets/" + hookScriptName})
		if err != nil {
			t.Logf("cleanup: failed to delete snippet %s: %v", hookScriptName, err)
		}
	})

	tests := []struct {
		name string
		step []resource.TestStep
	}{
		{"clone with network device", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "template" {
					node_name = "{{.NodeName}}"
					started   = false
					template = true
					network_device {
						bridge = "vmbr0"
					}
				}
				resource "proxmox_virtual_environment_vm" "clone" {
					node_name = "{{.NodeName}}"
					started   = false
					clone {
						vm_id = proxmox_virtual_environment_vm.template.vm_id
					}
				}`),
			Check: resource.ComposeTestCheckFunc(
				ResourceAttributes("proxmox_virtual_environment_vm.clone", map[string]string{
					"network_device.#":        "1",
					"network_device.0.bridge": "vmbr0",
				}),
			),
		}}},
		{"clone persists boot_order on first apply", []resource.TestStep{{
			// Template auto-derives boot order ["scsi0", "net0"]; the clone overrides it to
			// just ["scsi0"]. Without applying boot_order on the clone create path, state
			// retains the inherited order, producing a non-empty plan after the first apply.
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "template" {
					node_name = "{{.NodeName}}"
					started   = false
					template  = true
					disk {
						datastore_id = "local-lvm"
						interface    = "scsi0"
						size         = 8
					}
					network_device {
						bridge = "vmbr0"
					}
				}
				resource "proxmox_virtual_environment_vm" "clone" {
					node_name  = "{{.NodeName}}"
					started    = false
					boot_order = ["scsi0"]
					clone {
						vm_id = proxmox_virtual_environment_vm.template.vm_id
					}
				}`),
			Check: ResourceAttributes("proxmox_virtual_environment_vm.clone", map[string]string{
				"boot_order.#": "1",
				"boot_order.0": "scsi0",
			}),
		}}},
		{"clone machine type", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "template" {
					node_name = "{{.NodeName}}"
					started   = false
					template  = true
					machine   = "q35"
				}
				resource "proxmox_virtual_environment_vm" "clone" {
					node_name = "{{.NodeName}}"
					started   = false
					clone {
						vm_id = proxmox_virtual_environment_vm.template.vm_id
					}
					machine = "pc"
				}`),
			Check: ResourceAttributes("proxmox_virtual_environment_vm.clone", map[string]string{
				"machine": "pc",
			}),
		}}},
		{"clone no vga block", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "template" {
					node_name = "{{.NodeName}}"
					started   = false
				}
				resource "proxmox_virtual_environment_vm" "clone" {
					node_name = "{{.NodeName}}"
					started   = false
					clone {
						vm_id = proxmox_virtual_environment_vm.template.vm_id
					}
				}`),
			Check: resource.ComposeTestCheckFunc(
				ResourceAttributes("proxmox_virtual_environment_vm.clone", map[string]string{
					"vga.#": "0",
				}),
			),
		}}},
		{"clone with network devices", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "template" {
					node_name = "{{.NodeName}}"
					started   = false
					network_device {
						bridge = "vmbr0"
					}
				}
				resource "proxmox_virtual_environment_vm" "clone" {
					node_name = "{{.NodeName}}"
					started   = false
					clone {
						vm_id = proxmox_virtual_environment_vm.template.vm_id
					}
				}`),
			Check: resource.ComposeTestCheckFunc(
				ResourceAttributes("proxmox_virtual_environment_vm.clone", map[string]string{
					"network_device.#":        "1",
					"network_device.0.bridge": "vmbr0",
				}),
			),
		}}},
		{"clone initialization datastore does not exist", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "template" {
					node_name = "{{.NodeName}}"
					started   = false
				}
				resource "proxmox_virtual_environment_vm" "clone" {
					node_name = "{{.NodeName}}"
					started   = false
					clone {
						vm_id = proxmox_virtual_environment_vm.template.vm_id
					}
					initialization {
						datastore_id = "doesnotexist"
						ip_config {
							ipv4 {
								address = "172.16.2.57/32"
								gateway = "172.16.2.10"
							}
						}
					}
				}`),
			ExpectError: regexp.MustCompile(`storage 'doesnotexist' does not exist`),
		}}},
		{"clone hotplug inherited", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "template_hotplug" {
					node_name = "{{.NodeName}}"
					started   = false
					template  = true
					hotplug   = "cpu,disk"
				}
				resource "proxmox_virtual_environment_vm" "clone_hotplug_inherit" {
					node_name = "{{.NodeName}}"
					started   = false
					clone {
						vm_id = proxmox_virtual_environment_vm.template_hotplug.vm_id
					}
				}`),
			Check: resource.ComposeTestCheckFunc(
				ResourceAttributes("proxmox_virtual_environment_vm.clone_hotplug_inherit", map[string]string{
					"hotplug": "cpu,disk",
				}),
			),
		}}},
		{"clone hotplug override", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "template_hotplug2" {
					node_name = "{{.NodeName}}"
					started   = false
					template  = true
					hotplug   = "cpu,disk"
				}
				resource "proxmox_virtual_environment_vm" "clone_hotplug_override" {
					node_name = "{{.NodeName}}"
					started   = false
					clone {
						vm_id = proxmox_virtual_environment_vm.template_hotplug2.vm_id
					}
					hotplug = "network,usb"
				}`),
			Check: resource.ComposeTestCheckFunc(
				ResourceAttributes("proxmox_virtual_environment_vm.clone_hotplug_override", map[string]string{
					"hotplug": "network,usb",
				}),
			),
		}}},
		// test for user_account drift after clone: template has user_account,
		// cloned VM has only ip_config, subsequent apply should show no changes
		{"clone user_account drift", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "template_user_account" {
					node_name = "{{.NodeName}}"
					started   = false
					template  = true
					initialization {
						user_account {
							username = "testuser"
							keys     = ["ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIGqBd4Zt0epWwHwL7z6UU8FZOAOLJb8ycaHWRkEDkhrN testkey"]
						}
					}
				}
				resource "proxmox_virtual_environment_vm" "clone_user_account" {
					node_name = "{{.NodeName}}"
					started   = false
					clone {
						vm_id = proxmox_virtual_environment_vm.template_user_account.vm_id
					}
					initialization {
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.clone_user_account", map[string]string{
						"initialization.0.ip_config.0.ipv4.0.address": "dhcp",
					}),
					NoResourceAttributesSet("proxmox_virtual_environment_vm.clone_user_account", []string{
						"initialization.0.user_account.0.username",
						"initialization.0.user_account.0.keys.0",
					}),
				),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "template_user_account" {
					node_name = "{{.NodeName}}"
					started   = false
					template  = true
					initialization {
						user_account {
							username = "testuser"
							keys     = ["ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIGqBd4Zt0epWwHwL7z6UU8FZOAOLJb8ycaHWRkEDkhrN testkey"]
						}
					}
				}
				resource "proxmox_virtual_environment_vm" "clone_user_account" {
					node_name = "{{.NodeName}}"
					started   = false
					clone {
						vm_id = proxmox_virtual_environment_vm.template_user_account.vm_id
					}
					initialization {
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
				}`),
				PlanOnly: true,
			},
		}},
		// test for panic when cloning with empty ip_config block (no ipv4/ipv6)
		// see https://github.com/bpg/terraform-provider-proxmox/issues/2517
		{"clone with empty ip_config block", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "template_multi_nic" {
					node_name = "{{.NodeName}}"
					started   = false
					template  = true
					network_device {
						bridge = "vmbr0"
					}
					network_device {
						bridge = "vmbr0"
					}
				}
				resource "proxmox_virtual_environment_vm" "clone_empty_ip_config" {
					node_name = "{{.NodeName}}"
					started   = false
					clone {
						vm_id = proxmox_virtual_environment_vm.template_multi_nic.vm_id
					}
					initialization {
						datastore_id = "local-lvm"
						ip_config {}
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
					}
				}`),
			Check: resource.ComposeTestCheckFunc(
				ResourceAttributes("proxmox_virtual_environment_vm.clone_empty_ip_config", map[string]string{
					"initialization.0.ip_config.#":                "2",
					"initialization.0.ip_config.1.ipv4.0.address": "dhcp",
				}),
			),
		}}},
		// A template hookscript can only be set as root (e.g. `qm set`). Cloning it with an API token must not
		// write hookscript, whether it is omitted (inherited) or explicitly set to the inherited value.
		{"clone inherits template hookscript", []resource.TestStep{
			{
				Config: te.RenderConfig(`
					resource "proxmox_virtual_environment_vm" "template_hookscript" {
						node_name = "{{.NodeName}}"
						started   = false
						template  = true
						lifecycle {
							ignore_changes = [hook_script_file_id]
						}
					}`),
				Check: func(s *terraform.State) error {
					rs, ok := s.RootModule().Resources["proxmox_virtual_environment_vm.template_hookscript"]
					if !ok {
						return fmt.Errorf("resource template_hookscript not found in state")
					}

					te.ExecuteNodeCommands([]string{
						fmt.Sprintf("printf '#!/bin/bash\\nexit 0\\n' > /var/lib/vz/snippets/%s", hookScriptName),
						fmt.Sprintf("chmod +x /var/lib/vz/snippets/%s", hookScriptName),
						fmt.Sprintf("qm set %s --hookscript %s", rs.Primary.Attributes["vm_id"], hookScriptID),
					})

					return nil
				},
			},
			{
				Config: te.RenderConfig(`
					resource "proxmox_virtual_environment_vm" "template_hookscript" {
						node_name = "{{.NodeName}}"
						started   = false
						template  = true
						lifecycle {
							ignore_changes = [hook_script_file_id]
						}
					}
					resource "proxmox_virtual_environment_vm" "clone_hookscript" {
						node_name = "{{.NodeName}}"
						started   = false
						clone {
							vm_id = proxmox_virtual_environment_vm.template_hookscript.vm_id
						}
					}
					resource "proxmox_virtual_environment_vm" "clone_hookscript_explicit" {
						node_name           = "{{.NodeName}}"
						started             = false
						hook_script_file_id = "{{.HookScriptID}}"
						clone {
							vm_id = proxmox_virtual_environment_vm.template_hookscript.vm_id
						}
					}`),
				Check: resource.ComposeTestCheckFunc(
					checkVMHookScript(te, "proxmox_virtual_environment_vm.clone_hookscript", hookScriptID),
					checkVMHookScript(te, "proxmox_virtual_environment_vm.clone_hookscript_explicit", hookScriptID),
				),
			},
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: te.AccProviders,
				Steps:                    tt.step,
			})
		})
	}
}

// checkVMHookScript asserts the hookscript of the VM in the Proxmox config, not just in the Terraform state.
func checkVMHookScript(te *Environment, resourceName string, expected string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return fmt.Errorf("resource %s not found in state", resourceName)
		}

		vmID, err := strconv.Atoi(rs.Primary.Attributes["vm_id"])
		if err != nil {
			return fmt.Errorf("failed to parse vm_id: %w", err)
		}

		cfg, err := te.NodeClient().VM(vmID).GetVM(context.Background())
		if err != nil {
			return fmt.Errorf("failed to get VM config: %w", err)
		}

		if cfg.HookScript == nil || *cfg.HookScript != expected {
			return fmt.Errorf("%s: expected hookscript %q, got %v", resourceName, expected, cfg.HookScript)
		}

		return nil
	}
}

func TestAccResourceVMVirtioSCSISingleWithAgent(t *testing.T) {
	te := InitEnvironment(t)
	imageFileID := te.DownloadCloudImage()
	te.AddTemplateVars(map[string]any{"ImageFileID": imageFileID})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_file" "cloud_config" {
					content_type = "snippets"
					datastore_id = "local"
					node_name = "{{.NodeName}}"
					overwrite = true
					source_raw {
						data = <<-EOF
						#cloud-config
						runcmd:
						  - apt update
						  - apt install -y qemu-guest-agent
						  - systemctl enable qemu-guest-agent
						  - systemctl start qemu-guest-agent
						EOF
						file_name = "{{.TestName}}-cloud-config.yaml"
					}
				}

				resource "proxmox_virtual_environment_vm" "test_vm_scsi_single" {
					node_name = "{{.NodeName}}"
					started   = true
					stop_on_destroy = true
					agent {
						enabled = true
					}
					cpu {
						cores = 2
					}
					memory {
						dedicated = 2048
					}
					disk {
						datastore_id = "local-lvm"
						file_id      = "{{.ImageFileID}}"
						interface    = "scsi0"
						iothread     = true
						discard      = "on"
						size         = 20
					}
					scsi_hardware = "virtio-scsi-single"
					initialization {
						interface = "scsi1"
						ip_config {
							ipv4 {
								address = "dhcp"
							}
						}
						user_data_file_id = proxmox_virtual_environment_file.cloud_config.id
					}
					network_device {
						bridge = "vmbr0"
					}
				}`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_vm_scsi_single", map[string]string{
						"scsi_hardware":             "virtio-scsi-single",
						"agent.0.enabled":           "true",
						"ipv4_addresses.#":          "2",
						"network_interface_names.#": "2",
					}),
				),
			},
		},
	})
}

func TestAccResourceVMUpdateWhileStopped(t *testing.T) {
	t.Parallel()

	te := InitEnvironment(t)
	imageFileID := te.DownloadCloudImage()
	te.AddTemplateVars(map[string]any{"ImageFileID": imageFileID})

	var vmID string

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`
					resource "proxmox_virtual_environment_file" "cloud_config" {
						content_type = "snippets"
						datastore_id = "local"
						node_name    = "{{.NodeName}}"
						overwrite    = true
						source_raw {
							data = <<-EOF
							#cloud-config
							runcmd:
							  - apt update
							  - apt install -y qemu-guest-agent
							  - systemctl enable qemu-guest-agent
							  - systemctl start qemu-guest-agent
							EOF
							file_name = "{{.TestName}}-cloud-config.yaml"
						}
					}

					resource "proxmox_virtual_environment_vm" "test_update_while_stopped" {
						node_name = "{{.NodeName}}"
						started   = false
						stop_on_destroy = true

						cpu {
							cores = 2
							type  = "kvm64"
						}

						memory {
							dedicated = 1024
						}

						agent {
							enabled = true
						}

						disk {
							datastore_id = "local-lvm"
							file_id      = "{{.ImageFileID}}"
							interface    = "virtio0"
							iothread     = true
							discard      = "on"
							size         = 20
						}

						initialization {
							ip_config {
								ipv4 {
									address = "dhcp"
								}
							}
							user_data_file_id = proxmox_virtual_environment_file.cloud_config.id
						}

						network_device {
							bridge = "vmbr0"
						}
					}
				`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrWith(
						"proxmox_virtual_environment_vm.test_update_while_stopped",
						"vm_id",
						func(v string) error {
							vmID = v
							return nil
						},
					),
				),
			},
			{
				PreConfig: func() {
					if vmID == "" {
						t.Fatalf("vm_id was not captured from state")
					}
					err := stopVM(te, vmID)
					if err != nil {
						t.Fatalf("failed to stop VM out-of-band: %v", err)
					}
					waitForVMStopped(te, vmID)
				},
				Config: te.RenderConfig(`
					resource "proxmox_virtual_environment_file" "cloud_config" {
						content_type = "snippets"
						datastore_id = "local"
						node_name    = "{{.NodeName}}"
						overwrite    = true
						source_raw {
							data = <<-EOF
							#cloud-config
							runcmd:
							  - apt update
							  - apt install -y qemu-guest-agent
							  - systemctl enable qemu-guest-agent
							  - systemctl start qemu-guest-agent
							EOF
							file_name = "{{.TestName}}-cloud-config.yaml"
						}
					}

					resource "proxmox_virtual_environment_vm" "test_update_while_stopped" {
						node_name = "{{.NodeName}}"
						started   = true
						stop_on_destroy = true

						cpu {
							cores = 2
							type  = "host"
						}

						memory {
							dedicated = 1024
						}

						agent {
							enabled = true
						}

						disk {
							datastore_id = "local-lvm"
							file_id      = "{{.ImageFileID}}"
							interface    = "virtio0"
							iothread     = true
							discard      = "on"
							size         = 20
						}

						initialization {
							ip_config {
								ipv4 {
									address = "dhcp"
								}
							}
							user_data_file_id = proxmox_virtual_environment_file.cloud_config.id
						}

						network_device {
							bridge = "vmbr0"
						}
					}
				`),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes("proxmox_virtual_environment_vm.test_update_while_stopped", map[string]string{
						"agent.0.enabled":           "true",
						"ipv4_addresses.#":          "2",
						"network_interface_names.#": "2",
					}),
					func(*terraform.State) error {
						id, err := strconv.Atoi(vmID)
						if err != nil {
							return fmt.Errorf("invalid vm_id %q: %w", vmID, err)
						}

						status, err := te.NodeClient().VM(id).GetVMStatus(context.Background())
						if err != nil {
							return fmt.Errorf("failed to get VM status: %w", err)
						}

						if status == nil || status.Status != "running" {
							return fmt.Errorf("expected VM %s to be running, got %v", vmID, status)
						}

						return nil
					},
				),
			},
		},
	})
}

func TestAccResourceVMMigrateRemoveHostPCI(t *testing.T) {
	te := InitEnvironment(t)

	hostPCIID := utils.GetAnyStringEnv("PROXMOX_VE_ACC_VM_MIGRATE_HOSTPCI_ID")
	if te.Node2Name == "" || hostPCIID == "" {
		t.Skip("PROXMOX_VE_ACC_NODE_2_NAME and PROXMOX_VE_ACC_VM_MIGRATE_HOSTPCI_ID must be set")
	}

	te.AddTemplateVars(map[string]any{
		"HostPCIID": hostPCIID,
	})

	resourceName := "proxmox_virtual_environment_vm.test_migrate_hostpci"

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_migrate_hostpci" {
					node_name       = "{{.NodeName}}"
					started         = true
					stop_on_destroy = true
					migrate         = true
					name            = "test-migrate-hostpci"

					hostpci {
						device = "hostpci0"
						id     = "{{.HostPCIID}}"
					}
				}`, WithRootPAMAuth()),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "node_name", te.NodeName),
					resource.TestCheckResourceAttr(resourceName, "hostpci.#", "1"),
					resource.TestCheckResourceAttr(resourceName, "hostpci.0.device", "hostpci0"),
					resource.TestCheckResourceAttr(resourceName, "hostpci.0.id", hostPCIID),
				),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_migrate_hostpci" {
					node_name       = "{{.Node2Name}}"
					started         = true
					stop_on_destroy = true
					migrate         = true
					name            = "test-migrate-hostpci"
				}`, WithRootPAMAuth()),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(resourceName, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "node_name", te.Node2Name),
					resource.TestCheckResourceAttr(resourceName, "hostpci.#", "0"),
				),
			},
		},
	})
}

// TestAccResourceVMHostUSBBeyondUSB3 checks that usb4 and higher are read back, imported, and removed
// (issue #3009).
func TestAccResourceVMHostUSBBeyondUSB3(t *testing.T) {
	te := InitEnvironment(t)

	testVMID := 100000 + rand.Intn(99999)

	te.AddTemplateVars(map[string]any{
		"TestVMID":    testVMID,
		"MappingName": SafeResourceName("usb-map"),
	})

	resourceName := "proxmox_virtual_environment_vm.test_usb"

	blocks := []string{
		`host = "1234:0001"`,
		`host = "1234:0002"`,
		`host = "1234:0003"`,
		`host = "1234:0004"`,
		`mapping = proxmox_hardware_mapping_usb.test.name
						usb3    = true`,
		`host = "1234:0006"
						usb3 = true`,
	}

	usbConfig := func(count int) string {
		var usb strings.Builder

		for _, block := range blocks[:count] {
			fmt.Fprintf(&usb, `
					usb {
						%s
					}`, block)
		}

		return te.RenderConfig(`
				resource "proxmox_hardware_mapping_usb" "test" {
					name = "{{.MappingName}}"
					map  = [{
						id   = "1234:0005"
						node = "{{.NodeName}}"
					}]
				}

				resource "proxmox_virtual_environment_vm" "test_usb" {
					node_name = "{{.NodeName}}"
					vm_id     = {{.TestVMID}}
					started   = false
					machine   = "q35"
					`+usb.String()+`
				}`, WithRootPAMAuth())
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: usbConfig(6),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "usb.#", "6"),
					resource.TestCheckResourceAttrPair(resourceName, "usb.4.mapping", "proxmox_hardware_mapping_usb.test", "name"),
					resource.TestCheckResourceAttr(resourceName, "usb.4.usb3", "true"),
					resource.TestCheckResourceAttr(resourceName, "usb.5.host", "1234:0006"),
					resource.TestCheckResourceAttr(resourceName, "usb.5.usb3", "true"),
				),
			},
			{
				Config:   usbConfig(6),
				PlanOnly: true,
			},
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateId:     fmt.Sprintf("%s/%d", te.NodeName, testVMID),
			},
			{
				Config: usbConfig(4),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "usb.#", "4"),
				),
			},
			{
				Config:   usbConfig(4),
				PlanOnly: true,
			},
		},
	})
}

// TestAccResourceVMDestroyAfterNodeDrift checks that delete finds a VM moved since the last persisted refresh:
// plan-only steps don't save state and the post-test destroy runs with -refresh=false.
func TestAccResourceVMDestroyAfterNodeDrift(t *testing.T) {
	te := InitEnvironment(t)

	if te.Node2Name == "" {
		t.Skip("PROXMOX_VE_ACC_NODE_2_NAME must be set")
	}

	vmID := 100000 + rand.Intn(99999)

	te.AddTemplateVars(map[string]any{
		"TestVMID": vmID,
	})

	config := te.RenderConfig(`
	resource "proxmox_virtual_environment_vm" "test_destroy_drift" {
		node_name = "{{.NodeName}}"
		vm_id     = {{.TestVMID}}
		name      = "test-destroy-drift"
		started   = false

		lifecycle {
			ignore_changes = [node_name]
		}
	}`)

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: config,
			},
			{
				// Plan-only steps don't persist state, so the implicit destroy still sees the original node.
				PreConfig: func() {
					ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
					defer cancel()

					err := te.NodeClient().VM(vmID).MigrateVM(ctx, &vms.MigrateRequestBody{TargetNode: te.Node2Name}).Err()
					require.NoError(t, err, "out-of-band migration to %s must succeed", te.Node2Name)
				},
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func stopVM(te *Environment, vmID string) error {
	id, err := strconv.Atoi(vmID)
	if err != nil {
		return fmt.Errorf("invalid vm_id %q: %w", vmID, err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	return te.NodeClient().VM(id).StopVM(ctx).Err()
}

func waitForVMStopped(te *Environment, vmID string) {
	te.t.Helper()

	id, err := strconv.Atoi(vmID)
	require.NoError(te.t, err, "invalid vm_id %q", vmID)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	err = te.NodeClient().VM(id).WaitForVMStatus(ctx, "stopped")
	require.NoError(te.t, err, "failed waiting for VM %s to stop on node %s", vmID, te.NodeName)
}
