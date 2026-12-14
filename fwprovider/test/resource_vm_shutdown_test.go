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
	"fmt"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// TestAccResourceVMDestroyShutdownWithoutAgent verifies that destroying a running VM without the guest agent uses an
// ACPI shutdown, not a hard stop, when stop_on_destroy is false.
func TestAccResourceVMDestroyShutdownWithoutAgent(t *testing.T) {
	te := InitEnvironment(t)
	imageFileID := te.DownloadCloudImage()
	te.AddTemplateVars(map[string]any{"ImageFileID": imageFileID})

	var vmID string

	since := time.Now().Unix()
	resourceName := "proxmox_virtual_environment_vm.test_destroy_shutdown"

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		CheckDestroy: func(*terraform.State) error {
			counts, err := vmTaskCounts(te, vmID, since)
			if err != nil {
				return err
			}

			if counts["qmstart"] == 0 {
				return fmt.Errorf("expected a qmstart task for VM %s in the task list, got %v", vmID, counts)
			}

			if counts["qmshutdown"] != 1 || counts["qmstop"] != 0 {
				return fmt.Errorf("expected one qmshutdown and no qmstop task for VM %s, got %v", vmID, counts)
			}

			return nil
		},
		Steps: []resource.TestStep{{
			Config: te.RenderConfig(`
			resource "proxmox_virtual_environment_vm" "test_destroy_shutdown" {
				node_name           = "{{.NodeName}}"
				name                = "test-destroy-shutdown"
				stop_on_destroy     = false
				timeout_shutdown_vm = 120

				agent {
					enabled = false
				}

				memory {
					dedicated = 1024
				}

				disk {
					datastore_id = "local-lvm"
					file_format  = "raw"
					file_id      = "{{.ImageFileID}}"
					interface    = "scsi0"
					size         = 8
				}

				network_device {
					bridge = "vmbr0"
				}
			}`),
			Check: resource.ComposeTestCheckFunc(
				captureVMID(resourceName, &vmID),
				checkVMStatus(te, &vmID, "running"),
				func(*terraform.State) error {
					// without the agent there is no readiness signal, and a guest that is still booting ignores ACPI
					time.Sleep(45 * time.Second)
					return nil
				},
			),
		}},
	})
}

// TestAccResourceVMDestroyShutdownTimeout verifies that destroying a VM whose guest ignores ACPI (no OS here) succeeds
// once PVE force-stops it at the end of timeout_shutdown_vm.
func TestAccResourceVMDestroyShutdownTimeout(t *testing.T) {
	te := InitEnvironment(t)

	var vmID string

	since := time.Now().Unix()
	resourceName := "proxmox_virtual_environment_vm.test_destroy_shutdown_timeout"

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		CheckDestroy: func(*terraform.State) error {
			counts, err := vmTaskCounts(te, vmID, since)
			if err != nil {
				return err
			}

			if counts["qmshutdown"] != 1 || counts["qmstop"] != 0 || counts["qmdestroy"] != 1 {
				return fmt.Errorf("expected one qmshutdown, one qmdestroy and no qmstop task for VM %s, got %v", vmID, counts)
			}

			return nil
		},
		Steps: []resource.TestStep{{
			Config: te.RenderConfig(`
			resource "proxmox_virtual_environment_vm" "test_destroy_shutdown_timeout" {
				node_name           = "{{.NodeName}}"
				name                = "test-destroy-shutdown-timeout"
				stop_on_destroy     = false
				timeout_shutdown_vm = 20
			}`),
			Check: resource.ComposeTestCheckFunc(
				captureVMID(resourceName, &vmID),
				checkVMStatus(te, &vmID, "running"),
			),
		}},
	})
}

// TestAccResourceVMUpdateStopWithoutAgent verifies that powering off a running VM without the guest agent during an
// update is a hard stop: the guest has no OS here, so an ACPI shutdown would wait for the whole timeout_shutdown_vm.
func TestAccResourceVMUpdateStopWithoutAgent(t *testing.T) {
	te := InitEnvironment(t)

	var vmID string

	since := time.Now().Unix()
	resourceName := "proxmox_virtual_environment_vm.test_update_stop"

	config := func(started bool) string {
		return te.RenderConfig(fmt.Sprintf(`
		resource "proxmox_virtual_environment_vm" "test_update_stop" {
			node_name           = "{{.NodeName}}"
			name                = "test-update-stop"
			started             = %t
			stop_on_destroy     = true
			timeout_shutdown_vm = 60
		}`, started))
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: config(true),
				Check: resource.ComposeTestCheckFunc(
					captureVMID(resourceName, &vmID),
					checkVMStatus(te, &vmID, "running"),
				),
			},
			{
				Config: config(false),
				Check: resource.ComposeTestCheckFunc(
					checkVMStatus(te, &vmID, "stopped"),
					func(*terraform.State) error {
						counts, err := vmTaskCounts(te, vmID, since)
						if err != nil {
							return err
						}

						if counts["qmstop"] != 1 || counts["qmshutdown"] != 0 {
							return fmt.Errorf("expected one qmstop and no qmshutdown task for VM %s, got %v", vmID, counts)
						}

						return nil
					},
				),
			},
		},
	})
}

// vmTaskCounts counts the node tasks of a VM by type. The since filter keeps out tasks of earlier VMs with the same ID.
func vmTaskCounts(te *Environment, vmID string, since int64) (map[string]int, error) {
	id, err := strconv.Atoi(vmID)
	if err != nil {
		return nil, fmt.Errorf("invalid vm_id %q: %w", vmID, err)
	}

	var resBody struct {
		Data []struct {
			Type string `json:"type"`
		} `json:"data,omitempty"`
	}

	nodeClient := te.NodeClient()
	path := nodeClient.ExpandPath(fmt.Sprintf("tasks?vmid=%d&since=%d&limit=500", id, since))

	if err := nodeClient.DoRequest(context.Background(), http.MethodGet, path, nil, &resBody); err != nil {
		return nil, fmt.Errorf("listing tasks for VM %d: %w", id, err)
	}

	counts := map[string]int{}
	for _, task := range resBody.Data {
		counts[task.Type]++
	}

	return counts, nil
}
