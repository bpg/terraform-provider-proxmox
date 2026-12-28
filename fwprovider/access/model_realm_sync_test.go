/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package access

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/require"
)

func strSet(elems ...string) types.Set {
	vals := make([]attr.Value, len(elems))
	for i, e := range elems {
		vals[i] = types.StringValue(e)
	}

	return types.SetValueMust(types.StringType, vals)
}

func makeRealmSyncV0State(t *testing.T, ctx context.Context, rv types.String) tfsdk.State {
	t.Helper()

	s := *realmSyncSchemaV0()
	state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
	// Distinct values catch accidentally swapped field assignments.
	prior := realmSyncModelV0{
		ID:             types.StringValue("sync-id"),
		Realm:          types.StringValue("ldap.local"),
		Scope:          types.StringValue("users"),
		RemoveVanished: rv,
		EnableNew:      types.BoolValue(true),
		Full:           types.BoolValue(false),
		Purge:          types.BoolValue(true),
		DryRun:         types.BoolValue(false),
	}
	require.False(t, state.Set(ctx, prior).HasError())

	return state
}

func assertPreservedRealmSyncFields(t *testing.T, got realmSyncModel) {
	t.Helper()

	require.Equal(t, types.StringValue("sync-id"), got.ID)
	require.Equal(t, types.StringValue("ldap.local"), got.Realm)
	require.Equal(t, types.StringValue("users"), got.Scope)
	require.Equal(t, types.BoolValue(true), got.EnableNew)
	require.Equal(t, types.BoolValue(false), got.Full)
	require.Equal(t, types.BoolValue(true), got.Purge)
	require.Equal(t, types.BoolValue(false), got.DryRun)
}

func TestRealmSyncModelToSyncRequest(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	strPtr := func(s string) *string { return &s }

	tests := []struct {
		name     string
		value    types.Set
		expected *string
	}{
		{"null omits remove_vanished", types.SetNull(types.StringType), nil},
		{"unknown omits remove_vanished", types.SetUnknown(types.StringType), nil},
		{"empty set sends none", strSet(), strPtr("none")},
		{"single element", strSet("entry"), strPtr("entry")},
		{"multiple elements sorted", strSet("entry", "acl"), strPtr("acl;entry")},
		{"all elements sorted", strSet("properties", "entry", "acl"), strPtr("acl;entry;properties")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var diags diag.Diagnostics

			m := &realmSyncModel{Realm: types.StringValue("test.local"), RemoveVanished: tt.value}
			body := m.toSyncRequest(ctx, &diags)
			require.False(t, diags.HasError(), "unexpected diags: %v", diags)
			require.Equal(t, tt.expected, body.RemoveVanished)
		})
	}
}

func TestRealmSyncUpgradeStateV0(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	tests := []struct {
		name     string
		input    types.String
		expected types.Set
	}{
		{"null stays null", types.StringNull(), types.SetNull(types.StringType)},
		{"empty string becomes null", types.StringValue(""), types.SetNull(types.StringType)},
		{"whitespace only becomes null", types.StringValue("   "), types.SetNull(types.StringType)},
		{"separators and whitespace only becomes null", types.StringValue("; ;"), types.SetNull(types.StringType)},
		{"none becomes empty set", types.StringValue("none"), strSet()},
		{"padded none becomes empty set", types.StringValue(" none "), strSet()},
		{"semicolon list", types.StringValue("acl;entry"), strSet("acl", "entry")},
		{"trimmed with trailing separator", types.StringValue(" entry ; acl ; "), strSet("acl", "entry")},
		{"duplicates collapse in set", types.StringValue("acl;acl"), strSet("acl")},
		{"unknown token preserved", types.StringValue("acl;custom"), strSet("acl", "custom")},
	}

	runUpgrade := func(t *testing.T, r resource.ResourceWithUpgradeState, input types.String, want types.Set) {
		t.Helper()

		var schemaResp resource.SchemaResponse
		r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
		upgrader := r.UpgradeState(ctx)[0]
		require.NotNil(t, upgrader.PriorSchema)

		priorState := makeRealmSyncV0State(t, ctx, input)
		resp := &resource.UpgradeStateResponse{
			State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)},
		}

		upgrader.StateUpgrader(ctx, resource.UpgradeStateRequest{State: &priorState}, resp)
		require.False(t, resp.Diagnostics.HasError(), "unexpected diags: %v", resp.Diagnostics)

		var got realmSyncModel
		require.False(t, resp.State.Get(ctx, &got).HasError())
		assertPreservedRealmSyncFields(t, got)
		require.True(t, want.Equal(got.RemoveVanished), "expected %v, got %v", want, got.RemoveVanished)
	}

	longRes := NewRealmSyncResource().(resource.ResourceWithUpgradeState)

	for _, tt := range tests {
		t.Run("long/"+tt.name, func(t *testing.T) {
			t.Parallel()
			runUpgrade(t, longRes, tt.input, tt.expected)
		})
	}

	t.Run("short inherits upgrade", func(t *testing.T) {
		t.Parallel()
		runUpgrade(t, NewRealmSyncShortResource().(resource.ResourceWithUpgradeState), types.StringValue("acl;entry"), strSet("acl", "entry"))
	})
}

func TestRealmSyncShortMoveState(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	res := NewRealmSyncShortResource().(*realmSyncShort)

	var schemaResp resource.SchemaResponse
	res.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	targetType := schemaResp.Schema.Type().TerraformType(ctx)
	movers := res.MoveState(ctx)
	require.Len(t, movers, 2)

	newResp := func() *resource.MoveStateResponse {
		return &resource.MoveStateResponse{TargetState: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(targetType, nil)}}
	}

	t.Run("v0 source states upgrade to v1", func(t *testing.T) {
		t.Parallel()

		for _, tc := range []struct {
			name     string
			input    types.String
			expected types.Set
		}{
			{"list", types.StringValue("acl;entry"), strSet("acl", "entry")},
			{"none", types.StringValue("none"), strSet()},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				src := makeRealmSyncV0State(t, ctx, tc.input)
				resp := newResp()
				movers[0].StateMover(ctx, resource.MoveStateRequest{
					SourceTypeName: oldRealmSyncTypeName, SourceSchemaVersion: 0, SourceState: &src,
				}, resp)
				require.False(t, resp.Diagnostics.HasError(), "unexpected diags: %v", resp.Diagnostics)

				var got realmSyncModel
				require.False(t, resp.TargetState.Get(ctx, &got).HasError())
				assertPreservedRealmSyncFields(t, got)
				require.True(t, tc.expected.Equal(got.RemoveVanished), "expected %v, got %v", tc.expected, got.RemoveVanished)
			})
		}
	})

	t.Run("v1 source state copies via PrefixMoveState after v0 mover skips nil", func(t *testing.T) {
		t.Parallel()

		want := strSet("acl", "entry")
		src := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(targetType, nil)}
		model := realmSyncModel{
			ID: types.StringValue("sync-id"), Realm: types.StringValue("ldap.local"), Scope: types.StringValue("users"),
			RemoveVanished: want, EnableNew: types.BoolValue(true), Full: types.BoolValue(false),
			Purge: types.BoolValue(true), DryRun: types.BoolValue(false),
		}
		require.False(t, src.Set(ctx, model).HasError())

		resp := newResp()
		movers[0].StateMover(ctx, resource.MoveStateRequest{
			SourceTypeName: oldRealmSyncTypeName, SourceSchemaVersion: 1, SourceState: nil,
		}, resp)
		require.False(t, resp.Diagnostics.HasError())
		require.True(t, resp.TargetState.Raw.IsNull())

		movers[1].StateMover(ctx, resource.MoveStateRequest{
			SourceTypeName: oldRealmSyncTypeName, SourceSchemaVersion: 1, SourceState: &src,
		}, resp)
		require.False(t, resp.Diagnostics.HasError(), "unexpected diags: %v", resp.Diagnostics)

		var got realmSyncModel
		require.False(t, resp.TargetState.Get(ctx, &got).HasError())
		assertPreservedRealmSyncFields(t, got)
		require.True(t, want.Equal(got.RemoveVanished), "expected %v, got %v", want, got.RemoveVanished)
	})

	t.Run("corrupt v0 state returns TF_LOG=DEBUG hint and never reaches PrefixMoveState", func(t *testing.T) {
		t.Parallel()

		resp := newResp()

		calls := 0
		for _, m := range movers {
			calls++

			m.StateMover(ctx, resource.MoveStateRequest{
				SourceTypeName: oldRealmSyncTypeName, SourceSchemaVersion: 0, SourceState: nil,
			}, resp)

			if resp.Diagnostics.HasError() || !resp.TargetState.Raw.IsNull() {
				break
			}
		}

		require.Equal(t, 1, calls)
		require.True(t, resp.Diagnostics.HasError())
		require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "TF_LOG=DEBUG")
	})

	t.Run("non-matching source type is skipped", func(t *testing.T) {
		t.Parallel()

		src := makeRealmSyncV0State(t, ctx, types.StringValue("acl"))

		resp := newResp()
		for _, m := range movers {
			m.StateMover(ctx, resource.MoveStateRequest{
				SourceTypeName: "proxmox_virtual_environment_other", SourceSchemaVersion: 0, SourceState: &src,
			}, resp)
		}

		require.False(t, resp.Diagnostics.HasError())
		require.True(t, resp.TargetState.Raw.IsNull())
	})
}

func TestRealmSyncRemoveVanishedSchemaValidator(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	var schemaResp resource.SchemaResponse
	NewRealmSyncShortResource().Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	require.Equal(t, int64(1), schemaResp.Schema.Version)

	attrSchema, ok := schemaResp.Schema.Attributes["remove_vanished"].(schema.SetAttribute)
	require.True(t, ok)
	require.True(t, attrSchema.Optional)
	require.False(t, attrSchema.Computed)

	tests := []struct {
		name      string
		value     types.Set
		expectErr bool
	}{
		{"null", types.SetNull(types.StringType), false},
		{"unknown", types.SetUnknown(types.StringType), false},
		{"empty set", strSet(), false},
		{"single valid", strSet("acl"), false},
		{"all valid", strSet("acl", "properties", "entry"), false},
		{"unknown element allowed", types.SetValueMust(types.StringType, []attr.Value{types.StringValue("acl"), types.StringUnknown()}), false},
		{"null element rejected", types.SetValueMust(types.StringType, []attr.Value{types.StringValue("acl"), types.StringNull()}), true},
		{"none rejected", strSet("none"), true},
		{"unknown rejected", strSet("invalid"), true},
		{"semicolon string rejected", strSet("acl;entry"), true},
		{"empty element rejected", strSet(""), true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			req := validator.SetRequest{Path: path.Root("remove_vanished"), ConfigValue: tt.value}
			var resp validator.SetResponse

			for _, v := range attrSchema.Validators {
				v.ValidateSet(ctx, req, &resp)
			}

			require.Equal(t, tt.expectErr, resp.Diagnostics.HasError(), "diags: %v", resp.Diagnostics)
		})
	}
}
