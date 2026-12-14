/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package network

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"

	"github.com/bpg/terraform-provider-proxmox/proxmox/nodes"
	proxmoxtypes "github.com/bpg/terraform-provider-proxmox/proxmox/types"
)

func TestOVSBridgeModelExport(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	ports, d := types.SetValueFrom(ctx, types.StringType, []string{"eth2", " eth3 ", ""})
	require.False(t, d.HasError())

	m := ovsBridgeResourceModel{
		Name:       types.StringValue("vmbr20"),
		Autostart:  types.BoolValue(true),
		Ports:      ports,
		OVSOptions: types.StringValue("rstp_enable=true"),
		Comment:    types.StringNull(),
	}

	body := m.exportToNetworkInterfaceCreateUpdateBody()

	require.Equal(t, "vmbr20", body.Iface)
	require.Equal(t, "OVSBridge", body.Type)
	// ovs_ports is set by Create and Update, from the configuration and the attached interfaces.
	require.Nil(t, body.OVSPorts)
	require.NotNil(t, body.OVSOptions)
	require.Equal(t, "rstp_enable=true", *body.OVSOptions)
	require.Nil(t, body.Comments)
	require.Nil(t, body.BridgePorts)

	var diags diag.Diagnostics

	require.ElementsMatch(t, []string{"eth2", "eth3"}, m.ownedPorts(ctx, &diags))
	require.False(t, diags.HasError())

	m.Ports = types.SetUnknown(types.StringType)
	require.Empty(t, m.ownedPorts(ctx, &diags))
}

func TestOVSPortsForWrite(t *testing.T) {
	t.Parallel()

	attached := map[string]struct{}{"bond1": {}, "mgmt": {}}

	// Owned ports and attached interfaces are sent together, sorted and without duplicates.
	require.Equal(t, "bond1 eth2 eth3 mgmt", ovsPortsForWrite([]string{"eth3", " eth2 ", "eth3", ""}, attached))

	// No owned ports: the attached interfaces stay on the bridge.
	require.Equal(t, "bond1 mgmt", ovsPortsForWrite(nil, attached))

	// Nothing at all.
	require.Empty(t, ovsPortsForWrite(nil, nil))
}

func TestOVSAttachedAndOwnedPorts(t *testing.T) {
	t.Parallel()

	vmbr20 := "vmbr20"
	vmbr30 := "vmbr30"

	ifaces := []*nodes.NetworkInterfaceListResponseData{
		{Iface: "vmbr20", Type: "OVSBridge"},
		{Iface: "eth2", Type: "OVSPort", OVSBridge: &vmbr20},
		{Iface: "bond1", Type: "OVSBond", OVSBridge: &vmbr20},
		{Iface: "mgmt", Type: "OVSIntPort", OVSBridge: &vmbr20},
		{Iface: "stor", Type: "OVSIntPort", OVSBridge: &vmbr30},
		{Iface: "eth3", Type: "eth"},
		nil,
	}

	attached := ovsAttachedPorts(ifaces, "vmbr20")
	require.Equal(t, map[string]struct{}{"bond1": {}, "mgmt": {}}, attached)

	ovsPorts := "mgmt eth2 bond1 eth4"
	require.Equal(t, []string{"eth2", "eth4"}, ovsOwnedPorts(&ovsPorts, attached))
	require.Nil(t, ovsOwnedPorts(nil, attached))
}

func TestOVSBridgeModelImport(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	ovsPorts := "eth2 bond1 int1 eth3"
	ovsOptions := " rstp_enable=true "
	mtu := "9000"

	m := ovsBridgeResourceModel{Ports: types.SetUnknown(types.StringType)}

	err := m.importFromNetworkInterfaceList(ctx, &nodes.NetworkInterfaceListResponseData{
		Iface:      "vmbr20",
		Type:       "OVSBridge",
		OVSPorts:   &ovsPorts,
		OVSOptions: &ovsOptions,
		MTU:        &mtu,
	}, map[string]struct{}{"bond1": {}, "int1": {}})
	require.NoError(t, err)

	var got []string

	// Attached bonds and internal ports are not part of `ports`.
	require.False(t, m.Ports.ElementsAs(ctx, &got, false).HasError())
	require.ElementsMatch(t, []string{"eth2", "eth3"}, got)
	require.Equal(t, "rstp_enable=true", m.OVSOptions.ValueString())
	require.Equal(t, int64(9000), m.MTU.ValueInt64())
	require.False(t, m.Autostart.ValueBool())

	// Only attached interfaces: no owned ports.
	ovsPorts = "bond1 int1"
	m = ovsBridgeResourceModel{Ports: types.SetUnknown(types.StringType)}
	require.NoError(t, m.importFromNetworkInterfaceList(ctx, &nodes.NetworkInterfaceListResponseData{
		Iface:    "vmbr20",
		Type:     "OVSBridge",
		OVSPorts: &ovsPorts,
	}, map[string]struct{}{"bond1": {}, "int1": {}}))
	require.True(t, m.Ports.IsNull())
}

func TestOVSBridgeModelImportNoPorts(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	// Unknown (not configured) ports become null when the bridge has none.
	m := ovsBridgeResourceModel{Ports: types.SetUnknown(types.StringType)}
	require.NoError(t, m.importFromNetworkInterfaceList(ctx, &nodes.NetworkInterfaceListResponseData{
		Iface: "vmbr20",
		Type:  "OVSBridge",
	}, nil))
	require.True(t, m.Ports.IsNull())

	// An explicitly configured empty set is kept, so the result matches the plan.
	empty, d := types.SetValueFrom(ctx, types.StringType, []string{})
	require.False(t, d.HasError())

	m = ovsBridgeResourceModel{Ports: empty}
	require.NoError(t, m.importFromNetworkInterfaceList(ctx, &nodes.NetworkInterfaceListResponseData{
		Iface: "vmbr20",
		Type:  "OVSBridge",
	}, nil))
	require.False(t, m.Ports.IsNull())
	require.Empty(t, m.Ports.Elements())
}

func TestOVSBridgeModelImportWrongType(t *testing.T) {
	t.Parallel()

	m := ovsBridgeResourceModel{}

	err := m.importFromNetworkInterfaceList(context.Background(), &nodes.NetworkInterfaceListResponseData{
		Iface: "vmbr0",
		Type:  "bridge",
	}, nil)
	require.Error(t, err)
}

func TestOVSBondModelRoundTrip(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	slaves, d := types.SetValueFrom(ctx, types.StringType, []string{"ens2f0", "ens1f0"})
	require.False(t, d.HasError())

	m := ovsBondResourceModel{
		Name:      types.StringValue("bond1"),
		OVSBridge: types.StringValue("vmbr20"),
		Slaves:    slaves,
		BondMode:  types.StringValue("active-backup"),
		OVSTag:    types.Int64Value(100),
	}

	var diags diag.Diagnostics

	body := m.exportToNetworkInterfaceCreateUpdateBody(ctx, &diags)
	require.False(t, diags.HasError())

	require.Equal(t, "OVSBond", body.Type)
	require.Equal(t, "vmbr20", *body.OVSBridge)
	require.Equal(t, "ens1f0 ens2f0", *body.OVSBonds)
	require.Equal(t, "active-backup", *body.BondMode)
	require.Equal(t, "100", *body.OVSTag)
	require.Nil(t, body.OVSOptions)

	ovsBonds := "ens2f0 ens1f0"
	tag := proxmoxtypes.CustomInt64(100)

	var got ovsBondResourceModel

	require.NoError(t, got.importFromNetworkInterfaceList(ctx, &nodes.NetworkInterfaceListResponseData{
		Iface:     "bond1",
		Type:      "OVSBond",
		OVSBridge: body.OVSBridge,
		OVSBonds:  &ovsBonds,
		BondMode:  body.BondMode,
		OVSTag:    &tag,
	}))

	var gotSlaves []string

	require.False(t, got.Slaves.ElementsAs(ctx, &gotSlaves, false).HasError())
	require.ElementsMatch(t, []string{"ens1f0", "ens2f0"}, gotSlaves)
	require.Equal(t, "vmbr20", got.OVSBridge.ValueString())
	require.Equal(t, "active-backup", got.BondMode.ValueString())
	require.Equal(t, int64(100), got.OVSTag.ValueInt64())
	require.True(t, got.OVSOptions.IsNull())
	require.True(t, got.MTU.IsNull())
}

func TestOVSIntPortModelRoundTrip(t *testing.T) {
	t.Parallel()

	m := ovsIntPortResourceModel{
		Name:       types.StringValue("mgmt"),
		OVSBridge:  types.StringValue("vmbr20"),
		OVSTag:     types.Int64Null(),
		OVSOptions: types.StringValue("vlan_mode=access"),
	}

	body := m.exportToNetworkInterfaceCreateUpdateBody()

	require.Equal(t, "OVSIntPort", body.Type)
	require.Equal(t, "vmbr20", *body.OVSBridge)
	require.Nil(t, body.OVSTag)
	require.Equal(t, "vlan_mode=access", *body.OVSOptions)

	var got ovsIntPortResourceModel

	require.NoError(t, got.importFromNetworkInterfaceList(&nodes.NetworkInterfaceListResponseData{
		Iface:      "mgmt",
		Type:       "OVSIntPort",
		OVSBridge:  body.OVSBridge,
		OVSOptions: body.OVSOptions,
	}))

	require.Equal(t, "vmbr20", got.OVSBridge.ValueString())
	require.True(t, got.OVSTag.IsNull())
	require.Equal(t, "vlan_mode=access", got.OVSOptions.ValueString())

	require.Error(t, got.importFromNetworkInterfaceList(&nodes.NetworkInterfaceListResponseData{
		Iface: "mgmt",
		Type:  "OVSBond",
	}))
}

func TestOVSTagAndOptionsFromIface(t *testing.T) {
	t.Parallel()

	// PVE returns the tag of bonds, ports and internal ports in ovs_tag.
	ovsTag := proxmoxtypes.CustomInt64(50)
	require.Equal(t, int64(50), ovsTagFromIface(&nodes.NetworkInterfaceListResponseData{OVSTag: &ovsTag}).ValueInt64())
	require.True(t, ovsTagFromIface(&nodes.NetworkInterfaceListResponseData{}).IsNull())

	// No options means null.
	require.True(t, ovsOptionsFromIface(&nodes.NetworkInterfaceListResponseData{}, types.StringNull()).IsNull())

	// Reordered options keep the configured value.
	opts := "b=2 a=1"
	rest := ovsOptionsFromIface(&nodes.NetworkInterfaceListResponseData{OVSOptions: &opts}, types.StringValue("a=1 b=2"))
	require.Equal(t, "a=1 b=2", rest.ValueString())

	// Changed options are reported as PVE returns them.
	rest = ovsOptionsFromIface(&nodes.NetworkInterfaceListResponseData{OVSOptions: &opts}, types.StringValue("a=1 c=3"))
	require.Equal(t, "b=2 a=1", rest.ValueString())
}

func TestOVSIntPortNameValidator(t *testing.T) {
	t.Parallel()

	for name, wantErr := range map[string]bool{
		"mgmt":    false,
		"vlan50":  false,
		"storage": false,
		"bond0":   true,
		"bond12":  true,
		"eth1":    true,
		"nic0":    true,
		"if3":     true,
		"enp1s0":  true,
		"ens18":   true,
		"ib0":     true,
		"ibx":     true,
		"bondx":   false,
		"ethx":    false,
	} {
		resp := &validator.StringResponse{}
		ovsIntPortNameValidator{}.ValidateString(context.Background(), validator.StringRequest{
			Path:        path.Root("name"),
			ConfigValue: types.StringValue(name),
		}, resp)
		require.Equal(t, wantErr, resp.Diagnostics.HasError(), name)
	}
}

func TestOVSReservedOptionsValidator(t *testing.T) {
	t.Parallel()

	v := ovsReservedOptionsValidator{reserved: []string{"bond_mode", "lacp", "tag"}}

	for value, wantErr := range map[string]bool{
		"other_config:lacp-time=fast": false,
		"lacp=active":                 true,
		"bond_mode=balance-tcp":       true,
		"rstp_enable=true tag=5":      true,
	} {
		resp := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{
			Path:        path.Root("ovs_options"),
			ConfigValue: types.StringValue(value),
		}, resp)
		require.Equal(t, wantErr, resp.Diagnostics.HasError(), value)
	}
}
