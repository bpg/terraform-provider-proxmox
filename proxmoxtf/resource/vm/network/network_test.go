/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package network

import (
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/stretchr/testify/require"

	"github.com/bpg/terraform-provider-proxmox/proxmox/nodes/vms"
)

func TestNetworkDeviceTrunksValidation(t *testing.T) {
	t.Parallel()

	device, ok := Schema()[MkNetworkDevice].Elem.(*schema.Resource)
	require.True(t, ok)

	validate := device.Schema[mkNetworkDeviceTrunks].ValidateDiagFunc

	for _, valid := range []string{"", "10", "10;20;30", "1-4094", "10;20-30;100-200"} {
		require.False(t, validate(valid, cty.Path{}).HasError(), "%q must be accepted", valid)
	}

	for _, invalid := range []string{"10,20", "10;", ";10", "10-", "-10", "10-20-30", "10; 20", "all"} {
		require.True(t, validate(invalid, cty.Path{}).HasError(), "%q must be rejected", invalid)
	}
}

func TestNetworkDeviceTrunksRoundTrip(t *testing.T) {
	t.Parallel()

	for _, trunks := range []string{"", "10;20;30", "1-4094", "10;20-30;100-200"} {
		t.Run(trunks, func(t *testing.T) {
			t.Parallel()

			d := schema.TestResourceDataRaw(t, Schema(), map[string]any{
				MkNetworkDevice: []any{map[string]any{mkNetworkDeviceTrunks: trunks}},
			})

			devices, err := GetNetworkDeviceObjects(d)
			require.NoError(t, err)
			require.Len(t, devices, 1)

			diags := ReadNetworkDeviceObjects(d, &vms.GetResponseData{
				NetworkDevices: vms.CustomNetworkDeviceMap{"net0": &devices[0]},
			})
			require.Empty(t, diags)
			require.Equal(t, trunks, d.Get(MkNetworkDevice+".0."+mkNetworkDeviceTrunks))
		})
	}
}
