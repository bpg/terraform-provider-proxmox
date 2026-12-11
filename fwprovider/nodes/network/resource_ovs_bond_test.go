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
	"regexp"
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
			// Step 4: LACP mode with extra OVS options
			{
				Config: config(`
					bond_mode   = "lacp-balance-tcp"
					ovs_options = "other_config:lacp-time=fast"
				`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes(accTestOVSBondName, map[string]string{
						"bond_mode":   "lacp-balance-tcp",
						"ovs_options": "other_config:lacp-time=fast",
					}),
					checkInterfaceType(te, bond, "OVSBond"),
				),
			},
			// Step 5: Another LACP mode, options removed
			{
				Config: config(`bond_mode = "lacp-balance-slb"`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes(accTestOVSBondName, map[string]string{
						"bond_mode": "lacp-balance-slb",
					}),
					test.NoResourceAttributesSet(accTestOVSBondName, []string{
						"ovs_options",
					}),
				),
			},
			// Step 6: The bridge must not show a diff after the bond attached itself
			{
				Config:   config(`bond_mode = "lacp-balance-slb"`),
				PlanOnly: true,
			},
			// Step 7: ImportState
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

// ovsBondConfig renders a bridge and a bond on it; `bridgeAttrs` and `bondAttrs` are added to the two resources.
func ovsBondConfig(te *test.Environment, bridge, bond, slave1, slave2, bridgeAttrs, bondAttrs string) string {
	return te.RenderConfig(fmt.Sprintf(`
	resource "proxmox_network_ovs_bridge" "test" {
		name      = "%s"
		node_name = "{{.NodeName}}"
		%s
	}

	resource "proxmox_network_ovs_bond" "test" {
		name       = "%s"
		node_name  = "{{.NodeName}}"
		ovs_bridge = proxmox_network_ovs_bridge.test.name
		slaves     = ["%s", "%s"]
		%s
	}
	`, bridge, bridgeAttrs, bond, slave1, slave2, bondAttrs))
}

// TestAccResourceOVSBondReload creates the bond with `reload = false`: the change stays staged until the next reload.
// OVS bonds are no kernel interfaces, so the node's pending changes show whether the reload happened.
func TestAccResourceOVSBondReload(t *testing.T) {
	te := test.InitEnvironment(t)

	slaves := skipUnlessOVS(t, "PROXMOX_VE_ACC_BOND_SLAVE1", "PROXMOX_VE_ACC_BOND_SLAVE2")

	bridge := fmt.Sprintf("vmbr%d", gofakeit.Number(1000, 4094))
	bond := fmt.Sprintf("bond%d", gofakeit.Number(10, 9999))

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: ovsBondConfig(te, bridge, bond, slaves[0], slaves[1], "", "reload = false"),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes(accTestOVSBondName, map[string]string{
						"reload": "false",
					}),
					checkNodePendingChanges(te, true),
				),
			},
			{
				Config: ovsBondConfig(te, bridge, bond, slaves[0], slaves[1], "", "reload = true"),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes(accTestOVSBondName, map[string]string{
						"reload": "true",
					}),
					checkNodePendingChanges(te, false),
				),
			},
		},
	})
}

func TestAccResourceOVSBondStagedDestroy(t *testing.T) {
	te := test.InitEnvironment(t)

	slaves := skipUnlessOVS(t, "PROXMOX_VE_ACC_BOND_SLAVE1", "PROXMOX_VE_ACC_BOND_SLAVE2")

	bridge := fmt.Sprintf("vmbr%d", gofakeit.Number(1000, 4094))
	bond := fmt.Sprintf("bond%d", gofakeit.Number(10, 9999))

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		CheckDestroy:             checkStagedDestroy(te),
		Steps: []resource.TestStep{
			{
				Config: ovsBondConfig(te, bridge, bond, slaves[0], slaves[1], "", ""),
				Check:  checkNodePendingChanges(te, false),
			},
			// Both stage their destroy, so nothing reloads the node before CheckDestroy.
			{
				Config: ovsBondConfig(te, bridge, bond, slaves[0], slaves[1], "reload = false", "reload = false"),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes(accTestOVSBondName, map[string]string{
						"reload": "false",
					}),
					checkNodePendingChanges(te, false),
				),
			},
		},
	})
}

// TestAccResourceOVSBondCreateRollsBackOnReadMiss hides the new bond from the list and denies its own GET, so the read
// after the create fails: the create must remove the staged bond again.
func TestAccResourceOVSBondCreateRollsBackOnReadMiss(t *testing.T) {
	te := test.InitEnvironment(t)

	slaves := skipUnlessOVS(t, "PROXMOX_VE_ACC_BOND_SLAVE1", "PROXMOX_VE_ACC_BOND_SLAVE2")

	bridge := fmt.Sprintf("vmbr%d", gofakeit.Number(1000, 4094))
	bond := fmt.Sprintf("bond%d", gofakeit.Number(10, 9999))
	cleanupStagedInterface(t, te, bond)

	proxy := newInterfaceReadProxy(t, bond)
	proxy.dropFromList.Store(true)
	proxy.denyLookup.Store(true)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(fmt.Sprintf(`
				resource "proxmox_network_ovs_bridge" "test" {
					name      = "%s"
					node_name = "{{.NodeName}}"
				}

				resource "proxmox_network_ovs_bond" "test" {
					name       = "%s"
					node_name  = "{{.NodeName}}"
					ovs_bridge = proxmox_network_ovs_bridge.test.name
					slaves     = ["%s", "%s"]
				}
				`, bridge, bond, slaves[0], slaves[1]), test.WithInsecureEndpoint(proxy.url)),
				ExpectError: regexp.MustCompile(`Unable to Read OVS Bond`),
			},
		},
	})

	requireInterfaceNotStaged(t, te, bond)
}

// TestAccResourceOVSBondReadListMiss: a bond missing from the list is read through its own GET and stays in the state;
// a failed GET is an error, not a removal.
func TestAccResourceOVSBondReadListMiss(t *testing.T) {
	te := test.InitEnvironment(t)

	slaves := skipUnlessOVS(t, "PROXMOX_VE_ACC_BOND_SLAVE1", "PROXMOX_VE_ACC_BOND_SLAVE2")

	bridge := fmt.Sprintf("vmbr%d", gofakeit.Number(1000, 4094))
	bond := fmt.Sprintf("bond%d", gofakeit.Number(10, 9999))

	proxy := newInterfaceReadProxy(t, bond)
	config := te.RenderConfig(fmt.Sprintf(`
	resource "proxmox_network_ovs_bridge" "test" {
		name      = "%s"
		node_name = "{{.NodeName}}"
	}

	resource "proxmox_network_ovs_bond" "test" {
		name       = "%s"
		node_name  = "{{.NodeName}}"
		ovs_bridge = proxmox_network_ovs_bridge.test.name
		slaves     = ["%s", "%s"]
	}
	`, bridge, bond, slaves[0], slaves[1]), test.WithInsecureEndpoint(proxy.url))

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig:    func() { proxy.dropFromList.Store(true) },
				RefreshState: true,
				Check:        checkResourceInState(accTestOVSBondName, true),
			},
			{
				PreConfig:    func() { proxy.denyLookup.Store(true) },
				RefreshState: true,
				ExpectError:  regexp.MustCompile(`Unable to Read OVS Bond`),
			},
			{
				PreConfig: func() {
					proxy.dropFromList.Store(false)
					proxy.denyLookup.Store(false)
				},
				RefreshState: true,
				Check:        checkResourceInState(accTestOVSBondName, true),
			},
		},
	})
}
