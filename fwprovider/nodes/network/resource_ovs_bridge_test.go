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
	"context"
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/brianvoe/gofakeit/v7"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/stretchr/testify/require"

	"github.com/bpg/terraform-provider-proxmox/fwprovider/test"
)

const (
	accTestOVSBridgeName = "proxmox_network_ovs_bridge.test"
)

// TestAccResourceOVSBridge requires the openvswitch-switch package on the test node.
//
// Set PROXMOX_VE_ACC_OVS=1 in testacc.env to enable it. Set PROXMOX_VE_ACC_OVS_PORT to a free eth-type
// interface (see TestAccResourceLinuxBond for creating a veth pair) to also exercise `ports`.
func TestAccResourceOVSBridge(t *testing.T) {
	te := test.InitEnvironment(t)

	if os.Getenv("PROXMOX_VE_ACC_OVS") == "" {
		t.Skip("skipping: PROXMOX_VE_ACC_OVS must be set on a node with openvswitch-switch installed")
	}

	port := os.Getenv("PROXMOX_VE_ACC_OVS_PORT")
	iface := fmt.Sprintf("vmbr%d", gofakeit.Number(1000, 4094))
	ipV4cidr1 := fmt.Sprintf("%s/24", gofakeit.IPv4Address())
	ipV4cidr2 := fmt.Sprintf("%s/24", gofakeit.IPv4Address())

	withOptionals := func(ovsOptions string) string {
		return te.RenderConfig(fmt.Sprintf(`
		resource "proxmox_network_ovs_bridge" "test" {
			address        = "%s"
			address6       = "fd00:a1::1/64"
			comment        = "created by terraform"
			gateway6       = "fd00:a1::fe"
			mtu            = 1400
			name           = "%s"
			node_name      = "{{.NodeName}}"
			ovs_options    = "%s"
			timeout_reload = 60
		}
		`, ipV4cidr1, iface, ovsOptions))
	}

	steps := []resource.TestStep{
		// Step 1: Create with no ports
		{
			Config: te.RenderConfig(fmt.Sprintf(`
			resource "proxmox_network_ovs_bridge" "test" {
				name           = "%s"
				node_name      = "{{.NodeName}}"
				timeout_reload = 60
			}
			`, iface)),
			Check: resource.ComposeTestCheckFunc(
				test.ResourceAttributes(accTestOVSBridgeName, map[string]string{
					"name":      iface,
					"autostart": "true",
				}),
				test.NoResourceAttributesSet(accTestOVSBridgeName, []string{
					"address",
					"comment",
					"ovs_options",
				}),
				test.ResourceAttributesSet(accTestOVSBridgeName, []string{
					"id",
				}),
			),
		},
		// Step 2: Add addresses, comment, mtu and ovs_options
		{
			Config: withOptionals("rstp_enable=true mcast_snooping_enable=true"),
			Check: test.ResourceAttributes(accTestOVSBridgeName, map[string]string{
				"address":     ipV4cidr1,
				"address6":    "fd00:a1::1/64",
				"gateway6":    "fd00:a1::fe",
				"comment":     "created by terraform",
				"mtu":         "1400",
				"ovs_options": "rstp_enable=true mcast_snooping_enable=true",
			}),
		},
		// Step 3: Import with the optional attributes set
		{
			ResourceName:            accTestOVSBridgeName,
			ImportState:             true,
			ImportStateVerify:       true,
			ImportStateVerifyIgnore: []string{"timeout_reload"},
		},
		// Step 4: The same ovs_options in another order
		{
			Config: withOptionals("mcast_snooping_enable=true rstp_enable=true"),
			Check: test.ResourceAttributes(accTestOVSBridgeName, map[string]string{
				"ovs_options": "mcast_snooping_enable=true rstp_enable=true",
			}),
		},
		// Step 5: Change address, remove the other optional attributes
		{
			Config: te.RenderConfig(fmt.Sprintf(`
			resource "proxmox_network_ovs_bridge" "test" {
				address        = "%s"
				autostart      = false
				name           = "%s"
				node_name      = "{{.NodeName}}"
				timeout_reload = 60
			}
			`, ipV4cidr2, iface)),
			Check: resource.ComposeTestCheckFunc(
				test.ResourceAttributes(accTestOVSBridgeName, map[string]string{
					"address":   ipV4cidr2,
					"autostart": "false",
				}),
				test.NoResourceAttributesSet(accTestOVSBridgeName, []string{
					"address6",
					"comment",
					"gateway6",
					"mtu",
					"ovs_options",
				}),
			),
		},
	}

	if port != "" {
		steps = append(steps,
			// Step 6: Attach a port
			resource.TestStep{
				Config: te.RenderConfig(fmt.Sprintf(`
				resource "proxmox_network_ovs_bridge" "test" {
					name           = "%s"
					node_name      = "{{.NodeName}}"
					ports          = ["%s"]
					timeout_reload = 60
				}
				`, iface, port)),
				Check: test.ResourceAttributes(accTestOVSBridgeName, map[string]string{
					"ports.#": "1",
					"ports.0": port,
				}),
			},
			// Step 7: Explicitly remove all ports
			resource.TestStep{
				Config: te.RenderConfig(fmt.Sprintf(`
				resource "proxmox_network_ovs_bridge" "test" {
					name           = "%s"
					node_name      = "{{.NodeName}}"
					ports          = []
					timeout_reload = 60
				}
				`, iface)),
				Check: test.ResourceAttributes(accTestOVSBridgeName, map[string]string{
					"ports.#": "0",
				}),
			},
		)
	}

	importIgnore := []string{"timeout_reload"}

	if port != "" {
		// The last step configures `ports = []`, which import reads back as null. Import of a non-empty
		// `ports` is covered by TestAccResourceOVSBridgePorts.
		importIgnore = append(importIgnore, "ports")
	}

	steps = append(steps, resource.TestStep{
		ResourceName:            accTestOVSBridgeName,
		ImportState:             true,
		ImportStateVerify:       true,
		ImportStateVerifyIgnore: importIgnore,
	})

	// Use sequential Test (not ParallelTest) because network reload (ifreload -a) applies
	// ALL pending changes globally — concurrent network tests would interfere with each other.
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps:                    steps,
	})
}

// TestAccResourceOVSBridgePorts manages a bridge with several ports and checks that import reads them back.
//
// Needs PROXMOX_VE_ACC_OVS, PROXMOX_VE_ACC_BOND_SLAVE1 and PROXMOX_VE_ACC_BOND_SLAVE2 (used as bridge ports here).
func TestAccResourceOVSBridgePorts(t *testing.T) {
	te := test.InitEnvironment(t)

	ports := skipUnlessOVS(t, "PROXMOX_VE_ACC_BOND_SLAVE1", "PROXMOX_VE_ACC_BOND_SLAVE2")
	port1, port2 := ports[0], ports[1]

	iface := fmt.Sprintf("vmbr%d", gofakeit.Number(1000, 4094))

	config := func(ports string) string {
		return te.RenderConfig(fmt.Sprintf(`
		resource "proxmox_network_ovs_bridge" "test" {
			name           = "%s"
			node_name      = "{{.NodeName}}"
			ports          = %s
			timeout_reload = 60
		}
		`, iface, ports))
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: config(fmt.Sprintf(`["%s", "%s"]`, port1, port2)),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes(accTestOVSBridgeName, map[string]string{
						"ports.#": "2",
					}),
					resource.TestCheckTypeSetElemAttr(accTestOVSBridgeName, "ports.*", port1),
					resource.TestCheckTypeSetElemAttr(accTestOVSBridgeName, "ports.*", port2),
					checkOVSBridgePorts(te, iface, port1, port2),
				),
			},
			{
				ResourceName:      accTestOVSBridgeName,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"timeout_reload",
				},
			},
			{
				Config: config(fmt.Sprintf(`["%s"]`, port2)),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes(accTestOVSBridgeName, map[string]string{
						"ports.#": "1",
						"ports.0": port2,
					}),
					checkOVSBridgePorts(te, iface, port2),
				),
			},
			{
				Config: config(`[]`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes(accTestOVSBridgeName, map[string]string{
						"ports.#": "0",
					}),
					checkOVSBridgePorts(te, iface),
				),
			},
		},
	})
}

// TestAccResourceOVSBridgePortsWithAttached manages the ports of a bridge that also has an OVS bond and an internal
// port attached through their `ovs_bridge`: `ports` holds the owned port only, and writing it keeps the bond and the
// internal port on the bridge.
//
// Needs PROXMOX_VE_ACC_OVS, PROXMOX_VE_ACC_OVS_PORT, PROXMOX_VE_ACC_BOND_SLAVE1 and PROXMOX_VE_ACC_BOND_SLAVE2.
func TestAccResourceOVSBridgePortsWithAttached(t *testing.T) {
	te := test.InitEnvironment(t)

	env := skipUnlessOVS(t, "PROXMOX_VE_ACC_OVS_PORT", "PROXMOX_VE_ACC_BOND_SLAVE1", "PROXMOX_VE_ACC_BOND_SLAVE2")
	port, slave1, slave2 := env[0], env[1], env[2]

	bridge := fmt.Sprintf("vmbr%d", gofakeit.Number(1000, 4094))
	bond := fmt.Sprintf("bond%d", gofakeit.Number(10, 9999))
	intport := fmt.Sprintf("rv%d", gofakeit.Number(10, 999))
	ipV4cidr := fmt.Sprintf("%s/24", gofakeit.IPv4Address())

	config := func(bridgeAttrs string) string {
		return te.RenderConfig(fmt.Sprintf(`
		resource "proxmox_network_ovs_bridge" "test" {
			name           = "%s"
			node_name      = "{{.NodeName}}"
			timeout_reload = 60
			%s
		}

		resource "proxmox_network_ovs_bond" "test" {
			name           = "%s"
			node_name      = "{{.NodeName}}"
			ovs_bridge     = proxmox_network_ovs_bridge.test.name
			slaves         = ["%s", "%s"]
			timeout_reload = 60
		}

		resource "proxmox_network_ovs_intport" "test" {
			name           = "%s"
			node_name      = "{{.NodeName}}"
			ovs_bridge     = proxmox_network_ovs_bridge.test.name
			address        = "%s"
			timeout_reload = 60
		}
		`, bridge, bridgeAttrs, bond, slave1, slave2, intport, ipV4cidr))
	}

	attachedIntact := resource.ComposeTestCheckFunc(
		checkInterfaceType(te, intport, "OVSIntPort"),
		checkInterfaceType(te, bond, "OVSBond"),
		resource.TestCheckResourceAttr(accTestOVSIntPortName, "address", ipV4cidr),
	)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			// The bond and the internal port attach themselves; `ports` only reports the owned port.
			{
				Config: config(fmt.Sprintf(`ports = ["%s"]`, port)),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes(accTestOVSBridgeName, map[string]string{
						"ports.#": "1",
						"ports.0": port,
					}),
					checkOVSBridgePorts(te, bridge, port, bond, intport),
					attachedIntact,
				),
			},
			// Updating the bridge with `ports` set sends the attached interfaces along.
			{
				Config: config(fmt.Sprintf(`
					ports   = ["%s"]
					comment = "updated by terraform"
				`, port)),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(accTestOVSBridgeName, "comment", "updated by terraform"),
					checkOVSBridgePorts(te, bridge, port, bond, intport),
					attachedIntact,
				),
			},
			// A refresh reads the attached interfaces without a diff.
			{
				Config: config(fmt.Sprintf(`
					ports   = ["%s"]
					comment = "updated by terraform"
				`, port)),
				PlanOnly: true,
			},
			// Import reads only the owned port into `ports`.
			{
				ResourceName:            accTestOVSBridgeName,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"timeout_reload"},
			},
			// Removing the owned port keeps the attached interfaces.
			{
				Config: config(`ports = []`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes(accTestOVSBridgeName, map[string]string{
						"ports.#": "0",
					}),
					checkOVSBridgePorts(te, bridge, bond, intport),
					attachedIntact,
				),
			},
			// Listing an attached interface in `ports` is rejected instead of detaching it.
			{
				Config:      config(fmt.Sprintf(`ports = ["%s", "%s"]`, port, intport)),
				ExpectError: regexp.MustCompile(`must not be listed in ports`),
			},
		},
	})
}

// TestAccResourceOVSBridgeUnmanagedPortsUpdate updates a bridge with `ports` unset while an attached internal port is
// removed in the same apply: the bridge update must not send the old `ovs_ports`.
func TestAccResourceOVSBridgeUnmanagedPortsUpdate(t *testing.T) {
	te := test.InitEnvironment(t)

	skipUnlessOVS(t)

	bridge := fmt.Sprintf("vmbr%d", gofakeit.Number(1000, 4094))
	intport := fmt.Sprintf("rv%d", gofakeit.Number(10, 999))

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(fmt.Sprintf(`
				resource "proxmox_network_ovs_bridge" "test" {
					name           = "%s"
					node_name      = "{{.NodeName}}"
					timeout_reload = 60
				}

				resource "proxmox_network_ovs_intport" "test" {
					name           = "%s"
					node_name      = "{{.NodeName}}"
					ovs_bridge     = proxmox_network_ovs_bridge.test.name
					timeout_reload = 60
				}
				`, bridge, intport)),
				Check: resource.ComposeTestCheckFunc(
					test.NoResourceAttributesSet(accTestOVSBridgeName, []string{"ports.#"}),
					checkOVSBridgePorts(te, bridge, intport),
				),
			},
			{
				Config: te.RenderConfig(fmt.Sprintf(`
				resource "proxmox_network_ovs_bridge" "test" {
					comment        = "updated by terraform"
					name           = "%s"
					node_name      = "{{.NodeName}}"
					timeout_reload = 60
				}
				`, bridge)),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(accTestOVSBridgeName, "comment", "updated by terraform"),
					checkOVSBridgePorts(te, bridge),
				),
			},
		},
	})
}

func TestAccResourceOVSBridgeReload(t *testing.T) {
	te := test.InitEnvironment(t)

	skipUnlessOVS(t)

	iface := fmt.Sprintf("vmbr%d", gofakeit.Number(1000, 4094))

	config := func(reload string) string {
		return te.RenderConfig(fmt.Sprintf(`
		resource "proxmox_network_ovs_bridge" "test" {
			name      = "%s"
			node_name = "{{.NodeName}}"
			%s
		}`, iface, reload))
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: config(`reload = false`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes(accTestOVSBridgeName, map[string]string{
						"reload": "false",
					}),
					checkInterfaceActive(te, iface, false),
					checkNodePendingChanges(te, true),
				),
			},
			{
				Config: config(`reload = true`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes(accTestOVSBridgeName, map[string]string{
						"reload": "true",
					}),
					checkInterfaceActive(te, iface, true),
					checkNodePendingChanges(te, false),
				),
			},
			{
				Config: config(""),
				Check: test.ResourceAttributes(accTestOVSBridgeName, map[string]string{
					"reload": "true",
				}),
			},
		},
	})
}

func TestAccResourceOVSBridgeStagedDestroy(t *testing.T) {
	te := test.InitEnvironment(t)

	skipUnlessOVS(t)

	iface := fmt.Sprintf("vmbr%d", gofakeit.Number(1000, 4094))

	config := func(reload string) string {
		return te.RenderConfig(fmt.Sprintf(`
		resource "proxmox_network_ovs_bridge" "test" {
			name      = "%s"
			node_name = "{{.NodeName}}"
			%s
		}`, iface, reload))
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		CheckDestroy:             checkStagedDestroy(te),
		Steps: []resource.TestStep{
			{
				Config: config(""),
				Check: resource.ComposeTestCheckFunc(
					checkInterfaceActive(te, iface, true),
					checkNodePendingChanges(te, false),
				),
			},
			{
				Config: config(`reload = false`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes(accTestOVSBridgeName, map[string]string{
						"reload": "false",
					}),
					checkInterfaceActive(te, iface, true),
					checkNodePendingChanges(te, false),
				),
			},
		},
	})
}

// TestAccResourceOVSBridgeCreateRollsBackOnReadMiss hides the new bridge from the list and denies its own GET, so the
// read after the create fails: the create must remove the staged bridge again.
func TestAccResourceOVSBridgeCreateRollsBackOnReadMiss(t *testing.T) {
	te := test.InitEnvironment(t)

	skipUnlessOVS(t)

	iface := fmt.Sprintf("vmbr%d", gofakeit.Number(1000, 4094))
	cleanupStagedInterface(t, te, iface)

	proxy := newInterfaceReadProxy(t, iface)
	proxy.dropFromList.Store(true)
	proxy.denyLookup.Store(true)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(fmt.Sprintf(`
				resource "proxmox_network_ovs_bridge" "test_rollback" {
					name           = "%s"
					node_name      = "{{.NodeName}}"
					timeout_reload = 60
				}
				`, iface), test.WithInsecureEndpoint(proxy.url)),
				ExpectError: regexp.MustCompile(`Unable to Read OVS Bridge`),
			},
		},
	})

	requireInterfaceNotStaged(t, te, iface)
}

// TestAccResourceOVSBridgeReadConfirmsAbsence deletes the bridge out of band: the refresh confirms it is gone and
// drops it from the state.
func TestAccResourceOVSBridgeReadConfirmsAbsence(t *testing.T) {
	te := test.InitEnvironment(t)

	skipUnlessOVS(t)

	const address = "proxmox_network_ovs_bridge.test_absence"

	iface := fmt.Sprintf("vmbr%d", gofakeit.Number(1000, 4094))
	cleanupLeftoverInterface(t, te, iface)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(fmt.Sprintf(`
				resource "proxmox_network_ovs_bridge" "test_absence" {
					name           = "%s"
					node_name      = "{{.NodeName}}"
					timeout_reload = 60
				}
				`, iface)),
			},
			{
				PreConfig: func() {
					ctx := context.Background()

					require.NoError(t, te.NodeClient().DeleteNetworkInterface(ctx, iface))
					require.NoError(t, te.NodeClient().ReloadNetworkConfiguration(ctx))
				},
				RefreshState:       true,
				ExpectNonEmptyPlan: true,
				Check:              checkResourceInState(address, false),
			},
		},
	})
}
