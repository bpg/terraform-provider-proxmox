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
	accTestOVSIntPortName = "proxmox_network_ovs_intport.test"
)

// TestAccResourceOVSIntPort requires the openvswitch-switch package on the test node.
// Set PROXMOX_VE_ACC_OVS=1 in testacc.env to enable it.
func TestAccResourceOVSIntPort(t *testing.T) {
	te := test.InitEnvironment(t)

	if os.Getenv("PROXMOX_VE_ACC_OVS") == "" {
		t.Skip("skipping: PROXMOX_VE_ACC_OVS must be set on a node with openvswitch-switch installed")
	}

	bridge := fmt.Sprintf("vmbr%d", gofakeit.Number(1000, 4094))
	port := fmt.Sprintf("ovsint%d", gofakeit.Number(10, 9999))
	ipV4cidr := fmt.Sprintf("%s/24", gofakeit.IPv4Address())

	config := func(attrs string) string {
		return te.RenderConfig(fmt.Sprintf(`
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
			%s
		}
		`, bridge, port, attrs))
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			// Step 1: Create untagged without address
			{
				Config: config(""),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes(accTestOVSIntPortName, map[string]string{
						"name":       port,
						"ovs_bridge": bridge,
					}),
					test.NoResourceAttributesSet(accTestOVSIntPortName, []string{
						"ovs_tag",
						"address",
					}),
				),
			},
			// Step 2: Tag it and give it an address
			{
				Config: config(fmt.Sprintf(`
					ovs_tag = 50
					address = "%s"
					comment = "created by terraform"
				`, ipV4cidr)),
				Check: test.ResourceAttributes(accTestOVSIntPortName, map[string]string{
					"ovs_tag": "50",
					"address": ipV4cidr,
					"comment": "created by terraform",
				}),
			},
			// Step 3: Remove tag, address and comment
			{
				Config: config(""),
				Check: test.NoResourceAttributesSet(accTestOVSIntPortName, []string{
					"ovs_tag",
					"address",
					"comment",
				}),
			},
			// Step 4: ImportState
			{
				ResourceName:      accTestOVSIntPortName,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"timeout_reload",
				},
			},
		},
	})
}
