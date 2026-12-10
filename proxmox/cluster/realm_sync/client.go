/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package realm_sync

import (
	"github.com/bpg/terraform-provider-proxmox/proxmox/api"
)

// Client is an interface for accessing the Proxmox cluster realm sync job API.
type Client struct {
	api.Client
}

// ExpandPath expands a relative path to a full cluster realm sync job API path.
func (c *Client) ExpandPath(path string) string {
	return c.Client.ExpandPath("jobs/realm-sync/" + path)
}
