/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL can be obtained
 * at http://mozilla.org/MPL/2.0/.
 */

package agent

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"

	"github.com/bpg/terraform-provider-proxmox/proxmox/nodes/vms"
)

func TestResourceSchemaType(t *testing.T) {
	t.Parallel()

	attribute, ok := ResourceSchema().(schema.SingleNestedAttribute)
	require.True(t, ok)

	agentType, ok := attribute.Attributes["type"].(schema.StringAttribute)
	require.True(t, ok)
	require.True(t, agentType.Optional)
	require.True(t, agentType.Computed)
	require.Nil(t, agentType.Default)
}

func TestModelToAPIOmitsUnsetType(t *testing.T) {
	t.Parallel()

	model := Model{
		Enabled:  types.BoolValue(true),
		Trim:     types.BoolValue(false),
		Type:     types.StringUnknown(),
	}

	apiAgent := model.toAPI()

	require.Nil(t, apiAgent.Type)
}

func TestFillUpdateBodyRemovesAgentBlock(t *testing.T) {
	t.Parallel()

	plan := types.ObjectNull(map[string]attr.Type{
		"enabled":   types.BoolType,
		"trim":      types.BoolType,
		"type":      types.StringType,
	})

	stateModel := Model{
		Enabled:  types.BoolValue(true),
		Trim:     types.BoolValue(false),
		Type:     types.StringValue("virtio"),
	}
	state, d := types.ObjectValueFrom(context.Background(), attributeTypes(), stateModel)
	require.False(t, d.HasError())

	body := &vms.UpdateRequestBody{}
	FillUpdateBody(context.Background(), plan, state, body, &diag.Diagnostics{})

	require.Contains(t, body.Delete, "agent")
}
