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

	ports, d := types.SetValueFrom(ctx, types.StringType, []string{"eth2", " bond1 "})
	require.False(t, d.HasError())

	m := ovsBridgeResourceModel{
		Name:       types.StringValue("vmbr20"),
		Autostart:  types.BoolValue(true),
		Ports:      ports,
		OVSOptions: types.StringValue("rstp_enable=true"),
		Comment:    types.StringNull(),
	}

	var diags diag.Diagnostics

	body := m.exportToNetworkInterfaceCreateUpdateBody(ctx, &diags)
	require.False(t, diags.HasError())

	require.Equal(t, "vmbr20", body.Iface)
	require.Equal(t, "OVSBridge", body.Type)
	require.NotNil(t, body.OVSPorts)
	require.Equal(t, "bond1 eth2", *body.OVSPorts)
	require.NotNil(t, body.OVSOptions)
	require.Equal(t, "rstp_enable=true", *body.OVSOptions)
	require.Nil(t, body.Comments)
	require.Nil(t, body.BridgePorts)
}

func TestOVSBridgeModelExportUnmanagedPorts(t *testing.T) {
	t.Parallel()

	m := ovsBridgeResourceModel{
		Name:      types.StringValue("vmbr20"),
		Autostart: types.BoolValue(true),
		Ports:     types.SetUnknown(types.StringType),
	}

	var diags diag.Diagnostics

	body := m.exportToNetworkInterfaceCreateUpdateBody(context.Background(), &diags)
	require.False(t, diags.HasError())
	require.Nil(t, body.OVSPorts)
}

func TestOVSBridgeModelImport(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	ovsPorts := "eth2 bond1 int1"
	ovsOptions := " rstp_enable=true "
	mtu := "9000"

	m := ovsBridgeResourceModel{Ports: types.SetUnknown(types.StringType)}

	err := m.importFromNetworkInterfaceList(ctx, &nodes.NetworkInterfaceListResponseData{
		Iface:      "vmbr20",
		Type:       "OVSBridge",
		OVSPorts:   &ovsPorts,
		OVSOptions: &ovsOptions,
		MTU:        &mtu,
	})
	require.NoError(t, err)

	var got []string

	require.False(t, m.Ports.ElementsAs(ctx, &got, false).HasError())
	require.ElementsMatch(t, []string{"bond1", "eth2", "int1"}, got)
	require.Equal(t, "rstp_enable=true", m.OVSOptions.ValueString())
	require.Equal(t, int64(9000), m.MTU.ValueInt64())
	require.False(t, m.Autostart.ValueBool())
}

func TestOVSBridgeModelImportNoPorts(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	// Unknown (not configured) ports become null when the bridge has none.
	m := ovsBridgeResourceModel{Ports: types.SetUnknown(types.StringType)}
	require.NoError(t, m.importFromNetworkInterfaceList(ctx, &nodes.NetworkInterfaceListResponseData{
		Iface: "vmbr20",
		Type:  "OVSBridge",
	}))
	require.True(t, m.Ports.IsNull())

	// An explicitly configured empty set is kept, so the result matches the plan.
	empty, d := types.SetValueFrom(ctx, types.StringType, []string{})
	require.False(t, d.HasError())

	m = ovsBridgeResourceModel{Ports: empty}
	require.NoError(t, m.importFromNetworkInterfaceList(ctx, &nodes.NetworkInterfaceListResponseData{
		Iface: "vmbr20",
		Type:  "OVSBridge",
	}))
	require.False(t, m.Ports.IsNull())
	require.Empty(t, m.Ports.Elements())
}

func TestOVSBridgeModelImportWrongType(t *testing.T) {
	t.Parallel()

	m := ovsBridgeResourceModel{}

	err := m.importFromNetworkInterfaceList(context.Background(), &nodes.NetworkInterfaceListResponseData{
		Iface: "vmbr0",
		Type:  "bridge",
	})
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

	// PVE leaves an OVS bond's tag in ovs_options; it is read back as the tag.
	opts := "other_config:lacp-time=fast tag=100"
	tag, rest := ovsTagAndOptionsFromIface(&nodes.NetworkInterfaceListResponseData{OVSOptions: &opts}, types.StringNull())
	require.Equal(t, int64(100), tag.ValueInt64())
	require.Equal(t, "other_config:lacp-time=fast", rest.ValueString())

	// An explicit ovs_tag wins, and no options left means null.
	ovsTag := proxmoxtypes.CustomInt64(50)
	opts = "tag=50"
	tag, rest = ovsTagAndOptionsFromIface(
		&nodes.NetworkInterfaceListResponseData{OVSOptions: &opts, OVSTag: &ovsTag},
		types.StringNull(),
	)
	require.Equal(t, int64(50), tag.ValueInt64())
	require.True(t, rest.IsNull())

	// Reordered options keep the configured value.
	opts = "b=2 a=1"
	_, rest = ovsTagAndOptionsFromIface(&nodes.NetworkInterfaceListResponseData{OVSOptions: &opts}, types.StringValue("a=1 b=2"))
	require.Equal(t, "a=1 b=2", rest.ValueString())

	// Changed options are reported as PVE returns them.
	_, rest = ovsTagAndOptionsFromIface(&nodes.NetworkInterfaceListResponseData{OVSOptions: &opts}, types.StringValue("a=1 c=3"))
	require.Equal(t, "b=2 a=1", rest.ValueString())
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
