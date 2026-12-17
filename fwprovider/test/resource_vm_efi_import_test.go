//go:build acceptance || all

//testacc:tier=medium
//testacc:resource=vm

/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package test

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccResourceVMEFIImport(t *testing.T) {
	t.Parallel()

	source := os.Getenv("PROXMOX_VE_ACC_EFI_VARS")
	if source == "" {
		t.Skip("PROXMOX_VE_ACC_EFI_VARS must identify a disposable 4m EFI VARS image on the node")
	}

	te := InitEnvironment(t)

	const name = "proxmox_virtual_environment_vm.test"

	config := func(image, description string, preEnrolled bool) string {
		return te.RenderConfig(fmt.Sprintf(`
			resource "proxmox_virtual_environment_vm" "test" {
				node_name   = "{{.NodeName}}"
				name        = "test-efi-import"
				description = %q
				started     = false
				on_boot     = false
				machine     = "q35"
				bios        = "ovmf"

				efi_disk {
					datastore_id      = "local-lvm"
					file_format       = "raw"
					type              = "4m"
					pre_enrolled_keys = %t
					import_from       = %q
				}

				tpm_state {
					datastore_id = "local-lvm"
					version      = "v2.0"
				}
			}`, description, preEnrolled, image))
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: config(source, "initial", true),
				Check: resource.ComposeTestCheckFunc(
					ResourceAttributes(name, map[string]string{
						"efi_disk.0.type": "4m", "tpm_state.0.version": "v2.0", "started": "false",
					}),
					resource.TestCheckNoResourceAttr(name, "efi_disk.0.import_from"),
				),
			},
			{RefreshState: true},
			{Config: config("local:import/unavailable.raw", "initial", true), PlanOnly: true},
			{
				Config: config("local:import/unavailable.raw", "updated", true),
				Check:  resource.TestCheckResourceAttr(name, "description", "updated"),
			},
			{
				ResourceName: name, ImportState: true, ImportStateIdFunc: vmImportID(name),
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if len(states) != 1 || states[0].Attributes["efi_disk.0.type"] != "4m" ||
						states[0].Attributes["efi_disk.0.import_from"] != "" || states[0].Attributes["tpm_state.0.version"] != "v2.0" {
						return fmt.Errorf("expected EFI and TPM metadata without an EFI import source")
					}

					return nil
				},
			},
			{
				Config: config(source, "updated", false), PlanOnly: true,
				ExpectError: regexp.MustCompile("cannot reinitialize"),
			},
		},
	})
}
