/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package resource

import (
	"context"
	"errors"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// A computed marker from an old disk is not a request to set one on the next disk.
func configuredEFIMSCert(raw cty.Value) cty.Value {
	value, err := cty.GetAttrPath(mkEFIDisk).IndexInt(0).GetAttr(mkEFIDiskMSCert).Apply(raw)
	if err != nil {
		return cty.NullVal(cty.String)
	}

	value, _ = value.Unmark()

	return value
}

func efiMSCertDiff(_ context.Context, d *schema.ResourceDiff, _ any) error {
	if configuredEFIMSCert(d.GetRawConfig()).IsNull() {
		return nil
	}

	if len(d.Get(mkClone).([]any)) != 0 {
		return errors.New("efi_disk.ms_cert cannot be used with clone")
	}

	if d.Id() == "" {
		return nil
	}

	before, _ := d.GetChange(mkEFIDisk)
	if len(before.([]any)) == 0 {
		return errors.New("efi_disk.ms_cert can only initialize a new VM")
	}

	// Reallocating an EFI disk would discard firmware changes made in the guest.
	if d.HasChanges(mkEFIDisk+".0."+mkEFIDiskMSCert, mkEFIDisk+".0."+mkEFIDiskPreEnrolledKeys,
		mkEFIDisk+".0."+mkEFIDiskFileFormat, mkEFIDisk+".0."+mkEFIDiskType) {
		return errors.New("cannot reinitialize an existing EFI disk in place: use an explicit VM replacement or update the keys in the guest")
	}

	return nil
}
