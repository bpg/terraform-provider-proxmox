/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package pools

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

type MembershipType = string

var ErrInvalidMembershipType = errors.New("invalid pool membership type")

const (
	MembershipTypeNetwork MembershipType = "network"
	MembershipTypeVm      MembershipType = "vm"
	MembershipTypeStorage MembershipType = "storage"
)

func NewMembershipType(raw string) (MembershipType, error) {
	switch raw {
	case MembershipTypeNetwork, MembershipTypeVm,
		MembershipTypeStorage:
		return raw, nil
	default:
		return "", ErrInvalidMembershipType
	}
}

type poolMembershipModel struct {
	ID        types.String `tfsdk:"id"`
	VmID      types.Int64  `tfsdk:"vm_id"`
	NetworkID types.String `tfsdk:"network_id"`
	StorageID types.String `tfsdk:"storage_id"`
	PoolID    types.String `tfsdk:"pool_id"`
	Type      types.String `tfsdk:"type"`
}

const networkKeyFormat = "use vnet/<zone>/<vnet>, optionally followed by /<VLAN tag (1-4094)> or /*"

const sdnIDPattern = `[A-Za-z][A-Za-z0-9]{1,7}`

// Match canonical VLAN tags 1-4094, or a wildcard.
const vlanTagPattern = `[1-9][0-9]{0,2}|[1-3][0-9]{3}|40[0-8][0-9]|409[0-4]|\*`

var networkKeyPattern = regexp.MustCompile(`^vnet/` + sdnIDPattern + `/` + sdnIDPattern + `(/(` + vlanTagPattern + `))?$`)

const poolMembershipIDFormat = "{pool_id}/{type}/{member_id}"

// Proxmox API for managing resource pools does not differentiate lxc containers and vms. All of them are considered VMs.
func (p poolMembershipModel) deduceMembershipType() (MembershipType, error) {
	var membershipType MembershipType

	switch {
	case !p.VmID.IsNull():
		membershipType = MembershipTypeVm
	case !p.NetworkID.IsNull():
		membershipType = MembershipTypeNetwork
	case !p.StorageID.IsNull():
		membershipType = MembershipTypeStorage
	default:
		return "", ErrInvalidMembershipType
	}

	return membershipType, nil
}

func (p poolMembershipModel) generateID() (types.String, error) {
	var memberID string

	switch p.Type.ValueString() {
	case MembershipTypeVm:
		memberID = strconv.FormatInt(p.VmID.ValueInt64(), 10)
	case MembershipTypeNetwork:
		memberID = p.NetworkID.ValueString()
	case MembershipTypeStorage:
		memberID = p.StorageID.ValueString()
	default:
		return types.String{}, ErrInvalidMembershipType
	}

	return types.StringValue(fmt.Sprintf("%s/%s/%s", p.PoolID.ValueString(), p.Type.ValueString(), memberID)), nil
}

func createMembershipModelFromID(id string) (*poolMembershipModel, error) {
	poolID, membershipRawType, memberRawID, idParseErr := parseMembershipResourceID(id)

	if idParseErr != nil {
		return nil, idParseErr
	}

	membershipType, err := NewMembershipType(membershipRawType)
	if err != nil {
		return nil, err
	}

	model := poolMembershipModel{
		ID:     types.StringValue(id),
		PoolID: types.StringValue(poolID),
		Type:   types.StringValue(membershipType),
	}

	switch membershipType {
	case MembershipTypeVm:
		vmID, err := strconv.ParseInt(memberRawID, 10, 64)
		if err != nil {
			vmIDErr := fmt.Errorf("wrong vm_id format: %s", memberRawID)
			return nil, errors.Join(vmIDErr, err)
		}

		model.VmID = types.Int64Value(vmID)

	case MembershipTypeNetwork:
		if !networkKeyPattern.MatchString(memberRawID) {
			return nil, fmt.Errorf("invalid network_id %q: %s", memberRawID, networkKeyFormat)
		}

		model.NetworkID = types.StringValue(memberRawID)
	case MembershipTypeStorage:
		model.StorageID = types.StringValue(memberRawID)
	}

	return &model, nil
}

func parseMembershipResourceID(id string) (string, string, string, error) {
	parts := strings.SplitN(id, "/", 3)

	if len(parts) != 3 || (parts[1] != MembershipTypeNetwork && strings.Contains(parts[2], "/")) {
		return "", "", "", fmt.Errorf("invalid pool membership ID format %#v, expected: %s", id, poolMembershipIDFormat)
	}

	return parts[0], parts[1], parts[2], nil
}
