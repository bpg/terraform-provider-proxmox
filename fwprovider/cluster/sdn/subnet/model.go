/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package subnet

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"github.com/bpg/terraform-provider-proxmox/fwprovider/attribute"
	customtypes "github.com/bpg/terraform-provider-proxmox/fwprovider/types"
	"github.com/bpg/terraform-provider-proxmox/proxmox/cluster/sdn/subnets"
	proxmoxtypes "github.com/bpg/terraform-provider-proxmox/proxmox/types"
)

type model struct {
	ID   types.String            `tfsdk:"id"`
	VNet types.String            `tfsdk:"vnet"`
	CIDR customtypes.IPCIDRValue `tfsdk:"cidr"`

	DhcpDnsServer customtypes.IPAddrValue `tfsdk:"dhcp_dns_server"`
	DhcpRange     types.Object            `tfsdk:"dhcp_range"`
	DnsZonePrefix types.String            `tfsdk:"dns_zone_prefix"`
	Gateway       customtypes.IPAddrValue `tfsdk:"gateway"`
	SNAT          types.Bool              `tfsdk:"snat"`
}

type dhcpRangeModel struct {
	StartAddress customtypes.IPAddrValue `tfsdk:"start_address"`
	EndAddress   customtypes.IPAddrValue `tfsdk:"end_address"`
}

func dhcpRangeAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"start_address": customtypes.IPAddrType{},
		"end_address":   customtypes.IPAddrType{},
	}
}

func (m *model) fromAPI(subnet *subnets.SubnetData) error {
	m.ID = types.StringValue(subnet.ID)
	m.VNet = types.StringPointerValue(subnet.VNet)

	parts := strings.SplitN(subnet.ID, "-", 2)
	if len(parts) < 2 {
		return fmt.Errorf("invalid subnet ID format: expected canonical format with '-', got: %s", subnet.ID)
	}

	cidr := parts[1]
	m.CIDR = customtypes.NewIPCIDRValue(strings.ReplaceAll(cidr, "-", "/"))

	m.DhcpDnsServer = customtypes.NewIPAddrPointerValue(subnet.DHCPDNSServer)

	if len(subnet.DHCPRange) == 0 {
		m.DhcpRange = types.ObjectNull(dhcpRangeAttrTypes())
	} else {
		r := subnet.DHCPRange[0]
		m.DhcpRange = types.ObjectValueMust(dhcpRangeAttrTypes(), map[string]attr.Value{
			"start_address": customtypes.NewIPAddrPointerValue(&r.StartAddress),
			"end_address":   customtypes.NewIPAddrPointerValue(&r.EndAddress),
		})
	}

	m.DnsZonePrefix = m.handleDeletedValue(subnet.DNSZonePrefix)
	m.Gateway = customtypes.NewIPAddrPointerValue(subnet.Gateway)
	m.SNAT = types.BoolPointerValue(subnet.SNAT.PointerBool())

	return nil
}

func (m *model) handleDeletedValue(value *string) types.String {
	if value == nil {
		return types.StringNull()
	}

	if *value == "deleted" {
		return types.StringNull()
	}

	return types.StringValue(*value)
}

func (m *model) toAPI(ctx context.Context, diags *diag.Diagnostics) *subnets.Subnet {
	subnet := &subnets.Subnet{}
	subnet.VNet = m.VNet.ValueStringPointer()
	subnet.ID = m.ID.ValueString()

	subnet.DHCPDNSServer = m.DhcpDnsServer.ValueStringPointer()

	if attribute.IsDefined(m.DhcpRange) {
		var dhcpRange dhcpRangeModel

		diags.Append(m.DhcpRange.As(ctx, &dhcpRange, basetypes.ObjectAsOptions{})...)

		subnet.DHCPRange = subnets.DHCPRange{
			{
				StartAddress: dhcpRange.StartAddress.ValueString(),
				EndAddress:   dhcpRange.EndAddress.ValueString(),
			},
		}
	}

	subnet.DNSZonePrefix = m.DnsZonePrefix.ValueStringPointer()
	subnet.Gateway = m.Gateway.ValueStringPointer()
	subnet.SNAT = proxmoxtypes.CustomBoolPtr(m.SNAT.ValueBoolPointer())

	return subnet
}
