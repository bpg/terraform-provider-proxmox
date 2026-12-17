/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package resource

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/bpg/terraform-provider-proxmox/proxmox/nodes/vms"
)

func TestCDROMState(t *testing.T) {
	t.Parallel()

	drive := func(file string) *vms.CustomStorageDevice {
		return &vms.CustomStorageDevice{Media: new("cdrom"), FileVolume: file}
	}
	devices := vms.CustomStorageDevices{
		"ide0": drive("local:iso/a.iso"), "ide1": drive("local:vm-100-cloudinit"),
		"ide2": drive("none"), "ide3": drive("cdrom"), "scsi0": {FileVolume: "local:vm-100-disk-0"},
	}
	old := []any{map[string]any{mkCDROMFileID: ""}, map[string]any{mkCDROMInterface: "ide0", mkCDROMFileID: "none"}}

	got := cdromState(devices, 100, old, false)
	require.Len(t, got, 2)
	require.Equal(t, "ide3", got[0].(map[string]any)[mkCDROMInterface])
	require.Empty(t, got[0].(map[string]any)[mkCDROMFileID])
	require.Equal(t, "local:iso/a.iso", got[1].(map[string]any)[mkCDROMFileID])
	require.Empty(t, cdromState(devices, 100, nil, false))

	imported := cdromState(devices, 100, nil, true)
	require.Len(t, imported, 3)
	require.Equal(t, "ide0", imported[0].(map[string]any)[mkCDROMInterface])
	require.Equal(t, "ide2", imported[1].(map[string]any)[mkCDROMInterface])
	require.Equal(t, "ide3", imported[2].(map[string]any)[mkCDROMInterface])

	delete(devices, "ide0")
	devices["ide3"] = drive("local:iso/changed.iso")
	got = cdromState(devices, 100, old, false)
	require.Len(t, got, 1)
	require.Equal(t, "local:iso/changed.iso", got[0].(map[string]any)[mkCDROMFileID])
}

func TestCDROMChanges(t *testing.T) {
	t.Parallel()

	before := map[string]string{"ide0": "none", "ide1": "local:iso/a.iso", "ide2": "none"}
	after := map[string]string{"ide1": "none", "ide2": "none", "ide3": "local:iso/b.iso"}
	body := &vms.UpdateRequestBody{}
	removed := updateCDROMs(body, before, after)
	require.Equal(t, []string{"ide0"}, removed)
	require.Len(t, body.CustomStorageDevices, 2)
	require.Equal(t, "none", body.CustomStorageDevices["ide1"].FileVolume)
	require.Equal(t, "local:iso/b.iso", body.CustomStorageDevices["ide3"].FileVolume)
	require.Equal(t, "cdrom", *body.CustomStorageDevices["ide3"].Media)
}

func TestCDROMOccupiedSlot(t *testing.T) {
	t.Parallel()

	config := &vms.GetResponseData{StorageDevices: vms.CustomStorageDevices{
		"ide0":  opticalDrive("local:vm-101-cloudinit"),
		"ide1":  opticalDrive("none"),
		"scsi0": {FileVolume: "local:vm-101-disk-0"},
	}}
	require.Error(t, checkCDROMSlots(map[string]string{"ide0": "none"}, config, 101))
	require.Error(t, checkCDROMSlots(map[string]string{"scsi0": "none"}, config, 101))
	require.NoError(t, checkCDROMSlots(map[string]string{"ide1": "none", "sata0": "none"}, config, 101))
}

func TestCDROMCardinalityChangesAreNeverReorders(t *testing.T) {
	t.Parallel()

	require.False(t, suppressCDROMReorder("cdrom.#", "1", "0", nil))
	require.False(t, suppressCDROMReorder("cdrom.#", "0", "1", nil))
	require.False(t, suppressCDROMReorder("cdrom.#", "3", "2", nil))
}
