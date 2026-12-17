//go:build acceptance || all

//testacc:tier=medium
//testacc:resource=vm

/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package test

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/bpg/terraform-provider-proxmox/proxmox/api"
	"github.com/bpg/terraform-provider-proxmox/proxmox/nodes/vms"
)

// Lose the response only after PVE has accepted a real create. The test
// retains the original UPID independently so it can verify the outcome.
type lostCreateResponse struct {
	api.Client

	upid  string
	posts int
}

func (c *lostCreateResponse) DoRequest(ctx context.Context, method, path string, requestBody, responseBody any) error {
	if method != http.MethodPost {
		return c.Client.DoRequest(ctx, method, path, requestBody, responseBody)
	}

	c.posts++

	var response vms.CreateResponseBody
	if err := c.Client.DoRequest(ctx, method, path, requestBody, &response); err != nil {
		return err
	}

	if response.TaskID != nil {
		c.upid = *response.TaskID
	}

	return &api.HTTPError{Code: 596, Message: "lost response"}
}

func TestAccResourceVMCreateResponseLost(t *testing.T) {
	te := InitEnvironment(t)
	ctx := t.Context()
	id, err := te.ClusterClient().GetNextID(ctx, nil)
	require.NoError(t, err)

	vm := te.NodeClient().VM(*id)
	transport := &lostCreateResponse{Client: vm.Client}
	client := &vms.Client{Client: transport}
	name := fmt.Sprintf("test-lost-response-%d", time.Now().UnixNano())
	result := client.CreateVM(ctx, &vms.CreateRequestBody{VMID: *id, Name: &name})

	require.NotEmpty(t, transport.upid)
	require.NoError(t, vm.Tasks().WaitForTask(ctx, transport.upid).Err())

	config, err := vm.GetVM(ctx)
	require.NoError(t, err)
	require.Equal(t, &name, config.Name)

	t.Cleanup(func() {
		require.NoError(t, vm.DeleteVM(context.Background(), false, false).Err())
	})

	require.ErrorContains(t, result.Err(), "lost response")
	require.Equal(t, 1, transport.posts)
}
