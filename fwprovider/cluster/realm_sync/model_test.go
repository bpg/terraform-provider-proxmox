/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package realm_sync

import (
	"encoding/json"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"

	"github.com/bpg/terraform-provider-proxmox/proxmox/cluster/realm_sync"
	proxmoxtypes "github.com/bpg/terraform-provider-proxmox/proxmox/types"
)

func TestRealmSyncJobToAPICreate(t *testing.T) {
	t.Parallel()

	m := &realmSyncJobModel{
		ID:             types.StringValue("sync-1"),
		Realm:          types.StringValue("pve"),
		Schedule:       types.StringValue("*-*-* 02:00"),
		Scope:          types.StringValue("both"),
		RemoveVanished: types.StringValue("entry"),
		EnableNew:      types.BoolValue(false),
		Enabled:        types.BoolValue(true),
		Comment:        types.StringValue("nightly"),
	}

	body := m.toAPICreate()

	require.Equal(t, "pve", body.Realm)
	require.Equal(t, "*-*-* 02:00", body.Schedule)
	require.Equal(t, new("both"), body.Scope)
	require.Equal(t, new("entry"), body.RemoveVanished)
	require.NotNil(t, body.EnableNew)
	require.False(t, bool(*body.EnableNew))
	require.NotNil(t, body.Enabled)
	require.True(t, bool(*body.Enabled))
	require.Equal(t, new("nightly"), body.Comment)

	raw, err := json.Marshal(body)
	require.NoError(t, err)
	require.JSONEq(t, `{
		"realm":"pve",
		"schedule":"*-*-* 02:00",
		"scope":"both",
		"remove-vanished":"entry",
		"enable-new":0,
		"enabled":1,
		"comment":"nightly"
	}`, string(raw))
}

func TestRealmSyncJobToAPIUpdateDelete(t *testing.T) {
	t.Parallel()

	t.Run("removed optional fields are sent as delete", func(t *testing.T) {
		t.Parallel()

		plan := &realmSyncJobModel{
			Schedule: types.StringValue("*-*-* 02:00"),
			Scope:    types.StringValue("users"),
			Comment:  types.StringNull(),
		}
		state := &realmSyncJobModel{
			Scope:   types.StringValue("users"),
			Comment: types.StringValue("old"),
		}

		body := plan.toAPIUpdate(state)

		// scope is Required, so it is never sent through the delete list.
		require.Contains(t, body.Delete, "comment")
		require.NotContains(t, body.Delete, "scope")
		require.NotContains(t, body.Delete, "remove-vanished")
	})

	t.Run("unchanged fields are not deleted", func(t *testing.T) {
		t.Parallel()

		plan := &realmSyncJobModel{
			Schedule: types.StringValue("*-*-* 03:00"),
			Scope:    types.StringValue("groups"),
		}
		state := &realmSyncJobModel{
			Scope: types.StringValue("groups"),
		}

		body := plan.toAPIUpdate(state)

		require.Empty(t, body.Delete)
		require.Equal(t, new("groups"), body.Scope)
	})
}

func TestRealmSyncJobFromAPI(t *testing.T) {
	t.Parallel()

	t.Run("all fields set", func(t *testing.T) {
		t.Parallel()

		data := &realm_sync.GetResponseData{
			ID:             "sync-1",
			Realm:          "pve",
			Schedule:       "*-*-* 02:00",
			Scope:          new("users"),
			RemoveVanished: new("entry"),
			EnableNew:      proxmoxtypes.CustomBoolPtr(new(true)),
			Enabled:        proxmoxtypes.CustomBoolPtr(new(false)),
			Comment:        new("nightly"),
			LastRun:        new(proxmoxtypes.CustomInt64(100)),
			NextRun:        new(proxmoxtypes.CustomInt64(200)),
		}

		m := &realmSyncJobModel{}
		m.fromAPI(data)

		require.Equal(t, types.StringValue("sync-1"), m.ID)
		require.Equal(t, types.StringValue("pve"), m.Realm)
		require.Equal(t, types.StringValue("*-*-* 02:00"), m.Schedule)
		require.Equal(t, types.StringValue("users"), m.Scope)
		require.Equal(t, types.StringValue("entry"), m.RemoveVanished)
		require.Equal(t, types.BoolValue(true), m.EnableNew)
		require.Equal(t, types.BoolValue(false), m.Enabled)
		require.Equal(t, types.StringValue("nightly"), m.Comment)
	})

	t.Run("optional fields absent", func(t *testing.T) {
		t.Parallel()

		data := &realm_sync.GetResponseData{
			ID:       "sync-1",
			Realm:    "pve",
			Schedule: "*-*-* 02:00",
		}

		m := &realmSyncJobModel{}
		m.fromAPI(data)

		require.True(t, m.Scope.IsNull())
		require.True(t, m.RemoveVanished.IsNull())
		require.True(t, m.Comment.IsNull())
		// enable_new and enabled fall back to the documented default of true.
		require.Equal(t, types.BoolValue(true), m.EnableNew)
		require.Equal(t, types.BoolValue(true), m.Enabled)
	})

	t.Run("omitted id keeps existing value", func(t *testing.T) {
		t.Parallel()

		// A single-job GET omits the id field; fromAPI must not blank it out.
		data := &realm_sync.GetResponseData{
			Realm:    "pve",
			Schedule: "*-*-* 02:00",
		}

		m := &realmSyncJobModel{ID: types.StringValue("sync-1")}
		m.fromAPI(data)

		require.Equal(t, types.StringValue("sync-1"), m.ID)
	})

	t.Run("data source item maps last and next run", func(t *testing.T) {
		t.Parallel()

		data := &realm_sync.GetResponseData{
			ID:      "sync-1",
			Realm:   "pve",
			LastRun: new(proxmoxtypes.CustomInt64(100)),
			NextRun: new(proxmoxtypes.CustomInt64(200)),
		}

		item := &realmSyncJobDataSourceItem{}
		item.fromAPI(data)

		require.Equal(t, types.Int64Value(100), item.LastRun)
		require.Equal(t, types.Int64Value(200), item.NextRun)
	})

	t.Run("data source item absent runs are null", func(t *testing.T) {
		t.Parallel()

		data := &realm_sync.GetResponseData{ID: "sync-1", Realm: "pve"}

		item := &realmSyncJobDataSourceItem{}
		item.fromAPI(data)

		require.True(t, item.LastRun.IsNull())
		require.True(t, item.NextRun.IsNull())
	})
}

func TestRealmSyncJobRequestFieldNames(t *testing.T) {
	t.Parallel()

	t.Run("create body field names", func(t *testing.T) {
		t.Parallel()

		raw, err := json.Marshal(&realm_sync.CreateRequestBody{
			Realm: "pve",
			RequestBodyCommon: realm_sync.RequestBodyCommon{
				Schedule:       "*-*-* 02:00",
				RemoveVanished: new("entry"),
				EnableNew:      proxmoxtypes.CustomBoolPtr(new(true)),
			},
		})
		require.NoError(t, err)
		require.JSONEq(t, `{"realm":"pve","schedule":"*-*-* 02:00","remove-vanished":"entry","enable-new":1}`, string(raw))
	})

	t.Run("update body delete field name", func(t *testing.T) {
		t.Parallel()

		raw, err := json.Marshal(&realm_sync.UpdateRequestBody{
			RequestBodyCommon: realm_sync.RequestBodyCommon{Schedule: "*-*-* 02:00"},
			Delete:            []string{"scope"},
		})
		require.NoError(t, err)
		require.JSONEq(t, `{"schedule":"*-*-* 02:00","delete":["scope"]}`, string(raw))
	})

	t.Run("response field names", func(t *testing.T) {
		t.Parallel()

		var got realm_sync.GetResponseData

		require.NoError(t, json.Unmarshal(
			[]byte(`{"id":"j","realm":"pve","schedule":"daily","remove-vanished":"entry","enable-new":1,"last-run":5,"next-run":9}`),
			&got,
		))
		require.Equal(t, new("entry"), got.RemoveVanished)
		require.NotNil(t, got.EnableNew)
		require.True(t, bool(*got.EnableNew))
		require.NotNil(t, got.LastRun)
		require.Equal(t, int64(5), int64(*got.LastRun))
		require.Equal(t, int64(9), int64(*got.NextRun))
	})
}
