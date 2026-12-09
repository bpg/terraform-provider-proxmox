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
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/bpg/terraform-provider-proxmox/fwprovider/attribute"
	"github.com/bpg/terraform-provider-proxmox/proxmox"
	"github.com/bpg/terraform-provider-proxmox/proxmox/api"
	"github.com/bpg/terraform-provider-proxmox/proxmox/nodes"
)

const (
	ovsBondType    = "OVSBond"
	ovsIntPortType = "OVSIntPort"
)

// ovsBridgeRefAttribute is the `ovs_bridge` attribute shared by OVS bonds and internal ports.
func ovsBridgeRefAttribute(kind string) schema.StringAttribute {
	return schema.StringAttribute{
		Description: fmt.Sprintf("The OVS bridge the %s is attached to.", kind),
		MarkdownDescription: fmt.Sprintf("The OVS bridge the %s is attached to (`ovs_bridge`). ", kind) +
			"The bridge must exist before this interface is created. Changing it forces a new resource.",
		Required: true,
		Validators: []validator.String{
			stringvalidator.LengthAtLeast(1),
		},
		PlanModifiers: []planmodifier.String{
			stringplanmodifier.RequiresReplace(),
		},
	}
}

// ovsTagAttribute is the `ovs_tag` attribute shared by OVS bonds and internal ports.
func ovsTagAttribute(kind string) schema.Int64Attribute {
	return schema.Int64Attribute{
		Description:         fmt.Sprintf("The VLAN tag of the %s.", kind),
		MarkdownDescription: fmt.Sprintf("The VLAN tag of the %s (`ovs_tag`), 1 - 4094.", kind),
		Optional:            true,
		Validators: []validator.Int64{
			int64validator.Between(1, 4094),
		},
	}
}

// ovsReservedOptionsValidator rejects `ovs_options` that set options PVE derives from other attributes.
type ovsReservedOptionsValidator struct {
	reserved []string
}

func (v ovsReservedOptionsValidator) Description(_ context.Context) string {
	return fmt.Sprintf("must not set the %s options", strings.Join(v.reserved, ", "))
}

func (v ovsReservedOptionsValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v ovsReservedOptionsValidator) ValidateString(
	_ context.Context,
	req validator.StringRequest,
	resp *validator.StringResponse,
) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	for token := range strings.FieldsSeq(req.ConfigValue.ValueString()) {
		key, _, _ := strings.Cut(token, "=")

		if slices.Contains(v.reserved, key) {
			resp.Diagnostics.AddAttributeError(
				req.Path,
				"Invalid OVS Option",
				fmt.Sprintf("The %q option is managed by Proxmox VE from a dedicated attribute and must not be set "+
					"in ovs_options (reserved: %s).", key, strings.Join(v.reserved, ", ")),
			)
		}
	}
}

// ovsIfaceNameValidator matches the interface names PVE accepts for OVS bonds and internal ports.
func ovsIfaceNameValidator() validator.String {
	return stringvalidator.RegexMatches(
		regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,9}$`),
		`must contain only letters, numbers, and underscores (_), start with a letter, `+
			`and be no longer than 10 characters`,
	)
}

// ovsIntPortReservedNameRE matches the names PVE assigns a type by name before it looks at `ovs_type`
// (PVE/Network/Interfaces.pm): such an internal port would be read back as a bond or a physical interface.
var ovsIntPortReservedNameRE = regexp.MustCompile(`^(?:(?:bond|eth|nic|if)\d+|en.*|ib.*)$`)

// ovsIntPortNameValidator rejects internal port names that PVE would not read back as an OVSIntPort.
type ovsIntPortNameValidator struct{}

func (v ovsIntPortNameValidator) Description(_ context.Context) string {
	return "must not be a name Proxmox VE types by name: bond<N>, eth<N>, nic<N>, if<N>, or starting with en or ib"
}

func (v ovsIntPortNameValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v ovsIntPortNameValidator) ValidateString(
	_ context.Context,
	req validator.StringRequest,
	resp *validator.StringResponse,
) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	if name := req.ConfigValue.ValueString(); ovsIntPortReservedNameRE.MatchString(name) {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid OVS Internal Port Name",
			fmt.Sprintf("Proxmox VE assigns %q a type by its name (bond<N>, eth<N>, nic<N>, if<N>, or a name "+
				"starting with en or ib), so it would not be read back as an OVS internal port. Choose another name.", name),
		)
	}
}

// ovsTagPtrFromValue converts the `ovs_tag` attribute to the API representation.
func ovsTagPtrFromValue(v types.Int64) *string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}

	s := strconv.FormatInt(v.ValueInt64(), 10)

	return &s
}

// ovsTagFromIface reads `ovs_tag` from the API. PVE moves the `tag=N` option of OVS bonds, ports and internal
// ports into `ovs_tag` when it reads the network configuration.
func ovsTagFromIface(iface *nodes.NetworkInterfaceListResponseData) types.Int64 {
	if iface.OVSTag == nil {
		return types.Int64Null()
	}

	return types.Int64Value(int64(*iface.OVSTag))
}

// ovsOptionsValue returns the `ovs_options` attribute for the tokens PVE returned, keeping the current value when it
// holds the same tokens in a different order.
func ovsOptionsValue(current types.String, tokens []string) types.String {
	if len(tokens) == 0 {
		return types.StringNull()
	}

	if attribute.IsDefined(current) && sameTokens(strings.Fields(current.ValueString()), tokens) {
		return current
	}

	return types.StringValue(strings.Join(tokens, " "))
}

func sameTokens(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}

	a = slices.Clone(a)
	b = slices.Clone(b)

	slices.Sort(a)
	slices.Sort(b)

	return slices.Equal(a, b)
}

// ovsAttachedPorts returns the OVS bonds and internal ports attached to the bridge through their `ovs_bridge`.
// PVE adds such interfaces to the bridge's `ovs_ports` itself when it creates them, and removes them when it deletes
// them, so they are not part of the bridge's `ports` attribute.
func ovsAttachedPorts(ifaces []*nodes.NetworkInterfaceListResponseData, bridge string) map[string]struct{} {
	attached := map[string]struct{}{}

	for _, iface := range ifaces {
		if iface == nil || (iface.Type != ovsBondType && iface.Type != ovsIntPortType) {
			continue
		}

		if iface.OVSBridge != nil && strings.TrimSpace(*iface.OVSBridge) == bridge {
			attached[iface.Iface] = struct{}{}
		}
	}

	return attached
}

// ovsOwnedPorts returns the members of a bridge's `ovs_ports` that the bridge owns: everything except the attached
// bonds and internal ports.
func ovsOwnedPorts(ovsPorts *string, attached map[string]struct{}) []string {
	if ovsPorts == nil {
		return nil
	}

	ports := strings.Fields(*ovsPorts)
	owned := make([]string, 0, len(ports))

	for _, port := range ports {
		if _, ok := attached[port]; !ok {
			owned = append(owned, port)
		}
	}

	slices.Sort(owned)

	return owned
}

// ovsPortsForWrite returns the `ovs_ports` value to send for the bridge: the owned ports from the configuration plus
// the attached bonds and internal ports, which PVE would otherwise detach. Empty means no ports.
func ovsPortsForWrite(owned []string, attached map[string]struct{}) string {
	all := make([]string, 0, len(owned)+len(attached))

	for _, port := range owned {
		if port = strings.TrimSpace(port); port != "" && !slices.Contains(all, port) {
			all = append(all, port)
		}
	}

	for port := range attached {
		if !slices.Contains(all, port) {
			all = append(all, port)
		}
	}

	slices.Sort(all)

	return strings.Join(all, " ")
}

// mtuValueFromIface converts the API `mtu` to the attribute value.
func mtuValueFromIface(iface *nodes.NetworkInterfaceListResponseData) types.Int64 {
	if iface.MTU == nil {
		return types.Int64Null()
	}

	v, err := strconv.Atoi(*iface.MTU)
	if err != nil {
		return types.Int64Null()
	}

	return types.Int64Value(int64(v))
}

// ovsOptionsFromIface reads `ovs_options` from the API, ignoring option order (see ovsOptionsValue).
func ovsOptionsFromIface(iface *nodes.NetworkInterfaceListResponseData, current types.String) types.String {
	if iface.OVSOptions == nil {
		return types.StringNull()
	}

	return ovsOptionsValue(current, strings.Fields(*iface.OVSOptions))
}

// optionalTrimmedString converts an optional API string to a null-when-empty attribute value.
func optionalTrimmedString(s *string) types.String {
	if s == nil || strings.TrimSpace(*s) == "" {
		return types.StringNull()
	}

	return types.StringValue(strings.TrimSpace(*s))
}

// checkIfaceType reports an error when PVE returns the interface with a different type than expected.
func checkIfaceType(iface *nodes.NetworkInterfaceListResponseData, want string) error {
	if iface.Type != "" && iface.Type != want {
		return fmt.Errorf("interface %q is of type %q, expected %q", iface.Iface, iface.Type, want)
	}

	return nil
}

// lookupNetworkInterface returns the interface from the node's interface list. A missing entry is not proof that the
// interface is gone (ADR-005), so a list miss is confirmed with the interface's own GET. It returns nil when the
// interface does not exist; when a request fails, it adds an error with the given summary and returns nil.
func lookupNetworkInterface(
	ctx context.Context,
	client proxmox.Client,
	nodeName string,
	name string,
	summary string,
	diags *diag.Diagnostics,
) *nodes.NetworkInterfaceListResponseData {
	ifaces, err := client.Node(nodeName).ListNetworkInterfaces(ctx)
	if err != nil {
		diags.AddError(summary, fmt.Sprintf("Could not list the network interfaces of node %q: %s", nodeName, err.Error()))

		return nil
	}

	for _, iface := range ifaces {
		if iface != nil && iface.Iface == name {
			return iface
		}
	}

	iface, err := client.Node(nodeName).GetNetworkInterface(ctx, name)
	if err != nil {
		if !errors.Is(err, api.ErrResourceDoesNotExist) {
			diags.AddError(summary, err.Error())
		}

		return nil
	}

	return iface
}

// deleteOVSInterface deletes an OVS interface and, unless `reload` is false, reloads the node network. An interface
// that is already gone counts as deleted.
func deleteOVSInterface(
	ctx context.Context,
	client proxmox.Client,
	kind string,
	nodeName types.String,
	name types.String,
	reload types.Bool,
	timeout types.Int64,
	diags *diag.Diagnostics,
) {
	err := client.Node(nodeName.ValueString()).DeleteNetworkInterface(ctx, name.ValueString())
	if err != nil && !errors.Is(err, api.ErrResourceDoesNotExist) {
		diags.AddError(fmt.Sprintf("Unable to Delete %s %q", kind, name.ValueString()), err.Error())

		return
	}

	if reload.IsNull() || reload.ValueBool() {
		reloadNodeNetwork(ctx, client, nodeName.ValueString(), timeout.ValueInt64(), diags)
	}
}

// reloadNodeNetwork reloads the network configuration of a node within the given timeout.
func reloadNodeNetwork(
	ctx context.Context,
	client proxmox.Client,
	nodeName string,
	timeoutSeconds int64,
	diags *diag.Diagnostics,
) {
	reloadCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutSeconds)*time.Second)
	defer cancel()

	err := client.Node(nodeName).ReloadNetworkConfiguration(reloadCtx)
	if err != nil {
		diags.AddError(
			"Unable to Reload Network Configuration",
			fmt.Sprintf("Could not reload network configuration on node %q: %s", nodeName, err.Error()),
		)
	}
}

// importOVSInterface imports an OVS interface from a `node_name:iface` identifier: newModel builds the model with the
// identity attributes and defaults, and read fills in the rest from the node.
func importOVSInterface[M any](
	ctx context.Context,
	req resource.ImportStateRequest,
	resp *resource.ImportStateResponse,
	kind string,
	newModel func(nodeName, iface string) *M,
	read func(ctx context.Context, model *M, diags *diag.Diagnostics) bool,
) {
	nodeName, iface, err := parseImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Unable to Import %s %q", kind, req.ID), err.Error())

		return
	}

	model := newModel(nodeName, iface)

	found := read(ctx, model, &resp.Diagnostics)

	if resp.Diagnostics.HasError() {
		return
	}

	if !found {
		resp.Diagnostics.AddError(
			fmt.Sprintf("%s %q Not Found", kind, iface),
			fmt.Sprintf("Interface %q on node %q was not found", iface, nodeName),
		)

		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, *model)...)
}

// parseImportID splits a `node_name:iface` import identifier.
func parseImportID(id string) (string, string, error) {
	parts := strings.Split(id, ":")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("expected import identifier with format: `node_name:iface`. Got: %q", id)
	}

	return parts[0], parts[1], nil
}
