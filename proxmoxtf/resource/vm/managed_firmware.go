/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package resource

import (
	"errors"

	"github.com/bpg/terraform-provider-proxmox/proxmox/nodes/vms"
)

// Never keep stale device state or silently allocate fresh firmware for an
// existing binding. Import starts without a prior hardware configuration.
func checkManagedFirmware(cfg *vms.GetResponseData, efi, tpm any) error {
	priorEFI, _ := efi.([]any)
	priorTPM, _ := tpm.([]any)

	if len(priorEFI) > 0 && (cfg.EFIDisk == nil || cfg.EFIDisk.FileVolume == "") {
		return errors.New("previously managed EFI disk is missing. Verify the VM and recover its variable store before proceeding")
	}

	if len(priorTPM) > 0 && (cfg.TPMState == nil || cfg.TPMState.FileVolume == "") {
		return errors.New("previously managed TPM state is missing. Verify the VM and recover the original TPM before proceeding")
	}

	return nil
}
