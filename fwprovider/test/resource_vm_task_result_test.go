//go:build acceptance || all

//testacc:tier=light
//testacc:resource=vm

/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/bpg/terraform-provider-proxmox/proxmox/nodes/tasks"
	"github.com/bpg/terraform-provider-proxmox/proxmox/nodes/vms"
)

// TestAccResourceVMTaskResult checks the actual task returned by the VM client.
// Neither the list of recent tasks nor the provider log is used.
func TestAccResourceVMTaskResult(t *testing.T) {
	t.Parallel()

	te := InitEnvironment(t)
	ctx := t.Context()
	id, err := te.ClusterClient().GetNextID(ctx, nil)
	require.NoError(t, err)

	node := te.NodeClient()
	vm := node.VM(*id)
	name := fmt.Sprintf("test-task-%d", time.Now().UnixNano())

	check := func(result tasks.TaskResult, kind string) {
		t.Helper()
		require.NoError(t, result.Err())
		task, err := tasks.ParseTaskID(result.UPID())
		require.NoError(t, err)
		require.Equal(t, node.NodeName, task.NodeName)
		require.Equal(t, strconv.Itoa(*id), task.ID)
		require.Equal(t, kind, task.Type)

		status, err := vm.Tasks().GetTaskStatus(ctx, result.UPID())
		require.NoError(t, err)
		require.Equal(t, "stopped", status.Status)
		require.Equal(t, "OK", status.ExitCode)
	}
	result := vm.CreateVM(ctx, &vms.CreateRequestBody{VMID: *id, Name: &name})
	require.NoError(t, result.Err())

	config, err := vm.GetVM(ctx)
	require.NoError(t, err)
	require.Equal(t, &name, config.Name)
	check(result, "qmcreate")

	description := "Metadata update"
	update := vm.UpdateVMWithResult(ctx, &vms.UpdateRequestBody{Description: &description})
	require.NoError(t, update.Err())

	if update.UPID() != "" {
		check(update, "qmconfig")
	}

	config, err = vm.GetVM(ctx)
	require.NoError(t, err)
	require.Equal(t, &name, config.Name)
	require.NotNil(t, config.Description)
	require.Equal(t, description, strings.TrimSpace(*config.Description))
	check(vm.DeleteVM(ctx, false, false), "qmdestroy")
}
