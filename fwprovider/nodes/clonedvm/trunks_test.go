/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package clonedvm

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/require"
)

func TestParseTrunk(t *testing.T) {
	t.Parallel()

	for _, valid := range []string{"1", "4094", "10-20", "10-10", "1-4094"} {
		_, err := parseTrunk(valid)
		require.NoError(t, err, "%q must be accepted", valid)
	}

	for _, invalid := range []string{"", "0", "4095", "0-10", "10-4095", "20-10", "10-", "-10", "10-20-30", "+10", "10;20", "all"} {
		_, err := parseTrunk(invalid)
		require.Error(t, err, "%q must be rejected", invalid)
	}
}

func TestSortTrunks(t *testing.T) {
	t.Parallel()

	trunks := []string{"10", "100-200", "20-30", "4094", "5"}
	sortTrunks(trunks)

	require.Equal(t, []string{"5", "10", "20-30", "100-200", "4094"}, trunks)
}

// TestStateWithNumericTrunks checks that a state written when trunks was a set of numbers can still be read.
func TestStateWithNumericTrunks(t *testing.T) {
	t.Parallel()

	resp := &resource.SchemaResponse{}
	(&Resource{}).Schema(t.Context(), resource.SchemaRequest{}, resp)
	require.Empty(t, resp.Diagnostics)

	state := tfprotov6.RawState{JSON: []byte(`{"network":{"net0":{"trunks":[10,20]}}}`)}

	value, err := state.UnmarshalWithOpts(resp.Schema.Type().TerraformType(t.Context()), tfprotov6.UnmarshalOpts{})
	require.NoError(t, err)

	trunks, _, err := tftypes.WalkAttributePath(
		value, tftypes.NewAttributePath().WithAttributeName("network").WithElementKeyString("net0").WithAttributeName("trunks"))
	require.NoError(t, err)

	trunksValue, ok := trunks.(tftypes.Value)
	require.True(t, ok)

	var elements []tftypes.Value
	require.NoError(t, trunksValue.As(&elements))
	require.ElementsMatch(t, []tftypes.Value{
		tftypes.NewValue(tftypes.String, "10"),
		tftypes.NewValue(tftypes.String, "20"),
	}, elements)
}
