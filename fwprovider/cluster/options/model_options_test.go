/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package options

import (
	"encoding/json"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bpg/terraform-provider-proxmox/proxmox/cluster"
)

// TestFromAPI_BandwidthLimit covers the parsing loop for the comma-separated `bwlimit`
// API value, especially the guard against malformed segments that would otherwise
// index out of bounds on `SplitN` returning a length-1 slice.
func TestFromAPI_BandwidthLimit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		input         string
		expectErr     bool
		wantClone     *int64
		wantDefault   *int64
		wantMigration *int64
		wantMove      *int64
		wantRestore   *int64
	}{
		{
			name:      "happy path — all five keys",
			input:     "clone=100,default=200,migration=300,move=400,restore=500",
			wantClone: new(int64(100)), wantDefault: new(int64(200)),
			wantMigration: new(int64(300)), wantMove: new(int64(400)), wantRestore: new(int64(500)),
		},
		{
			name:      "trailing comma — must not panic",
			input:     "clone=100,",
			wantClone: new(int64(100)),
		},
		{
			name:      "bare token without equals — skipped, no panic",
			input:     "clone=100,garbage",
			wantClone: new(int64(100)),
		},
		{
			name:  "empty string — no keys set",
			input: "",
		},
		{
			name:      "unknown key — ignored, others still parsed",
			input:     "clone=100,future_key=42",
			wantClone: new(int64(100)),
		},
		{
			name:      "non-numeric value — error returned",
			input:     "clone=abc",
			expectErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			input := tt.input
			resp := &cluster.OptionsResponseData{}
			resp.BandwidthLimit = &input

			m := &clusterOptionsModel{}
			err := m.fromAPI(resp)

			if tt.expectErr {
				require.Error(t, err)
				return
			}

			require.NoError(t, err)
			assertInt64(t, "clone", m.BandwidthLimitClone, tt.wantClone)
			assertInt64(t, "default", m.BandwidthLimitDefault, tt.wantDefault)
			assertInt64(t, "migration", m.BandwidthLimitMigration, tt.wantMigration)
			assertInt64(t, "move", m.BandwidthLimitMove, tt.wantMove)
			assertInt64(t, "restore", m.BandwidthLimitRestore, tt.wantRestore)
		})
	}
}

// assertInt64 asserts that the Terraform Int64 value matches the expected pointer:
// nil → null, non-nil → value equals the pointee.
func assertInt64(t *testing.T, name string, got attrInt64, want *int64) {
	t.Helper()

	if want == nil {
		assert.Truef(t, got.IsNull(), "%s: expected null, got %s", name, got.String())
		return
	}

	assert.Equalf(t, *want, got.ValueInt64(), "%s: value mismatch", name)
}

// attrInt64 is a minimal interface satisfied by terraform-plugin-framework's types.Int64,
// used here to keep the assertion helper decoupled from the concrete package import.
type attrInt64 interface {
	IsNull() bool
	ValueInt64() int64
	String() string
}

// TestNextIDData covers serialisation of the `next-id` property string. Unset booleans must be omitted so that
// configurations keep working on Proxmox VE releases that predate `unique` and `enforce`.
func TestNextIDData(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		nextID *clusterOptionsNextIDModel
		want   string
	}{
		{
			name: "next_id not set",
			want: "",
		},
		{
			name:   "all attributes null",
			nextID: &clusterOptionsNextIDModel{},
			want:   "",
		},
		{
			name: "range only — booleans omitted",
			nextID: &clusterOptionsNextIDModel{
				Lower: types.Int64Value(100),
				Upper: types.Int64Value(200),
			},
			want: "lower=100,upper=200",
		},
		{
			name: "range with unique and enforce enabled",
			nextID: &clusterOptionsNextIDModel{
				Lower:   types.Int64Value(100),
				Upper:   types.Int64Value(200),
				Unique:  types.BoolValue(true),
				Enforce: types.BoolValue(true),
			},
			want: "lower=100,upper=200,unique=1,enforce=1",
		},
		{
			name: "unique only",
			nextID: &clusterOptionsNextIDModel{
				Unique: types.BoolValue(true),
			},
			want: "unique=1",
		},
		{
			name: "enforce only",
			nextID: &clusterOptionsNextIDModel{
				Enforce: types.BoolValue(true),
			},
			want: "enforce=1",
		},
		{
			name: "booleans explicitly disabled are sent",
			nextID: &clusterOptionsNextIDModel{
				Unique:  types.BoolValue(false),
				Enforce: types.BoolValue(false),
			},
			want: "unique=0,enforce=0",
		},
		{
			name: "unknown booleans omitted",
			nextID: &clusterOptionsNextIDModel{
				Lower:   types.Int64Value(100),
				Unique:  types.BoolUnknown(),
				Enforce: types.BoolNull(),
			},
			want: "lower=100",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			m := &clusterOptionsModel{NextID: tt.nextID}
			assert.Equal(t, tt.want, m.nextIDData())
		})
	}
}

// TestFromAPI_NextID covers reading `unique` and `enforce` back from the decoded `next-id` object, which Proxmox VE
// returns with booleans as numbers and integers as strings.
func TestFromAPI_NextID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		body        string
		wantUnique  types.Bool
		wantEnforce types.Bool
	}{
		{
			name:        "both enabled",
			body:        `{"next-id":{"lower":"100","upper":"200","unique":1,"enforce":1}}`,
			wantUnique:  types.BoolValue(true),
			wantEnforce: types.BoolValue(true),
		},
		{
			name:        "both explicitly disabled",
			body:        `{"next-id":{"lower":"100","unique":0,"enforce":0}}`,
			wantUnique:  types.BoolValue(false),
			wantEnforce: types.BoolValue(false),
		},
		{
			name:        "unique only",
			body:        `{"next-id":{"unique":1}}`,
			wantUnique:  types.BoolValue(true),
			wantEnforce: types.BoolNull(),
		},
		{
			name:        "enforce only",
			body:        `{"next-id":{"enforce":1}}`,
			wantUnique:  types.BoolNull(),
			wantEnforce: types.BoolValue(true),
		},
		{
			name:        "mixed values",
			body:        `{"next-id":{"unique":0,"enforce":1}}`,
			wantUnique:  types.BoolValue(false),
			wantEnforce: types.BoolValue(true),
		},
		{
			name:        "absent — older Proxmox VE or never set",
			body:        `{"next-id":{"lower":"100","upper":"200"}}`,
			wantUnique:  types.BoolNull(),
			wantEnforce: types.BoolNull(),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			resp := &cluster.OptionsResponseData{}
			require.NoError(t, json.Unmarshal([]byte(tt.body), resp))

			m := &clusterOptionsModel{}
			require.NoError(t, m.fromAPI(resp))
			require.NotNil(t, m.NextID)

			assert.Equal(t, tt.wantUnique, m.NextID.Unique, "unique")
			assert.Equal(t, tt.wantEnforce, m.NextID.Enforce, "enforce")
		})
	}
}
