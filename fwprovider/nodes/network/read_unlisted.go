/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package network

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"

	"github.com/bpg/terraform-provider-proxmox/proxmox/api"
	"github.com/bpg/terraform-provider-proxmox/proxmox/nodes"
)

// readUnlistedInterface reads an interface the node list omitted and reports whether it exists. The list hides
// bridges the caller has no SDN permission on, so only the interface's own GET can confirm it is gone. A failed
// lookup is not evidence of absence and is reported as a diagnostic.
func readUnlistedInterface(
	ctx context.Context,
	client *nodes.Client,
	kind string,
	iface string,
	importFn func(*nodes.NetworkInterfaceListResponseData) error,
	diags *diag.Diagnostics,
) bool {
	summary := fmt.Sprintf("Unable to Read %s %q", kind, iface)

	data, err := client.GetNetworkInterface(ctx, iface)
	if err != nil {
		if !errors.Is(err, api.ErrResourceDoesNotExist) {
			diags.AddError(summary, err.Error())
		}

		return false
	}

	if err := importFn(data); err != nil {
		diags.AddError(summary, err.Error())

		return false
	}

	return true
}
