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
	"regexp"
	"testing"

	"github.com/brianvoe/gofakeit/v7"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/stretchr/testify/require"

	"github.com/bpg/terraform-provider-proxmox/fwprovider/test"
	"github.com/bpg/terraform-provider-proxmox/proxmox/access"
	"github.com/bpg/terraform-provider-proxmox/proxmox/nodes"
	proxmoxtypes "github.com/bpg/terraform-provider-proxmox/proxmox/types"
)

func TestAccResourceLinuxBridge(t *testing.T) {
	te := test.InitEnvironment(t)

	iface := fmt.Sprintf("vmbr%d", gofakeit.Number(10, 9999))
	ipV4cidr1 := fmt.Sprintf("%s/24", gofakeit.IPv4Address())
	ipV4cidr2 := fmt.Sprintf("%s/24", gofakeit.IPv4Address())
	ipV6cidr := "FE80:0000:0000:0000:0202:B3FF:FE1E:8329/64"

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			// Create and Read testing
			{
				Config: te.RenderConfig(fmt.Sprintf(`
				resource "proxmox_network_linux_bridge" "test" {
					address = "%s"
					autostart = true
					comment = "created by terraform"
					mtu = 1499
					name = "%s"
					node_name = "{{.NodeName}}"
					timeout_reload = 60
					vlan_aware = true
				}
				`, ipV4cidr1, iface)),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_network_linux_bridge.test", map[string]string{
						"address":        ipV4cidr1,
						"autostart":      "true",
						"comment":        "created by terraform",
						"mtu":            "1499",
						"name":           iface,
						"timeout_reload": "60",
						"vlan_aware":     "true",
					}),
					test.ResourceAttributesSet("proxmox_network_linux_bridge.test", []string{
						"id",
					}),
				),
			},
			// Update testing
			{
				Config: te.RenderConfig(fmt.Sprintf(`
				resource "proxmox_network_linux_bridge" "test" {
					address = "%s"
					address6 = "%s"
					autostart = false
					comment = ""
					mtu = null
					name = "%s"
					node_name = "{{.NodeName}}"
					timeout_reload = 60
					vlan_aware = false
				}`, ipV4cidr2, ipV6cidr, iface)),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_network_linux_bridge.test", map[string]string{
						"address":        ipV4cidr2,
						"address6":       ipV6cidr,
						"autostart":      "false",
						"comment":        "",
						"name":           iface,
						"timeout_reload": "60",
						"vlan_aware":     "false",
					}),
					test.NoResourceAttributesSet("proxmox_network_linux_bridge.test", []string{
						"mtu",
					}),
					test.ResourceAttributesSet("proxmox_network_linux_bridge.test", []string{
						"id",
					}),
				),
			},
			// Update testing (remove v4 + v6)
			{
				Config: te.RenderConfig(fmt.Sprintf(`
				resource "proxmox_network_linux_bridge" "test" {
					autostart  = false
					comment    = ""
					mtu        = null
					name       = "%s"
					node_name  = "{{.NodeName}}"
					vlan_aware = false
				}`, iface)),
				Check: resource.ComposeTestCheckFunc(
					test.NoResourceAttributesSet("proxmox_network_linux_bridge.test", []string{
						"address",
						"address6",
						"mtu",
					}),
					test.ResourceAttributes("proxmox_network_linux_bridge.test", map[string]string{
						"autostart":  "false",
						"comment":    "",
						"name":       iface,
						"vlan_aware": "false",
					}),
					test.ResourceAttributesSet("proxmox_network_linux_bridge.test", []string{
						"id",
					}),
				),
			},
			// ImportState testing
			{
				ResourceName:      "proxmox_network_linux_bridge.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"comment", // "" comments translates to null in the PVE, but nulls are not imported as empty strings.
					"timeout_reload",
				},
			},
		},
	})
}

func TestAccResourceLinuxBridgeVIDs(t *testing.T) {
	te := test.InitEnvironment(t)

	iface := fmt.Sprintf("vmbr%d", gofakeit.Number(10, 9999))
	ipV4cidr := fmt.Sprintf("%s/24", gofakeit.IPv4Address())

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			// Create with a hyphenated VID range.
			{
				Config: te.RenderConfig(fmt.Sprintf(`
				resource "proxmox_network_linux_bridge" "test" {
					address    = "%s"
					name       = "%s"
					node_name  = "{{.NodeName}}"
					vlan_aware = true
					vids       = "2-4094"
				}
				`, ipV4cidr, iface)),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_network_linux_bridge.test", map[string]string{
						"vids":       "2-4094",
						"vlan_aware": "true",
					}),
				),
			},
			// Update to a space-separated VID list.
			{
				Config: te.RenderConfig(fmt.Sprintf(`
				resource "proxmox_network_linux_bridge" "test" {
					address    = "%s"
					name       = "%s"
					node_name  = "{{.NodeName}}"
					vlan_aware = true
					vids       = "10 20 30"
				}
				`, ipV4cidr, iface)),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_network_linux_bridge.test", map[string]string{
						"vids": "10 20 30",
					}),
				),
			},
			// Remove vids from config — vidsPlanModifier preserves the prior state value when vlan_aware stays
			// true. Users explicitly reset by setting vids = "2-4094".
			{
				Config: te.RenderConfig(fmt.Sprintf(`
				resource "proxmox_network_linux_bridge" "test" {
					address    = "%s"
					name       = "%s"
					node_name  = "{{.NodeName}}"
					vlan_aware = true
				}
				`, ipV4cidr, iface)),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_network_linux_bridge.test", map[string]string{
						"vids": "10 20 30",
					}),
				),
			},
			// Reset vids to the implicit PVE default by setting it explicitly.
			{
				Config: te.RenderConfig(fmt.Sprintf(`
				resource "proxmox_network_linux_bridge" "test" {
					address    = "%s"
					name       = "%s"
					node_name  = "{{.NodeName}}"
					vlan_aware = true
					vids       = "2-4094"
				}
				`, ipV4cidr, iface)),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_network_linux_bridge.test", map[string]string{
						"vids": "2-4094",
					}),
				),
			},
			// ImportState testing — round-trip with vids set.
			{
				Config: te.RenderConfig(fmt.Sprintf(`
				resource "proxmox_network_linux_bridge" "test" {
					address    = "%s"
					name       = "%s"
					node_name  = "{{.NodeName}}"
					vlan_aware = true
					vids       = "100-200"
				}
				`, ipV4cidr, iface)),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_network_linux_bridge.test", map[string]string{
						"vids": "100-200",
					}),
				),
			},
			{
				ResourceName:      "proxmox_network_linux_bridge.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"timeout_reload",
				},
			},
		},
	})
}

// TestAccResourceLinuxBridgeVIDsToggleVLANAware exercises the plan modifier
// branch that nulls vids when vlan_aware flips from true to false, and the
// CheckDelete plumbing that removes bridge_vids from PVE on that transition.
func TestAccResourceLinuxBridgeVIDsToggleVLANAware(t *testing.T) {
	te := test.InitEnvironment(t)

	iface := fmt.Sprintf("vmbr%d", gofakeit.Number(10, 9999))
	ipV4cidr := fmt.Sprintf("%s/24", gofakeit.IPv4Address())

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			// Create with vlan_aware = true and an explicit vids list.
			{
				Config: te.RenderConfig(fmt.Sprintf(`
				resource "proxmox_network_linux_bridge" "test" {
					address    = "%s"
					name       = "%s"
					node_name  = "{{.NodeName}}"
					vlan_aware = true
					vids       = "100 200"
				}
				`, ipV4cidr, iface)),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_network_linux_bridge.test", map[string]string{
						"vlan_aware": "true",
						"vids":       "100 200",
					}),
				),
			},
			// Flip vlan_aware to false and drop vids from config — the plan modifier
			// must null vids (rather than pin the prior "100 200" via state) and the
			// Update path must send bridge_vids in the delete list.
			{
				Config: te.RenderConfig(fmt.Sprintf(`
				resource "proxmox_network_linux_bridge" "test" {
					address    = "%s"
					name       = "%s"
					node_name  = "{{.NodeName}}"
					vlan_aware = false
				}
				`, ipV4cidr, iface)),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_network_linux_bridge.test", map[string]string{
						"vlan_aware": "false",
					}),
					test.NoResourceAttributesSet("proxmox_network_linux_bridge.test", []string{
						"vids",
					}),
				),
			},
		},
	})
}

// Regression test for #2851: `ports` referencing an unknown value must not
// break `tofu validate` / `terraform plan`.
func TestAccResourceLinuxBridgeUnknownPorts(t *testing.T) {
	te := test.InitEnvironment(t)

	iface := fmt.Sprintf("vmbr%d", gofakeit.Number(10, 9999))

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(fmt.Sprintf(`
				resource "terraform_data" "ports_source" {
					input = ["enp1s0"]
				}

				resource "proxmox_network_linux_bridge" "test" {
					name      = "%s"
					node_name = "{{.NodeName}}"
					ports     = terraform_data.ports_source.output
				}
				`, iface)),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestAccResourceLinuxBridgeVIDsValidation(t *testing.T) {
	te := test.InitEnvironment(t)

	iface := fmt.Sprintf("vmbr%d", gofakeit.Number(10, 9999))
	ipV4cidr := fmt.Sprintf("%s/24", gofakeit.IPv4Address())

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			// `vids = ""` rejected by per-attribute LengthAtLeast(1) validator.
			{
				Config: te.RenderConfig(fmt.Sprintf(`
				resource "proxmox_network_linux_bridge" "test" {
					address    = "%s"
					name       = "%s"
					node_name  = "{{.NodeName}}"
					vlan_aware = true
					vids       = ""
				}
				`, ipV4cidr, iface)),
				ExpectError: regexp.MustCompile(`(?s)at least 1`),
				PlanOnly:    true,
			},
			// vids set + vlan_aware omitted → ValidateConfig still errors. PVE
			// defaults vlan_aware to false, so the misconfiguration is real;
			// only an unresolved (unknown) vlan_aware should be skipped.
			{
				Config: te.RenderConfig(fmt.Sprintf(`
				resource "proxmox_network_linux_bridge" "test" {
					address   = "%s"
					name      = "%s"
					node_name = "{{.NodeName}}"
					vids      = "1 2 3"
				}
				`, ipV4cidr, iface)),
				ExpectError: regexp.MustCompile(`(?s)requires.*vlan_aware`),
				PlanOnly:    true,
			},
			// vids set + vlan_aware explicitly false → ValidateConfig errors.
			// Covers the migration scenario: a user toggling vlan_aware off
			// without first removing vids.
			{
				Config: te.RenderConfig(fmt.Sprintf(`
				resource "proxmox_network_linux_bridge" "test" {
					address    = "%s"
					name       = "%s"
					node_name  = "{{.NodeName}}"
					vlan_aware = false
					vids       = "1 2 3"
				}
				`, ipV4cidr, iface)),
				ExpectError: regexp.MustCompile(`(?s)requires.*vlan_aware`),
				PlanOnly:    true,
			},
			// Comma-separated list rejected by per-attribute RegexMatches validator.
			// Catches the most common malformed input (users reaching for CSV).
			{
				Config: te.RenderConfig(fmt.Sprintf(`
				resource "proxmox_network_linux_bridge" "test" {
					address    = "%s"
					name       = "%s"
					node_name  = "{{.NodeName}}"
					vlan_aware = true
					vids       = "1,2,3"
				}
				`, ipV4cidr, iface)),
				ExpectError: regexp.MustCompile(`(?s)space-separated list of VLAN IDs`),
				PlanOnly:    true,
			},
		},
	})
}

func TestAccResourceLinuxBridgeReload(t *testing.T) {
	te := test.InitEnvironment(t)

	iface := fmt.Sprintf("vmbr%d", gofakeit.Number(10, 9999))
	ipV4cidr := fmt.Sprintf("%s/24", gofakeit.IPv4Address())

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(fmt.Sprintf(`
				resource "proxmox_network_linux_bridge" "test" {
					address   = "%s"
					name      = "%s"
					node_name = "{{.NodeName}}"
					reload    = false
				}`, ipV4cidr, iface)),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_network_linux_bridge.test", map[string]string{
						"reload": "false",
					}),
					checkInterfaceActive(te, iface, false),
				),
			},
			{
				Config: te.RenderConfig(fmt.Sprintf(`
				resource "proxmox_network_linux_bridge" "test" {
					address   = "%s"
					name      = "%s"
					node_name = "{{.NodeName}}"
					reload    = true
				}`, ipV4cidr, iface)),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_network_linux_bridge.test", map[string]string{
						"reload": "true",
					}),
					checkInterfaceActive(te, iface, true),
				),
			},
			{
				Config: te.RenderConfig(fmt.Sprintf(`
				resource "proxmox_network_linux_bridge" "test" {
					address   = "%s"
					name      = "%s"
					node_name = "{{.NodeName}}"
				}`, ipV4cidr, iface)),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_network_linux_bridge.test", map[string]string{
						"reload": "true",
					}),
					checkInterfaceActive(te, iface, true),
				),
			},
			{
				ResourceName:      "proxmox_network_linux_bridge.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"timeout_reload",
				},
			},
		},
	})
}

func TestAccResourceLinuxBridgeStagedDestroy(t *testing.T) {
	te := test.InitEnvironment(t)

	iface := fmt.Sprintf("vmbr%d", gofakeit.Number(10, 9999))
	ipV4cidr := fmt.Sprintf("%s/24", gofakeit.IPv4Address())

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		CheckDestroy:             checkStagedDestroy(te),
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(fmt.Sprintf(`
				resource "proxmox_network_linux_bridge" "test" {
					address   = "%s"
					name      = "%s"
					node_name = "{{.NodeName}}"
				}`, ipV4cidr, iface)),
				Check: resource.ComposeTestCheckFunc(
					checkInterfaceActive(te, iface, true),
					checkNodePendingChanges(te, false),
				),
			},
			{
				Config: te.RenderConfig(fmt.Sprintf(`
				resource "proxmox_network_linux_bridge" "test" {
					address   = "%s"
					name      = "%s"
					node_name = "{{.NodeName}}"
					reload    = false
				}`, ipV4cidr, iface)),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_network_linux_bridge.test", map[string]string{
						"reload": "false",
					}),
					checkInterfaceActive(te, iface, true),
					checkNodePendingChanges(te, false),
				),
			},
		},
	})
}

func TestAccResourceLinuxBridgeCreateRollsBackOnReadMiss(t *testing.T) {
	te := test.InitEnvironment(t)

	iface := fmt.Sprintf("vmbr%d", gofakeit.Number(10, 9999))
	cleanupStagedInterface(t, te, iface)

	endpoint := newInterfaceListDropProxy(t, iface)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(fmt.Sprintf(`
				resource "proxmox_network_linux_bridge" "test_rollback" {
					name           = "%s"
					node_name      = "{{.NodeName}}"
					timeout_reload = 60
				}
				`, iface), test.WithInsecureEndpoint(endpoint)),
				ExpectError: regexp.MustCompile(`not found after creation`),
			},
		},
	})

	requireInterfaceNotStaged(t, te, iface)
}

// TestAccResourceLinuxBridgeReadListMiss runs the Read outcomes for a bridge the node list omits: the bridge's own
// GET reads it, the GET fails, and the GET confirms the bridge is gone.
func TestAccResourceLinuxBridgeReadListMiss(t *testing.T) {
	te := test.InitEnvironment(t)

	const address = "proxmox_network_linux_bridge.test_list_miss"

	iface := fmt.Sprintf("vmbr%d", gofakeit.Number(10, 9999))
	tmpl := fmt.Sprintf(`
	resource "proxmox_network_linux_bridge" "test_list_miss" {
		name           = "%s"
		node_name      = "{{.NodeName}}"
		timeout_reload = 60
	}
	`, iface)

	const comment = "changed out of band"

	t.Run("lookup reads the interface", func(t *testing.T) {
		cleanupLeftoverInterface(t, te, iface)

		proxy := newInterfaceReadProxy(t, iface)
		config := te.RenderConfig(tmpl, test.WithInsecureEndpoint(proxy.url))

		resource.Test(t, resource.TestCase{
			ProtoV6ProviderFactories: te.AccProviders,
			Steps: []resource.TestStep{
				{Config: config},
				{
					PreConfig:    func() { proxy.dropFromList.Store(true) },
					RefreshState: true,
					Check:        checkResourceInState(address, true),
				},
				{
					// The refresh must come from the GET body, or drift on a hidden interface goes unnoticed.
					PreConfig: func() {
						err := te.NodeClient().UpdateNetworkInterface(context.Background(), iface,
							&nodes.NetworkInterfaceCreateUpdateRequestBody{
								Iface:    iface,
								Type:     "bridge",
								Comments: new(comment),
							})
						require.NoError(t, err)
					},
					RefreshState:       true,
					ExpectNonEmptyPlan: true,
					Check:              resource.TestCheckResourceAttr(address, "comment", comment),
				},
				{
					PreConfig: func() { proxy.dropFromList.Store(false) },
					Config:    config,
					Check:     resource.TestCheckNoResourceAttr(address, "comment"),
				},
			},
		})
	})

	t.Run("lookup fails", func(t *testing.T) {
		cleanupLeftoverInterface(t, te, iface)

		proxy := newInterfaceReadProxy(t, iface)
		config := te.RenderConfig(tmpl, test.WithInsecureEndpoint(proxy.url))

		resource.Test(t, resource.TestCase{
			ProtoV6ProviderFactories: te.AccProviders,
			Steps: []resource.TestStep{
				{Config: config},
				{
					PreConfig: func() {
						proxy.dropFromList.Store(true)
						proxy.denyLookup.Store(true)
					},
					RefreshState: true,
					ExpectError:  regexp.MustCompile(`Unable to Read`),
				},
				{
					PreConfig: func() {
						proxy.dropFromList.Store(false)
						proxy.denyLookup.Store(false)
					},
					RefreshState: true,
					Check:        checkResourceInState(address, true),
				},
			},
		})
	})

	t.Run("lookup confirms absence", func(t *testing.T) {
		cleanupLeftoverInterface(t, te, iface)

		resource.Test(t, resource.TestCase{
			ProtoV6ProviderFactories: te.AccProviders,
			Steps: []resource.TestStep{
				{Config: te.RenderConfig(tmpl)},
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
	})
}

// TestAccResourceLinuxBridgeLimitedToken manages a bridge with tokens PVE itself hides it from: the node list
// drops a bridge the caller has neither SDN.Audit nor SDN.Use on, and the bridge's own GET needs Sys.Audit.
func TestAccResourceLinuxBridgeLimitedToken(t *testing.T) {
	te := test.InitEnvironment(t)
	ctx := context.Background()

	const address = "proxmox_network_linux_bridge.test_limited_token"

	newToken := func(t *testing.T, aclPath, role string) string {
		t.Helper()

		userID := test.SafeResourceName("bridge-ro") + "@pve"
		tokenName := "limited"

		require.NoError(t, te.AccessClient().CreateUser(ctx, &access.UserCreateRequestBody{ID: userID}))

		t.Cleanup(func() {
			_ = te.AccessClient().DeleteUserToken(context.Background(), userID, tokenName)
			_ = te.AccessClient().DeleteUser(context.Background(), userID)
		})

		token, err := te.AccessClient().CreateUserToken(ctx, userID, tokenName, &access.UserTokenCreateRequestBody{
			PrivSeparate: proxmoxtypes.CustomBool(true).Pointer(),
		})
		require.NoError(t, err)

		if aclPath != "" {
			require.NoError(t, te.AccessClient().UpdateACL(ctx, &access.ACLUpdateRequestBody{
				Path:   aclPath,
				Roles:  []string{role},
				Tokens: []string{userID + "!" + tokenName},
				Users:  []string{userID},
			}))
		}

		return token
	}

	bridgeConfig := func(iface, extra string) string {
		return fmt.Sprintf(`
		resource "proxmox_network_linux_bridge" "test_limited_token" {
			name           = "%s"
			node_name      = "{{.NodeName}}"
			timeout_reload = 60
			%s
		}
		`, iface, extra)
	}

	t.Run("token without SDN.Audit keeps the bridge", func(t *testing.T) {
		iface := fmt.Sprintf("vmbr%d", gofakeit.Number(10, 9999))
		cleanupLeftoverInterface(t, te, iface)

		// PVEAuditor on /nodes grants Sys.Audit there and nothing under /sdn.
		token := newToken(t, "/nodes", "PVEAuditor")
		config := bridgeConfig(iface, "")

		resource.Test(t, resource.TestCase{
			ProtoV6ProviderFactories: te.AccProviders,
			Steps: []resource.TestStep{
				{Config: te.RenderConfig(config)},
				{
					Config: te.RenderConfig(config, test.WithAPITokenValue(token)),
					Check:  checkResourceInState(address, true),
				},
				{Config: te.RenderConfig(config)},
			},
		})
	})

	t.Run("token without Sys.Audit reports the failed lookup", func(t *testing.T) {
		iface := fmt.Sprintf("vmbr%d", gofakeit.Number(10, 9999))
		cleanupLeftoverInterface(t, te, iface)

		token := newToken(t, "", "")
		config := bridgeConfig(iface, "")

		resource.Test(t, resource.TestCase{
			ProtoV6ProviderFactories: te.AccProviders,
			Steps: []resource.TestStep{
				{Config: te.RenderConfig(config)},
				{
					Config:      te.RenderConfig(config, test.WithAPITokenValue(token)),
					ExpectError: regexp.MustCompile(`Unable to Read`),
				},
				{Config: te.RenderConfig(config)},
			},
		})
	})

	t.Run("token without SDN.Audit updates the bridge", func(t *testing.T) {
		iface := fmt.Sprintf("vmbr%d", gofakeit.Number(10, 9999))
		cleanupLeftoverInterface(t, te, iface)

		// Enough to change and read the bridge, with nothing under /sdn.
		role := test.SafeResourceName("bridge-rw")

		require.NoError(t, te.AccessClient().CreateRole(ctx, &access.RoleCreateRequestBody{
			ID:         role,
			Privileges: proxmoxtypes.CustomPrivileges{"Sys.Audit", "Sys.Modify"},
		}))

		t.Cleanup(func() { _ = te.AccessClient().DeleteRole(context.Background(), role) })

		token := newToken(t, "/nodes", role)
		updated := bridgeConfig(iface, `comment = "updated"`)

		resource.Test(t, resource.TestCase{
			ProtoV6ProviderFactories: te.AccProviders,
			Steps: []resource.TestStep{
				{Config: te.RenderConfig(bridgeConfig(iface, ""))},
				{
					Config: te.RenderConfig(updated, test.WithAPITokenValue(token)),
					Check: resource.ComposeTestCheckFunc(
						resource.TestCheckResourceAttr(address, "comment", "updated"),
						// The update must be reloaded, not left staged behind a failed read-back.
						checkNodePendingChanges(te, false),
					),
				},
				{Config: te.RenderConfig(updated)},
			},
		})
	})
}
