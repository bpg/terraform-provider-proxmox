/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package resource

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/bpg/terraform-provider-proxmox/proxmox"
	"github.com/bpg/terraform-provider-proxmox/proxmox/nodes/vms"
)

// vmCloneTargetExists identifies a collision on the clone's configuration,
// including the task error when cloning directly to a different node.
func vmCloneTargetExists(err error, vmID int) bool {
	if err == nil {
		return false
	}

	message := err.Error()

	return strings.Contains(message, "config file already exists") ||
		strings.Contains(message, fmt.Sprintf("VM %d already exists", vmID)) ||
		(strings.Contains(message, "close (rename) atomic file") &&
			strings.Contains(message, fmt.Sprintf("/qemu-server/%d.conf", vmID)) &&
			strings.Contains(message, "File exists"))
}

// vmMatchingCloneNode returns the node of an unlocked VM with the exact
// description supplied for the clone. Any missing or ambiguous information
// must leave the original clone error in place.
func vmMatchingCloneNode(ctx context.Context, client proxmox.Client, vmID int, description string, expectedNodes ...string) string {
	node, err := client.Cluster().GetVMNodeName(ctx, vmID)
	if err != nil || node == nil || !slices.Contains(expectedNodes, *node) {
		return ""
	}

	config, err := client.Node(*node).VM(vmID).GetVM(ctx)
	if err != nil || !vmCloneDescriptionMatches(config, description) {
		return ""
	}

	return *node
}

func vmCloneDescriptionMatches(config *vms.GetResponseData, description string) bool {
	return config != nil && strings.TrimSpace(description) != "" &&
		config.Description != nil && *config.Description == description &&
		(config.Lock == nil || *config.Lock == "")
}
