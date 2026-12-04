//go:build acceptance || all

//testacc:tier=light
//testacc:resource=options

/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package options_test

import (
	"context"
	"fmt"
	"testing"

	goversion "github.com/hashicorp/go-version"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/stretchr/testify/require"

	"github.com/bpg/terraform-provider-proxmox/fwprovider/test"
	"github.com/bpg/terraform-provider-proxmox/proxmox/cluster"
	"github.com/bpg/terraform-provider-proxmox/proxmox/version"
	"github.com/bpg/terraform-provider-proxmox/utils"
)

const accTestClusterOptionsName = "proxmox_cluster_options.test_options"

func TestAccResourceClusterOptions(t *testing.T) {
	if utils.GetAnyStringEnv("TF_ACC") == "" {
		t.Skip("Acceptance tests are disabled")
	}

	t.Parallel()

	te := test.InitEnvironment(t)

	// Steps that set next-id unique or enforce need PVE 9.3+ (pve-cluster 9.1.10+). PreConfig runs before SkipFunc, so
	// PreConfig must check this too.
	skipNextIDFlags := !supportsNextIDFlags(t, te)
	skipNextIDFlagsFunc := func() (bool, error) { return skipNextIDFlags, nil }

	resource.Test(
		t, resource.TestCase{
			ProtoV6ProviderFactories: te.AccProviders,
			Steps: []resource.TestStep{
				// Create and Read testing
				{
					Config: testAccResourceClusterOptionsCreatedConfig(),
					Check:  testAccResourceClusterOptionsCreatedCheck(),
				},
				// ImportState testing
				{
					ResourceName:      accTestClusterOptionsName,
					ImportState:       true,
					ImportStateVerify: true,
				},
				// Update to the dynamic CRS scheduler; requires PVE 9.2+ (pve-ha-manager 5.2+)
				{
					Config: testAccResourceClusterOptionsCrsDynamicConfig(),
					Check:  testAccResourceClusterOptionsCrsDynamicCheck(),
				},
				// ImportState testing with dynamic CRS options
				{
					ResourceName:      accTestClusterOptionsName,
					ImportState:       true,
					ImportStateVerify: true,
				},
				// Update testing
				{
					Config: testAccResourceClusterOptionsUpdatedConfig(),
					Check:  testAccResourceClusterOptionsUpdatedCheck(),
				},
				// next-id unique and enforce. The two are never enabled together and the range stays wide, so guests
				// created by tests running in parallel are not rejected.
				{
					SkipFunc: skipNextIDFlagsFunc,
					Config:   testAccResourceClusterOptionsNextIDConfig("pl", "unique = true"),
					Check: resource.ComposeTestCheckFunc(
						resource.TestCheckResourceAttr(accTestClusterOptionsName, "next_id.unique", "true"),
						resource.TestCheckNoResourceAttr(accTestClusterOptionsName, "next_id.enforce"),
						testAccCheckClusterOptionsNextIDFlags(te, new(true), nil),
					),
				},
				// Changing an unrelated option must not drop unique from the next-id property string
				{
					SkipFunc: skipNextIDFlagsFunc,
					Config:   testAccResourceClusterOptionsNextIDConfig("de", "unique = true"),
					Check: resource.ComposeTestCheckFunc(
						resource.TestCheckResourceAttr(accTestClusterOptionsName, "keyboard", "de"),
						testAccCheckClusterOptionsNextIDFlags(te, new(true), nil),
					),
				},
				{
					SkipFunc: skipNextIDFlagsFunc,
					Config:   testAccResourceClusterOptionsNextIDConfig("de", "unique = false\n enforce = true"),
					Check: resource.ComposeTestCheckFunc(
						resource.TestCheckResourceAttr(accTestClusterOptionsName, "next_id.unique", "false"),
						resource.TestCheckResourceAttr(accTestClusterOptionsName, "next_id.enforce", "true"),
						testAccCheckClusterOptionsNextIDFlags(te, new(false), new(true)),
					),
				},
				{
					SkipFunc:          skipNextIDFlagsFunc,
					ResourceName:      accTestClusterOptionsName,
					ImportState:       true,
					ImportStateVerify: true,
				},
				// unique set outside Terraform must be read back, and show up as drift
				{
					SkipFunc: skipNextIDFlagsFunc,
					PreConfig: func() {
						if skipNextIDFlags {
							return
						}

						err := te.ClusterClient().CreateUpdateOptions(t.Context(), &cluster.OptionsRequestData{
							NextID: new("lower=100,upper=999999999,unique=1"),
						})
						require.NoError(t, err)
					},
					RefreshState:       true,
					ExpectNonEmptyPlan: true,
					Check: resource.ComposeTestCheckFunc(
						resource.TestCheckResourceAttr(accTestClusterOptionsName, "next_id.unique", "true"),
						resource.TestCheckNoResourceAttr(accTestClusterOptionsName, "next_id.enforce"),
					),
				},
				// Applying a configuration that leaves unique unset removes it
				{
					SkipFunc: skipNextIDFlagsFunc,
					Config:   testAccResourceClusterOptionsNextIDConfig("de", ""),
					Check: resource.ComposeTestCheckFunc(
						resource.TestCheckNoResourceAttr(accTestClusterOptionsName, "next_id.unique"),
						resource.TestCheckNoResourceAttr(accTestClusterOptionsName, "next_id.enforce"),
						testAccCheckClusterOptionsNextIDFlags(te, nil, nil),
					),
				},
				// unique without a range; Proxmox VE must not report default boundaries back
				{
					SkipFunc: skipNextIDFlagsFunc,
					Config: `
  resource "proxmox_cluster_options" "test_options" {
    next_id = {
      unique = true
    }
  }
	`,
					Check: resource.ComposeTestCheckFunc(
						resource.TestCheckResourceAttr(accTestClusterOptionsName, "next_id.unique", "true"),
						resource.TestCheckNoResourceAttr(accTestClusterOptionsName, "next_id.lower"),
						resource.TestCheckNoResourceAttr(accTestClusterOptionsName, "next_id.upper"),
						testAccCheckClusterOptionsNextIDFlags(te, new(true), nil),
					),
				},
				{
					SkipFunc:          skipNextIDFlagsFunc,
					ResourceName:      accTestClusterOptionsName,
					ImportState:       true,
					ImportStateVerify: true,
				},
			},
		},
	)
}

func testAccResourceClusterOptionsCreatedConfig() string {
	return fmt.Sprintf(
		`
	resource "proxmox_cluster_options" "test_options" {
		bandwidth_limit_default   = 666666
		bandwidth_limit_migration = 555554
		console                   = "html5"
		crs_ha                    = "static"
		email_from                = "example@example.com"
		ha_shutdown_policy        = "freeze"
		http_proxy                = "http://example.com"
		keyboard                  = "pl"
		language                  = "en"
		max_workers               = 5
		migration_cidr            = "10.0.0.0/8"
		migration_type            = "secure"
    bandwidth_limit_restore   = 777777
		next_id = {
		  lower = %d
			upper = %d
		}
		notify = {
      ha_fencing_mode            = "never"
      ha_fencing_target          = "default-matcher"
      package_updates            = "always"
      package_updates_target     = "default-matcher"
      replication        = "always"
      replication_target = "default-matcher"
    }
	}
	`,
		100,
		999999999,
	)
}

func testAccResourceClusterOptionsCreatedCheck() resource.TestCheckFunc {
	return resource.ComposeTestCheckFunc(
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "bandwidth_limit_default", "666666"),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "bandwidth_limit_migration", "555554"),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "bandwidth_limit_restore", "777777"),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "console", "html5"),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "crs_ha", "static"),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "email_from", "example@example.com"),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "ha_shutdown_policy", "freeze"),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "http_proxy", "http://example.com"),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "id", "cluster"),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "keyboard", "pl"),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "language", "en"),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "max_workers", "5"),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "migration_cidr", "10.0.0.0/8"),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "migration_type", "secure"),
		resource.TestCheckResourceAttr(
			accTestClusterOptionsName,
			"next_id.lower",
			fmt.Sprintf("%d", 100),
		),
		resource.TestCheckResourceAttr(
			accTestClusterOptionsName,
			"next_id.upper",
			fmt.Sprintf("%d", 999999999),
		),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "notify.ha_fencing_mode", "never"),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "notify.ha_fencing_target", "default-matcher"),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "notify.package_updates", "always"),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "notify.package_updates_target", "default-matcher"),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "notify.replication", "always"),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "notify.replication_target", "default-matcher"),
		resource.TestCheckNoResourceAttr(accTestClusterOptionsName, "bandwidth_limit_move"),
	)
}

func testAccResourceClusterOptionsCrsDynamicConfig() string {
	return `
  resource "proxmox_cluster_options" "test_options" {
    crs_ha                              = "dynamic"
    crs_ha_rebalance_on_start           = true
    crs_ha_auto_rebalance               = true
    crs_ha_auto_rebalance_hold_duration = 5
    crs_ha_auto_rebalance_margin        = 15
    crs_ha_auto_rebalance_method        = "topsis"
    crs_ha_auto_rebalance_threshold     = 40
  }
	`
}

func testAccResourceClusterOptionsCrsDynamicCheck() resource.TestCheckFunc {
	return resource.ComposeTestCheckFunc(
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "id", "cluster"),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "crs_ha", "dynamic"),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "crs_ha_rebalance_on_start", "true"),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "crs_ha_auto_rebalance", "true"),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "crs_ha_auto_rebalance_hold_duration", "5"),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "crs_ha_auto_rebalance_margin", "15"),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "crs_ha_auto_rebalance_method", "topsis"),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "crs_ha_auto_rebalance_threshold", "40"),
	)
}

func testAccResourceClusterOptionsUpdatedConfig() string {
	return `
  resource "proxmox_cluster_options" "test_options" {
    bandwidth_limit_clone     = 0
    bandwidth_limit_default   = 333333
    bandwidth_limit_migration = 111111
    email_from                = "ged@gont.earthsea"
    language                  = "en"
    migration_cidr            = "10.0.0.1/8"
    migration_type            = "secure"
		next_id = {
		  lower = 555
			upper = 666
		}
    notify = {
      ha_fencing_mode        = "always"
      ha_fencing_target      = "custom-matcher"
      package_updates        = "auto"
      package_updates_target = "custom-matcher"
      replication            = "never"
      replication_target     = "custom-matcher"
    }
  }
	`
}

func testAccResourceClusterOptionsUpdatedCheck() resource.TestCheckFunc {
	return resource.ComposeTestCheckFunc(
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "bandwidth_limit_clone", "0"),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "bandwidth_limit_default", "333333"),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "bandwidth_limit_migration", "111111"),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "email_from", "ged@gont.earthsea"),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "id", "cluster"),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "language", "en"),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "migration_cidr", "10.0.0.1/8"),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "migration_type", "secure"),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "next_id.lower", "555"),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "next_id.upper", "666"),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "notify.ha_fencing_mode", "always"),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "notify.ha_fencing_target", "custom-matcher"),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "notify.package_updates", "auto"),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "notify.package_updates_target", "custom-matcher"),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "notify.replication", "never"),
		resource.TestCheckResourceAttr(accTestClusterOptionsName, "notify.replication_target", "custom-matcher"),
		resource.TestCheckNoResourceAttr(accTestClusterOptionsName, "bandwidth_limit_move"),
		resource.TestCheckNoResourceAttr(accTestClusterOptionsName, "bandwidth_limit_restore"),
		resource.TestCheckNoResourceAttr(accTestClusterOptionsName, "console"),
		resource.TestCheckNoResourceAttr(accTestClusterOptionsName, "crs_ha"),
		resource.TestCheckNoResourceAttr(accTestClusterOptionsName, "crs_ha_rebalance_on_start"),
		resource.TestCheckNoResourceAttr(accTestClusterOptionsName, "crs_ha_auto_rebalance"),
		resource.TestCheckNoResourceAttr(accTestClusterOptionsName, "crs_ha_auto_rebalance_hold_duration"),
		resource.TestCheckNoResourceAttr(accTestClusterOptionsName, "crs_ha_auto_rebalance_margin"),
		resource.TestCheckNoResourceAttr(accTestClusterOptionsName, "crs_ha_auto_rebalance_method"),
		resource.TestCheckNoResourceAttr(accTestClusterOptionsName, "crs_ha_auto_rebalance_threshold"),
		resource.TestCheckNoResourceAttr(accTestClusterOptionsName, "ha_shutdown_policy"),
		resource.TestCheckNoResourceAttr(accTestClusterOptionsName, "http_proxy"),
		resource.TestCheckNoResourceAttr(accTestClusterOptionsName, "keyboard"),
		resource.TestCheckNoResourceAttr(accTestClusterOptionsName, "max_workers"),
	)
}

func testAccResourceClusterOptionsNextIDConfig(keyboard, nextIDFlags string) string {
	return fmt.Sprintf(`
  resource "proxmox_cluster_options" "test_options" {
    keyboard = %q
    next_id = {
      lower = 100
      upper = 999999999
      %s
    }
  }
	`, keyboard, nextIDFlags)
}

// supportsNextIDFlags reports whether the Proxmox VE under test knows the next-id unique and enforce subproperties.
func supportsNextIDFlags(t *testing.T, te *test.Environment) bool {
	t.Helper()

	ver, err := (&version.Client{Client: te.Client()}).Version(t.Context())
	require.NoError(t, err)

	return !ver.Version.LessThan(goversion.Must(goversion.NewVersion("9.3.0")))
}

// testAccCheckClusterOptionsNextIDFlags checks the next-id flags stored by Proxmox VE, independently of Terraform
// state. A nil expectation means the flag must be absent from the property string.
func testAccCheckClusterOptionsNextIDFlags(te *test.Environment, wantUnique, wantEnforce *bool) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		opts, err := te.ClusterClient().GetOptions(context.Background())
		if err != nil {
			return fmt.Errorf("failed to get cluster options: %w", err)
		}

		if opts.NextID == nil {
			return fmt.Errorf("next-id is not set")
		}

		for _, flag := range []struct {
			name string
			got  *bool
			want *bool
		}{
			{"unique", opts.NextID.Unique.PointerBool(), wantUnique},
			{"enforce", opts.NextID.Enforce.PointerBool(), wantEnforce},
		} {
			switch {
			case flag.want == nil && flag.got != nil:
				return fmt.Errorf("next-id %s: expected absent, got %t", flag.name, *flag.got)
			case flag.want != nil && flag.got == nil:
				return fmt.Errorf("next-id %s: expected %t, got absent", flag.name, *flag.want)
			case flag.want != nil && *flag.want != *flag.got:
				return fmt.Errorf("next-id %s: expected %t, got %t", flag.name, *flag.want, *flag.got)
			}
		}

		return nil
	}
}
