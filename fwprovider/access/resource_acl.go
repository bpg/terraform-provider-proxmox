/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package access

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"

	"github.com/bpg/terraform-provider-proxmox/fwprovider/attribute"
	"github.com/bpg/terraform-provider-proxmox/fwprovider/config"
	"github.com/bpg/terraform-provider-proxmox/fwprovider/migration"
	"github.com/bpg/terraform-provider-proxmox/proxmox"
	proxmoxtypes "github.com/bpg/terraform-provider-proxmox/proxmox/types"
)

var (
	_ resource.Resource                     = (*aclResource)(nil)
	_ resource.ResourceWithConfigure        = (*aclResource)(nil)
	_ resource.ResourceWithImportState      = (*aclResource)(nil)
	_ resource.ResourceWithConfigValidators = (*aclResource)(nil)
)

type aclResource struct {
	client proxmox.Client
}

// NewACLResource creates a new ACL resource.
func NewACLResource() resource.Resource {
	return &aclResource{}
}

func (r *aclResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		DeprecationMessage: migration.DeprecationMessage("proxmox_acl"),
		Description:        "Manages ACLs on the Proxmox cluster",
		MarkdownDescription: "Manages ACLs on the Proxmox cluster.\n\n" +
			"ACLs are used to control access to resources in the Proxmox cluster.\n" +
			"Each ACL consists of a path, a user, group or token, a role, and a flag to allow propagation of permissions.",
		Attributes: map[string]schema.Attribute{
			"group_id": schema.StringAttribute{
				Description: "The group the ACL should apply to (mutually exclusive with `token_id` and `user_id`)",
				Optional:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"id": attribute.ResourceID(),
			"path": schema.StringAttribute{
				Description: "Access control path",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"propagate": schema.BoolAttribute{
				Description: "Allow to propagate (inherit) permissions.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(true),
			},
			"role_id": schema.StringAttribute{
				Description: "The role to apply",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"token_id": schema.StringAttribute{
				Description: "The token the ACL should apply to (mutually exclusive with `group_id` and `user_id`)",
				Optional:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"user_id": schema.StringAttribute{
				Description: "The user the ACL should apply to (mutually exclusive with `group_id` and `token_id`)",
				Optional:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
		},
	}
}

func (r *aclResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.Conflicting(
			path.MatchRoot("group_id"),
			path.MatchRoot("token_id"),
			path.MatchRoot("user_id"),
		),
	}
}

func (r *aclResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *aclResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_acl"
}

func (r *aclResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan aclResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	acls, err := r.client.Access().GetACL(ctx)
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Unable to Create ACL %q", plan.generateID().ValueString()), err.Error())
		return
	}

	if plan.findIn(acls) != nil {
		resp.Diagnostics.AddError(
			fmt.Sprintf("Unable to Create ACL %q", plan.generateID().ValueString()),
			fmt.Sprintf("An ACL granting role %q on path %q to %q already exists. "+
				"Import it with the ID %q to manage it with Terraform.",
				plan.RoleID.ValueString(), plan.Path.ValueString(), plan.entityID(), plan.generateID().ValueString()),
		)

		return
	}

	body := plan.toAPI()

	err = r.client.Access().UpdateACL(ctx, body)
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Unable to Create ACL %q", plan.generateID().ValueString()), err.Error())
		return
	}

	r.readBack(ctx, &plan, "After Creation", &resp.Diagnostics, &resp.State)
}

// readBack finds the ACL matching the plan in the API and saves it to the state.
func (r *aclResource) readBack(
	ctx context.Context,
	plan *aclResourceModel,
	phase string,
	diags *diag.Diagnostics,
	state *tfsdk.State,
) {
	summary := fmt.Sprintf("Unable to Read ACL %q %s", plan.generateID().ValueString(), phase)

	acls, err := r.client.Access().GetACL(ctx)
	if err != nil {
		diags.AddError(summary, err.Error())
		return
	}

	acl := plan.findIn(acls)
	if acl == nil {
		diags.AddError(
			summary,
			fmt.Sprintf("The API accepted the change, but the access control list has no entry granting role %q on path %q to %q. "+
				"Proxmox VE normalizes paths: check that the path starts with a slash and has no repeated or trailing slashes.",
				plan.RoleID.ValueString(), plan.Path.ValueString(), plan.entityID()),
		)

		return
	}

	readModel := &aclResourceModel{}
	readModel.fromAPI(acl)

	diags.Append(state.Set(ctx, readModel)...)
}

func (r *aclResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state aclResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	acls, err := r.client.Access().GetACL(ctx)
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Unable to Read ACL %q", state.ID.ValueString()), err.Error())
		return
	}

	if acl := state.findIn(acls); acl != nil {
		readModel := &aclResourceModel{}
		readModel.fromAPI(acl)

		resp.Diagnostics.Append(resp.State.Set(ctx, readModel)...)

		return
	}

	resp.State.RemoveResource(ctx)
}

func (r *aclResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var (
		state aclResourceModel
		plan  aclResourceModel
	)

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	stateBody := state.toAPI()
	stateBody.Delete = proxmoxtypes.CustomBool(true).Pointer()

	err := r.client.Access().UpdateACL(ctx, stateBody)
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Unable to Update ACL %q", state.ID.ValueString()), err.Error())
		return
	}

	planBody := plan.toAPI()

	err = r.client.Access().UpdateACL(ctx, planBody)
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Unable to Update ACL %q", state.ID.ValueString()), err.Error())
		return
	}

	r.readBack(ctx, &plan, "After Update", &resp.Diagnostics, &resp.State)
}

func (r *aclResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state aclResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	stateBody := state.toAPI()
	stateBody.Delete = proxmoxtypes.CustomBool(true).Pointer()

	err := r.client.Access().UpdateACL(ctx, stateBody)
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Unable to Delete ACL %q", state.ID.ValueString()), err.Error())
		return
	}
}

func (r *aclResource) ImportState(
	ctx context.Context,
	req resource.ImportStateRequest,
	resp *resource.ImportStateResponse,
) {
	model, err := parseACLResourceModelFromID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Unable to Import ACL %q", req.ID), err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, model)...)
}

// Short-name alias: proxmox_acl.

var (
	_ resource.Resource                     = (*aclShort)(nil)
	_ resource.ResourceWithConfigure        = (*aclShort)(nil)
	_ resource.ResourceWithImportState      = (*aclShort)(nil)
	_ resource.ResourceWithConfigValidators = (*aclShort)(nil)
	_ resource.ResourceWithMoveState        = (*aclShort)(nil)
)

// aclShort is the short-name alias (proxmox_acl) for aclResource.
// It embeds the original and overrides Metadata/Schema/MoveState.
type aclShort struct{ aclResource }

// NewACLShortResource creates the short-name alias for the ACL resource.
func NewACLShortResource() resource.Resource {
	return &aclShort{}
}

func (r *aclShort) Metadata(
	_ context.Context,
	_ resource.MetadataRequest,
	resp *resource.MetadataResponse,
) {
	resp.TypeName = "proxmox_acl"
}

func (r *aclShort) Schema(
	ctx context.Context,
	req resource.SchemaRequest,
	resp *resource.SchemaResponse,
) {
	r.aclResource.Schema(ctx, req, resp)
	resp.Schema.DeprecationMessage = ""
}

func (r *aclShort) MoveState(ctx context.Context) []resource.StateMover {
	var schemaResp resource.SchemaResponse
	r.aclResource.Schema(ctx, resource.SchemaRequest{}, &schemaResp)

	return []resource.StateMover{
		migration.PrefixMoveState("proxmox_virtual_environment_acl", &schemaResp.Schema),
	}
}
