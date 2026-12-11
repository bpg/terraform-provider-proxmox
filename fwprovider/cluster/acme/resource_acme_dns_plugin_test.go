//go:build acceptance || all

//testacc:tier=light
//testacc:resource=acme

/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package acme_test

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
	"github.com/stretchr/testify/require"

	"github.com/bpg/terraform-provider-proxmox/fwprovider/test"
)

func TestAccResourceACMEDNSPlugin(t *testing.T) {
	t.Parallel()

	te := test.InitEnvironment(t)
	pluginName := test.SafeResourceName("test-plugin")
	te.AddTemplateVars(map[string]interface{}{
		"PluginName": pluginName,
	})

	tests := []struct {
		name string
		step []resource.TestStep
	}{
		{"basic plugin creation", []resource.TestStep{
			{
				Config: te.RenderConfig(`
					resource "proxmox_acme_dns_plugin" "test_plugin" {
						plugin = "{{.PluginName}}"
						api = "cf"
						data = {
							"CF_API_EMAIL" = "test@example.com"
							"CF_API_KEY"   = "test-api-key"
						}
					}`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectSensitiveValue(
							"proxmox_acme_dns_plugin.test_plugin",
							tfjsonpath.New("data"),
						),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_acme_dns_plugin.test_plugin", map[string]string{
						"plugin": pluginName,
						"api":    "cf",
					}),
					test.ResourceAttributesSet("proxmox_acme_dns_plugin.test_plugin", []string{
						"digest",
					}),
				),
			},
			{
				ResourceName:                         "proxmox_acme_dns_plugin.test_plugin",
				ImportState:                          true,
				ImportStateVerify:                    true,
				ImportStateId:                        pluginName,
				ImportStateVerifyIdentifierAttribute: "plugin",
				ImportStateVerifyIgnore:              []string{"digest"}, // changes on re-read
			},
		}},
		{"plugin with validation delay", []resource.TestStep{
			{
				Config: te.RenderConfig(`
					resource "proxmox_acme_dns_plugin" "test_plugin_delay" {
						plugin = "{{.PluginName}}-delay"
						api = "cf"
						data = {
							"CF_API_EMAIL" = "test@example.com"
							"CF_API_KEY"   = "test-api-key"
						}
						validation_delay = 60
					}`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_acme_dns_plugin.test_plugin_delay", map[string]string{
						"plugin":           fmt.Sprintf("%s-delay", pluginName),
						"api":              "cf",
						"validation_delay": "60",
					}),
				),
			},
		}},
		{"plugin with disable flag", []resource.TestStep{
			{
				Config: te.RenderConfig(`
					resource "proxmox_acme_dns_plugin" "test_plugin_disabled" {
						plugin = "{{.PluginName}}-disabled"
						api = "cf"
						data = {
							"CF_API_EMAIL" = "test@example.com"
							"CF_API_KEY"   = "test-api-key"
						}
						disable = true
					}`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_acme_dns_plugin.test_plugin_disabled", map[string]string{
						"plugin":  fmt.Sprintf("%s-disabled", pluginName),
						"api":     "cf",
						"disable": "true",
					}),
				),
			},
		}},
		{"update plugin", []resource.TestStep{
			{
				Config: te.RenderConfig(`
					resource "proxmox_acme_dns_plugin" "test_plugin_update" {
						plugin = "{{.PluginName}}-update"
						api = "cf"
						data = {
							"CF_API_EMAIL" = "test@example.com"
							"CF_API_KEY"   = "test-api-key"
						}
						validation_delay = 30
					}`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_acme_dns_plugin.test_plugin_update", map[string]string{
						"validation_delay": "30",
					}),
				),
			},
			{
				Config: te.RenderConfig(`
					resource "proxmox_acme_dns_plugin" "test_plugin_update" {
						plugin = "{{.PluginName}}-update"
						api = "cf"
						data = {
							"CF_API_EMAIL" = "test@example.com"
							"CF_API_KEY"   = "test-api-key"
						}
						validation_delay = 120
					}`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_acme_dns_plugin.test_plugin_update", map[string]string{
						"validation_delay": "120",
					}),
				),
			},
		}},
		{"invalid validation delay", []resource.TestStep{
			{
				Config: te.RenderConfig(`
					resource "proxmox_acme_dns_plugin" "test_plugin_invalid" {
						plugin = "{{.PluginName}}-invalid"
						api = "cf"
						data = {
							"CF_API_EMAIL" = "test@example.com"
							"CF_API_KEY"   = "test-api-key"
						}
						validation_delay = 200000
					}`),
				ExpectError: regexp.MustCompile(`Attribute validation_delay value must be between 0 and 172800`),
			},
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resource.ParallelTest(t, resource.TestCase{
				ProtoV6ProviderFactories: te.AccProviders,
				Steps:                    tt.step,
			})
		})
	}
}

func TestAccResourceACMEDNSPluginWriteOnly(t *testing.T) {
	t.Parallel()

	te := test.InitEnvironment(t)
	pluginName := test.SafeResourceName("test-plugin-wo")
	te.AddTemplateVars(map[string]interface{}{
		"PluginName": pluginName,
	})

	tests := []struct {
		name string
		step []resource.TestStep
	}{
		{"data_wo keeps secrets out of state", []resource.TestStep{
			{
				Config: te.RenderConfig(`
					resource "proxmox_acme_dns_plugin" "test_plugin_wo" {
						plugin = "{{.PluginName}}"
						api = "cf"
						data_wo = {
							"CF_API_EMAIL" = "test@example.com"
							"CF_API_KEY"   = "test-api-key"
						}
						data_wo_version = 1
					}`),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						"proxmox_acme_dns_plugin.test_plugin_wo",
						tfjsonpath.New("data"),
						knownvalue.Null(),
					),
				},
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_acme_dns_plugin.test_plugin_wo", map[string]string{
						"plugin": pluginName,
						"api":    "cf",
					}),
					test.ResourceAttributesSet("proxmox_acme_dns_plugin.test_plugin_wo", []string{
						"digest",
					}),
					// Write-only data_wo must never be persisted to state, and the
					// data mirror must stay empty when data_wo is used.
					resource.TestCheckNoResourceAttr("proxmox_acme_dns_plugin.test_plugin_wo", "data_wo.%"),
					// Behavioral proof: the write-only value actually reached the API
					// and was stored, even though it never lands in state.
					testCheckACMEPluginDataStored(te, pluginName, map[string]string{
						"CF_API_EMAIL": "test@example.com",
						"CF_API_KEY":   "test-api-key",
					}),
				),
			},
		}},
		{"data_wo_version triggers rotation", []resource.TestStep{
			{
				Config: te.RenderConfig(`
					resource "proxmox_acme_dns_plugin" "test_plugin_rotate" {
						plugin = "{{.PluginName}}-rotate"
						api = "cf"
						data_wo = {
							"CF_API_KEY" = "old-key"
						}
						data_wo_version = 1
					}`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("proxmox_acme_dns_plugin.test_plugin_rotate", "data_wo_version", "1"),
					testCheckACMEPluginDataStored(te, fmt.Sprintf("%s-rotate", pluginName), map[string]string{
						"CF_API_KEY": "old-key",
					}),
				),
			},
			{
				// Rotate the secret: new data_wo value + bumped version. The version
				// bump is what produces a diff (write-only values are invisible to TF).
				Config: te.RenderConfig(`
					resource "proxmox_acme_dns_plugin" "test_plugin_rotate" {
						plugin = "{{.PluginName}}-rotate"
						api = "cf"
						data_wo = {
							"CF_API_KEY" = "new-key"
						}
						data_wo_version = 2
					}`),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						"proxmox_acme_dns_plugin.test_plugin_rotate",
						tfjsonpath.New("data"),
						knownvalue.Null(),
					),
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("proxmox_acme_dns_plugin.test_plugin_rotate", "data_wo_version", "2"),
					testCheckACMEPluginDataStored(te, fmt.Sprintf("%s-rotate", pluginName), map[string]string{
						"CF_API_KEY": "new-key",
					}),
				),
			},
			{
				Config: te.RenderConfig(`
					resource "proxmox_acme_dns_plugin" "test_plugin_rotate" {
						plugin = "{{.PluginName}}-rotate"
						api = "cf"
						data_wo = {
							"CF_API_KEY" = "new-key"
						}
						data_wo_version = 2
					}`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(
							"proxmox_acme_dns_plugin.test_plugin_rotate",
							plancheck.ResourceActionNoop,
						),
					},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						"proxmox_acme_dns_plugin.test_plugin_rotate",
						tfjsonpath.New("data"),
						knownvalue.Null(),
					),
				},
			},
		}},
		{"removing data_wo deletes data from PVE", []resource.TestStep{
			{
				Config: te.RenderConfig(`
					resource "proxmox_acme_dns_plugin" "test_plugin_remove" {
						plugin = "{{.PluginName}}-remove"
						api = "cf"
						data_wo = {
							"CF_API_KEY" = "remove-me"
						}
						data_wo_version = 1
					}`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("proxmox_acme_dns_plugin.test_plugin_remove", "data_wo_version", "1"),
					testCheckACMEPluginDataStored(te, fmt.Sprintf("%s-remove", pluginName), map[string]string{
						"CF_API_KEY": "remove-me",
					}),
				),
			},
			{
				Config: te.RenderConfig(`
					resource "proxmox_acme_dns_plugin" "test_plugin_remove" {
						plugin = "{{.PluginName}}-remove"
						api = "cf"
					}`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr("proxmox_acme_dns_plugin.test_plugin_remove", "data_wo_version"),
					testCheckACMEPluginDataEmpty(te, fmt.Sprintf("%s-remove", pluginName)),
				),
			},
		}},
		{"data_wo_version requires data_wo", []resource.TestStep{
			{
				Config: te.RenderConfig(`
					resource "proxmox_acme_dns_plugin" "test_plugin_noversion" {
						plugin = "{{.PluginName}}-noversion"
						api = "cf"
						data_wo_version = 1
					}`),
				ExpectError: regexp.MustCompile(`Attribute "data_wo" must be specified when "data_wo_version" is specified`),
			},
		}},
		{"data_wo requires data_wo_version", []resource.TestStep{
			{
				Config: te.RenderConfig(`
					resource "proxmox_acme_dns_plugin" "test_plugin_noversion" {
						plugin = "{{.PluginName}}-noversion"
						api = "cf"
						data_wo = {
							"CF_API_KEY" = "test-api-key"
						}
					}`),
				ExpectError: regexp.MustCompile(`These attributes must be configured together: \[data_wo,data_wo_version\]`),
			},
		}},
		{"data and data_wo are mutually exclusive", []resource.TestStep{
			{
				Config: te.RenderConfig(`
					resource "proxmox_acme_dns_plugin" "test_plugin_conflict" {
						plugin = "{{.PluginName}}-conflict"
						api = "cf"
						data = {
							"CF_API_KEY" = "test-api-key"
						}
						data_wo = {
							"CF_API_KEY" = "test-api-key"
						}
						data_wo_version = 1
					}`),
				ExpectError: regexp.MustCompile(`These attributes cannot be configured together: \[data,data_wo\]`),
			},
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resource.ParallelTest(t, resource.TestCase{
				// Write-only attributes require Terraform 1.11+.
				TerraformVersionChecks: []tfversion.TerraformVersionCheck{
					tfversion.SkipBelow(tfversion.Version1_11_0),
				},
				ProtoV6ProviderFactories: te.AccProviders,
				Steps:                    tt.step,
			})
		})
	}
}

// TestAccResourceACMEDNSPluginDeletedOutside checks that a plugin removed outside Terraform is
// dropped from state and planned for creation, instead of failing the refresh.
func TestAccResourceACMEDNSPluginDeletedOutside(t *testing.T) {
	t.Parallel()

	te := test.InitEnvironment(t)
	pluginName := test.SafeResourceName("test-plugin-gone")
	te.AddTemplateVars(map[string]any{
		"PluginName": pluginName,
	})

	config := te.RenderConfig(`
		resource "proxmox_acme_dns_plugin" "test_plugin_gone" {
			plugin = "{{.PluginName}}"
			api    = "cf"
			data = {
				"CF_API_EMAIL" = "test@example.com"
				"CF_API_KEY"   = "test-api-key"
			}
		}`)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: config,
			},
			{
				PreConfig: func() {
					err := te.ClusterClient().ACME().Plugins().Delete(context.Background(), pluginName)
					require.NoError(t, err)
				},
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(
							"proxmox_acme_dns_plugin.test_plugin_gone",
							plancheck.ResourceActionCreate,
						),
					},
				},
				Check: test.ResourceAttributes("proxmox_acme_dns_plugin.test_plugin_gone", map[string]string{
					"plugin": pluginName,
				}),
			},
		},
	})
}

// testCheckACMEPluginDataStored verifies, via a direct API read, that the plugin's
// DNS data matches want. Used to prove write-only data_wo reaches the API even
// though it is absent from Terraform state.
func testCheckACMEPluginDataStored(te *test.Environment, pluginID string, want map[string]string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		plugin, err := te.ClusterClient().ACME().Plugins().Get(context.Background(), pluginID)
		if err != nil {
			return fmt.Errorf("reading ACME plugin %q: %w", pluginID, err)
		}

		if plugin.Data == nil {
			return fmt.Errorf("ACME plugin %q has no data; write-only data_wo was not stored", pluginID)
		}

		for k, v := range want {
			if got := (*plugin.Data)[k]; got != v {
				return fmt.Errorf("ACME plugin %q data[%q] = %q, want %q", pluginID, k, got, v)
			}
		}

		return nil
	}
}

// testCheckACMEPluginDataEmpty verifies, via a direct API read, that the plugin has no
// DNS data configured. Used to prove that removing data_wo sends delete=data.
func testCheckACMEPluginDataEmpty(te *test.Environment, pluginID string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		plugin, err := te.ClusterClient().ACME().Plugins().Get(context.Background(), pluginID)
		if err != nil {
			return fmt.Errorf("reading ACME plugin %q: %w", pluginID, err)
		}

		if plugin.Data != nil && len(*plugin.Data) > 0 {
			return fmt.Errorf("data still present on PVE after removing data_wo: %v", *plugin.Data)
		}

		return nil
	}
}
