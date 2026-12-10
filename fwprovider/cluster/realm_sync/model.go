/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package realm_sync

import (
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/bpg/terraform-provider-proxmox/fwprovider/attribute"
	"github.com/bpg/terraform-provider-proxmox/proxmox/cluster/realm_sync"
)

type realmSyncJobModel struct {
	ID             types.String `tfsdk:"id"`
	Realm          types.String `tfsdk:"realm"`
	Schedule       types.String `tfsdk:"schedule"`
	Scope          types.String `tfsdk:"scope"`
	RemoveVanished types.String `tfsdk:"remove_vanished"`
	EnableNew      types.Bool   `tfsdk:"enable_new"`
	Enabled        types.Bool   `tfsdk:"enabled"`
	Comment        types.String `tfsdk:"comment"`
}

func (m *realmSyncJobModel) toAPICreate() *realm_sync.CreateRequestBody {
	body := &realm_sync.CreateRequestBody{
		Realm: m.Realm.ValueString(),
	}

	m.fillRequestBody(&body.RequestBodyCommon)

	return body
}

func (m *realmSyncJobModel) toAPIUpdate(state *realmSyncJobModel) *realm_sync.UpdateRequestBody {
	body := &realm_sync.UpdateRequestBody{}

	m.fillRequestBody(&body.RequestBodyCommon)

	var toDelete []string

	attribute.CheckDelete(m.RemoveVanished, state.RemoveVanished, &toDelete, "remove-vanished")
	attribute.CheckDelete(m.Comment, state.Comment, &toDelete, "comment")

	if len(toDelete) > 0 {
		body.Delete = toDelete
	}

	return body
}

func (m *realmSyncJobModel) fillRequestBody(common *realm_sync.RequestBodyCommon) {
	common.Schedule = m.Schedule.ValueString()
	common.Scope = attribute.StringPtrFromValue(m.Scope)
	common.RemoveVanished = attribute.StringPtrFromValue(m.RemoveVanished)
	common.EnableNew = attribute.CustomBoolPtrFromValue(m.EnableNew)
	common.Enabled = attribute.CustomBoolPtrFromValue(m.Enabled)
	common.Comment = attribute.StringPtrFromValue(m.Comment)
}

func (m *realmSyncJobModel) fromAPI(data *realm_sync.GetResponseData) {
	// A single-job GET omits the id field, so only adopt it when the API actually
	// returned one; otherwise keep the id already held by the plan or state.
	if data.ID != "" {
		m.ID = types.StringValue(data.ID)
	}

	m.Realm = types.StringValue(data.Realm)
	m.Schedule = types.StringValue(data.Schedule)
	m.Scope = types.StringPointerValue(data.Scope)
	m.RemoveVanished = types.StringPointerValue(data.RemoveVanished)
	m.Comment = types.StringPointerValue(data.Comment)

	// enable_new and enabled default to true in PVE; when the API omits them, fall back to the
	// documented default so a Computed attribute is never left unknown after a read.
	if data.EnableNew != nil {
		m.EnableNew = data.EnableNew.ToValue()
	} else {
		m.EnableNew = types.BoolValue(true)
	}

	if data.Enabled != nil {
		m.Enabled = data.Enabled.ToValue()
	} else {
		m.Enabled = types.BoolValue(true)
	}
}

// realmSyncJobDataSourceItem is a single job entry in the realm sync jobs data source.
type realmSyncJobDataSourceItem struct {
	ID             types.String `tfsdk:"id"`
	Realm          types.String `tfsdk:"realm"`
	Schedule       types.String `tfsdk:"schedule"`
	Scope          types.String `tfsdk:"scope"`
	RemoveVanished types.String `tfsdk:"remove_vanished"`
	EnableNew      types.Bool   `tfsdk:"enable_new"`
	Enabled        types.Bool   `tfsdk:"enabled"`
	Comment        types.String `tfsdk:"comment"`
	LastRun        types.Int64  `tfsdk:"last_run"`
	NextRun        types.Int64  `tfsdk:"next_run"`
}

func (m *realmSyncJobDataSourceItem) fromAPI(data *realm_sync.GetResponseData) {
	m.ID = types.StringValue(data.ID)
	m.Realm = types.StringValue(data.Realm)
	m.Schedule = types.StringValue(data.Schedule)
	m.Scope = types.StringPointerValue(data.Scope)
	m.RemoveVanished = types.StringPointerValue(data.RemoveVanished)
	m.Comment = types.StringPointerValue(data.Comment)

	if data.EnableNew != nil {
		m.EnableNew = data.EnableNew.ToValue()
	} else {
		m.EnableNew = types.BoolValue(true)
	}

	if data.Enabled != nil {
		m.Enabled = data.Enabled.ToValue()
	} else {
		m.Enabled = types.BoolValue(true)
	}

	if data.LastRun != nil {
		m.LastRun = types.Int64Value(int64(*data.LastRun))
	} else {
		m.LastRun = types.Int64Null()
	}

	if data.NextRun != nil {
		m.NextRun = types.Int64Value(int64(*data.NextRun))
	} else {
		m.NextRun = types.Int64Null()
	}
}
