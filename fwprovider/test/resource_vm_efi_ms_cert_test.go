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
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccResourceVMEFIMSCert(t *testing.T) {
	t.Parallel()

	te := InitEnvironment(t)
	const name = "proxmox_virtual_environment_vm.test"
	const marker = "efi_disk.0.ms_cert"

	config := func(setting string) string {
		return te.RenderConfig(`
			resource "proxmox_virtual_environment_vm" "test" {
				node_name = "{{.NodeName}}"
				name      = "test-efi-ms-cert"
				started   = false
				on_boot   = false
				bios      = "ovmf"

				efi_disk {
					datastore_id      = "local-lvm"
					file_format       = "raw"
					type              = "4m"
					pre_enrolled_keys = true
					` + setting + `
				}
			}`)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{Config: config(`ms_cert = "2023k"`), Check: resource.TestCheckResourceAttr(name, marker, "2023k")},
			{RefreshState: true, Check: resource.TestCheckResourceAttr(name, marker, "2023k")},
			{Config: config(""), PlanOnly: true},
			{
				ResourceName: name, ImportState: true, ImportStateIdFunc: vmImportID(name),
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if len(states) != 1 || states[0].Attributes[marker] != "2023k" {
						return fmt.Errorf("expected the existing EFI certificate marker on import")
					}

					return nil
				},
			},
			{Config: config(`ms_cert = "2011"`), PlanOnly: true, ExpectError: regexp.MustCompile("cannot reinitialize")},
		},
	})
}
