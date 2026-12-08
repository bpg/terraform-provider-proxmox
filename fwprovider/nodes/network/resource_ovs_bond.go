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
	"regexp"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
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
	"github.com/bpg/terraform-provider-proxmox/proxmox"
	"github.com/bpg/terraform-provider-proxmox/proxmox/api"
	"github.com/bpg/terraform-provider-proxmox/proxmox/nodes"
)

var (
	_ resource.Resource                = &ovsBondResource{}
	_ resource.ResourceWithConfigure   = &ovsBondResource{}
	_ resource.ResourceWithImportState = &ovsBondResource{}
)

type ovsBondResourceModel struct {
	// Base attributes
	ID       types.String `tfsdk:"id"`
	NodeName types.String `tfsdk:"node_name"`
	Name     types.String `tfsdk:"name"`
	MTU      types.Int64  `tfsdk:"mtu"`
	Comment  types.String `tfsdk:"comment"`
	Timeout  types.Int64  `tfsdk:"timeout_reload"`
	Reload   types.Bool   `tfsdk:"reload"`
	// OVS bond attributes
	OVSBridge  types.String `tfsdk:"ovs_bridge"`
	Slaves     types.Set    `tfsdk:"slaves"`
	BondMode   types.String `tfsdk:"bond_mode"`
	OVSTag     types.Int64  `tfsdk:"ovs_tag"`
	OVSOptions types.String `tfsdk:"ovs_options"`
}

func (m *ovsBondResourceModel) exportToNetworkInterfaceCreateUpdateBody(
	ctx context.Context,
	diags *diag.Diagnostics,
) *nodes.NetworkInterfaceCreateUpdateRequestBody {
	body := &nodes.NetworkInterfaceCreateUpdateRequestBody{
		Iface: m.Name.ValueString(),
		Type:  ovsBondType,
	}

	body.MTU = attribute.Int64PtrFromValue(m.MTU)
	body.Comments = attribute.StringPtrFromValue(m.Comment)
	body.OVSBridge = attribute.StringPtrFromValue(m.OVSBridge)
	body.BondMode = attribute.StringPtrFromValue(m.BondMode)
	body.OVSTag = ovsTagPtrFromValue(m.OVSTag)
	body.OVSOptions = attribute.StringPtrFromValue(m.OVSOptions)

	if attribute.IsDefined(m.Slaves) {
		var slaves []string

		d := m.Slaves.ElementsAs(ctx, &slaves, false)
		diags.Append(d...)

		if d.HasError() {
			return body
		}

		var sanitized []string

		for _, s := range slaves {
			s = strings.TrimSpace(s)
			if len(s) > 0 {
				sanitized = append(sanitized, s)
			}
		}

		sort.Strings(sanitized)
		ovsBonds := strings.Join(sanitized, " ")

		if len(ovsBonds) > 0 {
			body.OVSBonds = &ovsBonds
		}
	}

	return body
}

func (m *ovsBondResourceModel) importFromNetworkInterfaceList(
	ctx context.Context,
	iface *nodes.NetworkInterfaceListResponseData,
) error {
	if err := checkIfaceType(iface, ovsBondType); err != nil {
		return err
	}

	m.MTU = mtuValueFromIface(iface)

	// When comments is nil in PVE (e.g. after setting comment=""), we preserve the model's
	// current value to avoid "inconsistent result after apply" errors. The CheckDelete in
	// Update handles actual comment removal.
	if iface.Comments != nil {
		m.Comment = types.StringValue(strings.TrimSpace(*iface.Comments))
	}

	m.OVSBridge = optionalTrimmedString(iface.OVSBridge)
	m.BondMode = optionalTrimmedString(iface.BondMode)
	m.OVSTag, m.OVSOptions = ovsTagAndOptionsFromIface(iface, m.OVSOptions)

	var slaves []string

	if iface.OVSBonds != nil {
		slaves = strings.Fields(*iface.OVSBonds)
	}

	sort.Strings(slaves)

	slavesSet, d := types.SetValueFrom(ctx, types.StringType, slaves)
	if d.HasError() {
		return fmt.Errorf("failed to parse OVS bond slaves: %v", slaves)
	}

	m.Slaves = slavesSet

	return nil
}

// NewOVSBondResource creates a new resource for managing Open vSwitch bond network interfaces.
func NewOVSBondResource() resource.Resource {
	return &ovsBondResource{}
}

type ovsBondResource struct {
	client proxmox.Client
}

func (r *ovsBondResource) Metadata(
	_ context.Context,
	_ resource.MetadataRequest,
	resp *resource.MetadataResponse,
) {
	resp.TypeName = "proxmox_network_ovs_bond"
}

// Schema defines the schema for the resource.
func (r *ovsBondResource) Schema(
	_ context.Context,
	_ resource.SchemaRequest,
	resp *resource.SchemaResponse,
) {
	resp.Schema = schema.Schema{
		Description: "Manages an Open vSwitch (OVS) bond network interface in a Proxmox VE node.",
		MarkdownDescription: "Manages an Open vSwitch (OVS) bond network interface in a Proxmox VE node.\n\n" +
			"~> The `openvswitch-switch` package must be installed on the node.\n\n" +
			"-> Proxmox VE adds the bond to the `ovs_ports` of its `ovs_bridge` on create and removes it on delete. " +
			"Leave `ports` unset on the `proxmox_network_ovs_bridge` resource, or list the bond there as well.",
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
				MarkdownDescription: "The interface name. Must be `bond[N]`, where 0 ≤ N (e.g. bond0, bond1): " +
					"Proxmox VE only recognizes OVS bonds with such names when it reads the network configuration.",
				Required: true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(regexp.MustCompile(`^bond\d{1,6}$`), "must be `bond[N]`, e.g. bond1"),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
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
			// OVS Bond attributes
			"ovs_bridge": ovsBridgeRefAttribute("bond"),
			"slaves": schema.SetAttribute{
				Description:         "The bond member interfaces.",
				MarkdownDescription: "The bond member interfaces (`ovs_bonds`), e.g. `[\"ens1f0\", \"ens2f0\"]`.",
				Required:            true,
				ElementType:         types.StringType,
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(2),
				},
			},
			"bond_mode": schema.StringAttribute{
				Description: "The OVS bonding mode.",
				MarkdownDescription: "The OVS bonding mode. Possible values are `active-backup`, `balance-slb`, " +
					"`lacp-balance-slb`, `lacp-balance-tcp`.",
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
				Validators: []validator.String{
					stringvalidator.OneOf(
						"active-backup",
						"balance-slb",
						"lacp-balance-slb",
						"lacp-balance-tcp",
					),
				},
			},
			"ovs_tag": ovsTagAttribute("bond"),
			"ovs_options": schema.StringAttribute{
				Description: "Additional OVS options for the bond.",
				MarkdownDescription: "Additional OVS options for the bond (`ovs_options`), e.g. " +
					"`other_config:lacp-time=fast`. Use `bond_mode` and `ovs_tag` instead of the `bond_mode`, `lacp` " +
					"and `tag` options: Proxmox VE manages those itself.",
				Optional: true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					ovsReservedOptionsValidator{reserved: []string{"bond_mode", "lacp", "tag"}},
				},
			},
		},
	}
}

func (r *ovsBondResource) Configure(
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

func (r *ovsBondResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan ovsBondResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	body := plan.exportToNetworkInterfaceCreateUpdateBody(ctx, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.Node(plan.NodeName.ValueString()).CreateNetworkInterface(ctx, body)
	if err != nil {
		resp.Diagnostics.AddError("Unable to Create OVS Bond", err.Error())

		return
	}

	plan.ID = types.StringValue(plan.NodeName.ValueString() + ":" + plan.Name.ValueString())

	found := r.read(ctx, &plan, &resp.Diagnostics)

	if !found && !resp.Diagnostics.HasError() {
		resp.Diagnostics.AddError(
			"Unable to Read OVS Bond After Creation",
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

func (r *ovsBondResource) read(ctx context.Context, model *ovsBondResourceModel, diags *diag.Diagnostics) bool {
	ifaces, err := r.client.Node(model.NodeName.ValueString()).ListNetworkInterfaces(ctx)
	if err != nil {
		diags.AddError("Unable to List Network Interfaces", err.Error())

		return false
	}

	for _, iface := range ifaces {
		if iface.Iface != model.Name.ValueString() {
			continue
		}

		if err = model.importFromNetworkInterfaceList(ctx, iface); err != nil {
			diags.AddError("Unable to Read OVS Bond", err.Error())

			return false
		}

		return true
	}

	return false
}

// Read reads an OVS Bond interface.
func (r *ovsBondResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ovsBondResourceModel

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

// Update updates an OVS Bond interface.
func (r *ovsBondResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state ovsBondResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	body := plan.exportToNetworkInterfaceCreateUpdateBody(ctx, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	var toDelete []string

	attribute.CheckDelete(plan.MTU, state.MTU, &toDelete, "mtu")
	attribute.CheckDelete(plan.Comment, state.Comment, &toDelete, "comments")
	attribute.CheckDelete(plan.OVSTag, state.OVSTag, &toDelete, "ovs_tag")
	attribute.CheckDelete(plan.OVSOptions, state.OVSOptions, &toDelete, "ovs_options")

	if len(toDelete) > 0 {
		body.Delete = toDelete
	}

	err := r.client.Node(plan.NodeName.ValueString()).UpdateNetworkInterface(ctx, plan.Name.ValueString(), body)
	if err != nil {
		resp.Diagnostics.AddError("Unable to Update OVS Bond", err.Error())

		return
	}

	found := r.read(ctx, &plan, &resp.Diagnostics)

	if resp.Diagnostics.HasError() {
		return
	}

	if !found {
		resp.Diagnostics.AddError(
			"Unable to Read OVS Bond After Update",
			fmt.Sprintf("Interface %q on node %q could not be found", plan.Name.ValueString(), plan.NodeName.ValueString()),
		)

		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)

	if plan.Reload.ValueBool() {
		reloadNodeNetwork(ctx, r.client, plan.NodeName.ValueString(), plan.Timeout.ValueInt64(), &resp.Diagnostics)
	}
}

// Delete deletes an OVS Bond interface.
func (r *ovsBondResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ovsBondResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.Node(state.NodeName.ValueString()).DeleteNetworkInterface(ctx, state.Name.ValueString())
	if err != nil && !errors.Is(err, api.ErrResourceDoesNotExist) {
		resp.Diagnostics.AddError("Unable to Delete OVS Bond", err.Error())

		return
	}

	if state.Reload.IsNull() || state.Reload.ValueBool() {
		reloadNodeNetwork(ctx, r.client, state.NodeName.ValueString(), state.Timeout.ValueInt64(), &resp.Diagnostics)
	}
}

func (r *ovsBondResource) ImportState(
	ctx context.Context,
	req resource.ImportStateRequest,
	resp *resource.ImportStateResponse,
) {
	nodeName, iface, err := parseImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Unable to Import OVS Bond", err.Error())

		return
	}

	state := ovsBondResourceModel{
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
			"OVS Bond Not Found",
			fmt.Sprintf("Interface %q on node %q was not found", iface, nodeName),
		)

		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}
