//go:build acceptance || all

//testacc:tier=light
//testacc:resource=access

/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package access_test

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"

	"github.com/bpg/terraform-provider-proxmox/fwprovider/test"
)

func TestAccRealmSync(t *testing.T) {
	t.Parallel()

	te := test.InitEnvironment(t)

	tests := []struct {
		name  string
		steps func(realm string) []resource.TestStep
	}{
		{
			name: "remove_vanished lifecycle",
			steps: func(realm string) []resource.TestStep {
				return []resource.TestStep{
					{
						Config: te.RenderConfig(testAccRealmLDAPWithSyncConfig(realm, "proxmox_realm_sync", "")),
						Check: resource.ComposeTestCheckFunc(
							test.ResourceAttributes("proxmox_realm_sync.sync", map[string]string{
								"realm":   realm,
								"scope":   "users",
								"dry_run": "true",
							}),
							test.NoResourceAttributesSet("proxmox_realm_sync.sync", []string{"remove_vanished.#"}),
						),
					},
					{
						Config: te.RenderConfig(testAccRealmLDAPWithSyncConfig(realm, "proxmox_realm_sync", "remove_vanished = []")),
						Check: test.ResourceAttributes("proxmox_realm_sync.sync", map[string]string{
							"remove_vanished.#": "0",
						}),
					},
					{
						Config: te.RenderConfig(testAccRealmLDAPWithSyncConfig(realm, "proxmox_realm_sync", `remove_vanished = ["entry", "acl"]`)),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr("proxmox_realm_sync.sync", "remove_vanished.#", "2"),
							resource.TestCheckTypeSetElemAttr("proxmox_realm_sync.sync", "remove_vanished.*", "acl"),
							resource.TestCheckTypeSetElemAttr("proxmox_realm_sync.sync", "remove_vanished.*", "entry"),
						),
					},
					{
						Config: te.RenderConfig(testAccRealmLDAPWithSyncConfig(realm, "proxmox_realm_sync", `remove_vanished = ["acl", "entry"]`)),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{
								plancheck.ExpectResourceAction("proxmox_realm_sync.sync", plancheck.ResourceActionNoop),
							},
						},
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr("proxmox_realm_sync.sync", "remove_vanished.#", "2"),
							resource.TestCheckTypeSetElemAttr("proxmox_realm_sync.sync", "remove_vanished.*", "acl"),
							resource.TestCheckTypeSetElemAttr("proxmox_realm_sync.sync", "remove_vanished.*", "entry"),
						),
					},
					{
						Config: te.RenderConfig(testAccRealmLDAPWithSyncConfig(
							realm,
							"proxmox_realm_sync",
							`remove_vanished = ["acl", "properties", "entry"]`,
						)),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr("proxmox_realm_sync.sync", "remove_vanished.#", "3"),
							resource.TestCheckTypeSetElemAttr("proxmox_realm_sync.sync", "remove_vanished.*", "acl"),
							resource.TestCheckTypeSetElemAttr("proxmox_realm_sync.sync", "remove_vanished.*", "properties"),
							resource.TestCheckTypeSetElemAttr("proxmox_realm_sync.sync", "remove_vanished.*", "entry"),
						),
					},
					{
						Config: te.RenderConfig(testAccRealmLDAPWithSyncConfig(realm, "proxmox_realm_sync", "")),
						Check:  test.NoResourceAttributesSet("proxmox_realm_sync.sync", []string{"remove_vanished.#"}),
					},
				}
			},
		},
		{
			name: "move from deprecated resource name",
			steps: func(realm string) []resource.TestStep {
				return []resource.TestStep{
					{
						Config: te.RenderConfig(testAccRealmLDAPWithSyncConfig(
							realm,
							"proxmox_virtual_environment_realm_sync",
							`remove_vanished = ["acl", "entry"]`,
						)),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr("proxmox_virtual_environment_realm_sync.sync", "remove_vanished.#", "2"),
							resource.TestCheckTypeSetElemAttr("proxmox_virtual_environment_realm_sync.sync", "remove_vanished.*", "acl"),
							resource.TestCheckTypeSetElemAttr("proxmox_virtual_environment_realm_sync.sync", "remove_vanished.*", "entry"),
						),
					},
					{
						Config: te.RenderConfig(fmt.Sprintf(`
moved {
  from = proxmox_virtual_environment_realm_sync.sync
  to   = proxmox_realm_sync.sync
}

%s`, testAccRealmLDAPWithSyncConfig(realm, "proxmox_realm_sync", `remove_vanished = ["entry", "acl"]`))),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{
								plancheck.ExpectResourceAction("proxmox_realm_sync.sync", plancheck.ResourceActionNoop),
							},
						},
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr("proxmox_realm_sync.sync", "remove_vanished.#", "2"),
							resource.TestCheckTypeSetElemAttr("proxmox_realm_sync.sync", "remove_vanished.*", "acl"),
							resource.TestCheckTypeSetElemAttr("proxmox_realm_sync.sync", "remove_vanished.*", "entry"),
						),
					},
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			realm := fmt.Sprintf("%s.local", test.SafeResourceName("realm-sync"))

			resource.ParallelTest(t, resource.TestCase{
				ProtoV6ProviderFactories: te.AccProviders,
				Steps:                    tt.steps(realm),
			})
		})
	}
}

func TestAccRealmSyncValidation(t *testing.T) {
	t.Parallel()

	te := test.InitEnvironment(t)

	invalidValues := []string{
		`["invalid"]`,
	}

	steps := make([]resource.TestStep, 0, len(invalidValues))
	for _, val := range invalidValues {
		steps = append(steps, resource.TestStep{
			PlanOnly: true,
			Config: fmt.Sprintf(`
resource "proxmox_realm_sync" "sync" {
  realm           = "test-realm-sync-invalid.local"
  scope           = "users"
  remove_vanished = %s
}
`, val),
			ExpectError: regexp.MustCompile(`Invalid Attribute Value Match`),
		})
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps:                    steps,
	})
}

func testAccRealmLDAPWithSyncConfig(realm, syncResourceType, removeVanishedLine string) string {
	return fmt.Sprintf(`
resource "proxmox_realm_ldap" "test" {
  realm     = %q
  server1   = "ldap.example.com"
  base_dn   = "dc=example,dc=com"
  user_attr = "uid"
  comment   = "Test LDAP realm for sync"
}

resource %q "sync" {
  realm   = proxmox_realm_ldap.test.realm
  scope   = "users"
  dry_run = true
  %s
}
`, realm, syncResourceType, removeVanishedLine)
}
