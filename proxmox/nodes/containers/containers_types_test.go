/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package containers

import (
	"encoding/json"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCustomLXCConfig_UnmarshalJSON(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		json       string
		expectedID []CustomIDMapEntry
		rawLen     int
	}{
		{
			name:       "null value",
			json:       `null`,
			expectedID: nil,
			rawLen:     0,
		},
		{
			name:       "empty array",
			json:       `[]`,
			expectedID: nil,
			rawLen:     0,
		},
		{
			name: "single uid mapping",
			json: `[["lxc.idmap", "u 0 100000 65536"]]`,
			expectedID: []CustomIDMapEntry{
				{Type: "uid", ContainerID: 0, HostID: 100000, Size: 65536},
			},
			rawLen: 1,
		},
		{
			name: "uid and gid mappings",
			json: `[["lxc.idmap", "u 0 100000 65536"], ["lxc.idmap", "g 0 100000 44"], ["lxc.idmap", "g 44 44 1"]]`,
			expectedID: []CustomIDMapEntry{
				{Type: "uid", ContainerID: 0, HostID: 100000, Size: 65536},
				{Type: "gid", ContainerID: 0, HostID: 100000, Size: 44},
				{Type: "gid", ContainerID: 44, HostID: 44, Size: 1},
			},
			rawLen: 3,
		},
		{
			name: "ignores non-idmap entries in IDMaps but preserves in Raw",
			json: `[["lxc.idmap", "u 0 100000 65536"], ["lxc.cap.drop", ""], ["lxc.idmap", "g 0 100000 65536"]]`,
			expectedID: []CustomIDMapEntry{
				{Type: "uid", ContainerID: 0, HostID: 100000, Size: 65536},
				{Type: "gid", ContainerID: 0, HostID: 100000, Size: 65536},
			},
			rawLen: 3,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var lxcConfig CustomLXCConfig
			err := json.Unmarshal([]byte(tt.json), &lxcConfig)
			require.NoError(t, err)
			assert.Equal(t, tt.expectedID, lxcConfig.IDMaps)
			assert.Len(t, lxcConfig.Raw, tt.rawLen)
		})
	}

	t.Run("error on unknown type character", func(t *testing.T) {
		t.Parallel()

		var lxcConfig CustomLXCConfig
		err := json.Unmarshal([]byte(`[["lxc.idmap", "x 0 100000 65536"]]`), &lxcConfig)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "unknown idmap type")
	})

	t.Run("error on trailing extra fields", func(t *testing.T) {
		t.Parallel()

		var lxcConfig CustomLXCConfig
		err := json.Unmarshal([]byte(`[["lxc.idmap", "u 0 100000 65536 extra-field"]]`), &lxcConfig)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "expected 4 fields, got 5")
	})

	t.Run("error on too few fields", func(t *testing.T) {
		t.Parallel()

		var lxcConfig CustomLXCConfig
		err := json.Unmarshal([]byte(`[["lxc.idmap", "u 0 100000"]]`), &lxcConfig)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "expected 4 fields, got 3")
	})

	t.Run("error on non-integer container_id", func(t *testing.T) {
		t.Parallel()

		var lxcConfig CustomLXCConfig
		err := json.Unmarshal([]byte(`[["lxc.idmap", "u abc 100000 65536"]]`), &lxcConfig)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "unable to parse container_id")
	})

	t.Run("error on non-integer host_id", func(t *testing.T) {
		t.Parallel()

		var lxcConfig CustomLXCConfig
		err := json.Unmarshal([]byte(`[["lxc.idmap", "u 0 xyz 65536"]]`), &lxcConfig)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "unable to parse host_id")
	})

	t.Run("error on non-integer size", func(t *testing.T) {
		t.Parallel()

		var lxcConfig CustomLXCConfig
		err := json.Unmarshal([]byte(`[["lxc.idmap", "u 0 100000 abc"]]`), &lxcConfig)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "unable to parse size")
	})
}

func TestGetResponseData_UnmarshalJSON_WithIDMaps(t *testing.T) {
	t.Parallel()

	jsonData := `{
		"digest": "abc123",
		"lxc": [
			["lxc.idmap", "u 0 100000 65536"],
			["lxc.idmap", "g 0 100000 65536"]
		]
	}`

	var data GetResponseData
	err := json.Unmarshal([]byte(jsonData), &data)
	require.NoError(t, err)

	require.Len(t, data.LXCConfig.IDMaps, 2)
	assert.Equal(t, "uid", data.LXCConfig.IDMaps[0].Type)
	assert.Equal(t, 0, data.LXCConfig.IDMaps[0].ContainerID)
	assert.Equal(t, 100000, data.LXCConfig.IDMaps[0].HostID)
	assert.Equal(t, 65536, data.LXCConfig.IDMaps[0].Size)
	assert.Equal(t, "gid", data.LXCConfig.IDMaps[1].Type)
	assert.Equal(t, 0, data.LXCConfig.IDMaps[1].ContainerID)
	assert.Equal(t, 100000, data.LXCConfig.IDMaps[1].HostID)
	assert.Equal(t, 65536, data.LXCConfig.IDMaps[1].Size)
	require.Len(t, data.LXCConfig.Raw, 2)
}

func TestGetStatusResponseBody_UnmarshalJSON_CPUs(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		json string
		want float64
	}{
		// PVE copies cores into cpus as a number.
		{"number from cores", `{"data": {"status": "stopped", "cpus": 2}}`, 2},
		// Without cores, PVE copies cpulimit into cpus as a string.
		{"string from cpulimit", `{"data": {"status": "stopped", "cpus": "2"}}`, 2},
		{"fractional string from cpulimit", `{"data": {"status": "stopped", "cpus": "0.5"}}`, 0.5},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var body GetStatusResponseBody
			require.NoError(t, json.Unmarshal([]byte(tt.json), &body))
			require.NotNil(t, body.Data)
			require.NotNil(t, body.Data.CPUCount)
			assert.InDelta(t, tt.want, float64(*body.Data.CPUCount), 1e-9)
			assert.Equal(t, "stopped", body.Data.Status)
		})
	}
}

func TestCustomNetworkInterface_HostManaged(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  *bool // nil = absent, else expected value
	}{
		{"host-managed=1", `"name=eth0,bridge=vmbr0,host-managed=1"`, new(true)},
		{"host-managed=0", `"name=eth0,bridge=vmbr0,host-managed=0"`, new(false)},
		{"flag absent", `"name=eth0,bridge=vmbr0"`, nil},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var ni CustomNetworkInterface
			require.NoError(t, json.Unmarshal([]byte(tc.input), &ni))

			if tc.want == nil {
				assert.Nil(t, ni.HostManaged)
				return
			}

			require.NotNil(t, ni.HostManaged)
			assert.Equal(t, *tc.want, bool(*ni.HostManaged))

			v := url.Values{}
			require.NoError(t, ni.EncodeValues("net0", &v))
			encoded := v.Get("net0")

			expected := "host-managed=0"
			if *tc.want {
				expected = "host-managed=1"
			}

			assert.Contains(t, encoded, expected,
				"expected EncodeValues output %q to contain %q", encoded, expected)
		})
	}
}

func TestCustomNetworkInterface_LinkDown(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"link_down=1", "name=eth0,bridge=vmbr0,link_down=1", "bridge=vmbr0,link_down=1,name=eth0"},
		{"link_down=0", "name=eth0,bridge=vmbr0,link_down=0", "bridge=vmbr0,link_down=0,name=eth0"},
		{"flag absent", "name=eth0,bridge=vmbr0", "bridge=vmbr0,name=eth0"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var ni CustomNetworkInterface
			require.NoError(t, json.Unmarshal([]byte(`"`+tc.input+`"`), &ni))

			v := url.Values{}
			require.NoError(t, ni.EncodeValues("net0", &v))
			assert.Equal(t, tc.want, v.Get("net0"))
		})
	}
}
