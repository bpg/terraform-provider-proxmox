/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package options

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/bpg/terraform-provider-proxmox/fwprovider/attribute"
	customtypes "github.com/bpg/terraform-provider-proxmox/fwprovider/types"
	"github.com/bpg/terraform-provider-proxmox/fwprovider/types/stringset"
	"github.com/bpg/terraform-provider-proxmox/proxmox/cluster"
)

const (
	// ClusterOptionsNextIDLowerMaximum is the maximum number for the "lower" range for the next VM ID option.
	// Note that this value is not documented in the section about the cluster options in the Proxmox VE API explorer but
	// [in the sections about QEMU (POST)] as well as [the dedicated Proxmox VE documentations about QEMU/KVM].
	//
	// [in the sections about QEMU (POST)]: https://pve.proxmox.com/pve-docs/api-viewer/#/nodes/{node}/qemu
	// [the dedicated Proxmox VE documentations about QEMU/KVM]: https://pve.proxmox.com/pve-docs/pve-admin-guide.html#_strong_qm_strong_qemu_kvm_virtual_machine_manager
	ClusterOptionsNextIDLowerMaximum = 999999999

	// ClusterOptionsNextIDLowerMinimum is the minimum number for the "lower" range for the next VM ID option.
	// Note that this value is not documented in the section about the cluster options in the Proxmox VE API explorer but
	// [in the sections about QEMU (POST)] as well as [the dedicated Proxmox VE documentations about QEMU/KVM].
	//
	// [in the sections about QEMU (POST)]: https://pve.proxmox.com/pve-docs/api-viewer/#/nodes/{node}/qemu
	// [the dedicated Proxmox VE documentations about QEMU/KVM]: https://pve.proxmox.com/pve-docs/pve-admin-guide.html#_strong_qm_strong_qemu_kvm_virtual_machine_manager
	ClusterOptionsNextIDLowerMinimum = 100
)

type clusterOptionsModel struct {
	ID                             types.String               `tfsdk:"id"`
	BandwidthLimitClone            types.Int64                `tfsdk:"bandwidth_limit_clone"`
	BandwidthLimitDefault          types.Int64                `tfsdk:"bandwidth_limit_default"`
	BandwidthLimitMigration        types.Int64                `tfsdk:"bandwidth_limit_migration"`
	BandwidthLimitMove             types.Int64                `tfsdk:"bandwidth_limit_move"`
	BandwidthLimitRestore          types.Int64                `tfsdk:"bandwidth_limit_restore"`
	Console                        types.String               `tfsdk:"console"`
	CrsHA                          types.String               `tfsdk:"crs_ha"`
	CrsHAAutoRebalance             types.Bool                 `tfsdk:"crs_ha_auto_rebalance"`
	CrsHAAutoRebalanceHoldDuration types.Int64                `tfsdk:"crs_ha_auto_rebalance_hold_duration"`
	CrsHAAutoRebalanceMargin       types.Int64                `tfsdk:"crs_ha_auto_rebalance_margin"`
	CrsHAAutoRebalanceMethod       types.String               `tfsdk:"crs_ha_auto_rebalance_method"`
	CrsHAAutoRebalanceThreshold    types.Int64                `tfsdk:"crs_ha_auto_rebalance_threshold"`
	CrsHARebalanceOnStart          types.Bool                 `tfsdk:"crs_ha_rebalance_on_start"`
	Description                    types.String               `tfsdk:"description"`
	EmailFrom                      types.String               `tfsdk:"email_from"`
	HAShutdownPolicy               types.String               `tfsdk:"ha_shutdown_policy"`
	HTTPProxy                      types.String               `tfsdk:"http_proxy"`
	Keyboard                       types.String               `tfsdk:"keyboard"`
	Language                       types.String               `tfsdk:"language"`
	MacPrefix                      types.String               `tfsdk:"mac_prefix"`
	MaxWorkers                     types.Int64                `tfsdk:"max_workers"`
	MigrationNetwork               customtypes.IPCIDRValue    `tfsdk:"migration_cidr"`
	MigrationType                  types.String               `tfsdk:"migration_type"`
	NextID                         *clusterOptionsNextIDModel `tfsdk:"next_id"`
	Notify                         *clusterOptionsNotifyModel `tfsdk:"notify"`
	RegisteredTags                 stringset.Value            `tfsdk:"registered_tags"`
	TagStyle                       *tagStyleModel             `tfsdk:"tag_style"`
	UserTagAccess                  *userTagAccessModel        `tfsdk:"user_tag_access"`
}

type tagStyleModel struct {
	CaseSensitive types.Bool               `tfsdk:"case_sensitive"`
	ColorMap      map[string]tagColorModel `tfsdk:"color_map"`
	Ordering      types.String             `tfsdk:"ordering"`
	Shape         types.String             `tfsdk:"shape"`
}

type tagColorModel struct {
	Background types.String `tfsdk:"background"`
	Text       types.String `tfsdk:"text"`
}

type userTagAccessModel struct {
	UserAllow     types.String    `tfsdk:"user_allow"`
	UserAllowList stringset.Value `tfsdk:"user_allow_list"`
}

type clusterOptionsNextIDModel struct {
	Lower   types.Int64 `tfsdk:"lower"`
	Upper   types.Int64 `tfsdk:"upper"`
	Unique  types.Bool  `tfsdk:"unique"`
	Enforce types.Bool  `tfsdk:"enforce"`
}

type clusterOptionsNotifyModel struct {
	HAFencingMode        types.String `tfsdk:"ha_fencing_mode"`
	HAFencingTarget      types.String `tfsdk:"ha_fencing_target"`
	PackageUpdates       types.String `tfsdk:"package_updates"`
	PackageUpdatesTarget types.String `tfsdk:"package_updates_target"`
	Replication          types.String `tfsdk:"replication"`
	ReplicationTarget    types.String `tfsdk:"replication_target"`
}

// haData returns HA settings parameter string for API, HA settings are
// defined, otherwise empty string is returned.
func (m *clusterOptionsModel) haData() string {
	var haDataParams []string

	if attribute.IsDefined(m.HAShutdownPolicy) {
		haDataParams = append(haDataParams, fmt.Sprintf("shutdown_policy=%s", m.HAShutdownPolicy.ValueString()))
	}

	if len(haDataParams) > 0 {
		return strings.Join(haDataParams, ",")
	}

	return ""
}

// migrationData returns migration settings parameter string for API, if any of migration
// settings are defined, otherwise empty string is returned.
func (m *clusterOptionsModel) migrationData() string {
	var migrationDataParams []string

	if attribute.IsDefined(m.MigrationType) {
		migrationDataParams = append(migrationDataParams, fmt.Sprintf("type=%s", m.MigrationType.ValueString()))
	}

	if attribute.IsDefined(m.MigrationNetwork) {
		migrationDataParams = append(migrationDataParams, fmt.Sprintf("network=%s", m.MigrationNetwork.ValueString()))
	}

	if len(migrationDataParams) > 0 {
		return strings.Join(migrationDataParams, ",")
	}

	return ""
}

// nextIDData returns settings for the "next-id" parameter string of the Proxmox VE API, if defined, otherwise an empty
// string is returned. Unset attributes are left out, so that configurations without `unique` or `enforce` keep working
// on Proxmox VE releases that predate them.
func (m *clusterOptionsModel) nextIDData() string {
	var nextIDDataParams []string

	if m.NextID == nil {
		return ""
	}

	if attribute.IsDefined(m.NextID.Lower) {
		nextIDDataParams = append(nextIDDataParams, fmt.Sprintf("lower=%d", m.NextID.Lower.ValueInt64()))
	}

	if attribute.IsDefined(m.NextID.Upper) {
		nextIDDataParams = append(nextIDDataParams, fmt.Sprintf("upper=%d", m.NextID.Upper.ValueInt64()))
	}

	addBool := func(name string, v types.Bool) {
		if attribute.IsDefined(v) {
			value := "0"
			if v.ValueBool() {
				value = "1"
			}

			nextIDDataParams = append(nextIDDataParams, fmt.Sprintf("%s=%s", name, value))
		}
	}

	addBool("unique", m.NextID.Unique)
	addBool("enforce", m.NextID.Enforce)

	if len(nextIDDataParams) > 0 {
		return strings.Join(nextIDDataParams, ",")
	}

	return ""
}

// notifyData returns settings for the "notify" parameter string of the Proxmox VE API, if defined, otherwise an empty
// string is returned.
func (m *clusterOptionsModel) notifyData() string {
	var notifyDataParams []string

	if m.Notify == nil {
		return ""
	}

	if attribute.IsDefined(m.Notify.HAFencingMode) {
		notifyDataParams = append(notifyDataParams, fmt.Sprintf("fencing=%s", m.Notify.HAFencingMode.ValueString()))
	}

	if attribute.IsDefined(m.Notify.HAFencingTarget) {
		notifyDataParams = append(
			notifyDataParams,
			fmt.Sprintf("target-fencing=%s", m.Notify.HAFencingTarget.ValueString()),
		)
	}

	if attribute.IsDefined(m.Notify.PackageUpdates) {
		notifyDataParams = append(
			notifyDataParams,
			fmt.Sprintf("package-updates=%s", m.Notify.PackageUpdates.ValueString()),
		)
	}

	if attribute.IsDefined(m.Notify.PackageUpdatesTarget) {
		notifyDataParams = append(
			notifyDataParams,
			fmt.Sprintf("target-package-updates=%s", m.Notify.PackageUpdatesTarget.ValueString()),
		)
	}

	if attribute.IsDefined(m.Notify.Replication) {
		notifyDataParams = append(notifyDataParams, fmt.Sprintf("replication=%s", m.Notify.Replication.ValueString()))
	}

	if attribute.IsDefined(m.Notify.ReplicationTarget) {
		notifyDataParams = append(
			notifyDataParams,
			fmt.Sprintf("target-replication=%s", m.Notify.ReplicationTarget.ValueString()),
		)
	}

	if len(notifyDataParams) > 0 {
		return strings.Join(notifyDataParams, ",")
	}

	return ""
}

// crsData returns cluster resource scheduling settings parameter string for API, if any of cluster resource scheduling
// settings are defined, otherwise empty string is returned.
func (m *clusterOptionsModel) crsData() string {
	var crsDataParams []string

	addString := func(name string, v types.String) {
		if attribute.IsDefined(v) {
			crsDataParams = append(crsDataParams, fmt.Sprintf("%s=%s", name, v.ValueString()))
		}
	}
	addBool := func(name string, v types.Bool) {
		if attribute.IsDefined(v) {
			value := "0"
			if v.ValueBool() {
				value = "1"
			}

			crsDataParams = append(crsDataParams, fmt.Sprintf("%s=%s", name, value))
		}
	}
	addInt64 := func(name string, v types.Int64) {
		if attribute.IsDefined(v) {
			crsDataParams = append(crsDataParams, fmt.Sprintf("%s=%d", name, v.ValueInt64()))
		}
	}

	addString("ha", m.CrsHA)
	addBool("ha-auto-rebalance", m.CrsHAAutoRebalance)
	addInt64("ha-auto-rebalance-hold-duration", m.CrsHAAutoRebalanceHoldDuration)
	addInt64("ha-auto-rebalance-margin", m.CrsHAAutoRebalanceMargin)
	addString("ha-auto-rebalance-method", m.CrsHAAutoRebalanceMethod)
	addInt64("ha-auto-rebalance-threshold", m.CrsHAAutoRebalanceThreshold)
	addBool("ha-rebalance-on-start", m.CrsHARebalanceOnStart)

	return strings.Join(crsDataParams, ",")
}

// bandwidthData returns bandwidth limit settings parameter string for API, if any of bandwidth
// limit settings are defined, otherwise empty string is returned.
func (m *clusterOptionsModel) bandwidthData() string {
	var bandwidthParams []string

	if attribute.IsDefined(m.BandwidthLimitClone) {
		bandwidthParams = append(bandwidthParams, fmt.Sprintf("clone=%d", m.BandwidthLimitClone.ValueInt64()))
	}

	if attribute.IsDefined(m.BandwidthLimitDefault) {
		bandwidthParams = append(bandwidthParams, fmt.Sprintf("default=%d", m.BandwidthLimitDefault.ValueInt64()))
	}

	if attribute.IsDefined(m.BandwidthLimitMigration) {
		bandwidthParams = append(bandwidthParams, fmt.Sprintf("migration=%d", m.BandwidthLimitMigration.ValueInt64()))
	}

	if attribute.IsDefined(m.BandwidthLimitMove) {
		bandwidthParams = append(bandwidthParams, fmt.Sprintf("move=%d", m.BandwidthLimitMove.ValueInt64()))
	}

	if attribute.IsDefined(m.BandwidthLimitRestore) {
		bandwidthParams = append(bandwidthParams, fmt.Sprintf("restore=%d", m.BandwidthLimitRestore.ValueInt64()))
	}

	if len(bandwidthParams) > 0 {
		return strings.Join(bandwidthParams, ",")
	}

	return ""
}

// tagListData joins a set of tags into the semicolon-separated form used by the Proxmox VE API, sorted so that the
// request does not depend on set iteration order. It returns an empty string for a null, unknown or empty set.
// It reads the elements directly, rather than with stringset.Value.ValueList, so that the property-string builders
// need no context or diagnostics.
func tagListData(tags stringset.Value) string {
	if !attribute.IsDefined(tags) {
		return ""
	}

	values := make([]string, 0, len(tags.Elements()))

	for _, e := range tags.Elements() {
		if s, ok := e.(types.String); ok && attribute.IsDefined(s) {
			values = append(values, s.ValueString())
		}
	}

	slices.Sort(values)

	return strings.Join(values, ";")
}

// tagListFromAPI converts a list of tags returned by the Proxmox VE API to a set, or null when there are none.
func tagListFromAPI(tags *[]string) stringset.Value {
	if tags == nil || len(*tags) == 0 {
		return stringset.NullValue()
	}

	values := make([]attr.Value, 0, len(*tags))
	for _, t := range *tags {
		values = append(values, types.StringValue(t))
	}

	return stringset.Value{SetValue: types.SetValueMust(types.StringType, values)}
}

// registeredTagsData returns the "registered-tags" parameter string for the Proxmox VE API, or an empty string.
func (m *clusterOptionsModel) registeredTagsData() string {
	return tagListData(m.RegisteredTags)
}

// tagStyleData returns the "tag-style" parameter string for the Proxmox VE API, or an empty string if no tag style
// settings are defined.
func (m *clusterOptionsModel) tagStyleData() string {
	if m.TagStyle == nil {
		return ""
	}

	var params []string

	if attribute.IsDefined(m.TagStyle.CaseSensitive) {
		value := "0"
		if m.TagStyle.CaseSensitive.ValueBool() {
			value = "1"
		}

		params = append(params, "case-sensitive="+value)
	}

	if len(m.TagStyle.ColorMap) > 0 {
		colors := make([]string, 0, len(m.TagStyle.ColorMap))

		for _, tag := range slices.Sorted(maps.Keys(m.TagStyle.ColorMap)) {
			color := m.TagStyle.ColorMap[tag]
			entry := tag + ":" + color.Background.ValueString()

			if attribute.IsDefined(color.Text) {
				entry += ":" + color.Text.ValueString()
			}

			colors = append(colors, entry)
		}

		params = append(params, "color-map="+strings.Join(colors, ";"))
	}

	if attribute.IsDefined(m.TagStyle.Ordering) {
		params = append(params, "ordering="+m.TagStyle.Ordering.ValueString())
	}

	if attribute.IsDefined(m.TagStyle.Shape) {
		params = append(params, "shape="+m.TagStyle.Shape.ValueString())
	}

	return strings.Join(params, ",")
}

// userTagAccessData returns the "user-tag-access" parameter string for the Proxmox VE API, or an empty string if no
// user tag access settings are defined.
func (m *clusterOptionsModel) userTagAccessData() string {
	if m.UserTagAccess == nil {
		return ""
	}

	var params []string

	if attribute.IsDefined(m.UserTagAccess.UserAllow) {
		params = append(params, "user-allow="+m.UserTagAccess.UserAllow.ValueString())
	}

	if list := tagListData(m.UserTagAccess.UserAllowList); list != "" {
		params = append(params, "user-allow-list="+list)
	}

	return strings.Join(params, ",")
}

// tagStyleFromAPI converts the "tag-style" option returned by the Proxmox VE API. When the API has no tag style,
// an object with no attributes set in the prior model is kept rather than replaced with null: such an object sends
// nothing to the API, so it cannot be read back, and replacing it would make the state disagree with the plan.
func tagStyleFromAPI(opts *cluster.OptionsResponseData, prior *tagStyleModel) *tagStyleModel {
	ts := opts.TagStyle
	if ts == nil {
		if prior != nil && !attribute.IsDefined(prior.CaseSensitive) && len(prior.ColorMap) == 0 &&
			!attribute.IsDefined(prior.Ordering) && !attribute.IsDefined(prior.Shape) {
			return prior
		}

		return nil
	}

	m := &tagStyleModel{
		CaseSensitive: types.BoolPointerValue(ts.CaseSensitive.PointerBool()),
		Ordering:      types.StringPointerValue(ts.Ordering),
		Shape:         types.StringPointerValue(ts.Shape),
	}

	if ts.ColorMap != nil {
		for entry := range strings.SplitSeq(*ts.ColorMap, ";") {
			// Proxmox VE validates entries as <tag>:<background>[:<text>]; skip anything else rather than fail the read.
			parts := strings.Split(entry, ":")
			if len(parts) < 2 || len(parts) > 3 {
				continue
			}

			color := tagColorModel{
				Background: types.StringValue(parts[1]),
				Text:       types.StringNull(),
			}

			if len(parts) == 3 {
				color.Text = types.StringValue(parts[2])
			}

			if m.ColorMap == nil {
				m.ColorMap = map[string]tagColorModel{}
			}

			m.ColorMap[parts[0]] = color
		}
	}

	return m
}

// userTagAccessFromAPI converts the "user-tag-access" option returned by the Proxmox VE API. An empty prior object is
// kept when the API has no value, for the same reason as in tagStyleFromAPI.
func userTagAccessFromAPI(
	opts *cluster.OptionsResponseData,
	prior *userTagAccessModel,
) *userTagAccessModel {
	uta := opts.UserTagAccess
	if uta == nil {
		if prior != nil && !attribute.IsDefined(prior.UserAllow) && !attribute.IsDefined(prior.UserAllowList) {
			return prior
		}

		return nil
	}

	return &userTagAccessModel{
		UserAllow:     types.StringPointerValue(uta.UserAllow),
		UserAllowList: tagListFromAPI(uta.UserAllowList),
	}
}

// checkCompositeDelete adds an API field name to the delete list if the plan's serialized value
// is empty but the state's was not. This is the string-based equivalent of attribute.CheckDelete
// for composite fields where multiple model fields serialize into a single API parameter.
func checkCompositeDelete(planData, stateData string, toDelete *[]string, apiName string) {
	if planData == "" && stateData != "" {
		*toDelete = append(*toDelete, apiName)
	}
}

// toAPI converts the Terraform model to a cluster options API request body.
func (m *clusterOptionsModel) toAPI() *cluster.OptionsRequestData {
	body := &cluster.OptionsRequestData{}

	if !m.EmailFrom.IsUnknown() {
		body.EmailFrom = m.EmailFrom.ValueStringPointer()
	}

	if !m.Keyboard.IsUnknown() {
		body.Keyboard = m.Keyboard.ValueStringPointer()
	}

	if !m.Language.IsUnknown() {
		body.Language = m.Language.ValueStringPointer()
	}

	if !m.MaxWorkers.IsUnknown() {
		body.MaxWorkers = m.MaxWorkers.ValueInt64Pointer()
	}

	nextIDData := m.nextIDData()
	if nextIDData != "" {
		body.NextID = &nextIDData
	}

	notifyData := m.notifyData()
	if notifyData != "" {
		body.Notify = &notifyData
	}

	if !m.Console.IsUnknown() {
		body.Console = m.Console.ValueStringPointer()
	}

	if !m.HTTPProxy.IsUnknown() {
		body.HTTPProxy = m.HTTPProxy.ValueStringPointer()
	}

	if !m.MacPrefix.IsUnknown() {
		body.MacPrefix = m.MacPrefix.ValueStringPointer()
	}

	if !m.Description.IsUnknown() {
		body.Description = m.Description.ValueStringPointer()
	}

	haData := m.haData()
	if haData != "" {
		body.HASettings = &haData
	}

	bandwidthData := m.bandwidthData()
	if bandwidthData != "" {
		body.BandwidthLimit = &bandwidthData
	}

	crsData := m.crsData()
	if crsData != "" {
		body.ClusterResourceScheduling = &crsData
	}

	migrationData := m.migrationData()
	if migrationData != "" {
		body.Migration = &migrationData
	}

	if registeredTagsData := m.registeredTagsData(); registeredTagsData != "" {
		body.RegisteredTags = &registeredTagsData
	}

	if tagStyleData := m.tagStyleData(); tagStyleData != "" {
		body.TagStyle = &tagStyleData
	}

	if userTagAccessData := m.userTagAccessData(); userTagAccessData != "" {
		body.UserTagAccess = &userTagAccessData
	}

	return body
}

// fromAPI populates the Terraform model from a cluster options API response.
func (m *clusterOptionsModel) fromAPI(opts *cluster.OptionsResponseData) error {
	m.BandwidthLimitClone = types.Int64Null()
	m.BandwidthLimitDefault = types.Int64Null()
	m.BandwidthLimitMigration = types.Int64Null()
	m.BandwidthLimitMove = types.Int64Null()
	m.BandwidthLimitRestore = types.Int64Null()

	if opts.BandwidthLimit != nil {
		for bandwidth := range strings.SplitSeq(*opts.BandwidthLimit, ",") {
			// Guard against malformed segments (e.g. trailing comma, bare token): SplitN returns len 1 without an "=".
			bandwidthData := strings.SplitN(bandwidth, "=", 2)
			if len(bandwidthData) != 2 {
				continue
			}

			bandwidthLimit, err := strconv.ParseInt(bandwidthData[1], 10, 64)
			if err != nil {
				return fmt.Errorf("failed to parse bandwidth limit: %s", *opts.BandwidthLimit)
			}

			switch bandwidthData[0] {
			case "clone":
				m.BandwidthLimitClone = types.Int64Value(bandwidthLimit)
			case "default":
				m.BandwidthLimitDefault = types.Int64Value(bandwidthLimit)
			case "migration":
				m.BandwidthLimitMigration = types.Int64Value(bandwidthLimit)
			case "move":
				m.BandwidthLimitMove = types.Int64Value(bandwidthLimit)
			case "restore":
				m.BandwidthLimitRestore = types.Int64Value(bandwidthLimit)
			}
		}
	}

	m.EmailFrom = types.StringPointerValue(opts.EmailFrom)
	m.Keyboard = types.StringPointerValue(opts.Keyboard)
	m.Language = types.StringPointerValue(opts.Language)

	if opts.MaxWorkers != nil {
		value := int64(*opts.MaxWorkers)
		m.MaxWorkers = types.Int64PointerValue(&value)
	} else {
		m.MaxWorkers = types.Int64Null()
	}

	m.Console = types.StringPointerValue(opts.Console)
	m.HTTPProxy = types.StringPointerValue(opts.HTTPProxy)
	m.MacPrefix = types.StringPointerValue(opts.MacPrefix)

	if opts.Description != nil && *opts.Description != "" {
		m.Description = types.StringPointerValue(opts.Description)
	} else {
		m.Description = types.StringNull()
	}

	if opts.HASettings != nil {
		m.HAShutdownPolicy = types.StringPointerValue(opts.HASettings.ShutdownPolicy)
	} else {
		m.HAShutdownPolicy = types.StringNull()
	}

	if opts.Migration != nil {
		m.MigrationType = types.StringPointerValue(opts.Migration.Type)
		m.MigrationNetwork = customtypes.NewIPCIDRPointerValue(opts.Migration.Network)
	} else {
		m.MigrationType = types.StringNull()
		m.MigrationNetwork = customtypes.NewIPCIDRPointerValue(nil)
	}

	if opts.NextID != nil {
		m.NextID = &clusterOptionsNextIDModel{}
		m.NextID.Lower = types.Int64PointerValue(opts.NextID.Lower.PointerInt64())
		m.NextID.Upper = types.Int64PointerValue(opts.NextID.Upper.PointerInt64())
		m.NextID.Unique = types.BoolPointerValue(opts.NextID.Unique.PointerBool())
		m.NextID.Enforce = types.BoolPointerValue(opts.NextID.Enforce.PointerBool())
	}

	if opts.Notify != nil {
		m.Notify = &clusterOptionsNotifyModel{}
		m.Notify.HAFencingMode = types.StringPointerValue(opts.Notify.HAFencingMode)
		m.Notify.HAFencingTarget = types.StringPointerValue(opts.Notify.HAFencingTarget)
		m.Notify.PackageUpdates = types.StringPointerValue(opts.Notify.PackageUpdates)
		m.Notify.PackageUpdatesTarget = types.StringPointerValue(opts.Notify.PackageUpdatesTarget)
		m.Notify.Replication = types.StringPointerValue(opts.Notify.Replication)
		m.Notify.ReplicationTarget = types.StringPointerValue(opts.Notify.ReplicationTarget)
	}

	if opts.ClusterResourceScheduling != nil {
		crs := opts.ClusterResourceScheduling
		m.CrsHA = types.StringPointerValue(crs.HA)
		m.CrsHAAutoRebalance = types.BoolPointerValue(crs.HaAutoRebalance.PointerBool())
		m.CrsHAAutoRebalanceHoldDuration = types.Int64PointerValue(crs.HaAutoRebalanceHoldDuration.PointerInt64())
		m.CrsHAAutoRebalanceMargin = types.Int64PointerValue(crs.HaAutoRebalanceMargin.PointerInt64())
		m.CrsHAAutoRebalanceMethod = types.StringPointerValue(crs.HaAutoRebalanceMethod)
		m.CrsHAAutoRebalanceThreshold = types.Int64PointerValue(crs.HaAutoRebalanceThreshold.PointerInt64())
		m.CrsHARebalanceOnStart = types.BoolPointerValue(crs.HaRebalanceOnStart.PointerBool())
	} else {
		m.CrsHA = types.StringNull()
		m.CrsHAAutoRebalance = types.BoolNull()
		m.CrsHAAutoRebalanceHoldDuration = types.Int64Null()
		m.CrsHAAutoRebalanceMargin = types.Int64Null()
		m.CrsHAAutoRebalanceMethod = types.StringNull()
		m.CrsHAAutoRebalanceThreshold = types.Int64Null()
		m.CrsHARebalanceOnStart = types.BoolNull()
	}

	m.RegisteredTags = tagListFromAPI(opts.RegisteredTags)
	m.TagStyle = tagStyleFromAPI(opts, m.TagStyle)
	m.UserTagAccess = userTagAccessFromAPI(opts, m.UserTagAccess)

	return nil
}
