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

func TestCustomEFIDiskMSCert(t *testing.T) {
	t.Parallel()

	disk := CustomEFIDisk{
		FileVolume: "images:1", Type: new("4m"), PreEnrolledKeys: types.CustomBool(true).Pointer(),
		MSCert: new("2023k"),
	}
	values := url.Values{}
	require.NoError(t, disk.EncodeValues("efidisk0", &values))
	require.Equal(t, "file=images:1,efitype=4m,pre-enrolled-keys=1,ms-cert=2023k", values.Get("efidisk0"))

	require.NoError(t, json.Unmarshal([]byte(`"images:vm-100-disk-1,efitype=4m,pre-enrolled-keys=1,ms-cert=2023k,size=4M"`), &disk))
	require.Equal(t, "2023k", *disk.MSCert)
	require.Equal(t, "images:vm-100-disk-1", disk.FileVolume)

	require.NoError(t, json.Unmarshal([]byte(`"images:vm-100-disk-1,efitype=4m"`), &disk))
	require.Nil(t, disk.MSCert)

	values = url.Values{}
	require.NoError(t, disk.EncodeValues("efidisk0", &values))
	require.Equal(t, "file=images:vm-100-disk-1,efitype=4m", values.Get("efidisk0"))

	disk.MSCert = new("2023k,format=raw")
	require.Error(t, disk.EncodeValues("efidisk0", &values))
}
