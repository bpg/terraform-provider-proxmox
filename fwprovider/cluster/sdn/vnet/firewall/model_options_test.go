/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package firewall

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"

	fw "github.com/bpg/terraform-provider-proxmox/proxmox/cluster/sdn/vnets/firewall"
)

func TestOptionsMapping(t *testing.T) {
	var model optionsModel
	model.fromAPI("fwnet", &fw.OptionsGetResponseData{})
	require.Equal(t, types.StringValue("fwnet"), model.ID)
	require.Equal(t, model.ID, model.VNet)
	require.Equal(t, types.BoolValue(false), model.Enable)
	require.True(t, model.PolicyForward.IsNull())
	require.True(t, model.LogLevelForward.IsNull())
	body := model.toAPI()
	require.False(t, bool(*body.Enable))
	require.Nil(t, body.PolicyForward)
	require.Nil(t, body.LogLevelForward)

	model.Enable = types.BoolValue(true)
	model.PolicyForward = types.StringValue("DROP")
	model.LogLevelForward = types.StringValue("info")
	body = model.toAPI()
	require.True(t, bool(*body.Enable))
	require.Equal(t, "DROP", *body.PolicyForward)
	require.Equal(t, "info", *body.LogLevelForward)
	var restored optionsModel
	restored.fromAPI("fwnet", &body.OptionsGetResponseData)
	require.Equal(t, model, restored)
}

func TestOptionsValidators(t *testing.T) {
	var response resource.SchemaResponse
	NewOptionsResource().Schema(t.Context(), resource.SchemaRequest{}, &response)

	for _, tc := range []struct {
		field          string
		valid, invalid []string
	}{
		{"vnet", []string{"ab", "test1234"}, []string{"1bad", "bad-name", "test12345"}},
		{"policy_forward", []string{"DROP", "ACCEPT"}, []string{"REJECT"}},
		{"log_level_forward", []string{"emerg", "alert", "crit", "err", "warning", "notice", "info", "debug", "nolog"}, []string{"warn"}},
	} {
		check := func(value string, invalid bool) {
			t.Helper()

			var result validator.StringResponse
			for _, v := range response.Schema.Attributes[tc.field].(schema.StringAttribute).Validators {
				v.ValidateString(t.Context(), validator.StringRequest{ConfigValue: types.StringValue(value)}, &result)
			}

			require.Equal(t, invalid, result.Diagnostics.HasError(), "%s=%s", tc.field, value)
		}
		for _, value := range tc.valid {
			check(value, false)
		}

		for _, value := range tc.invalid {
			check(value, true)
		}
	}
}

func TestUpdateDeletesRemovedOptions(t *testing.T) {
	state := optionsModel{PolicyForward: types.StringValue("DROP"), LogLevelForward: types.StringValue("info")}
	plan := state
	require.Empty(t, plan.updateBody(state).Delete)
	plan.PolicyForward = types.StringNull()
	require.Equal(t, []string{"policy_forward"}, plan.updateBody(state).Delete)
	plan.LogLevelForward = types.StringNull()
	require.Equal(t, []string{"policy_forward", "log_level_forward"}, plan.updateBody(state).Delete)
	require.Empty(t, plan.updateBody(plan).Delete)
}
