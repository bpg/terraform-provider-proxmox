//go:build acceptance || all

//testacc:tier=heavy
//testacc:resource=sdn

/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package firewall_test

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/stretchr/testify/require"

	"github.com/bpg/terraform-provider-proxmox/fwprovider/test"
	fw "github.com/bpg/terraform-provider-proxmox/proxmox/cluster/sdn/vnets/firewall"
	"github.com/bpg/terraform-provider-proxmox/proxmox/types"
)

func TestAccResourceSDNVNetFirewallOptions(t *testing.T) {
	te := test.InitEnvironment(t)
	const address = "proxmox_sdn_vnet_firewall_options.example"
	const base = `resource "proxmox_sdn_applier" "finalizer" {}

resource "proxmox_sdn_zone_simple" "example" {
  id         = "fwzone"
  depends_on = [proxmox_sdn_applier.finalizer]
}

resource "proxmox_sdn_vnet" "example" {
  id   = "fwnet"
  zone = proxmox_sdn_zone_simple.example.id
}

resource "proxmox_sdn_applier" "example" {
  lifecycle {
    replace_triggered_by = [proxmox_sdn_zone_simple.example, proxmox_sdn_vnet.example]
  }
}

`
	config := func(options string) string {
		return te.RenderConfig(base + `resource "proxmox_sdn_vnet_firewall_options" "example" {
 vnet = proxmox_sdn_vnet.example.id
 depends_on = [proxmox_sdn_applier.example]
 ` + options + "\n}")
	}
	minimal := config("")
	full := config(`enable = true
 policy_forward = "DROP"
 log_level_forward = "info"`)
	updated := config(`enable = false
 policy_forward = "ACCEPT"
 log_level_forward = "warning"`)
	client := func() fw.API { return te.ClusterClient().SDNVnets("fwnet").Firewall() }
	checkAPI := func(expected fw.OptionsGetResponseData) resource.TestCheckFunc {
		return func(_ *terraform.State) error {
			actual, err := client().GetVNetOptions(t.Context())
			if err != nil {
				return err
			}
			if diff := cmp.Diff(expected, *actual); diff != "" {
				return fmt.Errorf("unexpected VNet options (-want +got):\n%s", diff)
			}
			return nil
		}
	}
	on, off := types.CustomBool(true), types.CustomBool(false)
	drop, accept, info, warning := "DROP", "ACCEPT", "info", "warning"
	original := fw.OptionsGetResponseData{Enable: &on, PolicyForward: &drop, LogLevelForward: &info}
	changed := fw.OptionsGetResponseData{Enable: &off, PolicyForward: &accept, LogLevelForward: &warning}
	minimalCheck := resource.ComposeTestCheckFunc(
		test.ResourceAttributes(address, map[string]string{"id": "fwnet", "vnet": "fwnet", "enable": "false"}),
		test.NoResourceAttributesSet(address, []string{"policy_forward", "log_level_forward"}),
	)
	resource.Test(t, resource.TestCase{ProtoV6ProviderFactories: te.AccProviders, Steps: []resource.TestStep{
		{Config: te.RenderConfig(base)},
		{Config: minimal, PreConfig: func() {
			require.NoError(t, client().SetVNetOptions(t.Context(), &fw.OptionsPutRequestBody{OptionsGetResponseData: original}))
		}, Check: minimalCheck},
		{
			PreConfig: func() {
				require.NoError(t, client().SetVNetOptions(t.Context(), &fw.OptionsPutRequestBody{Delete: []string{"enable"}}))
			},
			Config: minimal, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}, Check: minimalCheck,
		},
		{Config: te.RenderConfig(base), Check: checkAPI(fw.OptionsGetResponseData{})},
		{Config: full, Check: checkAPI(original)},
		{Config: updated, Check: checkAPI(changed)},
		{
			PreConfig: func() {
				require.NoError(t, client().SetVNetOptions(t.Context(), &fw.OptionsPutRequestBody{OptionsGetResponseData: original}))
			},
			Config: updated, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate)}}, Check: checkAPI(changed),
		},
		{Config: minimal, Check: resource.ComposeTestCheckFunc(minimalCheck, checkAPI(fw.OptionsGetResponseData{Enable: &off}))},
		{ResourceName: address, ImportState: true, ImportStateId: "fwnet", ImportStateVerify: true},
		{Config: full, Check: checkAPI(original)},
		{Config: te.RenderConfig(base), Check: checkAPI(fw.OptionsGetResponseData{})},
	}})
}

func TestUnitResourceSDNVNetFirewallOptionsValidation(t *testing.T) {
	te := test.InitEnvironment(t)
	var steps []resource.TestStep
	for _, tc := range []struct{ body, pattern string }{
		{`vnet = "1bad"`, "valid SDN identifier"},
		{`vnet = "fwnet"
 policy_forward = "REJECT"`, `must\s+be\s+one\s+of`},
		{`vnet = "fwnet"
 log_level_forward = "verbose"`, `must\s+be\s+one\s+of`},
	} {
		steps = append(steps, resource.TestStep{Config: `resource "proxmox_sdn_vnet_firewall_options" "example" {
 ` + tc.body + "\n}", PlanOnly: true, ExpectError: regexp.MustCompile(tc.pattern)})
	}
	resource.UnitTest(t, resource.TestCase{ProtoV6ProviderFactories: te.AccProviders, Steps: steps})
}
