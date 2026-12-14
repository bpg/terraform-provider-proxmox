/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package cloudinitbootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/bpg/terraform-provider-proxmox/proxmox"
	"github.com/bpg/terraform-provider-proxmox/proxmox/api"
	"github.com/bpg/terraform-provider-proxmox/proxmox/nodes/storage"
	"github.com/bpg/terraform-provider-proxmox/proxmox/nodes/vms"
	"github.com/bpg/terraform-provider-proxmox/proxmox/retry"
)

// cloudInitResultPath is written by cloud-init when its final stage finishes; /run is cleared on reboot,
// so a result there always comes from the boot with our seed.
const cloudInitResultPath = "/run/cloud-init/result.json"

const cloudInitPollInterval = 10 * time.Second

// uploadISO builds the seed ISO and uploads it to the datastore as fileName.
func uploadISO(ctx context.Context, client proxmox.Client, ds *storage.Client, files map[string]string, fileName string) error {
	// The ISO holds the (sensitive) seed contents: keep it in a private 0700 directory.
	dir, err := os.MkdirTemp(client.TempDir(), "cloudinit-iso-")
	if err != nil {
		return fmt.Errorf("failed to create ISO directory: %w", err)
	}

	defer os.RemoveAll(dir)

	isoPath, err := buildISO(dir, files)
	if err != nil {
		return err
	}

	// Uploads run in parallel with other heavy API work and pveproxy sometimes drops the connection (EOF).
	// Retrying is safe: PVE overwrites an existing file, and the caller checked the name was free, so only our own
	// partial upload can be there.
	op := retry.NewAPICallOperation("cloud-init ISO upload",
		retry.WithAttempts(4),
		retry.WithBaseDelay(2*time.Second),
		retry.WithRetryIf(isRetryableUploadError),
	)

	return op.Do(ctx, func() error {
		f, err := os.Open(isoPath)
		if err != nil {
			return fmt.Errorf("failed to open ISO: %w", err)
		}

		defer f.Close()

		_, err = ds.APIUpload(ctx, &api.FileUploadRequest{
			ContentType: storage.ContentTypeISO,
			FileName:    fileName,
			File:        f,
		}, dir)

		return err
	})
}

func isRetryableUploadError(err error) bool {
	return retry.IsTransientAPIError(err) ||
		errors.Is(err, io.EOF) ||
		errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNRESET)
}

type cloudInitResult struct {
	V1 struct {
		Errors []string `json:"errors"`
	} `json:"v1"`
}

func checkCloudInitResult(content string) error {
	var res cloudInitResult
	if err := json.Unmarshal([]byte(content), &res); err != nil {
		return fmt.Errorf("unable to parse the cloud-init result: %w", err)
	}

	if len(res.V1.Errors) > 0 {
		return fmt.Errorf("cloud-init finished with errors: %s", strings.Join(res.V1.Errors, "; "))
	}

	return nil
}

// isPermanentAgentError reports errors that polling can't outlast: a missing privilege or no agent configured.
// "Agent not running" and "file not found" are expected while the guest boots and are retried.
func isPermanentAgentError(err error) bool {
	var httpErr *api.HTTPError
	if errors.As(err, &httpErr) && httpErr.Code >= 400 && httpErr.Code < 500 {
		return true
	}

	return strings.Contains(err.Error(), "No QEMU guest agent configured")
}

// agentFileHint explains a guest that refuses to let the agent read cloud-init's result, as RHEL-family images do by
// default. The errors stay retried: both show up briefly on a working guest, until user_data restarts the agent.
func agentFileHint(err error) string {
	msg := err.Error()

	switch {
	// qemu-ga's wording for a command left out of --allow-rpcs or listed in block-rpcs, in every version.
	case strings.Contains(msg, "has been disabled"):
		return ". The guest agent refuses the file commands this resource reads cloud-init's result with. Allow " +
			"guest-file-open, guest-file-read and guest-file-close in the guest: RHEL-family images block them in " +
			"/etc/sysconfig/qemu-ga (FILTER_RPC_ARGS, or BLOCK_RPCS or BLACKLIST_RPC on older versions), other images may " +
			"with block-rpcs in /etc/qemu/qemu-ga.conf. The resource documentation has a user_data example for RHEL-family images"
	case strings.Contains(msg, "Permission denied"):
		return ". On SELinux guests (RHEL family), the guest agent may not read " + cloudInitResultPath + " until " +
			"`setsebool -P virt_qemu_ga_read_nonsecurity_files on` is run in the guest. The resource documentation has " +
			"a user_data example for RHEL-family images"
	default:
		return ""
	}
}

var errStillRunning = errors.New("the VM is still running")

// waitForGuestPowerOff polls the VM until the guest powers itself off. A stop while a lock is set (a stop-mode backup, a
// migration) is Proxmox's doing, not the guest's, so it doesn't count.
func waitForGuestPowerOff(ctx context.Context, vm *vms.Client, timeout time.Duration) error {
	pollCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var lastErr error

	op := retry.NewPollOperation("guest power-off",
		retry.WithBaseDelay(cloudInitPollInterval),
		// PVE reports a deleted VM as a 500, which would otherwise be retried until the timeout.
		retry.WithRetryIf(func(err error) bool {
			return !isPermanentAgentError(err) && !errors.Is(err, api.ErrResourceDoesNotExist)
		}),
	)

	err := op.DoPoll(pollCtx, func() error {
		status, err := vm.GetVMStatus(pollCtx)

		switch {
		case err != nil:
			// Not the deadline that cut the last request short.
			if pollCtx.Err() == nil {
				lastErr = err
			}
		case status.Status != "stopped" || status.Lock != nil && *status.Lock != "":
			lastErr, err = nil, errStillRunning
		default:
			return nil
		}

		tflog.Debug(ctx, "waiting for the guest to power off", map[string]any{"vm_id": vm.VMID, "error": err.Error()})

		return err
	})

	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return fmt.Errorf("cancelled while waiting for the guest to power off: %w", ctx.Err())
	case pollCtx.Err() != nil && lastErr != nil:
		return fmt.Errorf("timed out after %s waiting for the guest to power off (last error: %w)", timeout, lastErr)
	case pollCtx.Err() != nil:
		return fmt.Errorf("timed out after %s waiting for the guest to power off. user_data must end by powering the "+
			"guest off (cloud-init: power_state with mode: poweroff; cloudbase-init: a script that runs shutdown /s). If "+
			"an earlier apply reported \"Unable to Remove Seed ISO\", the VM was bootstrapped already and won't power off "+
			"again: don't replace it, remove the seed ISO and start the VM by hand, then run untaint on this resource", timeout)
	default:
		return fmt.Errorf("unable to read the status of VM %d: %w", vm.VMID, err)
	}
}

// waitForCloudInit polls the guest until cloud-init has written its result file.
func waitForCloudInit(ctx context.Context, vm *vms.Client, timeout time.Duration) error {
	pollCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var (
		content string
		lastErr error
	)

	op := retry.NewPollOperation("cloud-init result",
		retry.WithBaseDelay(cloudInitPollInterval),
		retry.WithRetryIf(func(err error) bool { return !isPermanentAgentError(err) }),
	)

	err := op.DoPoll(pollCtx, func() error {
		c, err := vm.GetFileFromAgent(pollCtx, cloudInitResultPath)
		if err != nil {
			// Keep the agent's error, not the deadline that cut the last request short.
			if pollCtx.Err() == nil || lastErr == nil {
				lastErr = err
			}

			tflog.Debug(ctx, "waiting for cloud-init to finish", map[string]any{"vm_id": vm.VMID, "error": err.Error()})

			return err
		}

		content = c

		return nil
	})

	switch {
	case err == nil:
		return checkCloudInitResult(content)
	case ctx.Err() != nil:
		return fmt.Errorf("cancelled while waiting for cloud-init to finish: %w", ctx.Err())
	case pollCtx.Err() != nil && lastErr == nil:
		return fmt.Errorf("timed out after %s waiting for cloud-init to finish", timeout)
	case pollCtx.Err() != nil && strings.Contains(lastErr.Error(), "not running"):
		return fmt.Errorf("timed out after %s waiting for cloud-init to finish: the guest agent never answered (last "+
			"error: %w). Check that qemu-guest-agent is installed and started in the guest, e.g. by user_data", timeout, lastErr)
	case pollCtx.Err() != nil:
		return fmt.Errorf("timed out after %s waiting for cloud-init to finish (last error: %w)%s", timeout, lastErr, agentFileHint(lastErr))
	default:
		return fmt.Errorf("unable to read the cloud-init result: %w", err)
	}
}
