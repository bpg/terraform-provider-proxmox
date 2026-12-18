/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package firewall

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/bpg/terraform-provider-proxmox/proxmox/api"
)

func TestGroupNotFound(t *testing.T) {
	t.Parallel()

	missing := &api.HTTPError{Code: 500, Message: "no such security group 'web'"}
	other := &api.HTTPError{Code: 500, Message: "permission denied"}

	require.NoError(t, groupNotFound(nil))
	require.ErrorIs(t, groupNotFound(missing), api.ErrResourceDoesNotExist)
	require.ErrorIs(t, groupNotFound(missing), missing)
	require.NotErrorIs(t, groupNotFound(other), api.ErrResourceDoesNotExist)
	require.ErrorIs(t, groupNotFound(other), other)
}
