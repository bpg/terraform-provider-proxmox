/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package access

import (
	"context"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/bpg/terraform-provider-proxmox/proxmox/access"
	proxmoxtypes "github.com/bpg/terraform-provider-proxmox/proxmox/types"
)

type realmSyncModel struct {
	ID             types.String `tfsdk:"id"`
	Realm          types.String `tfsdk:"realm"`
	Scope          types.String `tfsdk:"scope"`
	RemoveVanished types.Set    `tfsdk:"remove_vanished"`
	EnableNew      types.Bool   `tfsdk:"enable_new"`
	Full           types.Bool   `tfsdk:"full"`
	Purge          types.Bool   `tfsdk:"purge"`
	DryRun         types.Bool   `tfsdk:"dry_run"`
}

type realmSyncModelV0 struct {
	ID             types.String `tfsdk:"id"`
	Realm          types.String `tfsdk:"realm"`
	Scope          types.String `tfsdk:"scope"`
	RemoveVanished types.String `tfsdk:"remove_vanished"`
	EnableNew      types.Bool   `tfsdk:"enable_new"`
	Full           types.Bool   `tfsdk:"full"`
	Purge          types.Bool   `tfsdk:"purge"`
	DryRun         types.Bool   `tfsdk:"dry_run"`
}

func (m *realmSyncModel) toSyncRequest(ctx context.Context, diags *diag.Diagnostics) *access.RealmSyncRequestBody {
	body := &access.RealmSyncRequestBody{}

	if !m.Scope.IsNull() {
		body.Scope = m.Scope.ValueStringPointer()
	}

	if !m.RemoveVanished.IsNull() && !m.RemoveVanished.IsUnknown() {
		var vals []string

		diags.Append(m.RemoveVanished.ElementsAs(ctx, &vals, false)...)

		if !diags.HasError() {
			if len(vals) == 0 {
				body.RemoveVanished = new("none")
			} else {
				slices.Sort(vals)
				body.RemoveVanished = new(strings.Join(vals, ";"))
			}
		}
	}

	if !m.EnableNew.IsNull() {
		body.EnableNew = proxmoxtypes.CustomBoolPtr(m.EnableNew.ValueBoolPointer())
	}

	// Full and Purge are deprecated by Proxmox in favor of RemoveVanished.
	// They are still sent to the API for backward compatibility, but may be
	// removed in future Proxmox versions.
	if !m.Full.IsNull() {
		body.Full = proxmoxtypes.CustomBoolPtr(m.Full.ValueBoolPointer())
	}

	if !m.Purge.IsNull() {
		body.Purge = proxmoxtypes.CustomBoolPtr(m.Purge.ValueBoolPointer())
	}

	if !m.DryRun.IsNull() {
		body.DryRun = proxmoxtypes.CustomBoolPtr(m.DryRun.ValueBoolPointer())
	}

	return body
}

func parseRemoveVanishedV0(ctx context.Context, raw types.String, diags *diag.Diagnostics) types.Set {
	if raw.IsNull() {
		return types.SetNull(types.StringType)
	}

	if raw.IsUnknown() {
		return types.SetUnknown(types.StringType)
	}

	trimmed := strings.TrimSpace(raw.ValueString())
	if trimmed == "" {
		return types.SetNull(types.StringType)
	}

	if trimmed == "none" {
		return types.SetValueMust(types.StringType, []attr.Value{})
	}

	var parts []string

	for part := range strings.SplitSeq(trimmed, ";") {
		if token := strings.TrimSpace(part); token != "" && !slices.Contains(parts, token) {
			parts = append(parts, token)
		}
	}

	if len(parts) == 0 {
		return types.SetNull(types.StringType)
	}

	// Keep unknown tokens so upgrading never locks an existing state; plan-time validation handles config.
	setVal, d := types.SetValueFrom(ctx, types.StringType, parts)
	diags.Append(d...)

	return setVal
}

func upgradeRealmSyncStateV0(ctx context.Context, prior realmSyncModelV0, diags *diag.Diagnostics) realmSyncModel {
	return realmSyncModel{
		ID:             prior.ID,
		Realm:          prior.Realm,
		Scope:          prior.Scope,
		RemoveVanished: parseRemoveVanishedV0(ctx, prior.RemoveVanished, diags),
		EnableNew:      prior.EnableNew,
		Full:           prior.Full,
		Purge:          prior.Purge,
		DryRun:         prior.DryRun,
	}
}
