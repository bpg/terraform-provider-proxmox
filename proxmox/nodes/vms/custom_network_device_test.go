/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package vms

import (
	"encoding/json"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCustomNetworkDevice_Trunks(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		trunks string
		want   []string
	}{
		{"single VLAN", "10", []string{"10"}},
		{"list of VLANs", "10;20;30", []string{"10", "20", "30"}},
		{"range", "1-4094", []string{"1-4094"}},
		{"VLANs and ranges", "10;20-30;100-200", []string{"10", "20-30", "100-200"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			config := "virtio=BC:24:11:00:00:01,bridge=vmbr0,trunks=" + tt.trunks

			data, err := json.Marshal(config)
			require.NoError(t, err)

			var device CustomNetworkDevice
			require.NoError(t, json.Unmarshal(data, &device))
			require.Equal(t, tt.want, device.Trunks)

			values := url.Values{}
			require.NoError(t, device.EncodeValues("net0", &values))
			require.Equal(t, "model=virtio,bridge=vmbr0,macaddr=BC:24:11:00:00:01,trunks="+tt.trunks, values.Get("net0"))
		})
	}
}
