/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package vms

import (
	"encoding/json"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/bpg/terraform-provider-proxmox/proxmox/types"
)

func TestCustomEFIDiskImportFrom(t *testing.T) {
	t.Parallel()

	disk := CustomEFIDisk{
		FileVolume: "images:0", Type: new("4m"), PreEnrolledKeys: types.CustomBool(false).Pointer(),
		ImportFrom: new("local:import/vars.raw"),
	}
	values := url.Values{}
	require.NoError(t, disk.EncodeValues("efidisk0", &values))
	require.Equal(t, "file=images:0,import-from=local:import/vars.raw,efitype=4m,pre-enrolled-keys=0", values.Get("efidisk0"))

	require.NoError(t, json.Unmarshal([]byte(`"images:vm-100-disk-1,efitype=4m,pre-enrolled-keys=1,size=4M"`), &disk))
	require.Nil(t, disk.ImportFrom)
	require.Equal(t, "images:vm-100-disk-1", disk.FileVolume)

	disk.ImportFrom = new("local:import/vars.raw")
	require.Error(t, disk.EncodeValues("efidisk0", &values))
	disk.FileVolume = "images:0"
	disk.ImportFrom = new("local:import/vars.raw,format=raw")
	require.Error(t, disk.EncodeValues("efidisk0", &values))
	disk.ImportFrom = new("local:import/vars.raw")
	disk.PreEnrolledKeys = nil
	require.Error(t, disk.EncodeValues("efidisk0", &values))
}
