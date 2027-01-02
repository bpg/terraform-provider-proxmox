/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package firewall_test

import (
	"encoding/json"
	"testing"

	"github.com/google/go-querystring/query"
	"github.com/stretchr/testify/require"

	"github.com/bpg/terraform-provider-proxmox/proxmox/cluster"
	fw "github.com/bpg/terraform-provider-proxmox/proxmox/cluster/sdn/vnets/firewall"
	"github.com/bpg/terraform-provider-proxmox/proxmox/types"
)

func TestOptionsPath(t *testing.T) {
	t.Parallel()

	client := (&cluster.Client{}).SDNVnets("fwnet").Firewall().(*fw.Client)
	require.Equal(t, "cluster/sdn/vnets/fwnet/firewall/options", client.ExpandPath("firewall/options"))
}

func TestOptionsEncoding(t *testing.T) {
	t.Parallel()

	for enable, encoded := range map[types.CustomBool]string{true: "1", false: "0"} {
		body := fw.OptionsPutRequestBody{
			OptionsGetResponseData: fw.OptionsGetResponseData{Enable: &enable},
			Delete:                 []string{"enable", "policy_forward", "log_level_forward"},
		}
		values, err := query.Values(body)
		require.NoError(t, err)
		require.Equal(t, []string{encoded}, values["enable"])
		require.Equal(t, []string{"enable,policy_forward,log_level_forward"}, values["delete"])
	}
}

func TestOptionsDecoding(t *testing.T) {
	t.Parallel()

	var response fw.OptionsGetResponseBody
	require.NoError(t, json.Unmarshal([]byte(`{"data":{"digest":"abc"}}`), &response))
	require.Equal(t, &fw.OptionsGetResponseData{}, response.Data)
	require.NoError(t, json.Unmarshal([]byte(`{"data":{"enable":1,"policy_forward":"DROP","log_level_forward":"info"}}`), &response))
	require.Equal(t, types.CustomBool(true), *response.Data.Enable)
	require.Equal(t, "DROP", *response.Data.PolicyForward)
	require.Equal(t, "info", *response.Data.LogLevelForward)
}
