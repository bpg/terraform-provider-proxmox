/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package access

import (
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/bpg/terraform-provider-proxmox/fwprovider/attribute"
	"github.com/bpg/terraform-provider-proxmox/proxmox/access"
	"github.com/bpg/terraform-provider-proxmox/proxmox/helpers/ptr"
)

type aclResourceModel struct {
	ID types.String `tfsdk:"id"`

	GroupID   types.String `tfsdk:"group_id"`
	Path      types.String `tfsdk:"path"`
	Propagate types.Bool   `tfsdk:"propagate"`
	RoleID    types.String `tfsdk:"role_id"`
	TokenID   types.String `tfsdk:"token_id"`
	UserID    types.String `tfsdk:"user_id"`
}

const aclIDFormat = "{path}?{group|user@realm|user@realm!token}?{role}"

func (r *aclResourceModel) entityID() string {
	return r.GroupID.ValueString() + r.TokenID.ValueString() + r.UserID.ValueString()
}

func (r *aclResourceModel) generateID() types.String {
	return types.StringValue(r.Path.ValueString() + "?" + r.entityID() + "?" + r.RoleID.ValueString())
}

// findIn returns the entry of acls that matches the path, role and group, user or token of the model.
func (r *aclResourceModel) findIn(acls []access.ACLGetResponseData) *access.ACLGetResponseData {
	for i := range acls {
		acl := &acls[i]

		var entityID types.String

		switch acl.Type {
		case "group":
			entityID = r.GroupID
		case "token":
			entityID = r.TokenID
		case "user":
			entityID = r.UserID
		default:
			continue
		}

		if acl.UserOrGroupID == entityID.ValueString() && acl.Path == r.Path.ValueString() && acl.RoleID == r.RoleID.ValueString() {
			return acl
		}
	}

	return nil
}

func parseACLResourceModelFromID(id string) (*aclResourceModel, error) {
	parts := strings.Split(id, "?")
	if len(parts) != 3 {
		return nil, fmt.Errorf("invalid ACL resource ID format %#v, expected %v", id, aclIDFormat)
	}

	entityID := parts[1]

	model := &aclResourceModel{
		ID:        types.StringValue(id),
		GroupID:   types.StringNull(),
		Path:      types.StringValue(parts[0]),
		Propagate: types.BoolNull(),
		RoleID:    types.StringValue(parts[2]),
		TokenID:   types.StringNull(),
		UserID:    types.StringNull(),
	}

	switch {
	case strings.Contains(entityID, "!"):
		model.TokenID = types.StringValue(entityID)
	case strings.Contains(entityID, "@"):
		model.UserID = types.StringValue(entityID)
	default:
		model.GroupID = types.StringValue(entityID)
	}

	return model, nil
}

func (r *aclResourceModel) toAPI() *access.ACLUpdateRequestBody {
	body := &access.ACLUpdateRequestBody{
		Path:      r.Path.ValueString(),
		Propagate: attribute.CustomBoolPtrFromValue(r.Propagate),
		Roles:     []string{r.RoleID.ValueString()},
	}

	if attribute.IsDefined(r.GroupID) {
		body.Groups = []string{r.GroupID.ValueString()}
	}

	if attribute.IsDefined(r.TokenID) {
		body.Tokens = []string{r.TokenID.ValueString()}
	}

	if attribute.IsDefined(r.UserID) {
		body.Users = []string{r.UserID.ValueString()}
	}

	return body
}

func (r *aclResourceModel) fromAPI(acl *access.ACLGetResponseData) {
	r.GroupID = types.StringNull()
	r.TokenID = types.StringNull()
	r.UserID = types.StringNull()

	switch acl.Type {
	case "group":
		r.GroupID = types.StringValue(acl.UserOrGroupID)
	case "token":
		r.TokenID = types.StringValue(acl.UserOrGroupID)
	case "user":
		r.UserID = types.StringValue(acl.UserOrGroupID)
	}

	r.Path = types.StringValue(acl.Path)
	r.Propagate = types.BoolValue(ptr.Or(acl.Propagate.PointerBool(), true))
	r.RoleID = types.StringValue(acl.RoleID)
	r.ID = r.generateID()
}
