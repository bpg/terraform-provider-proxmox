/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package firewall

import (
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/bpg/terraform-provider-proxmox/fwprovider/attribute"
	vnetfirewall "github.com/bpg/terraform-provider-proxmox/proxmox/cluster/sdn/vnets/firewall"
)

type optionsModel struct {
	ID              types.String `tfsdk:"id"`
	VNet            types.String `tfsdk:"vnet"`
	Enable          types.Bool   `tfsdk:"enable"`
	PolicyForward   types.String `tfsdk:"policy_forward"`
	LogLevelForward types.String `tfsdk:"log_level_forward"`
}

func (m *optionsModel) toAPI() *vnetfirewall.OptionsPutRequestBody {
	return &vnetfirewall.OptionsPutRequestBody{OptionsGetResponseData: vnetfirewall.OptionsGetResponseData{
		Enable:          attribute.CustomBoolPtrFromValue(m.Enable),
		PolicyForward:   attribute.StringPtrFromValue(m.PolicyForward),
		LogLevelForward: attribute.StringPtrFromValue(m.LogLevelForward),
	}}
}

func (m *optionsModel) fromAPI(vnet string, data *vnetfirewall.OptionsGetResponseData) {
	m.ID = types.StringValue(vnet)
	m.VNet = types.StringValue(vnet)
	m.Enable = attribute.BoolValueFromCustomBoolPtr(data.Enable)
	m.PolicyForward = types.StringPointerValue(data.PolicyForward)
	m.LogLevelForward = types.StringPointerValue(data.LogLevelForward)
}

func (m *optionsModel) updateBody(state optionsModel) *vnetfirewall.OptionsPutRequestBody {
	body := m.toAPI()
	attribute.CheckDelete(m.PolicyForward, state.PolicyForward, &body.Delete, "policy_forward")
	attribute.CheckDelete(m.LogLevelForward, state.LogLevelForward, &body.Delete, "log_level_forward")

	return body
}
