/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL can be obtained
 * at http://mozilla.org/MPL/2.0/.
 */

package vms

import (
	"encoding/json"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCustomAgentFreezeFSAliases(t *testing.T) {
	t.Parallel()

	tests := []struct {
		agentString string
		want        bool
	}{
		{"enabled=1,freeze-fs=0", false},
		{"enabled=1,freeze-fs-on-backup=0", false},
		{"enabled=1,guest-fsfreeze=0", false},
		{"enabled=1,freeze-fs=1", true},
		{"enabled=1,freeze-fs-on-backup=1", true},
		{"enabled=1,guest-fsfreeze=1", true},
	}

	for _, tt := range tests {
		t.Run(tt.agentString, func(t *testing.T) {
			t.Parallel()

			var agent CustomAgent
			require.NoError(t, json.Unmarshal([]byte(`"`+tt.agentString+`"`), &agent))
			require.NotNil(t, agent.FreezeFS)
			require.Equal(t, tt.want, bool(*agent.FreezeFS))

			values := url.Values{}
			require.NoError(t, agent.EncodeValues("agent", &values))

			wantEncoded := "freeze-fs=0"
			if tt.want {
				wantEncoded = "freeze-fs=1"
			}

			require.Contains(t, values.Get("agent"), wantEncoded)
		})
	}
}

func TestCustomAgentEncodeOmitsUnsetFreezeFS(t *testing.T) {
	t.Parallel()

	values := url.Values{}
	require.NoError(t, (&CustomAgent{}).EncodeValues("agent", &values))

	require.Empty(t, values.Get("agent"))
}
