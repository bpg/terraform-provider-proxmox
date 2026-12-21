/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package realm_sync

import (
	"github.com/bpg/terraform-provider-proxmox/proxmox/types"
)

// ListResponseBody contains the body from a realm sync job list response.
type ListResponseBody struct {
	Data []*GetResponseData `json:"data,omitempty"`
}

// GetResponseBody contains the body from a realm sync job get response.
type GetResponseBody struct {
	Data *GetResponseData `json:"data,omitempty"`
}

// GetResponseData contains the data from a realm sync job get response.
type GetResponseData struct {
	ID             string             `json:"id"`
	Realm          string             `json:"realm"`
	Schedule       string             `json:"schedule"`
	Scope          *string            `json:"scope,omitempty"`
	RemoveVanished *string            `json:"remove-vanished,omitempty"`
	EnableNew      *types.CustomBool  `json:"enable-new,omitempty"`
	Enabled        *types.CustomBool  `json:"enabled,omitempty"`
	Comment        *string            `json:"comment,omitempty"`
	LastRun        *types.CustomInt64 `json:"last-run,omitempty"`
	NextRun        *types.CustomInt64 `json:"next-run,omitempty"`
}

// RequestBodyCommon contains the fields shared by realm sync job create and update requests.
type RequestBodyCommon struct {
	Schedule       string            `json:"schedule"                  url:"schedule"`
	Scope          *string           `json:"scope,omitempty"           url:"scope,omitempty"`
	RemoveVanished *string           `json:"remove-vanished,omitempty" url:"remove-vanished,omitempty"`
	EnableNew      *types.CustomBool `json:"enable-new,omitempty"      url:"enable-new,omitempty,int"`
	Enabled        *types.CustomBool `json:"enabled,omitempty"         url:"enabled,omitempty,int"`
	Comment        *string           `json:"comment,omitempty"         url:"comment,omitempty"`
}

// CreateRequestBody contains the body for creating a new realm sync job.
// The job id is part of the request URL, not the body.
type CreateRequestBody struct {
	RequestBodyCommon

	Realm string `json:"realm" url:"realm"`
}

// UpdateRequestBody contains the body for updating an existing realm sync job.
// The realm is immutable and cannot be changed after creation, so it is not part of the update body.
type UpdateRequestBody struct {
	RequestBodyCommon

	Delete []string `json:"delete,omitempty" url:"delete,omitempty,comma"`
}
