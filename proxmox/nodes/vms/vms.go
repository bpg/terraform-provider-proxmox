/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package vms

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/bpg/terraform-provider-proxmox/proxmox/api"
	"github.com/bpg/terraform-provider-proxmox/proxmox/nodes/storage"
	"github.com/bpg/terraform-provider-proxmox/proxmox/nodes/tasks"
	"github.com/bpg/terraform-provider-proxmox/proxmox/retry"
	"github.com/bpg/terraform-provider-proxmox/utils/ip"
)

// CloneVM clones a virtual machine.
// The returned TaskResult carries any warnings from the task log.
func (c *Client) CloneVM(ctx context.Context, retries int, d *CloneRequestBody) tasks.TaskResult {
	// just a guard in case someone sets retries to zero unknowingly
	if retries <= 0 {
		retries = 1
	}

	op := retry.NewTaskOperation("VM clone",
		retry.WithAttempts(uint(retries)),
		retry.WithBaseDelay(10*time.Second),
		retry.WithRetryIf(retry.IsTransientAPIError),
		retry.WithAlreadyDoneCheck(retry.ErrorContains("already exists")),
	)

	return c.Tasks().DoTask(ctx, op,
		func() (*string, error) { return c.CloneVMAsync(ctx, d) },
	)
}

// CloneVMAsync clones a virtual machine asynchronously.
func (c *Client) CloneVMAsync(ctx context.Context, d *CloneRequestBody) (*string, error) {
	resBody := &CloneResponseBody{}

	err := c.DoRequest(ctx, http.MethodPost, c.ExpandPath("clone"), d, resBody)
	if err != nil {
		return nil, fmt.Errorf("error cloning VM: %w", err)
	}

	if resBody.Data == nil {
		return nil, api.ErrNoDataObjectInResponse
	}

	return resBody.Data, nil
}

// ConvertToTemplate converts a virtual machine to a template using proper endpoint.
func (c *Client) ConvertToTemplate(ctx context.Context) tasks.TaskResult {
	resBody := &UpdateAsyncResponseBody{}

	err := c.DoRequest(ctx, http.MethodPost, c.ExpandPath("template"), nil, resBody)
	if err != nil {
		return tasks.TaskFailed(fmt.Errorf("error converting VM %d to template: %w", c.VMID, err))
	}

	if resBody.Data != nil {
		return c.Tasks().WaitForTask(ctx, *resBody.Data)
	}

	return tasks.TaskOK()
}

// CreateVM creates a virtual machine.
func (c *Client) CreateVM(ctx context.Context, d *CreateRequestBody) tasks.TaskResult {
	op := retry.NewTaskOperation("VM create",
		// PVE writes the new VM's config with "lock: create" before it forks the worker and keeps it when the fork
		// fails, so a retry would only find that config and take "already exists" for success.
		retry.WithRetryIf(func(err error) bool {
			return retry.IsTransientAPIError(err) && !retry.IsNoWorkerUPID(err)
		}),
		retry.WithAlreadyDoneCheck(retry.ErrorContains("already exists")),
	)

	res := c.Tasks().DoTask(ctx, op,
		func() (*string, error) { return c.CreateVMAsync(ctx, d) },
	)
	if retry.IsNoWorkerUPID(res.Err()) {
		return res.WithError(fmt.Errorf(
			"%w\nPVE left VM %d with a locked, empty config; to remove it, run as root on the node: qm unlock %d && qm destroy %d",
			res.Err(), d.VMID, d.VMID, d.VMID,
		))
	}

	return res
}

// CreateVMAsync creates a virtual machine asynchronously.
func (c *Client) CreateVMAsync(ctx context.Context, d *CreateRequestBody) (*string, error) {
	resBody := &CreateResponseBody{}

	err := c.DoRequest(ctx, http.MethodPost, c.basePath(), d, resBody)
	if err != nil {
		return nil, fmt.Errorf("error creating VM: %w", err)
	}

	if resBody.TaskID == nil {
		return nil, api.ErrNoDataObjectInResponse
	}

	return resBody.TaskID, nil
}

// DeleteVM deletes a virtual machine.
func (c *Client) DeleteVM(ctx context.Context, purge bool, destroyUnreferencedDisks bool) tasks.TaskResult {
	purgeValue := 0
	if purge {
		purgeValue = 1
	}

	destroyUnreferencedDisksValue := 0
	if destroyUnreferencedDisks {
		destroyUnreferencedDisksValue = 1
	}

	op := retry.NewTaskOperation("VM delete",
		retry.WithRetryIf(func(err error) bool {
			return retry.IsTransientAPIError(err) && !errors.Is(err, api.ErrResourceDoesNotExist)
		}),
	)

	return c.Tasks().DoTask(ctx, op, func() (*string, error) {
		resBody := &DeleteResponseBody{}
		path := fmt.Sprintf("?destroy-unreferenced-disks=%d&purge=%d", destroyUnreferencedDisksValue, purgeValue)

		err := c.DoRequest(ctx, http.MethodDelete, c.ExpandPath(path), nil, resBody)
		if err != nil {
			return nil, fmt.Errorf("error deleting VM: %w", err)
		}

		if resBody.TaskID == nil {
			return nil, api.ErrNoDataObjectInResponse
		}

		return resBody.TaskID, nil
	})
}

// OwnsDisk reports whether the disk's volume belongs to this VM. Volume names that don't follow the
// vm-<id>- convention (LINSTOR, linked clones on directory storage) are checked against the owner PVE
// reports for them in the storage content list.
func (c *Client) OwnsDisk(ctx context.Context, disk *CustomStorageDevice) (bool, error) {
	if disk.IsOwnedBy(c.VMID) {
		return true, nil
	}

	datastoreID, _, found := strings.Cut(disk.FileVolume, ":")
	if !found || disk.PathInDatastore() == nil {
		return false, nil
	}

	storageClient := &storage.Client{Client: c.Client, StorageName: datastoreID}

	images, err := storageClient.ListVMImages(ctx, c.VMID)
	if err != nil {
		return false, fmt.Errorf("failed to check the owner of volume %s: %w", disk.FileVolume, err)
	}

	for _, image := range images {
		if image.VolumeID == disk.FileVolume && image.VMID != nil && *image.VMID == c.VMID {
			return true, nil
		}
	}

	return false, nil
}

// GetVM retrieves a virtual machine.
func (c *Client) GetVM(ctx context.Context) (*GetResponseData, error) {
	resBody := &GetResponseBody{}

	err := c.DoRequest(ctx, http.MethodGet, c.ExpandPath("config"), nil, resBody)
	if err != nil {
		return nil, fmt.Errorf("error retrieving VM %d: %w", c.VMID, err)
	}

	if resBody.Data == nil {
		return nil, api.ErrNoDataObjectInResponse
	}

	return resBody.Data, nil
}

// GetVMPendingConfig retrieves the virtual machine configuration with its current and pending values.
func (c *Client) GetVMPendingConfig(ctx context.Context) ([]PendingConfigItem, error) {
	resBody := &PendingConfigResponseBody{}

	err := c.DoRequest(ctx, http.MethodGet, c.ExpandPath("pending"), nil, resBody)
	if err != nil {
		return nil, fmt.Errorf("error retrieving pending configuration of VM %d: %w", c.VMID, err)
	}

	return resBody.Data, nil
}

// GetVMNetworkInterfacesFromAgent retrieves the network interfaces reported by the QEMU agent.
func (c *Client) GetVMNetworkInterfacesFromAgent(ctx context.Context) (*GetQEMUNetworkInterfacesResponseData, error) {
	resBody := &GetQEMUNetworkInterfacesResponseBody{}

	err := c.DoRequest(ctx, http.MethodGet, c.ExpandPath("agent/network-get-interfaces"), nil, resBody)
	if err != nil {
		return nil, fmt.Errorf("error retrieving VM network interfaces from agent: %w", err)
	}

	if resBody.Data == nil {
		return nil, api.ErrNoDataObjectInResponse
	}

	return resBody.Data, nil
}

// GetFileFromAgent reads a file inside the guest using the QEMU agent.
func (c *Client) GetFileFromAgent(ctx context.Context, path string) (string, error) {
	resBody := &GetAgentFileReadResponseBody{}

	err := c.DoRequest(ctx, http.MethodGet, c.ExpandPath("agent/file-read"), &GetAgentFileReadRequestBody{File: path}, resBody)
	if err != nil {
		return "", fmt.Errorf("error reading %s from VM %d via agent: %w", path, c.VMID, err)
	}

	if resBody.Data == nil {
		return "", api.ErrNoDataObjectInResponse
	}

	if resBody.Data.Truncated != nil && bool(*resBody.Data.Truncated) {
		return "", fmt.Errorf("%s on VM %d is too large to read via agent", path, c.VMID)
	}

	return resBody.Data.Content, nil
}

// GetVMStatus retrieves the status for a virtual machine.
func (c *Client) GetVMStatus(ctx context.Context) (*GetStatusResponseData, error) {
	resBody := &GetStatusResponseBody{}

	err := c.DoRequest(ctx, http.MethodGet, c.ExpandPath("status/current"), nil, resBody)
	if err != nil {
		return nil, fmt.Errorf("error retrieving VM status: %w", err)
	}

	if resBody.Data == nil {
		return nil, api.ErrNoDataObjectInResponse
	}

	return resBody.Data, nil
}

// MigrateVM migrates a virtual machine.
func (c *Client) MigrateVM(ctx context.Context, d *MigrateRequestBody) tasks.TaskResult {
	taskID, err := c.MigrateVMAsync(ctx, d)
	if err != nil {
		return tasks.TaskFailed(err)
	}

	return c.Tasks().WaitForTask(ctx, *taskID)
}

// MigrateVMAsync migrates a virtual machine asynchronously.
func (c *Client) MigrateVMAsync(ctx context.Context, d *MigrateRequestBody) (*string, error) {
	resBody := &MigrateResponseBody{}

	err := c.DoRequest(ctx, http.MethodPost, c.ExpandPath("migrate"), d, resBody)
	if err != nil {
		return nil, fmt.Errorf("error migrating VM: %w", err)
	}

	if resBody.Data == nil {
		return nil, api.ErrNoDataObjectInResponse
	}

	return resBody.Data, nil
}

// MoveVMDisk moves a virtual machine disk.
func (c *Client) MoveVMDisk(ctx context.Context, d *MoveDiskRequestBody) tasks.TaskResult {
	taskID, err := c.MoveVMDiskAsync(ctx, d)
	if err != nil {
		if strings.Contains(err.Error(), "you can't move to the same storage with same format") {
			// if someone tries to move to the same storage, the move is considered to be successful
			return tasks.TaskOK()
		}

		return tasks.TaskFailed(err)
	}

	return c.Tasks().WaitForTask(ctx, *taskID)
}

// MoveVMDiskAsync moves a virtual machine disk asynchronously.
func (c *Client) MoveVMDiskAsync(ctx context.Context, d *MoveDiskRequestBody) (*string, error) {
	resBody := &MoveDiskResponseBody{}

	err := c.DoRequest(ctx, http.MethodPost, c.ExpandPath("move_disk"), d, resBody)
	if err != nil {
		return nil, fmt.Errorf("error moving VM disk: %w", err)
	}

	if resBody.Data == nil {
		return nil, api.ErrNoDataObjectInResponse
	}

	return resBody.Data, nil
}

// ListVMs retrieves a list of virtual machines.
func (c *Client) ListVMs(ctx context.Context) ([]*ListResponseData, error) {
	resBody := &ListResponseBody{}

	err := c.DoRequest(ctx, http.MethodGet, c.basePath(), nil, resBody)
	if err != nil {
		return nil, fmt.Errorf("error retrieving VMs: %w", err)
	}

	if resBody.Data == nil {
		return nil, api.ErrNoDataObjectInResponse
	}

	return resBody.Data, nil
}

// RebuildCloudInitDisk regenerates and changes cloud-init config drive.
func (c *Client) RebuildCloudInitDisk(ctx context.Context) error {
	err := c.DoRequest(ctx, http.MethodPut, c.ExpandPath("cloudinit"), nil, nil)
	if err != nil {
		return fmt.Errorf("error rebuilding cloud-init drive: %w", err)
	}

	return nil
}

// RebootVMAndWaitForRunning reboots a virtual machine and waits for it to be running.
func (c *Client) RebootVMAndWaitForRunning(ctx context.Context, rebootTimeoutSec int) tasks.TaskResult {
	// We add 3 seconds padding to the timeout to account for retries and delays down the callstack.
	ctx, cancel := context.WithTimeout(ctx, time.Duration(rebootTimeoutSec+3)*time.Second)
	defer cancel()

	result := c.RebootVM(
		ctx,
		&RebootRequestBody{
			Timeout: &rebootTimeoutSec,
		},
	)
	if result.Err() != nil {
		return result
	}

	if err := c.WaitForVMStatus(ctx, "running"); err != nil {
		return result.WithError(err)
	}

	return result
}

// RebootVM reboots a virtual machine.
func (c *Client) RebootVM(ctx context.Context, d *RebootRequestBody) tasks.TaskResult {
	taskID, err := c.RebootVMAsync(ctx, d)
	if err != nil {
		return tasks.TaskFailed(err)
	}

	return c.Tasks().WaitForTask(ctx, *taskID)
}

// RebootVMAsync reboots a virtual machine asynchronously.
func (c *Client) RebootVMAsync(ctx context.Context, d *RebootRequestBody) (*string, error) {
	resBody := &RebootResponseBody{}

	err := c.DoRequest(ctx, http.MethodPost, c.ExpandPath("status/reboot"), d, resBody)
	if err != nil {
		return nil, fmt.Errorf("error rebooting VM: %w", err)
	}

	if resBody.Data == nil {
		return nil, api.ErrNoDataObjectInResponse
	}

	return resBody.Data, nil
}

// ResizeVMDisk resizes a virtual machine disk.
func (c *Client) ResizeVMDisk(ctx context.Context, d *ResizeDiskRequestBody) tasks.TaskResult {
	// Retry wraps the entire operation (dispatch + wait) because "does not exist"
	// errors can come from WaitForTask on NFS storage when a disk was just moved
	// and the storage needs time to sync.
	op := retry.NewAPICallOperation("VM disk resize",
		retry.WithAttempts(5),
		retry.WithRetryIf(func(err error) bool {
			return retry.IsNoWorkerUPID(err) || strings.Contains(err.Error(), "got timeout") ||
				strings.Contains(err.Error(), "does not exist")
		}),
	)

	var taskResult tasks.TaskResult

	if err := op.Do(ctx, func() error {
		taskID, err := c.ResizeVMDiskAsync(ctx, d)
		if err != nil {
			return err
		}

		taskResult = c.Tasks().WaitForTask(ctx, *taskID)

		return taskResult.Err()
	}); err != nil && taskResult.Err() == nil {
		return tasks.TaskFailed(err)
	}

	return taskResult
}

// ResizeVMDiskAsync resizes a virtual machine disk asynchronously.
func (c *Client) ResizeVMDiskAsync(ctx context.Context, d *ResizeDiskRequestBody) (*string, error) {
	resBody := &MoveDiskResponseBody{}

	err := c.DoRequest(ctx, http.MethodPut, c.ExpandPath("resize"), d, resBody)
	if err != nil {
		return nil, fmt.Errorf("error moving VM disk: %w", err)
	}

	if resBody.Data == nil {
		return nil, api.ErrNoDataObjectInResponse
	}

	return resBody.Data, nil
}

// ShutdownVM shuts down a virtual machine.
func (c *Client) ShutdownVM(ctx context.Context, d *ShutdownRequestBody) tasks.TaskResult {
	taskID, err := c.ShutdownVMAsync(ctx, d)
	if err != nil {
		return tasks.TaskFailed(err)
	}

	return c.Tasks().WaitForTask(ctx, *taskID)
}

// ShutdownVMAsync shuts down a virtual machine asynchronously.
func (c *Client) ShutdownVMAsync(ctx context.Context, d *ShutdownRequestBody) (*string, error) {
	resBody := &ShutdownResponseBody{}

	err := c.DoRequest(ctx, http.MethodPost, c.ExpandPath("status/shutdown"), d, resBody)
	if err != nil {
		return nil, fmt.Errorf("error shutting down VM: %w", err)
	}

	if resBody.Data == nil {
		return nil, api.ErrNoDataObjectInResponse
	}

	return resBody.Data, nil
}

// StartVM starts a virtual machine.
// The returned TaskResult carries any warnings from the task log, or an error if the dispatch or task fails.
func (c *Client) StartVM(ctx context.Context, timeoutSec int) tasks.TaskResult {
	taskID, err := c.StartVMAsync(ctx, timeoutSec)
	if err != nil {
		return tasks.TaskFailed(err)
	}

	if taskID == nil {
		return tasks.TaskOK()
	}

	return c.Tasks().WaitForTask(ctx, *taskID, tasks.WithIgnoreStatus(599))
}

// StartVMAsync starts a virtual machine asynchronously.
// Returns (nil, nil) if the VM is already running.
func (c *Client) StartVMAsync(ctx context.Context, timeoutSec int) (*string, error) {
	reqBody := &StartRequestBody{
		TimeoutSeconds: &timeoutSec,
	}
	resBody := &StartResponseBody{}

	op := retry.NewAPICallOperation("VM start",
		retry.WithRetryIf(retry.ErrorContains("got no worker upid")),
	)

	var alreadyRunning bool

	err := op.Do(ctx, func() error {
		err := c.DoRequest(ctx, http.MethodPost, c.ExpandPath("status/start"), reqBody, resBody)
		if err != nil && strings.Contains(err.Error(), "already running") {
			alreadyRunning = true
			return nil
		}

		return err
	})
	if err != nil {
		return nil, fmt.Errorf("error starting VM: %w", err)
	}

	if alreadyRunning {
		return nil, nil //nolint:nilnil // nil taskID means VM is already running, no task to wait for
	}

	if resBody.Data == nil {
		return nil, api.ErrNoDataObjectInResponse
	}

	return resBody.Data, nil
}

// StopVM stops a virtual machine.
func (c *Client) StopVM(ctx context.Context) tasks.TaskResult {
	taskID, err := c.StopVMAsync(ctx)
	if err != nil {
		return tasks.TaskFailed(err)
	}

	return c.Tasks().WaitForTask(ctx, *taskID)
}

// StopVMAsync stops a virtual machine asynchronously.
func (c *Client) StopVMAsync(ctx context.Context) (*string, error) {
	resBody := &StopResponseBody{}

	err := c.DoRequest(ctx, http.MethodPost, c.ExpandPath("status/stop"), nil, resBody)
	if err != nil {
		return nil, fmt.Errorf("error stopping VM: %w", err)
	}

	if resBody.Data == nil {
		return nil, api.ErrNoDataObjectInResponse
	}

	return resBody.Data, nil
}

// updateBackgroundDelay is how many seconds PVE waits for an update inside the request before it returns a task ID.
const updateBackgroundDelay = 5

type updateAsyncRequestBody struct {
	*UpdateRequestBody

	BackgroundDelay int `url:"background_delay"`
}

// UpdateVM updates a virtual machine and waits for the update to finish.
func (c *Client) UpdateVM(ctx context.Context, d *UpdateRequestBody) error {
	return c.UpdateVMWithResult(ctx, d).Err()
}

// UpdateVMWithResult also returns the worker ID and warnings, if PVE
// supplied them. Fast updates can complete inside the dispatch request.
func (c *Client) UpdateVMWithResult(ctx context.Context, d *UpdateRequestBody) tasks.TaskResult {
	// PVE drops the synchronous PUT after 30 seconds while the update carries on. A worker that failed to start
	// ("got no worker upid") is never run by PVE, so the request can be sent again.
	op := retry.NewTaskOperation("VM config update",
		retry.WithRetryIf(func(err error) bool {
			return retry.IsNoWorkerUPID(err) || strings.Contains(err.Error(), "got timeout")
		}),
	)

	return c.Tasks().DoTask(ctx, op,
		func() (*string, error) { return c.UpdateVMAsync(ctx, d) },
	)
}

// UpdateVMAsync updates a virtual machine asynchronously. It returns no task ID when the update has already finished.
func (c *Client) UpdateVMAsync(ctx context.Context, d *UpdateRequestBody) (*string, error) {
	resBody := &UpdateAsyncResponseBody{}

	// Without the delay a quick update's worker exits during a later request and can break that request's own
	// worker start ("got no worker upid").
	reqBody := &updateAsyncRequestBody{UpdateRequestBody: d, BackgroundDelay: updateBackgroundDelay}

	err := c.DoRequest(ctx, http.MethodPost, c.ExpandPath("config"), reqBody, resBody)
	if err != nil {
		return nil, fmt.Errorf("error updating VM: %w", err)
	}

	return resBody.Data, nil
}

// isAgentNotReadyError checks if an HTTP error indicates the agent is not ready yet.
// This includes HTTP 500 errors with messages like "QEMU guest agent is not running"
// which can occur with certain SCSI controller types (e.g., virtio-scsi-single),
// and "qmp command 'guest-ping' failed - got timeout" which occurs when the QMP socket
// is connected but the guest agent process hasn't fully initialized yet.
func isAgentNotReadyError(err error) bool {
	var httpError *api.HTTPError
	if !errors.As(err, &httpError) {
		return false
	}

	if httpError.Code == http.StatusBadRequest {
		return true
	}

	if httpError.Code == http.StatusInternalServerError {
		msg := strings.ToLower(httpError.Message)

		if strings.Contains(msg, "qemu guest agent") &&
			(strings.Contains(msg, "not running") ||
				strings.Contains(msg, "not available") ||
				strings.Contains(msg, "not ready")) {
			return true
		}

		if strings.Contains(msg, "got timeout") {
			return true
		}
	}

	return false
}

// WaitForAgentReady waits for the QEMU guest agent to become responsive by polling the agent/ping endpoint.
// This should be called before any operation that requires the guest agent (e.g., reboot via agent),
// because the agent may not be ready immediately after VM start — the guest OS needs time to boot
// and start the qemu-guest-agent service.
func (c *Client) WaitForAgentReady(ctx context.Context) error {
	op := retry.NewPollOperation("VM agent ready",
		retry.WithRetryIf(isAgentNotReadyError),
	)

	err := op.DoPoll(ctx, func() error {
		return c.DoRequest(ctx, http.MethodPost, c.ExpandPath("agent/ping"), nil, nil)
	})

	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return fmt.Errorf("timeout while waiting for the QEMU agent on VM %d to become ready", c.VMID)
	}

	if err != nil {
		return fmt.Errorf("error waiting for QEMU agent on VM %d: %w", c.VMID, err)
	}

	return nil
}

// WaitForNetworkInterfacesFromVMAgent waits for a virtual machine's QEMU agent to publish the network interfaces.
func (c *Client) WaitForNetworkInterfacesFromVMAgent(
	ctx context.Context,
	timeout time.Duration,
	waitForIPConfig *WaitForIPConfig, // configuration for which IP types to wait for (nil = wait for any global unicast)
) (*GetQEMUNetworkInterfacesResponseData, error) {
	if waitForIPConfig != nil && waitForIPConfig.Skip {
		// wait_for_ip.enabled = false: the caller disabled the agent IP lookup entirely.
		// Return a non-nil empty Result to honor the success contract (err == nil => Result != nil).
		return &GetQEMUNetworkInterfacesResponseData{
			Result: &[]GetQEMUNetworkInterfacesResponseResult{},
		}, nil
	}

	errNoIPsYet := errors.New("no ips yet")

	ctxWithTimeout, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	ch := make(chan os.Signal, 1)

	signal.Notify(ch, os.Interrupt)
	defer signal.Stop(ch)

	go func() {
		select {
		case <-ch:
			const msg = "interrupted by signal"
			tflog.Warn(ctx, msg)
			cancel()
		case <-ctxWithTimeout.Done():
		}
	}()

	op := retry.NewPollOperation("VM network interfaces",
		retry.WithRetryIf(func(err error) bool {
			return isAgentNotReadyError(err) || errors.Is(err, errNoIPsYet)
		}),
	)

	cfg := WaitForIPConfig{}
	if waitForIPConfig != nil {
		cfg = *waitForIPConfig
	}

	var (
		result   *GetQEMUNetworkInterfacesResponseData
		rejected []string
	)

	err := op.DoPoll(ctxWithTimeout, func() error {
		data, err := c.GetVMNetworkInterfacesFromAgent(ctxWithTimeout)
		if err != nil {
			if httpError, ok := errors.AsType[*api.HTTPError](err); ok {
				if httpError.Code == http.StatusForbidden {
					return err
				}

				if isAgentNotReadyError(err) {
					return errNoIPsYet
				}
			}

			return errNoIPsYet
		}

		if data == nil || data.Result == nil {
			return errNoIPsYet
		}

		ifaces := map[string][]string{}

		for _, nic := range *data.Result {
			if nic.IPAddresses != nil {
				for _, addr := range *nic.IPAddresses {
					ifaces[nic.Name] = append(ifaces[nic.Name], addr.Address)
				}
			}
		}

		match := cfg.Filter.Match(ifaces)
		rejected = match.Rejected

		if !match.Satisfied(cfg.IPv4, cfg.IPv6) {
			return errNoIPsYet
		}

		result = data

		return nil
	})

	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return nil, fmt.Errorf(
			"timeout while waiting for the QEMU agent on VM \"%d\" to publish the network interfaces%s",
			c.VMID, ip.RejectedSuffix(rejected),
		)
	}

	if err != nil {
		return nil, fmt.Errorf("error waiting for VM network interfaces: %w", err)
	}

	return result, nil
}

// WaitForVMConfigUnlock waits for a virtual machine configuration to become unlocked.
func (c *Client) WaitForVMConfigUnlock(ctx context.Context, ignoreErrorResponse bool) error {
	stillLocked := errors.New("still locked")

	op := retry.NewPollOperation("VM config unlock",
		retry.WithRetryIf(func(err error) bool {
			return errors.Is(err, stillLocked) || ignoreErrorResponse
		}),
	)

	err := op.DoPoll(ctx, func() error {
		data, err := c.GetVMStatus(ctx)
		if err != nil {
			return err
		}

		if data.Lock != nil && *data.Lock != "" {
			return stillLocked
		}

		return nil
	})

	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("timeout while waiting for VM %d configuration to become unlocked", c.VMID)
	}

	if err != nil && !ignoreErrorResponse {
		return fmt.Errorf("error waiting for VM %d configuration to become unlocked: %w", c.VMID, err)
	}

	return nil
}

// WaitForVMStatus waits for a virtual machine to reach a specific status.
func (c *Client) WaitForVMStatus(ctx context.Context, status string) error {
	status = strings.ToLower(status)
	unexpectedStatus := fmt.Errorf("unexpected status %q", status)

	op := retry.NewPollOperation("VM status",
		retry.WithRetryIf(func(err error) bool {
			return errors.Is(err, unexpectedStatus)
		}),
	)

	err := op.DoPoll(ctx, func() error {
		data, err := c.GetVMStatus(ctx)
		if err != nil {
			return err
		}

		if data.Status != status {
			return unexpectedStatus
		}

		return nil
	})

	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("timeout while waiting for VM %d to enter the status %q", c.VMID, status)
	}

	if err != nil {
		return fmt.Errorf("error waiting for VM %d to enter the status %q: %w", c.VMID, status, err)
	}

	return nil
}
