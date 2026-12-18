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

func TestCheckManagedFirmware(t *testing.T) {
	t.Parallel()

	cfg := &vms.GetResponseData{}
	existing := []any{map[string]any{"datastore_id": "local-lvm"}}

	require.NoError(t, checkManagedFirmware(cfg, nil, nil))
	require.ErrorContains(t, checkManagedFirmware(cfg, existing, nil), "EFI disk is missing")
	require.ErrorContains(t, checkManagedFirmware(cfg, nil, existing), "TPM state is missing")
	cfg.EFIDisk = &vms.CustomEFIDisk{FileVolume: "local-lvm:vm-100-disk-0"}
	require.ErrorContains(t, checkManagedFirmware(cfg, existing, existing), "TPM state is missing")
	cfg.TPMState = &vms.CustomTPMState{FileVolume: "local-lvm:vm-100-disk-1"}
	require.NoError(t, checkManagedFirmware(cfg, existing, existing))
}
