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
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccResourceVMOccupiedID(t *testing.T) {
	t.Parallel()

	te := InitEnvironment(t)
	const control = `
      resource "proxmox_virtual_environment_vm" "control" {
        node_name = "{{.NodeName}}"
        name      = "test-control"
        started   = false
        on_boot   = false
      }
    `
	const conflict = `
      resource "proxmox_virtual_environment_vm" "conflict" {
        node_name = "{{.NodeName}}"
        name      = "test-conflict"
        started   = false
        on_boot   = false
        vm_id     = proxmox_virtual_environment_vm.control.vm_id
      }
    `

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{Config: te.RenderConfig(control)},
			{
				Config:      te.RenderConfig(control + conflict),
				ExpectError: regexp.MustCompile(`(?i)cannot\s+confirm\s+VM\s+ID\s+[0-9]+\s+is\s+free`),
			},
			{Config: te.RenderConfig(control), PlanOnly: true},
		},
	})
}
