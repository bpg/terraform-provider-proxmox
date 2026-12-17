/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package resource

import (
	"context"
	"errors"
	"strings"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"

	"github.com/bpg/terraform-provider-proxmox/proxmox/nodes/vms"
)

// Only the create path may consume import_from. Read raw configuration because
// the SDK intentionally omits write-only values from the plan and state.
func efiImportSource(raw cty.Value) cty.Value {
	value, err := cty.GetAttrPath(mkEFIDisk).IndexInt(0).GetAttr(mkEFIDiskImportFrom).Apply(raw)
	if err != nil {
		return cty.NullVal(cty.String)
	}

	value, _ = value.Unmark()

	return value
}

func setEFIImportSource(disk *vms.CustomEFIDisk, raw cty.Value) error {
	source := efiImportSource(raw)

	if !source.IsKnown() {
		return errors.New("efi_disk.import_from must be known at create time")
	}

	if !source.IsNull() {
		disk.FileVolume = strings.TrimSuffix(disk.FileVolume, ":1") + ":0"
		disk.ImportFrom = new(source.AsString())
	}

	return nil
}

func efiImportDiff(_ context.Context, d *schema.ResourceDiff, _ any) error {
	if efiImportSource(d.GetRawConfig()).IsNull() {
		return nil
	}

	if len(d.Get(mkClone).([]any)) != 0 {
		return errors.New("efi_disk.import_from cannot be used with clone")
	}

	if d.Id() == "" {
		return nil
	}

	before, _ := d.GetChange(mkEFIDisk)
	if len(before.([]any)) == 0 {
		return errors.New("efi_disk.import_from can only initialize a new VM")
	}

	// Reallocating an EFI disk would discard firmware changes made in the guest.
	if d.HasChanges(mkEFIDisk+".0."+mkEFIDiskPreEnrolledKeys,
		mkEFIDisk+".0."+mkEFIDiskFileFormat, mkEFIDisk+".0."+mkEFIDiskType) {
		return errors.New("cannot reinitialize an existing EFI disk in place: use an explicit VM replacement or update the keys in the guest")
	}

	return nil
}
