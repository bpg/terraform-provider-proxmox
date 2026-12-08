/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package network

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/bpg/terraform-provider-proxmox/fwprovider/attribute"
	"github.com/bpg/terraform-provider-proxmox/proxmox"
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

	for _, token := range strings.Fields(req.ConfigValue.ValueString()) {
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

// ovsTagPtrFromValue converts the `ovs_tag` attribute to the API representation.
func ovsTagPtrFromValue(v types.Int64) *string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}

	s := strconv.FormatInt(v.ValueInt64(), 10)

	return &s
}

// ovsTagAndOptionsFromIface reads `ovs_tag` and `ovs_options` from the API.
//
// PVE writes the tag of OVS ports and bonds into `ovs_options` as `tag=N`, but only extracts it back into `ovs_tag`
// for ports, so a `tag=N` token left in `ovs_options` is read as the tag here. PVE also rebuilds `ovs_options` from
// a hash, which can reorder the options: when the tokens match the current value, the current value is kept.
func ovsTagAndOptionsFromIface(
	iface *nodes.NetworkInterfaceListResponseData,
	current types.String,
) (types.Int64, types.String) {
	tag := types.Int64Null()

	if iface.OVSTag != nil {
		tag = types.Int64Value(int64(*iface.OVSTag))
	}

	var rest []string

	if iface.OVSOptions != nil {
		for _, token := range strings.Fields(*iface.OVSOptions) {
			if v, ok := strings.CutPrefix(token, "tag="); ok {
				if n, err := strconv.ParseInt(v, 10, 64); err == nil {
					if tag.IsNull() {
						tag = types.Int64Value(n)
					}

					continue
				}
			}

			rest = append(rest, token)
		}
	}

	return tag, ovsOptionsValue(current, rest)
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

// parseImportID splits a `node_name:iface` import identifier.
func parseImportID(id string) (string, string, error) {
	parts := strings.Split(id, ":")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("expected import identifier with format: `node_name:iface`. Got: %q", id)
	}

	return parts[0], parts[1], nil
}
