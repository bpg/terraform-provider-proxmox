//go:build acceptance || all

//testacc:tier=heavy
//testacc:resource=network

/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package network_test

import (
	"fmt"
	"os"
	"testing"

	"github.com/brianvoe/gofakeit/v7"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/bpg/terraform-provider-proxmox/fwprovider/test"
)

const (
	accTestOVSBondName = "proxmox_network_ovs_bond.test"
)

// TestAccResourceOVSBond requires the openvswitch-switch package on the test node and two free eth-type
// interfaces. Set PROXMOX_VE_ACC_OVS=1, PROXMOX_VE_ACC_BOND_SLAVE1 and PROXMOX_VE_ACC_BOND_SLAVE2 in testacc.env
// (see TestAccResourceLinuxBond for creating a veth pair).
func TestAccResourceOVSBond(t *testing.T) {
	te := test.InitEnvironment(t)

	slave1 := os.Getenv("PROXMOX_VE_ACC_BOND_SLAVE1")
	slave2 := os.Getenv("PROXMOX_VE_ACC_BOND_SLAVE2")

	if os.Getenv("PROXMOX_VE_ACC_OVS") == "" || slave1 == "" || slave2 == "" {
		t.Skip("skipping: PROXMOX_VE_ACC_OVS, PROXMOX_VE_ACC_BOND_SLAVE1 and PROXMOX_VE_ACC_BOND_SLAVE2 must be set")
	}

	bridge := fmt.Sprintf("vmbr%d", gofakeit.Number(1000, 4094))
	bond := fmt.Sprintf("bond%d", gofakeit.Number(10, 9999))

	config := func(attrs string) string {
		return te.RenderConfig(fmt.Sprintf(`
		resource "proxmox_network_ovs_bridge" "test" {
			name           = "%s"
			node_name      = "{{.NodeName}}"
			timeout_reload = 60
		}

		resource "proxmox_network_ovs_bond" "test" {
			name           = "%s"
			node_name      = "{{.NodeName}}"
			ovs_bridge     = proxmox_network_ovs_bridge.test.name
			slaves         = ["%s", "%s"]
			timeout_reload = 60
			%s
		}
		`, bridge, bond, slave1, slave2, attrs))
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			// Step 1: Create with defaults
			{
				Config: config(""),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes(accTestOVSBondName, map[string]string{
						"name":       bond,
						"ovs_bridge": bridge,
						"slaves.#":   "2",
					}),
					test.NoResourceAttributesSet(accTestOVSBondName, []string{
						"ovs_tag",
						"comment",
					}),
				),
			},
			// Step 2: Set bond mode, tag and comment
			{
				Config: config(`
					bond_mode = "active-backup"
					ovs_tag   = 100
					comment   = "created by terraform"
				`),
				Check: test.ResourceAttributes(accTestOVSBondName, map[string]string{
					"bond_mode": "active-backup",
					"ovs_tag":   "100",
					"comment":   "created by terraform",
				}),
			},
			// Step 3: Remove tag and comment
			{
				Config: config(`
					bond_mode = "active-backup"
				`),
				Check: test.NoResourceAttributesSet(accTestOVSBondName, []string{
					"ovs_tag",
					"comment",
				}),
			},
			// Step 4: The bridge must not show a diff after the bond attached itself
			{
				Config:   config(`bond_mode = "active-backup"`),
				PlanOnly: true,
			},
			// Step 5: ImportState
			{
				ResourceName:      accTestOVSBondName,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"timeout_reload",
				},
			},
		},
	})
}
