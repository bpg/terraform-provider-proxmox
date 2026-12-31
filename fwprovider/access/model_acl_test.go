/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package access

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"

	"github.com/bpg/terraform-provider-proxmox/proxmox/access"
	proxmoxtypes "github.com/bpg/terraform-provider-proxmox/proxmox/types"
)

func TestACLResourceModelFindIn(t *testing.T) {
	t.Parallel()

	acls := []access.ACLGetResponseData{
		{Path: "/", RoleID: "PVEAuditor", Type: "group", UserOrGroupID: "admins"},
		{Path: "/vms", RoleID: "PVEVMUser", Type: "user", UserOrGroupID: "alice@pve"},
		{Path: "/vms", RoleID: "PVEVMAdmin", Type: "token", UserOrGroupID: "alice@pve!ci"},
	}

	model := func(path, role string, group, user, token types.String) *aclResourceModel {
		return &aclResourceModel{
			Path: types.StringValue(path), RoleID: types.StringValue(role), GroupID: group, UserID: user, TokenID: token,
		}
	}

	tests := []struct {
		name     string
		model    *aclResourceModel
		expected *access.ACLGetResponseData
	}{
		{
			"group match",
			model("/", "PVEAuditor", types.StringValue("admins"), types.StringNull(), types.StringNull()),
			&acls[0],
		},
		{
			"user match",
			model("/vms", "PVEVMUser", types.StringNull(), types.StringValue("alice@pve"), types.StringNull()),
			&acls[1],
		},
		{
			"token match",
			model("/vms", "PVEVMAdmin", types.StringNull(), types.StringNull(), types.StringValue("alice@pve!ci")),
			&acls[2],
		},
		{
			"same user other role",
			model("/vms", "PVEVMAdmin", types.StringNull(), types.StringValue("alice@pve"), types.StringNull()),
			nil,
		},
		{
			"same user other path",
			model("/", "PVEVMUser", types.StringNull(), types.StringValue("alice@pve"), types.StringNull()),
			nil,
		},
		{
			"group name used as user",
			model("/", "PVEAuditor", types.StringNull(), types.StringValue("admins"), types.StringNull()),
			nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			require.Equal(t, tt.expected, tt.model.findIn(acls))
		})
	}
}

func TestACLResourceModelToAPI(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		model    aclResourceModel
		expected *access.ACLUpdateRequestBody
	}{
		{
			"group",
			aclResourceModel{
				Path: types.StringValue("/"), RoleID: types.StringValue("PVEAuditor"),
				Propagate: types.BoolValue(true), GroupID: types.StringValue("admins"),
			},
			&access.ACLUpdateRequestBody{
				Path: "/", Roles: []string{"PVEAuditor"},
				Propagate: proxmoxtypes.CustomBool(true).Pointer(), Groups: []string{"admins"},
			},
		},
		{
			"user without propagation",
			aclResourceModel{
				Path: types.StringValue("/vms"), RoleID: types.StringValue("PVEVMUser"),
				Propagate: types.BoolValue(false), UserID: types.StringValue("alice@pve"),
			},
			&access.ACLUpdateRequestBody{
				Path: "/vms", Roles: []string{"PVEVMUser"},
				Propagate: proxmoxtypes.CustomBool(false).Pointer(), Users: []string{"alice@pve"},
			},
		},
		{
			"token with null propagate",
			aclResourceModel{
				Path: types.StringValue("/vms"), RoleID: types.StringValue("PVEVMAdmin"),
				Propagate: types.BoolNull(), TokenID: types.StringValue("alice@pve!ci"),
			},
			&access.ACLUpdateRequestBody{
				Path: "/vms", Roles: []string{"PVEVMAdmin"}, Tokens: []string{"alice@pve!ci"},
			},
		},
		{
			"unknown values are not sent",
			aclResourceModel{
				Path: types.StringValue("/"), RoleID: types.StringValue("PVEAuditor"),
				Propagate: types.BoolUnknown(), GroupID: types.StringUnknown(),
				TokenID: types.StringUnknown(), UserID: types.StringUnknown(),
			},
			&access.ACLUpdateRequestBody{Path: "/", Roles: []string{"PVEAuditor"}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			require.Equal(t, tt.expected, tt.model.toAPI())
		})
	}
}

func TestACLResourceModelFromAPI(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		acl      access.ACLGetResponseData
		expected aclResourceModel
	}{
		{
			"group",
			access.ACLGetResponseData{
				Path: "/", RoleID: "PVEAuditor", Type: "group", UserOrGroupID: "admins",
				Propagate: proxmoxtypes.CustomBool(true).Pointer(),
			},
			aclResourceModel{
				ID: types.StringValue("/?admins?PVEAuditor"), Path: types.StringValue("/"),
				RoleID: types.StringValue("PVEAuditor"), Propagate: types.BoolValue(true),
				GroupID: types.StringValue("admins"),
			},
		},
		{
			"user without propagation",
			access.ACLGetResponseData{
				Path: "/vms", RoleID: "PVEVMUser", Type: "user", UserOrGroupID: "alice@pve",
				Propagate: proxmoxtypes.CustomBool(false).Pointer(),
			},
			aclResourceModel{
				ID: types.StringValue("/vms?alice@pve?PVEVMUser"), Path: types.StringValue("/vms"),
				RoleID: types.StringValue("PVEVMUser"), Propagate: types.BoolValue(false),
				UserID: types.StringValue("alice@pve"),
			},
		},
		{
			"token with propagate omitted",
			access.ACLGetResponseData{
				Path: "/vms", RoleID: "PVEVMAdmin", Type: "token", UserOrGroupID: "alice@pve!ci",
			},
			aclResourceModel{
				ID: types.StringValue("/vms?alice@pve!ci?PVEVMAdmin"), Path: types.StringValue("/vms"),
				RoleID: types.StringValue("PVEVMAdmin"), Propagate: types.BoolValue(true),
				TokenID: types.StringValue("alice@pve!ci"),
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var model aclResourceModel

			model.fromAPI(&tt.acl)
			require.Equal(t, tt.expected, model)
		})
	}
}

func TestParseACLResourceModelFromID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		id       string
		expected *aclResourceModel
	}{
		{
			"group",
			"/?admins?PVEAuditor",
			&aclResourceModel{
				ID: types.StringValue("/?admins?PVEAuditor"), Path: types.StringValue("/"),
				RoleID: types.StringValue("PVEAuditor"), GroupID: types.StringValue("admins"),
			},
		},
		{
			"user",
			"/vms?alice@pve?PVEVMUser",
			&aclResourceModel{
				ID: types.StringValue("/vms?alice@pve?PVEVMUser"), Path: types.StringValue("/vms"),
				RoleID: types.StringValue("PVEVMUser"), UserID: types.StringValue("alice@pve"),
			},
		},
		{
			"token",
			"/vms?alice@pve!ci?PVEVMAdmin",
			&aclResourceModel{
				ID: types.StringValue("/vms?alice@pve!ci?PVEVMAdmin"), Path: types.StringValue("/vms"),
				RoleID: types.StringValue("PVEVMAdmin"), TokenID: types.StringValue("alice@pve!ci"),
			},
		},
		{"missing role", "/vms?alice@pve", nil},
		{"too many parts", "/vms?alice@pve?PVEVMUser?extra", nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			model, err := parseACLResourceModelFromID(tt.id)
			if tt.expected == nil {
				require.ErrorContains(t, err, "invalid ACL resource ID format")
				return
			}

			require.NoError(t, err)
			require.Equal(t, tt.expected, model)
			require.Equal(t, tt.id, model.generateID().ValueString())
		})
	}
}
