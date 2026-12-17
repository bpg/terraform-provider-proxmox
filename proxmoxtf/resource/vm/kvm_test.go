/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package resource

import (
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/stretchr/testify/require"
)

func TestConfiguredKVM(t *testing.T) {
	t.Parallel()

	raw := func(value cty.Value) cty.Value {
		return cty.ObjectVal(map[string]cty.Value{mkKVM: value})
	}
	require.Nil(t, configuredKVM(raw(cty.NullVal(cty.Bool))))
	require.Nil(t, configuredKVM(raw(cty.UnknownVal(cty.Bool))))
	require.True(t, bool(*configuredKVM(raw(cty.True))))
	require.False(t, bool(*configuredKVM(raw(cty.False))))
}
