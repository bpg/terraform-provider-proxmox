/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package ha

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bpg/terraform-provider-proxmox/proxmox/api"
	hagroups "github.com/bpg/terraform-provider-proxmox/proxmox/cluster/ha/groups"
	haresources "github.com/bpg/terraform-provider-proxmox/proxmox/cluster/ha/resources"
	harules "github.com/bpg/terraform-provider-proxmox/proxmox/cluster/ha/rules"
)

type haImportResource interface {
	resource.ResourceWithImportState
	resource.ResourceWithConfigure
}

func serveHAGet(t *testing.T, path string, status int, body string) api.Client {
	t.Helper()

	mux := http.NewServeMux()
	mux.HandleFunc("GET "+path, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, err := io.WriteString(w, body)
		assert.NoError(t, err)
	})

	server := httptest.NewTLSServer(mux)
	t.Cleanup(server.Close)

	conn, err := api.NewConnection(server.URL, true, "", nil)
	require.NoError(t, err)

	creds, err := api.NewCredentials("", "", "", "user@pve!token=test", "", "")
	require.NoError(t, err)

	client, err := api.NewClient(creds, conn)
	require.NoError(t, err)

	return client
}

// runImport runs what `terraform import` runs, ImportState then Read, and returns the read response.
func runImport(t *testing.T, r haImportResource, id string) *resource.ReadResponse {
	t.Helper()

	ctx := t.Context()

	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)

	empty := tfsdk.State{
		Schema: schemaResp.Schema,
		Raw:    tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil),
	}

	importResp := &resource.ImportStateResponse{State: empty}
	r.ImportState(ctx, resource.ImportStateRequest{ID: id}, importResp)
	require.False(t, importResp.Diagnostics.HasError(), "%v", importResp.Diagnostics)

	readResp := &resource.ReadResponse{State: importResp.State}
	r.Read(ctx, resource.ReadRequest{State: importResp.State}, readResp)

	return readResp
}

func TestHAImport_MissingIsAbsent(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		r    func(client api.Client) haImportResource
		path string
		id   string
		body string
	}{
		{
			name: "haresource",
			r: func(c api.Client) haImportResource {
				return &haResourceResource{client: &haresources.Client{Client: c}}
			},
			path: "/api2/json/cluster/ha/resources/vm:100",
			id:   "vm:100",
			body: `{"data":null,"message":"no such resource 'vm:100'\n"}`,
		},
		{
			name: "hagroup",
			r: func(c api.Client) haImportResource {
				return &hagroupResource{client: &hagroups.Client{Client: c}}
			},
			path: "/api2/json/cluster/ha/groups/g1",
			id:   "g1",
			body: `{"data":null,"message":"no such ha group 'g1'\n"}`,
		},
		{
			name: "harule",
			r: func(c api.Client) haImportResource {
				return &haruleResource{client: &harules.Client{Client: c}}
			},
			path: "/api2/json/cluster/ha/rules/r1",
			id:   "r1",
			body: `{"data":null,"message":"no such ha rule 'r1'\n"}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			readResp := runImport(t, tt.r(serveHAGet(t, tt.path, http.StatusInternalServerError, tt.body)), tt.id)

			require.False(t, readResp.Diagnostics.HasError(), "%v", readResp.Diagnostics)
			assert.True(t, readResp.State.Raw.IsNull(), "the read keeps a resource the cluster does not have")
		})
	}
}

func TestHAImport_ExistingIsImported(t *testing.T) {
	t.Parallel()

	t.Run("haresource", func(t *testing.T) {
		t.Parallel()

		client := serveHAGet(t, "/api2/json/cluster/ha/resources/vm:100", http.StatusOK,
			`{"data":{"sid":"vm:100","type":"vm","state":"started","max_restart":2}}`)
		r := &haResourceResource{client: &haresources.Client{Client: client}}

		readResp := runImport(t, r, "vm:100")

		require.False(t, readResp.Diagnostics.HasError(), "%v", readResp.Diagnostics)

		var got ResourceModel
		require.False(t, readResp.State.Get(t.Context(), &got).HasError())
		assert.Equal(t, "vm:100", got.ResourceID.ValueString())
		assert.Equal(t, "started", got.State.ValueString())
		assert.Equal(t, int64(2), got.MaxRestart.ValueInt64())
	})

	t.Run("hagroup", func(t *testing.T) {
		t.Parallel()

		client := serveHAGet(t, "/api2/json/cluster/ha/groups/g1", http.StatusOK,
			`{"data":{"group":"g1","type":"group","nodes":"node1:2,node2:1","nofailback":0,"restricted":0}}`)
		r := &hagroupResource{client: &hagroups.Client{Client: client}}

		readResp := runImport(t, r, "g1")

		require.False(t, readResp.Diagnostics.HasError(), "%v", readResp.Diagnostics)

		var got GroupModel
		require.False(t, readResp.State.Get(t.Context(), &got).HasError())
		assert.Equal(t, "g1", got.Group.ValueString())
		assert.False(t, got.Nodes.IsNull())
	})

	t.Run("harule", func(t *testing.T) {
		t.Parallel()

		client := serveHAGet(t, "/api2/json/cluster/ha/rules/r1", http.StatusOK,
			`{"data":{"rule":"r1","type":"node-affinity","resources":"vm:100","nodes":"node1:2","strict":0}}`)
		r := &haruleResource{client: &harules.Client{Client: client}}

		readResp := runImport(t, r, "r1")

		require.False(t, readResp.Diagnostics.HasError(), "%v", readResp.Diagnostics)

		var got RuleModel
		require.False(t, readResp.State.Get(t.Context(), &got).HasError())
		assert.Equal(t, "r1", got.Rule.ValueString())
		assert.Equal(t, RuleTypeNodeAffinity, got.Type.ValueString())
	})
}

func TestHAImport_OtherReadErrorFails(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		r    func(client api.Client) haImportResource
		path string
		id   string
	}{
		{
			name: "haresource",
			r: func(c api.Client) haImportResource {
				return &haResourceResource{client: &haresources.Client{Client: c}}
			},
			path: "/api2/json/cluster/ha/resources/vm:100",
			id:   "vm:100",
		},
		{
			name: "hagroup",
			r: func(c api.Client) haImportResource {
				return &hagroupResource{client: &hagroups.Client{Client: c}}
			},
			path: "/api2/json/cluster/ha/groups/g1",
			id:   "g1",
		},
		{
			name: "harule",
			r: func(c api.Client) haImportResource {
				return &haruleResource{client: &harules.Client{Client: c}}
			},
			path: "/api2/json/cluster/ha/rules/r1",
			id:   "r1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := serveHAGet(t, tt.path, http.StatusInternalServerError,
				`{"data":null,"message":"cfs-lock 'domain-ha' error: got lock request timeout\n"}`)
			readResp := runImport(t, tt.r(client), tt.id)

			assert.True(t, readResp.Diagnostics.HasError())
		})
	}
}
