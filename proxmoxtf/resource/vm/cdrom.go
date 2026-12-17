/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package resource

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"

	"github.com/bpg/terraform-provider-proxmox/proxmox/nodes/vms"
	"github.com/bpg/terraform-provider-proxmox/proxmoxtf/resource/vm/disk"
	"github.com/bpg/terraform-provider-proxmox/proxmoxtf/structure"
	"github.com/bpg/terraform-provider-proxmox/utils"
)

// The SDK can return the prior list from GetChange when the last block is
// removed. A change in cardinality can never be a reorder.
func suppressCDROMReorder(key, oldValue, newValue string, d *schema.ResourceData) bool {
	if key == mkCDROM+".#" {
		return false
	}

	return structure.SuppressIfListsOfMapsAreEqualIgnoringOrderByKey(mkCDROMInterface)(key, oldValue, newValue, d)
}

// Keep the original list representation. Interface is the device identity, not its list index.
func cdromFiles(blocks []any) (map[string]string, []string) {
	files := make(map[string]string, len(blocks))

	order := make([]string, 0, len(blocks))
	for _, entry := range blocks {
		block, ok := entry.(map[string]any)
		if !ok {
			continue
		}

		slot, _ := block[mkCDROMInterface].(string)
		if slot == "" {
			slot = dvCDROMInterface
		}

		file, _ := block[mkCDROMFileID].(string)
		files[slot] = file
		order = append(order, slot)
	}

	return files, order
}

func opticalDrive(file string) *vms.CustomStorageDevice {
	if file == "" {
		file = "cdrom"
	}

	return &vms.CustomStorageDevice{Media: new("cdrom"), FileVolume: file}
}

func isOpticalDrive(dev *vms.CustomStorageDevice, id int) bool {
	return dev != nil && dev.Media != nil && *dev.Media == "cdrom" && !dev.IsCloudInitDrive(id)
}

// An import discovers every optical drive. Ordinary refresh only follows previously
// managed slots so an inherited or independently attached drive is never adopted.
func cdromState(devices vms.CustomStorageDevices, id int, blocks []any, importing bool) []any {
	prior, slots := cdromFiles(blocks)
	if importing {
		slots = slices.Sorted(maps.Keys(devices))
	}

	state := make([]any, 0, len(slots))
	for _, slot := range slots {
		dev := devices[slot]
		if !isOpticalDrive(dev, id) {
			continue
		}

		file := dev.FileVolume
		if old, ok := prior[slot]; ok && !importing && old == "" && file == "cdrom" {
			file = ""
		}

		state = append(state, map[string]any{mkCDROMInterface: slot, mkCDROMFileID: file})
	}

	return state
}

func updateCDROMs(body *vms.UpdateRequestBody, before, after map[string]string) []string {
	add, change, remove := utils.MapDiff(after, before)
	maps.Copy(add, change)

	for slot, file := range add {
		body.AddCustomStorageDevice(slot, *opticalDrive(file))
	}

	return slices.Sorted(maps.Keys(remove))
}

// Check the live slot again before a write. A stale optical drive reference must
// never detach a data volume or replace an inherited cloud-init drive.
func checkCDROMSlots(files map[string]string, config *vms.GetResponseData, id int) error {
	for slot := range files {
		if dev := config.StorageDevices[slot]; dev != nil && !isOpticalDrive(dev, id) {
			return fmt.Errorf("CD-ROM interface %q is occupied by another device", slot)
		}
	}

	return nil
}

func cdromCollisionDiff(_ context.Context, d *schema.ResourceDiff, _ any) error {
	raw := d.GetRawConfig()
	if raw.IsNull() || !raw.IsKnown() {
		return nil
	}

	occupied := map[string]string{}

	if slot, known := initializationInterface(raw); known {
		if slot == "" && d.Id() == "" && len(d.Get(mkClone).([]any)) == 0 {
			slot = defaultInitializationInterface
		}

		if slot != "" {
			occupied[slot] = "initialization"
		}
	}

	for _, kind := range []string{disk.MkDisk, mkCDROM} {
		blocks := raw.GetAttr(kind)
		if blocks.IsNull() || !blocks.IsKnown() {
			continue
		}

		for i, block := range blocks.AsValueSlice() {
			if block.IsNull() || !block.IsKnown() {
				continue
			}

			value, _ := block.GetAttr("interface").Unmark()
			if !value.IsKnown() {
				continue
			}

			slot := ""
			if !value.IsNull() {
				slot = value.AsString()
			}

			if slot == "" && kind == mkCDROM {
				slot = dvCDROMInterface
			}

			if other, exists := occupied[slot]; exists && kind == mkCDROM {
				return fmt.Errorf("cdrom.%d.interface %q collides with %s, each device needs its own interface", i, slot, other)
			}

			occupied[slot] = fmt.Sprintf("%s.%d", kind, i)
		}
	}

	return nil
}

// PVE can append CD-ROMs to the boot order when changing media, even if
// boot was part of the same request. Check the effective (including pending)
// order before a power transition. Leave a computed order to PVE.
func reconcileCDROMBootOrder(ctx context.Context, client *vms.Client, d *schema.ResourceData) error {
	raw := d.GetRawConfig()
	if raw.IsNull() || !raw.IsKnown() {
		return nil
	}

	order := raw.GetAttr(mkBootOrder)
	if order.IsNull() || !order.IsWhollyKnown() || order.LengthInt() == 0 {
		return nil
	}

	desired := make([]string, 0, order.LengthInt())
	for _, value := range d.Get(mkBootOrder).([]any) {
		desired = append(desired, value.(string))
	}

	config, err := client.GetVM(ctx)
	if err != nil {
		return err
	}

	if boot := config.BootOrder; boot != nil && boot.Order != nil && slices.Equal(*boot.Order, desired) {
		return nil
	}

	return client.UpdateVM(ctx, &vms.UpdateRequestBody{Boot: &vms.CustomBoot{Order: &desired}})
}
