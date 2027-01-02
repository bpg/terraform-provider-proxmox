/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package firewall

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"

	"github.com/bpg/terraform-provider-proxmox/fwprovider/attribute"
	"github.com/bpg/terraform-provider-proxmox/fwprovider/config"
	"github.com/bpg/terraform-provider-proxmox/fwprovider/validators"
	"github.com/bpg/terraform-provider-proxmox/proxmox/api"
	"github.com/bpg/terraform-provider-proxmox/proxmox/cluster"
	vnetfirewall "github.com/bpg/terraform-provider-proxmox/proxmox/cluster/sdn/vnets/firewall"
)

var (
	_ resource.Resource                = &optionsResource{}
	_ resource.ResourceWithConfigure   = &optionsResource{}
	_ resource.ResourceWithImportState = &optionsResource{}
)

type optionsResource struct {
	client *cluster.Client
}

func NewOptionsResource() resource.Resource {
	return &optionsResource{}
}

func (r *optionsResource) Metadata(
	_ context.Context,
	_ resource.MetadataRequest,
	resp *resource.MetadataResponse,
) {
	resp.TypeName = "proxmox_sdn_vnet_firewall_options"
}

func (r *optionsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

	r.client = cfg.Client.Cluster()
}

func (r *optionsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages firewall options for a Proxmox VE SDN VNet.",
		Attributes: map[string]schema.Attribute{
			"id": attribute.ResourceID(),
			"vnet": schema.StringAttribute{
				Description:   "The ID of the VNet whose firewall options are managed.",
				Required:      true,
				Validators:    validators.SDNID(),
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"enable": schema.BoolAttribute{
				Description: "Enable the VNet firewall. Defaults to false.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
			},
			"policy_forward": schema.StringAttribute{
				Description: "Default policy for forwarded traffic (ACCEPT or DROP).",
				Optional:    true,
				Validators:  []validator.String{stringvalidator.OneOf("ACCEPT", "DROP")},
			},
			"log_level_forward": schema.StringAttribute{
				Description: "Log level for forwarded traffic (emerg, alert, crit, err, warning, notice, info, debug, or nolog).",
				Optional:    true,
				Validators:  []validator.String{stringvalidator.OneOf("emerg", "alert", "crit", "err", "warning", "notice", "info", "debug", "nolog")},
			},
		},
	}
}

func (r *optionsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan optionsModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	body := plan.toAPI()
	if plan.PolicyForward.IsNull() {
		body.Delete = append(body.Delete, "policy_forward")
	}

	if plan.LogLevelForward.IsNull() {
		body.Delete = append(body.Delete, "log_level_forward")
	}

	r.apply(ctx, plan, body, "Create", &resp.State, &resp.Diagnostics)
}

func (r *optionsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state optionsModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	data, err := r.client.SDNVnets(state.ID.ValueString()).Firewall().GetVNetOptions(ctx)
	if err != nil {
		if errors.Is(err, api.ErrResourceDoesNotExist) {
			resp.State.RemoveResource(ctx)
			return
		}

		resp.Diagnostics.AddError(fmt.Sprintf("Unable to Read SDN VNet Firewall Options %q", state.ID.ValueString()), err.Error())

		return
	}

	readModel := &optionsModel{}
	readModel.fromAPI(state.ID.ValueString(), data)

	resp.Diagnostics.Append(resp.State.Set(ctx, readModel)...)
}

func (r *optionsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan optionsModel

	var state optionsModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	r.apply(ctx, plan, plan.updateBody(state), "Update", &resp.State, &resp.Diagnostics)
}

func (r *optionsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state optionsModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.SDNVnets(state.ID.ValueString()).Firewall().SetVNetOptions(ctx, &vnetfirewall.OptionsPutRequestBody{
		Delete: []string{"enable", "policy_forward", "log_level_forward"},
	})
	if err != nil && !errors.Is(err, api.ErrResourceDoesNotExist) {
		resp.Diagnostics.AddError(fmt.Sprintf("Unable to Delete SDN VNet Firewall Options %q", state.ID.ValueString()), err.Error())
	}
}

func (r *optionsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	data, err := r.client.SDNVnets(req.ID).Firewall().GetVNetOptions(ctx)
	if err != nil {
		if errors.Is(err, api.ErrResourceDoesNotExist) {
			resp.Diagnostics.AddError("SDN VNet Firewall Options Not Found", err.Error())
			return
		}

		resp.Diagnostics.AddError(fmt.Sprintf("Unable to Import SDN VNet Firewall Options %q", req.ID), err.Error())

		return
	}

	readModel := &optionsModel{}
	readModel.fromAPI(req.ID, data)

	resp.Diagnostics.Append(resp.State.Set(ctx, readModel)...)
}

func (r *optionsResource) apply(ctx context.Context, plan optionsModel, body *vnetfirewall.OptionsPutRequestBody,
	action string, state *tfsdk.State, diagnostics *diag.Diagnostics,
) {
	vnet := plan.VNet.ValueString()

	client := r.client.SDNVnets(vnet).Firewall()
	if err := client.SetVNetOptions(ctx, body); err != nil {
		diagnostics.AddError(fmt.Sprintf("Unable to %s SDN VNet Firewall Options %q", action, vnet), err.Error())
		return
	}

	data, err := client.GetVNetOptions(ctx)
	if err != nil {
		diagnostics.AddError(fmt.Sprintf("Unable to Read SDN VNet Firewall Options %q", vnet), err.Error())
		return
	}

	plan.fromAPI(vnet, data)
	diagnostics.Append(state.Set(ctx, &plan)...)
}
