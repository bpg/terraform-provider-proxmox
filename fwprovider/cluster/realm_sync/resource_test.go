//go:build acceptance || all

//testacc:tier=light
//testacc:resource=cluster

/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package realm_sync_test

import (
	"context"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/stretchr/testify/require"

	"github.com/bpg/terraform-provider-proxmox/fwprovider/test"
)

// realmSyncJobTestLDAPRealm renders an LDAP realm used as the synchronization source for the
// realm sync job under test. The server address is a placeholder: PVE stores the realm
// configuration without contacting the server, so the job can be created and managed.
func realmSyncJobTestLDAPRealm(name string) string {
	return `
resource "proxmox_realm_ldap" "test" {
  realm     = "` + name + `"
  server1   = "ldap.example.com"
  base_dn   = "dc=example,dc=com"
  user_attr = "uid"
}
`
}

func TestAccResourceRealmSyncJob(t *testing.T) {
	t.Parallel()

	te := test.InitEnvironment(t)

	tests := []struct {
		name  string
		steps []resource.TestStep
	}{
		{"create and update realm sync job", []resource.TestStep{
			{
				Config: te.RenderConfig(realmSyncJobTestLDAPRealm("acc-rsj-realm") + `
				resource "proxmox_realm_sync_job" "test" {
					id             = "acc-rsj"
					realm          = proxmox_realm_ldap.test.realm
					schedule       = "*-*-* 02:00"
					scope          = "both"
					remove_vanished = "entry"
					comment        = "managed by terraform"
				}`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("proxmox_realm_sync_job.test", "id", "acc-rsj"),
					resource.TestCheckResourceAttr("proxmox_realm_sync_job.test", "schedule", "*-*-* 02:00"),
					resource.TestCheckResourceAttr("proxmox_realm_sync_job.test", "scope", "both"),
					resource.TestCheckResourceAttr("proxmox_realm_sync_job.test", "remove_vanished", "entry"),
					resource.TestCheckResourceAttr("proxmox_realm_sync_job.test", "comment", "managed by terraform"),
				),
			},
			{
				Config: te.RenderConfig(realmSyncJobTestLDAPRealm("acc-rsj-realm") + `
				resource "proxmox_realm_sync_job" "test" {
					id             = "acc-rsj"
					realm          = proxmox_realm_ldap.test.realm
					schedule       = "*-*-* 03:00"
					scope          = "users"
					remove_vanished = "acl;entry"
					enabled        = false
					comment        = "updated by terraform"
				}`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("proxmox_realm_sync_job.test", "id", "acc-rsj"),
					resource.TestCheckResourceAttr("proxmox_realm_sync_job.test", "schedule", "*-*-* 03:00"),
					resource.TestCheckResourceAttr("proxmox_realm_sync_job.test", "scope", "users"),
					resource.TestCheckResourceAttr("proxmox_realm_sync_job.test", "remove_vanished", "acl;entry"),
					resource.TestCheckResourceAttr("proxmox_realm_sync_job.test", "enabled", "false"),
					resource.TestCheckResourceAttr("proxmox_realm_sync_job.test", "comment", "updated by terraform"),
				),
			},
			{
				// Import round-trips the full configuration while optional fields are set.
				ResourceName:      "proxmox_realm_sync_job.test",
				ImportStateId:     "acc-rsj",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// Dropping optional attributes must clear them on the server via the API
				// "delete" parameter, not leave them stale.
				Config: te.RenderConfig(realmSyncJobTestLDAPRealm("acc-rsj-realm") + `
				resource "proxmox_realm_sync_job" "test" {
					id       = "acc-rsj"
					realm    = proxmox_realm_ldap.test.realm
					schedule = "*-*-* 03:00"
					scope    = "users"
				}`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr("proxmox_realm_sync_job.test", "remove_vanished"),
					resource.TestCheckNoResourceAttr("proxmox_realm_sync_job.test", "comment"),
				),
			},
		}},
		{"create with minimal attributes applies defaults", []resource.TestStep{
			{
				Config: te.RenderConfig(realmSyncJobTestLDAPRealm("acc-rsj-min-realm") + `
				resource "proxmox_realm_sync_job" "test_minimal" {
					id       = "acc-rsj-min"
					realm    = proxmox_realm_ldap.test.realm
					schedule = "sun 01:00"
					scope    = "users"
				}`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("proxmox_realm_sync_job.test_minimal", "id", "acc-rsj-min"),
					// enable_new and enabled default to true, matching the PVE default.
					resource.TestCheckResourceAttr("proxmox_realm_sync_job.test_minimal", "enable_new", "true"),
					resource.TestCheckResourceAttr("proxmox_realm_sync_job.test_minimal", "enabled", "true"),
				),
			},
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resource.ParallelTest(t, resource.TestCase{
				ProtoV6ProviderFactories: te.AccProviders,
				Steps:                    tt.steps,
			})
		})
	}
}

// TestAccResourceRealmSyncJobInvalidScope checks that an invalid scope is rejected at plan time.
func TestAccResourceRealmSyncJobInvalidScope(t *testing.T) {
	t.Parallel()

	te := test.InitEnvironment(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(realmSyncJobTestLDAPRealm("acc-rsj-bad-realm") + `
				resource "proxmox_realm_sync_job" "test" {
					id       = "acc-rsj-bad"
					realm    = proxmox_realm_ldap.test.realm
					schedule = "*-*-* 02:00"
					scope    = "bogus"
				}`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile("scope"),
			},
		},
	})
}

// TestAccResourceRealmSyncJobDeletedOutside checks that a realm sync job removed outside
// Terraform is dropped from state and planned for creation, instead of failing the refresh.
func TestAccResourceRealmSyncJobDeletedOutside(t *testing.T) {
	t.Parallel()

	te := test.InitEnvironment(t)

	config := te.RenderConfig(realmSyncJobTestLDAPRealm("acc-rsj-gone-realm") + `
	resource "proxmox_realm_sync_job" "test_gone" {
		id       = "acc-rsj-gone"
		realm    = proxmox_realm_ldap.test.realm
		schedule = "*-*-* 04:00"
		scope    = "users"
	}`)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: config,
			},
			{
				PreConfig: func() {
					err := te.ClusterClient().RealmSyncJobs().Delete(context.Background(), "acc-rsj-gone")
					require.NoError(t, err)
				},
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("proxmox_realm_sync_job.test_gone", plancheck.ResourceActionCreate),
					},
				},
				Check: resource.TestCheckResourceAttr("proxmox_realm_sync_job.test_gone", "id", "acc-rsj-gone"),
			},
			{
				Config: config,
				Check: func(*terraform.State) error {
					return te.ClusterClient().RealmSyncJobs().Delete(context.Background(), "acc-rsj-gone")
				},
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

// TestAccResourceRealmSyncJobImportNonExistent checks that importing a missing job fails with a
// clear error instead of silently succeeding.
func TestAccResourceRealmSyncJobImportNonExistent(t *testing.T) {
	t.Parallel()

	te := test.InitEnvironment(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(realmSyncJobTestLDAPRealm("acc-rsj-missing-realm") + `
				resource "proxmox_realm_sync_job" "test_missing" {
					id       = "acc-rsj-missing"
					realm    = proxmox_realm_ldap.test.realm
					schedule = "*-*-* 04:00"
					scope    = "users"
				}`),
				ResourceName:  "proxmox_realm_sync_job.test_missing",
				ImportState:   true,
				ImportStateId: "acc-rsj-missing",
				ExpectError:   regexp.MustCompile(`Realm Sync Job Not Found`),
			},
		},
	})
}

func TestAccDataSourceRealmSyncJobs(t *testing.T) {
	t.Parallel()

	te := test.InitEnvironment(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(realmSyncJobTestLDAPRealm("acc-rsj-ds-realm") + `
				resource "proxmox_realm_sync_job" "test_ds" {
					id       = "acc-rsj-ds"
					realm    = proxmox_realm_ldap.test.realm
					schedule = "*-*-* 05:00"
					scope    = "users"
					comment  = "managed by terraform"
				}

				data "proxmox_realm_sync_jobs" "all" {
					depends_on = [proxmox_realm_sync_job.test_ds]
				}`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("data.proxmox_realm_sync_jobs.all", "jobs.#"),
					// The data source returns every job in the cluster, so pin on `id` too.
					resource.TestCheckTypeSetElemNestedAttrs("data.proxmox_realm_sync_jobs.all", "jobs.*",
						map[string]string{
							"id":      "acc-rsj-ds",
							"comment": "managed by terraform",
						}),
				),
			},
		},
	})
}
