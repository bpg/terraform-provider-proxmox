/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package pools

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParsePoolMembershipID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		testName           string
		id                 string
		expectedPoolID     string
		expectedType       string
		expectedResourceID any
		expectError        bool
	}{
		{"correct vm id", "test-pool/vm/102", "test-pool", "vm", 102, false},
		{"correct storage id", "test-pool/storage/local-lvm", "test-pool", "storage", "local-lvm", false},
		{"vnet/rns001/rns001a", "test-pool/network/vnet/rns001/rns001a", "test-pool", "network", "vnet/rns001/rns001a", false},
		{"vnet/rns001/rns001a/1", "test-pool/network/vnet/rns001/rns001a/1", "test-pool", "network", "vnet/rns001/rns001a/1", false},
		{"vnet/rns001/rns001a/42", "test-pool/network/vnet/rns001/rns001a/42", "test-pool", "network", "vnet/rns001/rns001a/42", false},
		{"vnet/rns001/rns001a/4094", "test-pool/network/vnet/rns001/rns001a/4094", "test-pool", "network", "vnet/rns001/rns001a/4094", false},
		{"vnet/rns001/rns001a/*", "test-pool/network/vnet/rns001/rns001a/*", "test-pool", "network", "vnet/rns001/rns001a/*", false},
		{"network/vnet/rns001/rns001a/0", "test-pool/network/vnet/rns001/rns001a/0", "", "", nil, true},
		{"network/vnet/rns001/rns001a/4095", "test-pool/network/vnet/rns001/rns001a/4095", "", "", nil, true},
		{"network/vnet/rns001/rns001a/no", "test-pool/network/vnet/rns001/rns001a/no", "", "", nil, true},
		{"network/vnet/rns001/rns001a/42/43", "test-pool/network/vnet/rns001/rns001a/42/43", "", "", nil, true},
		{"network/vnet/rns001/rns001a/42,vnet/zz/vv/43", "test-pool/network/vnet/rns001/rns001a/42,vnet/zz/vv/43", "", "", nil, true},
		{"network/vnet/rns001/rns001a/", "test-pool/network/vnet/rns001/rns001a/", "", "", nil, true},
		{"network/vnet/zz/vv,vnet/zz/ww", "test-pool/network/vnet/zz/vv,vnet/zz/ww", "", "", nil, true},
		{"storage/local/extra", "test-pool/storage/local/extra", "", "", nil, true},
		{"vm/102/extra", "test-pool/vm/102/extra", "", "", nil, true},
		{"wrong vm id format", "test-pool/vm/asdlasd", "", "", 0, true},
		{"missing pool id", "vm/102", "", "", 0, true},
		{"wrong id format", "test-pool/lxc/102/hello", "", "", 0, true},
		{"unknown type", "test-pool/hello/102", "", "", 0, true},
	}

	for _, tt := range tests {
		t.Run(tt.testName, func(t *testing.T) {
			model, err := createMembershipModelFromID(tt.id)
			if tt.expectError {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
				assert.NotNil(t, model)
				assert.Equal(t, tt.id, model.ID.ValueString())
				assert.Equal(t, tt.expectedPoolID, model.PoolID.ValueString())
				assert.Equal(t, tt.expectedType, model.Type.ValueString())

				var value any

				switch tt.expectedType {
				case MembershipTypeNetwork:
					value = model.NetworkID.ValueString()
				case MembershipTypeStorage:
					value = model.StorageID.ValueString()
				case MembershipTypeVm:
					value = model.VmID.ValueInt64()
				}

				assert.EqualValues(t, tt.expectedResourceID, value)

				memberType, err := model.deduceMembershipType()
				require.NoError(t, err)
				assert.Equal(t, tt.expectedType, memberType)

				id, err := model.generateID()
				require.NoError(t, err)
				assert.Equal(t, tt.id, id.ValueString())
			}
		})
	}
}

func TestGeneratePoolMembershipID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		model       poolMembershipModel
		expectedID  string
		expectError bool
	}{
		{
			"vm pool membership",
			poolMembershipModel{VmID: types.Int64Value(102), PoolID: types.StringValue("test-pool")},
			"test-pool/vm/102",
			false,
		},
		{
			"storage pool membership",
			poolMembershipModel{StorageID: types.StringValue("local-lvm"), PoolID: types.StringValue("test-pool")},
			"test-pool/storage/local-lvm",
			false,
		},
		{
			"missing any resource id",
			poolMembershipModel{PoolID: types.StringValue("test-pool")},
			"",
			true,
		},
		{"empty model", poolMembershipModel{}, "", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			membershipType, err := tt.model.deduceMembershipType()
			if tt.expectError {
				require.Error(t, err)
			} else {
				require.NoError(t, err)

				tt.model.Type = types.StringValue(membershipType)
			}

			id, err := tt.model.generateID()

			if tt.expectError {
				assert.Error(t, err)
			} else {
				assert.Equal(t, tt.expectedID, id.ValueString())
			}
		})
	}
}
