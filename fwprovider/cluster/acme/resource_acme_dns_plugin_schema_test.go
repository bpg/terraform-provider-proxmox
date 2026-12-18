package acme

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/stretchr/testify/require"
)

func TestACMEPluginCredentialAttributesAreProtected(t *testing.T) {
	tests := []struct {
		name     string
		resource resource.Resource
	}{
		{name: "long resource name", resource: NewACMEPluginResource()},
		{name: "short resource name", resource: NewACMEPluginShortResource()},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var resp resource.SchemaResponse
			tt.resource.Schema(context.Background(), resource.SchemaRequest{}, &resp)

			require.False(t, resp.Diagnostics.HasError(), resp.Diagnostics)

			data, ok := resp.Schema.Attributes["data"].(schema.MapAttribute)
			require.True(t, ok)
			require.True(t, data.Sensitive)

			dataWO, ok := resp.Schema.Attributes["data_wo"].(schema.MapAttribute)
			require.True(t, ok)
			require.True(t, dataWO.WriteOnly)
			require.True(t, dataWO.Sensitive)

			dataWOVersion, ok := resp.Schema.Attributes["data_wo_version"].(schema.Int64Attribute)
			require.True(t, ok)
			require.True(t, dataWOVersion.Optional)
		})
	}
}
