/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package clonedvm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/require"

	"github.com/bpg/terraform-provider-proxmox/proxmox"
	"github.com/bpg/terraform-provider-proxmox/proxmox/api"
)

// newNodeDriftServer serves VM 101 as living on "pve2" while the state still says "pve", as after an HA migration.
func newNodeDriftServer(t *testing.T, deleted *atomic.Bool) *Resource {
	t.Helper()

	write := func(w http.ResponseWriter, body string) {
		if _, err := w.Write([]byte(body)); err != nil {
			t.Errorf("writing response: %v", err)
		}
	}

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/cluster/resources"):
			write(w, `{"data":[{"id":"qemu/101","type":"qemu","vmid":101,"node":"pve2","status":"stopped"}]}`)
		case strings.Contains(r.URL.Path, "/nodes/pve/qemu/101"):
			w.WriteHeader(http.StatusInternalServerError)
			write(w, `{"data":null,"message":"Configuration file 'nodes/pve/qemu-server/101.conf' does not exist"}`)
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/nodes/pve2/qemu/101/config"):
			write(w, `{"data":{"name":"cloned","memory":"512","cores":1}}`)
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/nodes/pve2/qemu/101/status/current"):
			write(w, `{"data":{"status":"stopped","vmid":101}}`)
		case r.Method == http.MethodDelete && strings.HasSuffix(strings.TrimSuffix(r.URL.Path, "/"), "/nodes/pve2/qemu/101"):
			deleted.Store(true)
			write(w, `{"data":"UPID:pve2:0000ABCD:0000ABCD:6543210A:qmdestroy:101:root@pam:"}`)
		case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/nodes/pve2/tasks/") &&
			strings.HasSuffix(r.URL.Path, "/status"):
			write(w, `{"data":{"status":"stopped","exitstatus":"OK"}}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotImplemented)
		}
	}))
	t.Cleanup(srv.Close)

	conn, err := api.NewConnection(srv.URL, true, "", nil)
	require.NoError(t, err)

	creds, err := api.NewCredentials("", "", "", "root@pam!test=00000000-0000-0000-0000-000000000000", "", "")
	require.NoError(t, err)

	apiClient, err := api.NewClient(creds, conn)
	require.NoError(t, err)

	return &Resource{client: proxmox.NewClient(apiClient, nil, "")}
}

func nodeDriftState(ctx context.Context, t *testing.T, r *Resource) (schema.Schema, tfsdk.State) {
	t.Helper()

	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), schemaResp.Diagnostics)

	s := schemaResp.Schema
	state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}

	for p, v := range map[string]any{
		"id":                                   types.Int64Value(101),
		"node_name":                            types.StringValue("pve"),
		"stop_on_destroy":                      types.BoolValue(true),
		"purge_on_destroy":                     types.BoolValue(true),
		"delete_unreferenced_disks_on_destroy": types.BoolValue(false),
		"clone": CloneModel{
			SourceVMID:      types.Int64Value(100),
			SourceNodeName:  types.StringNull(),
			Full:            types.BoolValue(true),
			TargetDatastore: types.StringNull(),
			TargetFormat:    types.StringNull(),
			SnapshotName:    types.StringNull(),
			PoolID:          types.StringNull(),
			Retries:         types.Int64Value(1),
			BandwidthLimit:  types.Int64Null(),
		},
	} {
		diags := state.SetAttribute(ctx, path.Root(p), v)
		require.False(t, diags.HasError(), diags)
	}

	return s, state
}

// TestReadFollowsVMMovedToAnotherNode checks that read finds a VM moved out of band (e.g. by HA) instead of
// dropping it from the state, which made Terraform plan to create it again.
func TestReadFollowsVMMovedToAnotherNode(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	r := newNodeDriftServer(t, &atomic.Bool{})
	s, state := nodeDriftState(ctx, t, r)

	resp := resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: state.Raw}}
	r.Read(ctx, resource.ReadRequest{State: state}, &resp)

	require.False(t, resp.Diagnostics.HasError(), resp.Diagnostics)
	require.False(t, resp.State.Raw.IsNull(), "a moved VM must stay in the state")

	var nodeName types.String

	diags := resp.State.GetAttribute(ctx, path.Root("node_name"), &nodeName)
	require.False(t, diags.HasError(), diags)
	require.Equal(t, "pve2", nodeName.ValueString())
}

// TestDeleteFindsVMMovedToAnotherNode checks that delete removes a VM moved since the last refresh
// (e.g. destroy with -refresh=false) instead of treating it as already gone.
func TestDeleteFindsVMMovedToAnotherNode(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	var deleted atomic.Bool

	r := newNodeDriftServer(t, &deleted)
	s, state := nodeDriftState(ctx, t, r)

	resp := resource.DeleteResponse{State: tfsdk.State{Schema: s, Raw: state.Raw}}
	r.Delete(ctx, resource.DeleteRequest{State: state}, &resp)

	require.False(t, resp.Diagnostics.HasError(), resp.Diagnostics)
	require.True(t, deleted.Load(), "the VM must be deleted on the node it moved to")
}
