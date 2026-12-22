/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package ha

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
)

func TestNodeAffinityFromAPI(t *testing.T) {
	t.Parallel()

	positive := AffinityPositive
	negative := AffinityNegative

	tests := []struct {
		name     string
		apiValue *string
		current  types.String
		expected types.String
	}{
		{"unset in API, null in config", nil, types.StringNull(), types.StringNull()},
		{"unset in API, positive in config", nil, types.StringValue(positive), types.StringValue(positive)},
		{"unset in API, negative in state", nil, types.StringValue(negative), types.StringNull()},
		{"positive in API, null in config", &positive, types.StringNull(), types.StringNull()},
		{"positive in API, positive in config", &positive, types.StringValue(positive), types.StringValue(positive)},
		{"negative in API, null in config", &negative, types.StringNull(), types.StringValue(negative)},
		{"negative in API, positive in state", &negative, types.StringValue(positive), types.StringValue(negative)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.expected, nodeAffinityFromAPI(tt.apiValue, tt.current))
		})
	}
}
