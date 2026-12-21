/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package realm_sync

import (
	"context"
	"errors"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/bpg/terraform-provider-proxmox/fwprovider/config"
	"github.com/bpg/terraform-provider-proxmox/proxmox/api"
	"github.com/bpg/terraform-provider-proxmox/proxmox/cluster/realm_sync"
)

var (
	_ resource.Resource                = &realmSyncJobResource{}
	_ resource.ResourceWithConfigure   = &realmSyncJobResource{}
	_ resource.ResourceWithImportState = &realmSyncJobResource{}
)

// removeVanishedPattern matches the PVE remove-vanished value: either "none" or a
// semicolon-separated list of acl, properties and entry.
var removeVanishedPattern = regexp.MustCompile(`^(none|(?:acl|properties|entry)(?:;(?:acl|properties|entry))*)$`)

type realmSyncJobResource struct {
	client *realm_sync.Client
}

// NewResource creates a new realm sync job resource.
func NewResource() resource.Resource {
	return &realmSyncJobResource{}
}

func (r *realmSyncJobResource) Metadata(
	_ context.Context,
	_ resource.MetadataRequest,
	resp *resource.MetadataResponse,
) {
	resp.TypeName = "proxmox_realm_sync_job"
}

func (r *realmSyncJobResource) Configure(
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

	r.client = cfg.Client.Cluster().RealmSyncJobs()
}

func (r *realmSyncJobResource) Schema(
	_ context.Context,
	_ resource.SchemaRequest,
	resp *resource.SchemaResponse,
) {
	resp.Schema = schema.Schema{
		Description: "Manages a Proxmox VE cluster realm sync job.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "The identifier of the realm sync job.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"realm": schema.StringAttribute{
				Description: "The authentication realm to synchronize. The realm must already " +
					"exist and be of LDAP or AD type. Immutable after creation.",
				Required: true,
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, 32),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"schedule": schema.StringAttribute{
				Description: "The sync schedule in systemd calendar event format.",
				Required:    true,
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, 128),
				},
			},
			"scope": schema.StringAttribute{
				Description: "What to sync. Required by Proxmox VE.",
				Required:    true,
				Validators: []validator.String{
					stringvalidator.OneOf("users", "groups", "both"),
				},
			},
			"remove_vanished": schema.StringAttribute{
				Description: "What to remove when a user or group vanishes during a sync: `none`, or a " +
					"semicolon-separated list of `acl`, `properties` and `entry`.",
				Optional: true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(removeVanishedPattern,
						"must be 'none' or a semicolon-separated list of 'acl', 'properties' and 'entry'"),
				},
			},
			"enable_new": schema.BoolAttribute{
				Description: "Enable newly synced users immediately.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(true),
			},
			"enabled": schema.BoolAttribute{
				Description: "Whether the realm sync job is enabled.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(true),
			},
			"comment": schema.StringAttribute{
				Description: "Description of the realm sync job, shown in the Proxmox VE web UI.",
				Optional:    true,
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, 512),
				},
			},
		},
	}
}

func (r *realmSyncJobResource) Create(
	ctx context.Context,
	req resource.CreateRequest,
	resp *resource.CreateResponse,
) {
	var plan realmSyncJobModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	createBody := plan.toAPICreate()

	err := r.client.Create(ctx, plan.ID.ValueString(), createBody)
	if err != nil {
		resp.Diagnostics.AddError("Unable to Create Realm Sync Job", err.Error())

		return
	}

	data, err := r.client.Get(ctx, plan.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Unable to Read Realm Sync Job After Creation", err.Error())

		return
	}

	plan.fromAPI(data)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *realmSyncJobResource) Read(
	ctx context.Context,
	req resource.ReadRequest,
	resp *resource.ReadResponse,
) {
	var state realmSyncJobModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	data, err := r.client.Get(ctx, state.ID.ValueString())
	if err != nil {
		if errors.Is(err, api.ErrResourceDoesNotExist) {
			resp.State.RemoveResource(ctx)

			return
		}

		resp.Diagnostics.AddError("Unable to Read Realm Sync Job", err.Error())

		return
	}

	state.fromAPI(data)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *realmSyncJobResource) Update(
	ctx context.Context,
	req resource.UpdateRequest,
	resp *resource.UpdateResponse,
) {
	var plan, state realmSyncJobModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	updateBody := plan.toAPIUpdate(&state)

	err := r.client.Update(ctx, plan.ID.ValueString(), updateBody)
	if err != nil {
		resp.Diagnostics.AddError("Unable to Update Realm Sync Job", err.Error())

		return
	}

	data, err := r.client.Get(ctx, plan.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Unable to Read Realm Sync Job After Update", err.Error())

		return
	}

	plan.fromAPI(data)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *realmSyncJobResource) Delete(
	ctx context.Context,
	req resource.DeleteRequest,
	resp *resource.DeleteResponse,
) {
	var state realmSyncJobModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.Delete(ctx, state.ID.ValueString())
	if err != nil && !errors.Is(err, api.ErrResourceDoesNotExist) {
		resp.Diagnostics.AddError("Unable to Delete Realm Sync Job", err.Error())
	}
}

func (r *realmSyncJobResource) ImportState(
	ctx context.Context,
	req resource.ImportStateRequest,
	resp *resource.ImportStateResponse,
) {
	data, err := r.client.Get(ctx, req.ID)
	if err != nil {
		if errors.Is(err, api.ErrResourceDoesNotExist) {
			resp.Diagnostics.AddError("Realm Sync Job Not Found",
				fmt.Sprintf("Realm sync job with ID '%s' was not found", req.ID))

			return
		}

		resp.Diagnostics.AddError("Unable to Import Realm Sync Job", err.Error())

		return
	}

	var model realmSyncJobModel

	model.ID = types.StringValue(req.ID)
	model.fromAPI(data)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
