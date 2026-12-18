/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package resource

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/bpg/terraform-provider-proxmox/proxmox/nodes/vms"
)

func TestVMCloneTargetExists(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		message string
		want    bool
	}{
		{"VM 123 already exists on node 'pve'", true},
		{"config file already exists", true},
		{"close (rename) atomic file '/etc/pve/nodes/pve/qemu-server/123.conf' failed: File exists", true},
		{"close (rename) atomic file '/etc/pve/nodes/pve/qemu-server/124.conf' failed: File exists", false},
		{"volume 'local-lvm:vm-123-disk-0' already exists", false},
		{"VM 124 already exists on node 'pve'", false},
		{"permission denied", false},
	} {
		t.Run(tt.message, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, vmCloneTargetExists(errors.New(tt.message), 123))
		})
	}

	assert.False(t, vmCloneTargetExists(nil, 123))
}

func TestVMCloneDescriptionMatches(t *testing.T) {
	t.Parallel()

	owner, other, locked, unlocked := "resource-owner", "other-owner", "clone", ""
	for _, tt := range []struct {
		name        string
		config      *vms.GetResponseData
		description string
		want        bool
	}{
		{"matching", &vms.GetResponseData{Description: &owner}, owner, true},
		{"empty lock", &vms.GetResponseData{Description: &owner, Lock: &unlocked}, owner, true},
		{"locked", &vms.GetResponseData{Description: &owner, Lock: &locked}, owner, false},
		{"different description", &vms.GetResponseData{Description: &other}, owner, false},
		{"missing description", &vms.GetResponseData{}, owner, false},
		{"empty marker", &vms.GetResponseData{Description: &unlocked}, "", false},
		{"missing config", nil, owner, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, vmCloneDescriptionMatches(tt.config, tt.description))
		})
	}
}
