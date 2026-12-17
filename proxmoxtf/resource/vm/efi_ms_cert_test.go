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

func TestConfiguredEFIMSCert(t *testing.T) {
	t.Parallel()

	config := func(marker cty.Value) cty.Value {
		return cty.ObjectVal(map[string]cty.Value{
			mkEFIDisk: cty.ListVal([]cty.Value{cty.ObjectVal(map[string]cty.Value{mkEFIDiskMSCert: marker})}),
		})
	}

	require.True(t, configuredEFIMSCert(cty.EmptyObjectVal).IsNull())
	require.True(t, configuredEFIMSCert(config(cty.NullVal(cty.String))).IsNull())
	require.False(t, configuredEFIMSCert(config(cty.UnknownVal(cty.String))).IsKnown())
	require.Equal(t, "2023k", configuredEFIMSCert(config(cty.StringVal("2023k"))).AsString())
}
