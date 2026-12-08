/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package network

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/bpg/terraform-provider-proxmox/fwprovider/attribute"
	"github.com/bpg/terraform-provider-proxmox/fwprovider/config"
	customtypes "github.com/bpg/terraform-provider-proxmox/fwprovider/types"
	"github.com/bpg/terraform-provider-proxmox/proxmox"
	"github.com/bpg/terraform-provider-proxmox/proxmox/api"
	"github.com/bpg/terraform-provider-proxmox/proxmox/nodes"
)

var (
	_ resource.Resource                = &ovsIntPortResource{}
	_ resource.ResourceWithConfigure   = &ovsIntPortResource{}
	_ resource.ResourceWithImportState = &ovsIntPortResource{}
)

type ovsIntPortResourceModel struct {
	// Base attributes
	ID       types.String            `tfsdk:"id"`
	NodeName types.String            `tfsdk:"node_name"`
	Name     types.String            `tfsdk:"name"`
	Address  customtypes.IPCIDRValue `tfsdk:"address"`
	Gateway  customtypes.IPAddrValue `tfsdk:"gateway"`
	Address6 customtypes.IPCIDRValue `tfsdk:"address6"`
	Gateway6 customtypes.IPAddrValue `tfsdk:"gateway6"`
	MTU      types.Int64             `tfsdk:"mtu"`
	Comment  types.String            `tfsdk:"comment"`
	Timeout  types.Int64             `tfsdk:"timeout_reload"`
	Reload   types.Bool              `tfsdk:"reload"`
	// OVS internal port attributes
	OVSBridge  types.String `tfsdk:"ovs_bridge"`
	OVSTag     types.Int64  `tfsdk:"ovs_tag"`
	OVSOptions types.String `tfsdk:"ovs_options"`
}

func (m *ovsIntPortResourceModel) exportToNetworkInterfaceCreateUpdateBody() *nodes.NetworkInterfaceCreateUpdateRequestBody {
	body := &nodes.NetworkInterfaceCreateUpdateRequestBody{
		Iface: m.Name.ValueString(),
		Type:  ovsIntPortType,
	}

	body.CIDR = m.Address.ValueStringPointer()
	body.Gateway = m.Gateway.ValueStringPointer()
	body.CIDR6 = m.Address6.ValueStringPointer()
	body.Gateway6 = m.Gateway6.ValueStringPointer()

	body.MTU = attribute.Int64PtrFromValue(m.MTU)
	body.Comments = attribute.StringPtrFromValue(m.Comment)
	body.OVSBridge = attribute.StringPtrFromValue(m.OVSBridge)
	body.OVSTag = ovsTagPtrFromValue(m.OVSTag)
	body.OVSOptions = attribute.StringPtrFromValue(m.OVSOptions)

	return body
}

func (m *ovsIntPortResourceModel) importFromNetworkInterfaceList(iface *nodes.NetworkInterfaceListResponseData) error {
	if err := checkIfaceType(iface, ovsIntPortType); err != nil {
		return err
	}

	m.Address = customtypes.NewIPCIDRPointerValue(iface.CIDR)
	m.Gateway = customtypes.NewIPAddrPointerValue(iface.Gateway)
	m.Address6 = customtypes.NewIPCIDRPointerValue(iface.CIDR6)
	m.Gateway6 = customtypes.NewIPAddrPointerValue(iface.Gateway6)

	m.MTU = mtuValueFromIface(iface)

	// When comments is nil in PVE (e.g. after setting comment=""), we preserve the model's
	// current value to avoid "inconsistent result after apply" errors. The CheckDelete in
	// Update handles actual comment removal.
	if iface.Comments != nil {
		m.Comment = types.StringValue(strings.TrimSpace(*iface.Comments))
	}

	m.OVSBridge = optionalTrimmedString(iface.OVSBridge)
	m.OVSTag, m.OVSOptions = ovsTagAndOptionsFromIface(iface, m.OVSOptions)

	return nil
}

// NewOVSIntPortResource creates a new resource for managing Open vSwitch internal port network interfaces.
func NewOVSIntPortResource() resource.Resource {
	return &ovsIntPortResource{}
}

type ovsIntPortResource struct {
	client proxmox.Client
}

func (r *ovsIntPortResource) Metadata(
	_ context.Context,
	_ resource.MetadataRequest,
	resp *resource.MetadataResponse,
) {
	resp.TypeName = "proxmox_network_ovs_intport"
}

// Schema defines the schema for the resource.
func (r *ovsIntPortResource) Schema(
	_ context.Context,
	_ resource.SchemaRequest,
	resp *resource.SchemaResponse,
) {
	resp.Schema = schema.Schema{
		Description: "Manages an Open vSwitch (OVS) internal port network interface in a Proxmox VE node.",
		MarkdownDescription: "Manages an Open vSwitch (OVS) internal port (`OVSIntPort`) network interface in a " +
			"Proxmox VE node. Internal ports give the host itself an interface on an OVS bridge, optionally on a " +
			"VLAN, e.g. for management, storage or cluster traffic.\n\n" +
			"~> The `openvswitch-switch` package must be installed on the node.\n\n" +
			"-> Proxmox VE adds the internal port to the `ovs_ports` of its `ovs_bridge` on create and removes it " +
			"on delete. Leave `ports` unset on the `proxmox_network_ovs_bridge` resource, or list the port there as well.",
		Attributes: map[string]schema.Attribute{
			// Base attributes
			"id": attribute.ResourceID("A unique identifier with format `<node name>:<iface>`"),
			"node_name": schema.StringAttribute{
				Description: "The name of the node.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"name": schema.StringAttribute{
				Description: "The interface name.",
				MarkdownDescription: "The interface name. Any string containing only letters, numbers, and " +
					"underscores (_), starting with a letter and at most 10 characters long (e.g. `mgmt`, `vlan50`).",
				Required:   true,
				Validators: []validator.String{ovsIfaceNameValidator()},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"address": schema.StringAttribute{
				Description: "The interface IPv4/CIDR address.",
				CustomType:  customtypes.IPCIDRType{},
				Optional:    true,
			},
			"gateway": schema.StringAttribute{
				Description: "Default gateway address.",
				CustomType:  customtypes.IPAddrType{},
				Optional:    true,
			},
			"address6": schema.StringAttribute{
				Description: "The interface IPv6/CIDR address.",
				CustomType:  customtypes.IPCIDRType{},
				Optional:    true,
			},
			"gateway6": schema.StringAttribute{
				Description: "Default IPv6 gateway address.",
				CustomType:  customtypes.IPAddrType{},
				Optional:    true,
			},
			"mtu": schema.Int64Attribute{
				Description: "The interface MTU.",
				Optional:    true,
			},
			"comment": schema.StringAttribute{
				Description: "Comment for the interface.",
				Optional:    true,
			},
			"timeout_reload": schema.Int64Attribute{
				Description: "Timeout for network reload operations in seconds (defaults to `100`).",
				Optional:    true,
				Computed:    true,
				Default:     int64default.StaticInt64(int64(nodes.NetworkReloadTimeout.Seconds())),
				Validators: []validator.Int64{
					int64validator.AtLeast(5),
				},
			},
			"reload": schema.BoolAttribute{
				Description: "Whether to reload the node network configuration after this interface is created, " +
					"updated or deleted (defaults to `true`). When `false`, the change is only staged on the node " +
					"and takes effect on the next reload. Any reload on the node, including one triggered by " +
					"another resource, applies all staged changes.",
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(true),
			},
			// OVS internal port attributes
			"ovs_bridge": ovsBridgeRefAttribute("internal port"),
			"ovs_tag":    ovsTagAttribute("internal port"),
			"ovs_options": schema.StringAttribute{
				Description: "Additional OVS options for the internal port.",
				MarkdownDescription: "Additional OVS options for the internal port (`ovs_options`). " +
					"Use `ovs_tag` instead of the `tag` option: Proxmox VE manages it itself.",
				Optional: true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					ovsReservedOptionsValidator{reserved: []string{"tag"}},
				},
			},
		},
	}
}

func (r *ovsIntPortResource) Configure(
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

func (r *ovsIntPortResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan ovsIntPortResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	body := plan.exportToNetworkInterfaceCreateUpdateBody()

	err := r.client.Node(plan.NodeName.ValueString()).CreateNetworkInterface(ctx, body)
	if err != nil {
		resp.Diagnostics.AddError("Unable to Create OVS Internal Port", err.Error())

		return
	}

	plan.ID = types.StringValue(plan.NodeName.ValueString() + ":" + plan.Name.ValueString())

	found := r.read(ctx, &plan, &resp.Diagnostics)

	if !found && !resp.Diagnostics.HasError() {
		resp.Diagnostics.AddError(
			"Unable to Read OVS Internal Port After Creation",
			fmt.Sprintf("Interface %q on node %q could not be found", plan.Name.ValueString(), plan.NodeName.ValueString()),
		)
	}

	if resp.Diagnostics.HasError() {
		rollbackCreatedInterface(ctx, r.client.Node(plan.NodeName.ValueString()), plan.Name.ValueString(), &resp.Diagnostics)

		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)

	if plan.Reload.ValueBool() {
		reloadNodeNetwork(ctx, r.client, plan.NodeName.ValueString(), plan.Timeout.ValueInt64(), &resp.Diagnostics)
	}
}

func (r *ovsIntPortResource) read(ctx context.Context, model *ovsIntPortResourceModel, diags *diag.Diagnostics) bool {
	ifaces, err := r.client.Node(model.NodeName.ValueString()).ListNetworkInterfaces(ctx)
	if err != nil {
		diags.AddError("Unable to List Network Interfaces", err.Error())

		return false
	}

	for _, iface := range ifaces {
		if iface.Iface != model.Name.ValueString() {
			continue
		}

		if err = model.importFromNetworkInterfaceList(iface); err != nil {
			diags.AddError("Unable to Read OVS Internal Port", err.Error())

			return false
		}

		return true
	}

	return false
}

// Read reads an OVS internal port interface.
func (r *ovsIntPortResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ovsIntPortResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if state.Reload.IsNull() {
		state.Reload = types.BoolValue(true)
	}

	found := r.read(ctx, &state, &resp.Diagnostics)

	if resp.Diagnostics.HasError() {
		return
	}

	if !found {
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update updates an OVS internal port interface.
func (r *ovsIntPortResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state ovsIntPortResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	body := plan.exportToNetworkInterfaceCreateUpdateBody()

	var toDelete []string

	attribute.CheckDelete(plan.Address, state.Address, &toDelete, "cidr")
	attribute.CheckDelete(plan.Address6, state.Address6, &toDelete, "cidr6")
	attribute.CheckDelete(plan.MTU, state.MTU, &toDelete, "mtu")
	attribute.CheckDelete(plan.Gateway, state.Gateway, &toDelete, "gateway")
	attribute.CheckDelete(plan.Gateway6, state.Gateway6, &toDelete, "gateway6")
	attribute.CheckDelete(plan.Comment, state.Comment, &toDelete, "comments")
	attribute.CheckDelete(plan.OVSTag, state.OVSTag, &toDelete, "ovs_tag")
	attribute.CheckDelete(plan.OVSOptions, state.OVSOptions, &toDelete, "ovs_options")

	if len(toDelete) > 0 {
		body.Delete = toDelete
	}

	err := r.client.Node(plan.NodeName.ValueString()).UpdateNetworkInterface(ctx, plan.Name.ValueString(), body)
	if err != nil {
		resp.Diagnostics.AddError("Unable to Update OVS Internal Port", err.Error())

		return
	}

	found := r.read(ctx, &plan, &resp.Diagnostics)

	if resp.Diagnostics.HasError() {
		return
	}

	if !found {
		resp.Diagnostics.AddError(
			"Unable to Read OVS Internal Port After Update",
			fmt.Sprintf("Interface %q on node %q could not be found", plan.Name.ValueString(), plan.NodeName.ValueString()),
		)

		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)

	if plan.Reload.ValueBool() {
		reloadNodeNetwork(ctx, r.client, plan.NodeName.ValueString(), plan.Timeout.ValueInt64(), &resp.Diagnostics)
	}
}

// Delete deletes an OVS internal port interface.
func (r *ovsIntPortResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ovsIntPortResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.Node(state.NodeName.ValueString()).DeleteNetworkInterface(ctx, state.Name.ValueString())
	if err != nil && !errors.Is(err, api.ErrResourceDoesNotExist) {
		resp.Diagnostics.AddError("Unable to Delete OVS Internal Port", err.Error())

		return
	}

	if state.Reload.IsNull() || state.Reload.ValueBool() {
		reloadNodeNetwork(ctx, r.client, state.NodeName.ValueString(), state.Timeout.ValueInt64(), &resp.Diagnostics)
	}
}

func (r *ovsIntPortResource) ImportState(
	ctx context.Context,
	req resource.ImportStateRequest,
	resp *resource.ImportStateResponse,
) {
	nodeName, iface, err := parseImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Unable to Import OVS Internal Port", err.Error())

		return
	}

	state := ovsIntPortResourceModel{
		ID:       types.StringValue(req.ID),
		NodeName: types.StringValue(nodeName),
		Name:     types.StringValue(iface),
		Timeout:  types.Int64Value(int64(nodes.NetworkReloadTimeout.Seconds())),
		Reload:   types.BoolValue(true),
	}

	found := r.read(ctx, &state, &resp.Diagnostics)

	if resp.Diagnostics.HasError() {
		return
	}

	if !found {
		resp.Diagnostics.AddError(
			"OVS Internal Port Not Found",
			fmt.Sprintf("Interface %q on node %q was not found", iface, nodeName),
		)

		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}
