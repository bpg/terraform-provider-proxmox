/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package access

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/bpg/terraform-provider-proxmox/fwprovider/attribute"
	"github.com/bpg/terraform-provider-proxmox/fwprovider/config"
	"github.com/bpg/terraform-provider-proxmox/fwprovider/migration"
	"github.com/bpg/terraform-provider-proxmox/proxmox"
	"github.com/bpg/terraform-provider-proxmox/proxmox/api"
)

const oldRealmSyncTypeName = "proxmox_virtual_environment_realm_sync"

var (
	_ resource.Resource                 = (*realmSyncResource)(nil)
	_ resource.ResourceWithConfigure    = (*realmSyncResource)(nil)
	_ resource.ResourceWithImportState  = (*realmSyncResource)(nil)
	_ resource.ResourceWithUpgradeState = (*realmSyncResource)(nil)
)

type realmSyncResource struct {
	client proxmox.Client
}

// NewRealmSyncResource creates a new realm sync resource.
func NewRealmSyncResource() resource.Resource {
	return &realmSyncResource{}
}

func (r *realmSyncResource) Metadata(
	_ context.Context,
	req resource.MetadataRequest,
	resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_realm_sync"
}

func (r *realmSyncResource) Schema(
	_ context.Context,
	_ resource.SchemaRequest,
	resp *resource.SchemaResponse,
) {
	resp.Schema = schema.Schema{
		Version:            1,
		DeprecationMessage: migration.DeprecationMessage("proxmox_realm_sync"),
		Description:        "Triggers synchronization of an existing authentication realm.",
		MarkdownDescription: "Triggers synchronization of an existing authentication realm using `/access/domains/{realm}/sync`. " +
			"This resource represents the last requested sync configuration; deleting it does not undo the sync.",
		Attributes: map[string]schema.Attribute{
			"id": attribute.ResourceID("Unique sync identifier (same as realm)."),
			"realm": schema.StringAttribute{
				Description: "Name of the realm to synchronize.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"scope": schema.StringAttribute{
				Description: "Sync scope: users, groups, or both.",
				Optional:    true,
				Validators: []validator.String{
					stringvalidator.OneOf("users", "groups", "both"),
				},
			},
			"remove_vanished": schema.SetAttribute{
				Description: "How to handle vanished entries (acl, properties, entry). " +
					"An empty set disables removal (sends none). When unset, Proxmox uses the realm's sync_defaults_options.",
				MarkdownDescription: "How to handle vanished entries (`acl`, `properties`, `entry`). " +
					"An empty set (`[]`) disables removal (sends `none`). " +
					"When unset, Proxmox uses the realm's `sync_defaults_options`.",
				ElementType: types.StringType,
				Optional:    true,
				Validators: []validator.Set{
					setvalidator.NoNullValues(),
					setvalidator.ValueStringsAre(
						stringvalidator.OneOf("acl", "properties", "entry"),
					),
				},
			},
			"enable_new": schema.BoolAttribute{
				Description: "Enable newly synced users.",
				Optional:    true,
			},
			"full": schema.BoolAttribute{
				Description:        "Perform a full sync.",
				Optional:           true,
				DeprecationMessage: "Deprecated by Proxmox: use remove_vanished instead.",
			},
			"purge": schema.BoolAttribute{
				Description:        "Purge removed entries.",
				Optional:           true,
				DeprecationMessage: "Deprecated by Proxmox: use remove_vanished instead.",
			},
			"dry_run": schema.BoolAttribute{
				Description: "Only simulate the sync without applying changes.",
				Optional:    true,
			},
		},
	}
}

func (r *realmSyncResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	if req.ProviderData == nil {
		return
	}

	cfg, ok := req.ProviderData.(config.Resource)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected config.Resource, got: %T", req.ProviderData),
		)

		return
	}

	r.client = cfg.Client
}

func (r *realmSyncResource) Create(
	ctx context.Context,
	req resource.CreateRequest,
	resp *resource.CreateResponse,
) {
	var plan realmSyncModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	body := plan.toSyncRequest(ctx, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.Access().SyncRealm(ctx, plan.Realm.ValueString(), body); err != nil {
		resp.Diagnostics.AddError("Error syncing realm", err.Error())
		return
	}

	// Use realm name as a stable ID for this sync config.
	plan.ID = plan.Realm

	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *realmSyncResource) Read(
	ctx context.Context,
	req resource.ReadRequest,
	resp *resource.ReadResponse,
) {
	// There is no persistent server-side representation of a sync operation.
	// Keep the current state as-is so Terraform can track the last requested
	// sync configuration.
	var state realmSyncModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	// Verify the underlying realm still exists. If not, remove from state.
	_, err := r.client.Access().GetRealm(ctx, state.Realm.ValueString())
	if err != nil {
		if errors.Is(err, api.ErrResourceDoesNotExist) {
			resp.State.RemoveResource(ctx)
			return
		}

		resp.Diagnostics.AddError(
			"Error Reading Realm for Sync",
			fmt.Sprintf("Could not verify existence of realm %q: %v", state.Realm.ValueString(), err),
		)

		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *realmSyncResource) Update(
	ctx context.Context,
	req resource.UpdateRequest,
	resp *resource.UpdateResponse,
) {
	var plan realmSyncModel
	var state realmSyncModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	body := plan.toSyncRequest(ctx, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.Access().SyncRealm(ctx, plan.Realm.ValueString(), body); err != nil {
		resp.Diagnostics.AddError("Error syncing realm", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *realmSyncResource) Delete(
	_ context.Context,
	_ resource.DeleteRequest,
	_ *resource.DeleteResponse,
) {
	// Sync is a one-shot operation; there is nothing to delete remotely.
	// Terraform will simply drop this resource from state.
}

func (r *realmSyncResource) ImportState(
	ctx context.Context,
	req resource.ImportStateRequest,
	resp *resource.ImportStateResponse,
) {
	// Import by realm name.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("realm"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}

func (r *realmSyncResource) UpgradeState(_ context.Context) map[int64]resource.StateUpgrader {
	return map[int64]resource.StateUpgrader{
		0: {
			PriorSchema: realmSyncSchemaV0(),
			StateUpgrader: func(ctx context.Context, req resource.UpgradeStateRequest, resp *resource.UpgradeStateResponse) {
				var prior realmSyncModelV0

				resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)

				if resp.Diagnostics.HasError() {
					return
				}

				upgraded := upgradeRealmSyncStateV0(ctx, prior, &resp.Diagnostics)
				if resp.Diagnostics.HasError() {
					return
				}

				resp.Diagnostics.Append(resp.State.Set(ctx, upgraded)...)
			},
		},
	}
}

func realmSyncSchemaV0() *schema.Schema {
	return &schema.Schema{
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
			},
			"realm": schema.StringAttribute{
				Required: true,
			},
			"scope": schema.StringAttribute{
				Optional: true,
			},
			"remove_vanished": schema.StringAttribute{
				Optional: true,
			},
			"enable_new": schema.BoolAttribute{
				Optional: true,
			},
			"full": schema.BoolAttribute{
				Optional: true,
			},
			"purge": schema.BoolAttribute{
				Optional: true,
			},
			"dry_run": schema.BoolAttribute{
				Optional: true,
			},
		},
	}
}

// Short-name alias: proxmox_realm_sync.

var (
	_ resource.Resource                 = (*realmSyncShort)(nil)
	_ resource.ResourceWithConfigure    = (*realmSyncShort)(nil)
	_ resource.ResourceWithImportState  = (*realmSyncShort)(nil)
	_ resource.ResourceWithMoveState    = (*realmSyncShort)(nil)
	_ resource.ResourceWithUpgradeState = (*realmSyncShort)(nil)
)

// realmSyncShort is the short-name alias (proxmox_realm_sync) for realmSyncResource.
// It embeds the original and overrides Metadata/Schema/MoveState.
type realmSyncShort struct{ realmSyncResource }

// NewRealmSyncShortResource creates the short-name alias for the realm sync resource.
func NewRealmSyncShortResource() resource.Resource {
	return &realmSyncShort{}
}

func (r *realmSyncShort) Metadata(
	_ context.Context,
	_ resource.MetadataRequest,
	resp *resource.MetadataResponse,
) {
	resp.TypeName = "proxmox_realm_sync"
}

func (r *realmSyncShort) Schema(
	ctx context.Context,
	req resource.SchemaRequest,
	resp *resource.SchemaResponse,
) {
	r.realmSyncResource.Schema(ctx, req, resp)
	resp.Schema.DeprecationMessage = ""
}

func (r *realmSyncShort) MoveState(ctx context.Context) []resource.StateMover {
	var schemaResp resource.SchemaResponse
	r.realmSyncResource.Schema(ctx, resource.SchemaRequest{}, &schemaResp)

	// Framework calls each mover even when SourceSchema fails to unmarshal, leaving SourceState nil.
	return []resource.StateMover{
		{
			SourceSchema: realmSyncSchemaV0(),
			StateMover: func(ctx context.Context, req resource.MoveStateRequest, resp *resource.MoveStateResponse) {
				if req.SourceTypeName != oldRealmSyncTypeName || req.SourceSchemaVersion != 0 {
					return
				}

				if req.SourceState == nil {
					resp.Diagnostics.AddError(
						"Unable to Move Realm Sync State",
						"Source state could not be decoded for schema version 0. "+
							"Re-run with TF_LOG=DEBUG to inspect the framework decode error.",
					)

					return
				}

				var prior realmSyncModelV0

				resp.Diagnostics.Append(req.SourceState.Get(ctx, &prior)...)

				if resp.Diagnostics.HasError() {
					return
				}

				upgraded := upgradeRealmSyncStateV0(ctx, prior, &resp.Diagnostics)
				if resp.Diagnostics.HasError() {
					return
				}

				resp.Diagnostics.Append(resp.TargetState.Set(ctx, upgraded)...)
			},
		},
		migration.PrefixMoveState(oldRealmSyncTypeName, &schemaResp.Schema),
	}
}
