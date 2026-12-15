/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package options

import (
	"encoding/json"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bpg/terraform-provider-proxmox/fwprovider/types/stringset"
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

func stringSet(values ...string) stringset.Value {
	elems := make([]attr.Value, 0, len(values))
	for _, v := range values {
		elems = append(elems, types.StringValue(v))
	}

	return stringset.Value{SetValue: types.SetValueMust(types.StringType, elems)}
}

// TestTagOptionsData covers serialisation of the `tag-style`, `user-tag-access` and `registered-tags` options.
// Lists and colour map entries are sorted so that the request does not depend on map or set iteration order.
func TestTagOptionsData(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name              string
		model             clusterOptionsModel
		wantTagStyle      string
		wantUserTagAccess string
		wantRegistered    string
	}{
		{
			name: "nothing set",
		},
		{
			name: "empty objects and null sets send nothing",
			model: clusterOptionsModel{
				RegisteredTags: stringset.NullValue(),
				TagStyle:       &tagStyleModel{},
				UserTagAccess:  &userTagAccessModel{UserAllowList: stringset.NullValue()},
			},
		},
		{
			name: "everything set",
			model: clusterOptionsModel{
				RegisteredTags: stringSet("zeta", "Alpha", "beta"),
				TagStyle: &tagStyleModel{
					CaseSensitive: types.BoolValue(true),
					ColorMap: map[string]tagColorModel{
						"zeta":  {Background: types.StringValue("C62828"), Text: types.StringValue("ffffff")},
						"Alpha": {Background: types.StringValue("2e7d32"), Text: types.StringNull()},
					},
					Ordering: types.StringValue("config"),
					Shape:    types.StringValue("full"),
				},
				UserTagAccess: &userTagAccessModel{
					UserAllow:     types.StringValue("list"),
					UserAllowList: stringSet("zz", "aa"),
				},
			},
			wantTagStyle:      "case-sensitive=1,color-map=Alpha:2e7d32;zeta:C62828:ffffff,ordering=config,shape=full",
			wantUserTagAccess: "user-allow=list,user-allow-list=aa;zz",
			wantRegistered:    "Alpha;beta;zeta",
		},
		{
			name: "case_sensitive false is sent",
			model: clusterOptionsModel{
				TagStyle: &tagStyleModel{CaseSensitive: types.BoolValue(false)},
			},
			wantTagStyle: "case-sensitive=0",
		},
		{
			name: "user_allow without a list",
			model: clusterOptionsModel{
				UserTagAccess: &userTagAccessModel{
					UserAllow:     types.StringValue("none"),
					UserAllowList: stringset.NullValue(),
				},
			},
			wantUserTagAccess: "user-allow=none",
		},
		{
			name: "user_allow_list without user_allow",
			model: clusterOptionsModel{
				UserTagAccess: &userTagAccessModel{
					UserAllow:     types.StringNull(),
					UserAllowList: stringSet("b", "a"),
				},
			},
			wantUserTagAccess: "user-allow-list=a;b",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.wantTagStyle, tt.model.tagStyleData(), "tag-style")
			assert.Equal(t, tt.wantUserTagAccess, tt.model.userTagAccessData(), "user-tag-access")
			assert.Equal(t, tt.wantRegistered, tt.model.registeredTagsData(), "registered-tags")

			body := tt.model.toAPI()
			assert.Equal(t, tt.wantTagStyle, ptrValue(body.TagStyle), "body tag-style")
			assert.Equal(t, tt.wantUserTagAccess, ptrValue(body.UserTagAccess), "body user-tag-access")
			assert.Equal(t, tt.wantRegistered, ptrValue(body.RegisteredTags), "body registered-tags")
		})
	}
}

// assertSetEqual compares sets by value: assert.Equal would compare their elements in order.
func assertSetEqual(t *testing.T, want, got stringset.Value, name string) {
	t.Helper()

	assert.Truef(t, want.Equal(got), "%s: expected %s, got %s", name, want, got)
}

func ptrValue(s *string) string {
	if s == nil {
		return ""
	}

	return *s
}

// TestFromAPI_Tags covers reading the tag options back from the decoded response, in the shape Proxmox VE 9.3 returns
// them: property strings decoded into objects, `color-map` left as a string, and lists decoded into arrays.
func TestFromAPI_Tags(t *testing.T) {
	t.Parallel()

	body := `{
		"tag-style": {"color-map": "zeta:C62828:ffffff;Alpha:2e7d32", "case-sensitive": 0, "shape": "full",
			"ordering": "config"},
		"user-tag-access": {"user-allow-list": ["zz", "aa", "MM"], "user-allow": "list"},
		"registered-tags": ["zeta", "Alpha", "beta"]
	}`

	resp := &cluster.OptionsResponseData{}
	require.NoError(t, json.Unmarshal([]byte(body), resp))

	m := &clusterOptionsModel{}
	require.NoError(t, m.fromAPI(resp))

	assertSetEqual(t, stringSet("Alpha", "beta", "zeta"), m.RegisteredTags, "registered_tags")

	require.NotNil(t, m.TagStyle)
	assert.Equal(t, types.BoolValue(false), m.TagStyle.CaseSensitive)
	assert.Equal(t, types.StringValue("config"), m.TagStyle.Ordering)
	assert.Equal(t, types.StringValue("full"), m.TagStyle.Shape)
	assert.Equal(t, map[string]tagColorModel{
		"zeta":  {Background: types.StringValue("C62828"), Text: types.StringValue("ffffff")},
		"Alpha": {Background: types.StringValue("2e7d32"), Text: types.StringNull()},
	}, m.TagStyle.ColorMap)

	require.NotNil(t, m.UserTagAccess)
	assert.Equal(t, types.StringValue("list"), m.UserTagAccess.UserAllow)
	assertSetEqual(t, stringSet("aa", "MM", "zz"), m.UserTagAccess.UserAllowList, "user_allow_list")

	// What is read back serialises to the same options, so an unchanged configuration produces no update.
	assert.Equal(t, "case-sensitive=0,color-map=Alpha:2e7d32;zeta:C62828:ffffff,ordering=config,shape=full",
		m.tagStyleData())
	assert.Equal(t, "user-allow=list,user-allow-list=MM;aa;zz", m.userTagAccessData())
}

// TestFromAPI_TagsAbsent covers options that are not set in Proxmox VE: they are read as null, except that an object
// with no attributes set is kept, because it sends nothing and so can never be read back.
func TestFromAPI_TagsAbsent(t *testing.T) {
	t.Parallel()

	t.Run("null when previously set", func(t *testing.T) {
		t.Parallel()

		m := &clusterOptionsModel{
			RegisteredTags: stringSet("a"),
			TagStyle:       &tagStyleModel{Shape: types.StringValue("full")},
			UserTagAccess:  &userTagAccessModel{UserAllow: types.StringValue("none")},
		}
		require.NoError(t, m.fromAPI(&cluster.OptionsResponseData{}))

		assert.True(t, m.RegisteredTags.IsNull(), "registered_tags")
		assert.Nil(t, m.TagStyle, "tag_style")
		assert.Nil(t, m.UserTagAccess, "user_tag_access")
	})

	t.Run("empty objects kept", func(t *testing.T) {
		t.Parallel()

		tagStyle := &tagStyleModel{}
		userTagAccess := &userTagAccessModel{UserAllowList: stringset.NullValue()}

		m := &clusterOptionsModel{TagStyle: tagStyle, UserTagAccess: userTagAccess}
		require.NoError(t, m.fromAPI(&cluster.OptionsResponseData{}))

		assert.Same(t, tagStyle, m.TagStyle, "tag_style")
		assert.Same(t, userTagAccess, m.UserTagAccess, "user_tag_access")
	})

	t.Run("malformed colour map entries skipped", func(t *testing.T) {
		t.Parallel()

		colorMap := "good:000000;bad;also:bad:entry:here"
		resp := &cluster.OptionsResponseData{}
		require.NoError(t, json.Unmarshal([]byte(`{"tag-style":{"color-map":`+strconv.Quote(colorMap)+`}}`), resp))

		m := &clusterOptionsModel{}
		require.NoError(t, m.fromAPI(resp))
		require.NotNil(t, m.TagStyle)
		assert.Equal(t, map[string]tagColorModel{
			"good": {Background: types.StringValue("000000"), Text: types.StringNull()},
		}, m.TagStyle.ColorMap)
	})
}
