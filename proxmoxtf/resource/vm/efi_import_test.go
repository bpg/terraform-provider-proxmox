/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package resource

import (
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/stretchr/testify/require"

	"github.com/bpg/terraform-provider-proxmox/proxmox/nodes/vms"
)

func TestSetEFIImportSource(t *testing.T) {
	t.Parallel()

	config := func(source cty.Value) cty.Value {
		return cty.ObjectVal(map[string]cty.Value{
			mkEFIDisk: cty.ListVal([]cty.Value{cty.ObjectVal(map[string]cty.Value{
				mkEFIDiskImportFrom: source,
			})}),
		})
	}
	disk := &vms.CustomEFIDisk{FileVolume: "local-lvm:1"}
	omitted := cty.NullVal(cty.String)
	require.NoError(t, setEFIImportSource(disk, config(omitted)))
	require.Equal(t, "local-lvm:1", disk.FileVolume)
	require.Nil(t, disk.ImportFrom)
	require.Error(t, setEFIImportSource(disk, config(cty.UnknownVal(cty.String))))
	require.NoError(t, setEFIImportSource(disk, config(cty.StringVal("/tmp/vars.raw"))))
	require.Equal(t, "local-lvm:0", disk.FileVolume)
	require.Equal(t, "/tmp/vars.raw", *disk.ImportFrom)
}
