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
		// Step 2: Add address, comment, mtu and ovs_options
		{
			Config: te.RenderConfig(fmt.Sprintf(`
			resource "proxmox_network_ovs_bridge" "test" {
				address        = "%s"
				comment        = "created by terraform"
				mtu            = 1500
				name           = "%s"
				node_name      = "{{.NodeName}}"
				ovs_options    = "rstp_enable=true"
				timeout_reload = 60
			}
			`, ipV4cidr1, iface)),
			Check: test.ResourceAttributes(accTestOVSBridgeName, map[string]string{
				"address":     ipV4cidr1,
				"comment":     "created by terraform",
				"mtu":         "1500",
				"ovs_options": "rstp_enable=true",
			}),
		},
		// Step 3: Change address, remove comment, mtu and ovs_options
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
					"comment",
					"mtu",
					"ovs_options",
				}),
			),
		},
	}

	if port != "" {
		steps = append(steps,
			// Step 4: Attach a port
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
			// Step 5: Explicitly remove all ports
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

	steps = append(steps, resource.TestStep{
		ResourceName:      accTestOVSBridgeName,
		ImportState:       true,
		ImportStateVerify: true,
		ImportStateVerifyIgnore: []string{
			"timeout_reload",
			"ports",
		},
	})

	// Use sequential Test (not ParallelTest) because network reload (ifreload -a) applies
	// ALL pending changes globally — concurrent network tests would interfere with each other.
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps:                    steps,
	})
}
