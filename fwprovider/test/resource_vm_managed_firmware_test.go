//go:build acceptance || all

//testacc:tier=light
//testacc:resource=vm

/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package test

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// Check normal creation, refresh and import with both devices. A missing
// device is injected in the unit test to avoid losing real key material.
func TestAccResourceVMManagedFirmware(t *testing.T) {
	t.Parallel()

	te := InitEnvironment(t)
	const addr = "proxmox_virtual_environment_vm.test"

	config := te.RenderConfig(`
      resource "proxmox_virtual_environment_vm" "test" {
        name      = "test-managed-efi"
        node_name = "{{.NodeName}}"
        started   = false
        on_boot   = false
        machine   = "q35"
        bios      = "ovmf"

        efi_disk {
          datastore_id = "local-lvm"
          type = "4m"
        }
        tpm_state {
          datastore_id = "local-lvm"
          version = "v2.0"
        }
      }
    `)
	check := ResourceAttributes(addr, map[string]string{"efi_disk.0.type": "4m", "tpm_state.0.version": "v2.0"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{Config: config, Check: check},
			{RefreshState: true, Check: check},
			{ResourceName: addr, ImportState: true, ImportStateIdFunc: vmImportID(addr)},
			{Config: config, PlanOnly: true},
		},
	})
}
