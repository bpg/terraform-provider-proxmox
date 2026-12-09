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
			// Step 2: Tag it, give it an address and OVS options
			{
				Config: config(fmt.Sprintf(`
					ovs_tag     = 50
					ovs_options = "vlan_mode=access"
					address     = "%s"
					comment     = "created by terraform"
				`, ipV4cidr)),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes(accTestOVSIntPortName, map[string]string{
						"ovs_tag":     "50",
						"ovs_options": "vlan_mode=access",
						"address":     ipV4cidr,
						"comment":     "created by terraform",
					}),
					checkInterfaceType(te, port, "OVSIntPort"),
				),
			},
			// Step 3: Remove tag, address and comment
			{
				Config: config(""),
				Check: test.NoResourceAttributesSet(accTestOVSIntPortName, []string{
					"ovs_tag",
					"ovs_options",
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

// ovsIntPortConfig renders a bridge and an internal port on it; `bridgeAttrs` and `portAttrs` are added to the two
// resources.
func ovsIntPortConfig(te *test.Environment, bridge, port, bridgeAttrs, portAttrs string, opt ...test.RenderConfigOption) string {
	return te.RenderConfig(fmt.Sprintf(`
	resource "proxmox_network_ovs_bridge" "test" {
		name      = "%s"
		node_name = "{{.NodeName}}"
		%s
	}

	resource "proxmox_network_ovs_intport" "test" {
		name       = "%s"
		node_name  = "{{.NodeName}}"
		ovs_bridge = proxmox_network_ovs_bridge.test.name
		%s
	}
	`, bridge, bridgeAttrs, port, portAttrs), opt...)
}

func TestAccResourceOVSIntPortReload(t *testing.T) {
	te := test.InitEnvironment(t)

	skipUnlessOVS(t)

	bridge := fmt.Sprintf("vmbr%d", gofakeit.Number(1000, 4094))
	port := fmt.Sprintf("ovsint%d", gofakeit.Number(10, 9999))

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: ovsIntPortConfig(te, bridge, port, "", "reload = false"),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes(accTestOVSIntPortName, map[string]string{
						"reload": "false",
					}),
					checkInterfaceActive(te, port, false),
					checkNodePendingChanges(te, true),
				),
			},
			{
				Config: ovsIntPortConfig(te, bridge, port, "", "reload = true"),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes(accTestOVSIntPortName, map[string]string{
						"reload": "true",
					}),
					checkInterfaceActive(te, port, true),
					checkNodePendingChanges(te, false),
				),
			},
		},
	})
}

func TestAccResourceOVSIntPortStagedDestroy(t *testing.T) {
	te := test.InitEnvironment(t)

	skipUnlessOVS(t)

	bridge := fmt.Sprintf("vmbr%d", gofakeit.Number(1000, 4094))
	port := fmt.Sprintf("ovsint%d", gofakeit.Number(10, 9999))

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		CheckDestroy:             checkStagedDestroy(te),
		Steps: []resource.TestStep{
			{
				Config: ovsIntPortConfig(te, bridge, port, "", ""),
				Check: resource.ComposeTestCheckFunc(
					checkInterfaceActive(te, port, true),
					checkNodePendingChanges(te, false),
				),
			},
			// Both stage their destroy, so nothing reloads the node before CheckDestroy.
			{
				Config: ovsIntPortConfig(te, bridge, port, "reload = false", "reload = false"),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes(accTestOVSIntPortName, map[string]string{
						"reload": "false",
					}),
					checkInterfaceActive(te, port, true),
					checkNodePendingChanges(te, false),
				),
			},
		},
	})
}

// TestAccResourceOVSIntPortCreateRollsBackOnReadMiss hides the new internal port from the list and denies its own GET,
// so the read after the create fails: the create must remove the staged port again.
func TestAccResourceOVSIntPortCreateRollsBackOnReadMiss(t *testing.T) {
	te := test.InitEnvironment(t)

	skipUnlessOVS(t)

	bridge := fmt.Sprintf("vmbr%d", gofakeit.Number(1000, 4094))
	port := fmt.Sprintf("ovsint%d", gofakeit.Number(10, 9999))
	cleanupStagedInterface(t, te, port)

	proxy := newInterfaceReadProxy(t, port)
	proxy.dropFromList.Store(true)
	proxy.denyLookup.Store(true)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config:      ovsIntPortConfig(te, bridge, port, "", "", test.WithInsecureEndpoint(proxy.url)),
				ExpectError: regexp.MustCompile(`Unable to Read OVS Internal Port`),
			},
		},
	})

	requireInterfaceNotStaged(t, te, port)
}

// TestAccResourceOVSIntPortReadListMiss: an internal port missing from the list is read through its own GET and stays
// in the state; a failed GET is an error, not a removal.
func TestAccResourceOVSIntPortReadListMiss(t *testing.T) {
	te := test.InitEnvironment(t)

	skipUnlessOVS(t)

	bridge := fmt.Sprintf("vmbr%d", gofakeit.Number(1000, 4094))
	port := fmt.Sprintf("ovsint%d", gofakeit.Number(10, 9999))

	proxy := newInterfaceReadProxy(t, port)
	config := ovsIntPortConfig(te, bridge, port, "", "", test.WithInsecureEndpoint(proxy.url))

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig:    func() { proxy.dropFromList.Store(true) },
				RefreshState: true,
				Check:        checkResourceInState(accTestOVSIntPortName, true),
			},
			{
				PreConfig:    func() { proxy.denyLookup.Store(true) },
				RefreshState: true,
				ExpectError:  regexp.MustCompile(`Unable to Read OVS Internal Port`),
			},
			{
				PreConfig: func() {
					proxy.dropFromList.Store(false)
					proxy.denyLookup.Store(false)
				},
				RefreshState: true,
				Check:        checkResourceInState(accTestOVSIntPortName, true),
			},
		},
	})
}
