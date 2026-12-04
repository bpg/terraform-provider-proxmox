//go:build acceptance || all

//testacc:tier=light
//testacc:resource=firewall

/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package firewall_test

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/stretchr/testify/require"

	"github.com/bpg/terraform-provider-proxmox/fwprovider/test"
	nodefirewall "github.com/bpg/terraform-provider-proxmox/proxmox/nodes/firewall"
	proxmoxtypes "github.com/bpg/terraform-provider-proxmox/proxmox/types"
)

func TestAccResourceNodeFirewallOptions(t *testing.T) {
	t.Parallel()

	te := test.InitEnvironment(t)

	// Checks tcpflags on PVE itself; nil means the option is absent from the node's firewall config.
	checkPVETCPFlags := func(want *bool) func(*terraform.State) error {
		return func(*terraform.State) error {
			opts, err := te.NodeClient().Firewall().GetNodeOptions(t.Context())
			if err != nil {
				return err
			}

			got := opts.TCPFlags.PointerBool()

			switch {
			case want == nil && got == nil:
				return nil
			case want == nil:
				return fmt.Errorf("expected tcpflags to be absent on PVE, got %t", *got)
			case got == nil:
				return fmt.Errorf("expected tcpflags=%t on PVE, got absent", *want)
			case *got != *want:
				return fmt.Errorf("expected tcpflags=%t on PVE, got %t", *want, *got)
			}

			return nil
		}
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		CheckDestroy:             checkPVETCPFlags(nil),
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`
						resource "proxmox_node_firewall" "test" {
							node_name      = "{{.NodeName}}"
						}
					`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_node_firewall.test", map[string]string{
						"enabled":                              "true",
						"log_level_in":                         "nolog",
						"log_level_out":                        "nolog",
						"log_level_forward":                    "nolog",
						"ndp":                                  "true",
						"nf_conntrack_allow_invalid":           "false",
						"nf_conntrack_max":                     "262144",
						"nf_conntrack_tcp_timeout_established": "432000",
						"nftables":                             "false",
						"nosmurfs":                             "true",
						"smurf_log_level":                      "nolog",
						"tcpflags":                             "false",
						"tcp_flags_log_level":                  "nolog",
					}),
				),
			},
			{
				PreConfig: func() {
					err := te.NodeClient().Firewall().SetNodeOptions(t.Context(), &nodefirewall.OptionsPutRequestBody{
						Delete: []string{"nf_conntrack_allow_invalid", "tcpflags"},
					})
					require.NoError(t, err)
				},
				Config: te.RenderConfig(`
						resource "proxmox_node_firewall" "test" {
							node_name      = "{{.NodeName}}"
						}
					`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("proxmox_node_firewall.test", "nf_conntrack_allow_invalid", "false"),
					resource.TestCheckResourceAttr("proxmox_node_firewall.test", "tcpflags", "false"),
				),
			},
			{
				Config: te.RenderConfig(`
						resource "proxmox_node_firewall" "test" {
							node_name                            = "{{.NodeName}}"
							enabled                              = true
							log_level_in                         = "err"
							log_level_out                        = "alert"
							log_level_forward                    = "warning"
							ndp                                  = true
							nf_conntrack_allow_invalid           = true
							nf_conntrack_max                     = 999999999
							nf_conntrack_tcp_timeout_established = 999999999
							nftables                             = true
							nosmurfs                             = true
							smurf_log_level                      = "emerg"
							tcpflags                             = true
							tcp_flags_log_level                  = "alert"
						}
					`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_node_firewall.test", map[string]string{
						"enabled":                              "true",
						"log_level_in":                         "err",
						"log_level_out":                        "alert",
						"log_level_forward":                    "warning",
						"ndp":                                  "true",
						"nf_conntrack_allow_invalid":           "true",
						"nf_conntrack_max":                     "999999999",
						"nf_conntrack_tcp_timeout_established": "999999999",
						"nftables":                             "true",
						"nosmurfs":                             "true",
						"smurf_log_level":                      "emerg",
						"tcpflags":                             "true",
						"tcp_flags_log_level":                  "alert",
					}),
					checkPVETCPFlags(new(true)),
				),
			},
			{
				// Drift: switch tcpflags off behind Terraform's back; the plan must restore it.
				PreConfig: func() {
					err := te.NodeClient().Firewall().SetNodeOptions(t.Context(), &nodefirewall.OptionsPutRequestBody{
						OptionsGetResponseData: nodefirewall.OptionsGetResponseData{TCPFlags: new(proxmoxtypes.CustomBool(false))},
					})
					require.NoError(t, err)
				},
				Config: te.RenderConfig(`
						resource "proxmox_node_firewall" "test" {
							node_name                            = "{{.NodeName}}"
							enabled                              = true
							log_level_in                         = "err"
							log_level_out                        = "alert"
							log_level_forward                    = "warning"
							ndp                                  = true
							nf_conntrack_allow_invalid           = true
							nf_conntrack_max                     = 999999999
							nf_conntrack_tcp_timeout_established = 999999999
							nftables                             = true
							nosmurfs                             = true
							smurf_log_level                      = "emerg"
							tcpflags                             = true
							tcp_flags_log_level                  = "alert"
						}
					`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("proxmox_node_firewall.test", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("proxmox_node_firewall.test", "tcpflags", "true"),
					checkPVETCPFlags(new(true)),
				),
			},
			{
				Config: te.RenderConfig(`
						resource "proxmox_node_firewall" "test" {
							node_name           = "{{.NodeName}}"
							enabled             = true
							log_level_in        = "alert"
							log_level_out       = "alert"
							log_level_forward   = "alert"
							ndp                 = true
							nftables            = true
							nosmurfs            = true
							smurf_log_level     = "alert"
							tcp_flags_log_level = "alert"
						}
					`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_node_firewall.test", map[string]string{
						"enabled":             "true",
						"log_level_in":        "alert",
						"log_level_out":       "alert",
						"log_level_forward":   "alert",
						"ndp":                 "true",
						"nftables":            "true",
						"nosmurfs":            "true",
						"smurf_log_level":     "alert",
						"tcpflags":            "false",
						"tcp_flags_log_level": "alert",
					}),
					checkPVETCPFlags(new(false)),
				),
			},
			{
				Config: te.RenderConfig(`
						resource "proxmox_node_firewall" "test" {
							node_name      = "{{.NodeName}}"
						}
					`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_node_firewall.test", map[string]string{
						"enabled":                              "true",
						"log_level_in":                         "nolog",
						"log_level_out":                        "nolog",
						"log_level_forward":                    "nolog",
						"ndp":                                  "true",
						"nf_conntrack_allow_invalid":           "false",
						"nf_conntrack_max":                     "262144",
						"nf_conntrack_tcp_timeout_established": "432000",
						"nftables":                             "false",
						"nosmurfs":                             "true",
						"smurf_log_level":                      "nolog",
						"tcpflags":                             "false",
						"tcp_flags_log_level":                  "nolog",
					}),
				),
			},
			{
				ResourceName:      "proxmox_node_firewall.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}
