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
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/bpg/terraform-provider-proxmox/fwprovider/attribute"
	"github.com/bpg/terraform-provider-proxmox/fwprovider/config"
	customtypes "github.com/bpg/terraform-provider-proxmox/fwprovider/types"
	"github.com/bpg/terraform-provider-proxmox/proxmox"
	"github.com/bpg/terraform-provider-proxmox/proxmox/api"
	"github.com/bpg/terraform-provider-proxmox/proxmox/nodes"
	proxmoxtypes "github.com/bpg/terraform-provider-proxmox/proxmox/types"
)

const ovsBridgeType = "OVSBridge"

var (
	_ resource.Resource                = &ovsBridgeResource{}
	_ resource.ResourceWithConfigure   = &ovsBridgeResource{}
	_ resource.ResourceWithImportState = &ovsBridgeResource{}
)

type ovsBridgeResourceModel struct {
	// Base attributes
	ID        types.String            `tfsdk:"id"`
	NodeName  types.String            `tfsdk:"node_name"`
	Name      types.String            `tfsdk:"name"`
	Address   customtypes.IPCIDRValue `tfsdk:"address"`
	Gateway   customtypes.IPAddrValue `tfsdk:"gateway"`
	Address6  customtypes.IPCIDRValue `tfsdk:"address6"`
	Gateway6  customtypes.IPAddrValue `tfsdk:"gateway6"`
	Autostart types.Bool              `tfsdk:"autostart"`
	MTU       types.Int64             `tfsdk:"mtu"`
	Comment   types.String            `tfsdk:"comment"`
	Timeout   types.Int64             `tfsdk:"timeout_reload"`
	Reload    types.Bool              `tfsdk:"reload"`
	// OVS bridge attributes
	Ports      types.Set    `tfsdk:"ports"`
	OVSOptions types.String `tfsdk:"ovs_options"`
}

// exportToNetworkInterfaceCreateUpdateBody builds the request body without `ovs_ports`, which depends on the
// configuration and on the attached interfaces, so Create and Update set it.
func (m *ovsBridgeResourceModel) exportToNetworkInterfaceCreateUpdateBody() *nodes.NetworkInterfaceCreateUpdateRequestBody {
	body := &nodes.NetworkInterfaceCreateUpdateRequestBody{
		Iface:     m.Name.ValueString(),
		Type:      ovsBridgeType,
		Autostart: proxmoxtypes.CustomBool(m.Autostart.ValueBool()).Pointer(),
	}

	body.CIDR = m.Address.ValueStringPointer()
	body.Gateway = m.Gateway.ValueStringPointer()
	body.CIDR6 = m.Address6.ValueStringPointer()
	body.Gateway6 = m.Gateway6.ValueStringPointer()

	body.MTU = attribute.Int64PtrFromValue(m.MTU)

	body.Comments = attribute.StringPtrFromValue(m.Comment)
	body.OVSOptions = attribute.StringPtrFromValue(m.OVSOptions)

	return body
}

// ownedPorts returns the configured `ports`, trimmed, without empty entries.
func (m *ovsBridgeResourceModel) ownedPorts(ctx context.Context, diags *diag.Diagnostics) []string {
	var ports []string

	if !attribute.IsDefined(m.Ports) {
		return ports
	}

	diags.Append(m.Ports.ElementsAs(ctx, &ports, false)...)

	owned := make([]string, 0, len(ports))

	for _, port := range ports {
		if port = strings.TrimSpace(port); port != "" {
			owned = append(owned, port)
		}
	}

	return owned
}

// importFromNetworkInterfaceList reads the bridge. `attached` holds the OVS bonds and internal ports attached to the
// bridge (see ovsAttachedPorts): they are left out of `ports`.
func (m *ovsBridgeResourceModel) importFromNetworkInterfaceList(
	ctx context.Context,
	iface *nodes.NetworkInterfaceListResponseData,
	attached map[string]struct{},
) error {
	if err := checkIfaceType(iface, ovsBridgeType); err != nil {
		return err
	}

	m.Address = customtypes.NewIPCIDRPointerValue(iface.CIDR)
	m.Gateway = customtypes.NewIPAddrPointerValue(iface.Gateway)
	m.Address6 = customtypes.NewIPCIDRPointerValue(iface.CIDR6)
	m.Gateway6 = customtypes.NewIPAddrPointerValue(iface.Gateway6)

	m.Autostart = types.BoolPointerValue(iface.Autostart.PointerBool())
	if m.Autostart.IsNull() {
		m.Autostart = types.BoolValue(false)
	}

	m.MTU = mtuValueFromIface(iface)

	// When comments is nil in PVE (e.g. after setting comment=""), we preserve the model's
	// current value to avoid "inconsistent result after apply" errors. The CheckDelete in
	// Update handles actual comment removal.
	if iface.Comments != nil {
		m.Comment = types.StringValue(strings.TrimSpace(*iface.Comments))
	}

	m.OVSOptions = ovsOptionsFromIface(iface, m.OVSOptions)

	ports := ovsOwnedPorts(iface.OVSPorts, attached)

	if len(ports) > 0 {
		portsSet, d := types.SetValueFrom(ctx, types.StringType, ports)
		if d.HasError() {
			return fmt.Errorf("failed to parse OVS bridge ports: %s", *iface.OVSPorts)
		}

		m.Ports = portsSet
	} else if !attribute.IsDefined(m.Ports) || len(m.Ports.Elements()) > 0 {
		// Keep an explicitly configured empty set as-is to stay consistent with the plan;
		// otherwise there are no ports, which is represented as null.
		m.Ports = types.SetNull(types.StringType)
	}

	return nil
}

// NewOVSBridgeResource creates a new resource for managing Open vSwitch bridge network interfaces.
func NewOVSBridgeResource() resource.Resource {
	return &ovsBridgeResource{}
}

type ovsBridgeResource struct {
	client proxmox.Client
}

func (r *ovsBridgeResource) Metadata(
	_ context.Context,
	_ resource.MetadataRequest,
	resp *resource.MetadataResponse,
) {
	resp.TypeName = "proxmox_network_ovs_bridge"
}

// Schema defines the schema for the resource.
func (r *ovsBridgeResource) Schema(
	_ context.Context,
	_ resource.SchemaRequest,
	resp *resource.SchemaResponse,
) {
	resp.Schema = schema.Schema{
		Description: "Manages an Open vSwitch (OVS) bridge network interface in a Proxmox VE node.",
		MarkdownDescription: "Manages an Open vSwitch (OVS) bridge network interface in a Proxmox VE node.\n\n" +
			"~> The `openvswitch-switch` package must be installed on the node.\n\n" +
			"-> `ports` holds the interfaces the bridge owns, such as physical NICs. OVS bonds and internal ports " +
			"attach themselves to the bridge through their `ovs_bridge` attribute: they are not listed in `ports`, " +
			"and the provider keeps them attached when it updates the bridge's ports.\n\n" +
			"~> Proxmox VE hides bridges from the interface list (`GET /nodes/{node}/network`) when the API user lacks " +
			"`SDN.Audit` or `SDN.Use` on `/sdn/zones/localnetwork/<iface>` (a grant on `/` propagates). " +
			"When a refresh or the read after an update does not find the bridge in the interface list, the provider " +
			"looks it up with `GET /nodes/{node}/network/{iface}`, which needs `Sys.Audit` on `/nodes/{node}`.",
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
				MarkdownDescription: "The interface name. Commonly vmbr[N], where 0 ≤ N ≤ 4094 (vmbr0 - vmbr4094), but " +
					"can be any string containing only letters, numbers, and underscores (_), " +
					"starting with a letter and at most 10 characters long.",
				Required: true,
				Validators: []validator.String{
					ovsIfaceNameValidator(),
				},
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
			"autostart": schema.BoolAttribute{
				Description: "Automatically start interface on boot (defaults to `true`).",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(true),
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
			// OVS Bridge attributes
			"ports": schema.SetAttribute{
				Description: "The interfaces the OVS bridge owns, e.g. physical NICs.",
				MarkdownDescription: "The interfaces the OVS bridge owns (part of `ovs_ports`), e.g. physical NICs. " +
					"OVS bonds and internal ports attached through their `ovs_bridge` are not listed here: Proxmox VE " +
					"adds them to `ovs_ports` itself, and the provider keeps them when it writes this attribute. " +
					"When unset, the provider reports the current ports without managing them.",
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
				PlanModifiers: []planmodifier.Set{
					setplanmodifier.UseStateForUnknown(),
				},
			},
			"ovs_options": schema.StringAttribute{
				Description:         "Additional OVS options for the bridge.",
				MarkdownDescription: "Additional OVS options for the bridge (`ovs_options`), e.g. `rstp_enable=true`.",
				Optional:            true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
		},
	}
}

func (r *ovsBridgeResource) Configure(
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

func (r *ovsBridgeResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan, config ovsBridgeResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)

	if resp.Diagnostics.HasError() {
		return
	}

	name := plan.Name.ValueString()
	body := plan.exportToNetworkInterfaceCreateUpdateBody()

	// `ovs_ports` is only sent when `ports` is configured; a new bridge has nothing attached yet.
	if !config.Ports.IsNull() {
		if ports := ovsPortsForWrite(plan.ownedPorts(ctx, &resp.Diagnostics), nil); ports != "" {
			body.OVSPorts = &ports
		}
	}

	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.Node(plan.NodeName.ValueString()).CreateNetworkInterface(ctx, body)
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Unable to Create OVS Bridge %q", name), err.Error())

		return
	}

	plan.ID = types.StringValue(plan.NodeName.ValueString() + ":" + plan.Name.ValueString())

	found := r.readConfirmed(ctx, &plan, &resp.Diagnostics)

	if !found && !resp.Diagnostics.HasError() {
		resp.Diagnostics.AddError(
			fmt.Sprintf("Unable to Read OVS Bridge %q After Creation", name),
			fmt.Sprintf(
				"Interface %q on node %q could not be found",
				plan.Name.ValueString(), plan.NodeName.ValueString()),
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

// listInterfaces returns the node's interfaces and the OVS bonds and internal ports attached to the bridge.
func (r *ovsBridgeResource) listInterfaces(
	ctx context.Context,
	model *ovsBridgeResourceModel,
	diags *diag.Diagnostics,
) ([]*nodes.NetworkInterfaceListResponseData, map[string]struct{}) {
	ifaces, err := r.client.Node(model.NodeName.ValueString()).ListNetworkInterfaces(ctx)
	if err != nil {
		diags.AddError(
			fmt.Sprintf("Unable to List Network Interfaces on Node %q", model.NodeName.ValueString()),
			err.Error(),
		)

		return nil, nil
	}

	return ifaces, ovsAttachedPorts(ifaces, model.Name.ValueString())
}

// readConfirmed reads the bridge from the node's interface list. A list miss is confirmed by the bridge's own GET:
// the list hides bridges the caller has no SDN permission on. A failed lookup is not evidence of absence and is
// reported as a diagnostic.
func (r *ovsBridgeResource) readConfirmed(ctx context.Context, model *ovsBridgeResourceModel, diags *diag.Diagnostics) bool {
	name := model.Name.ValueString()
	summary := fmt.Sprintf("Unable to Read OVS Bridge %q", name)

	ifaces, attached := r.listInterfaces(ctx, model, diags)

	if diags.HasError() {
		return false
	}

	for _, iface := range ifaces {
		if iface.Iface != name {
			continue
		}

		if err := model.importFromNetworkInterfaceList(ctx, iface, attached); err != nil {
			diags.AddError(summary, err.Error())

			return false
		}

		return true
	}

	iface, err := r.client.Node(model.NodeName.ValueString()).GetNetworkInterface(ctx, name)
	if err != nil {
		if !errors.Is(err, api.ErrResourceDoesNotExist) {
			diags.AddError(summary, err.Error())
		}

		return false
	}

	if err := model.importFromNetworkInterfaceList(ctx, iface, attached); err != nil {
		diags.AddError(summary, err.Error())

		return false
	}

	return true
}

// Read reads an OVS Bridge interface.
func (r *ovsBridgeResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ovsBridgeResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if state.Reload.IsNull() {
		state.Reload = types.BoolValue(true)
	}

	found := r.readConfirmed(ctx, &state, &resp.Diagnostics)

	if resp.Diagnostics.HasError() {
		return
	}

	if !found {
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update updates an OVS Bridge interface.
func (r *ovsBridgeResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state, config ovsBridgeResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)

	if resp.Diagnostics.HasError() {
		return
	}

	name := plan.Name.ValueString()
	body := plan.exportToNetworkInterfaceCreateUpdateBody()

	var toDelete []string

	attribute.CheckDelete(plan.Address, state.Address, &toDelete, "cidr")
	attribute.CheckDelete(plan.Address6, state.Address6, &toDelete, "cidr6")
	attribute.CheckDelete(plan.MTU, state.MTU, &toDelete, "mtu")
	attribute.CheckDelete(plan.Gateway, state.Gateway, &toDelete, "gateway")
	attribute.CheckDelete(plan.Gateway6, state.Gateway6, &toDelete, "gateway6")
	attribute.CheckDelete(plan.Comment, state.Comment, &toDelete, "comments")
	attribute.CheckDelete(plan.OVSOptions, state.OVSOptions, &toDelete, "ovs_options")

	// `ports` is optional+computed and the plan copies the state when it is unset, so only the configuration tells
	// whether the ports are managed. When they are, the attached bonds and internal ports are sent along: PVE
	// replaces `ovs_ports` as a whole and would detach them.
	if !config.Ports.IsNull() {
		_, attached := r.listInterfaces(ctx, &plan, &resp.Diagnostics)
		owned := plan.ownedPorts(ctx, &resp.Diagnostics)

		if resp.Diagnostics.HasError() {
			return
		}

		for _, port := range owned {
			if _, ok := attached[port]; ok {
				resp.Diagnostics.AddAttributeError(
					path.Root("ports"),
					fmt.Sprintf("Unable to Update OVS Bridge %q", name),
					fmt.Sprintf("%q is attached to the bridge through its own ovs_bridge attribute and must not be "+
						"listed in ports.", port),
				)
			}
		}

		if resp.Diagnostics.HasError() {
			return
		}

		if ports := ovsPortsForWrite(owned, attached); ports != "" {
			body.OVSPorts = &ports
		} else if attribute.IsDefined(state.Ports) && len(state.Ports.Elements()) > 0 {
			toDelete = append(toDelete, "ovs_ports")
		}
	}

	if len(toDelete) > 0 {
		body.Delete = toDelete
	}

	err := r.client.Node(plan.NodeName.ValueString()).UpdateNetworkInterface(ctx, name, body)
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Unable to Update OVS Bridge %q", name), err.Error())

		return
	}

	found := r.readConfirmed(ctx, &plan, &resp.Diagnostics)

	if resp.Diagnostics.HasError() {
		return
	}

	if !found {
		resp.Diagnostics.AddError(
			fmt.Sprintf("Unable to Read OVS Bridge %q After Update", name),
			fmt.Sprintf(
				"Interface %q on node %q could not be found",
				plan.Name.ValueString(), plan.NodeName.ValueString()),
		)

		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)

	if plan.Reload.ValueBool() {
		reloadNodeNetwork(ctx, r.client, plan.NodeName.ValueString(), plan.Timeout.ValueInt64(), &resp.Diagnostics)
	}
}

// Delete deletes an OVS Bridge interface.
func (r *ovsBridgeResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ovsBridgeResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	deleteOVSInterface(ctx, r.client, "OVS Bridge", state.NodeName, state.Name, state.Reload, state.Timeout, &resp.Diagnostics)
}

func (r *ovsBridgeResource) ImportState(
	ctx context.Context,
	req resource.ImportStateRequest,
	resp *resource.ImportStateResponse,
) {
	importOVSInterface(ctx, req, resp, "OVS Bridge", func(nodeName, iface string) *ovsBridgeResourceModel {
		return &ovsBridgeResourceModel{
			ID:       types.StringValue(req.ID),
			NodeName: types.StringValue(nodeName),
			Name:     types.StringValue(iface),
			Timeout:  types.Int64Value(int64(nodes.NetworkReloadTimeout.Seconds())),
			Reload:   types.BoolValue(true),
			Ports:    types.SetNull(types.StringType),
		}
	}, r.readConfirmed)
}
