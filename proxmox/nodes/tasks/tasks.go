/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package tasks

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	retrylib "github.com/avast/retry-go/v5"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/bpg/terraform-provider-proxmox/proxmox/api"
	"github.com/bpg/terraform-provider-proxmox/proxmox/retry"
)

// GetTaskStatus retrieves the status of a task.
func (c *Client) GetTaskStatus(ctx context.Context, upid string) (*GetTaskStatusResponseData, error) {
	resBody := &GetTaskStatusResponseBody{}

	path, err := c.BuildPath(upid, "status")
	if err != nil {
		return nil, fmt.Errorf("error building path for task status: %w", err)
	}

	err = c.DoRequest(ctx, http.MethodGet, path, nil, resBody)
	if err != nil {
		return nil, fmt.Errorf("error retrieving task status: %w", err)
	}

	if resBody.Data == nil {
		return nil, api.ErrNoDataObjectInResponse
	}

	return resBody.Data, nil
}

// GetTaskLog retrieves the log of a task. The log is returned as an array of
// lines. Each line is an object with a line number and the text of the line.
// Reads first 50 lines by default.
func (c *Client) GetTaskLog(ctx context.Context, upid string) ([]string, error) {
	resBody := &GetTaskLogResponseBody{}

	var lines []string

	path, err := c.BuildPath(upid, "log")
	if err != nil {
		return lines, fmt.Errorf("error building path for task log: %w", err)
	}

	err = c.DoRequest(ctx, http.MethodGet, path, nil, resBody)
	if err != nil {
		return lines, fmt.Errorf("error retrieving task log: %w", err)
	}

	if resBody.Data == nil {
		return lines, api.ErrNoDataObjectInResponse
	}

	for _, line := range resBody.Data {
		lines = append(lines, line.LineText)
	}

	return lines, nil
}

// DeleteTask deletes specific task.
func (c *Client) DeleteTask(ctx context.Context, upid string) error {
	path, err := c.baseTaskPath(upid)
	if err != nil {
		return fmt.Errorf("error creating task path: %w", err)
	}

	err = c.DoRequest(ctx, http.MethodDelete, path, nil, nil)
	if err != nil {
		if errors.Is(err, api.ErrResourceDoesNotExist) {
			return nil
		}

		return fmt.Errorf("error deleting task: %w", err)
	}

	return nil
}

type taskWaitOptions struct {
	failOnWarnings   bool
	ignoreStatusCode int
}

// TaskWaitOption is an option for waiting for a task to complete.
type TaskWaitOption interface {
	apply(opts *taskWaitOptions)
}

type withFailOnWarnings struct{}

// WithFailOnWarnings treats task warnings as fatal errors instead of the default behavior
// of capturing them as non-fatal warnings in the returned TaskResult.
func WithFailOnWarnings() TaskWaitOption {
	return withFailOnWarnings{}
}

func (w withFailOnWarnings) apply(opts *taskWaitOptions) {
	opts.failOnWarnings = true
}

type withIgnoreStatus struct {
	statusCode int
}

// WithIgnoreStatus is an option to ignore particular status code from PVE API when waiting for a task to complete.
func WithIgnoreStatus(statusCode int) TaskWaitOption {
	return withIgnoreStatus{statusCode: statusCode}
}

func (w withIgnoreStatus) apply(opts *taskWaitOptions) {
	opts.ignoreStatusCode = w.statusCode
}

// DoTask dispatches an async PVE task with retry and waits for its result.
// On dispatch failure, the returned TaskResult wraps the dispatch error.
// On success or task failure, the TaskResult comes from WaitForTask. When the task
// was already done (a dispatch error after a failed dispatch matched WithAlreadyDoneCheck,
// or a retry's task failure matched WithAlreadyDoneTaskCheck) or the dispatch returned no
// task ID (e.g. VM already running), a zero-value TaskOK() is returned.
func (c *Client) DoTask(
	ctx context.Context,
	op *retry.Operation,
	dispatchFn func() (*string, error),
	waitOpts ...TaskWaitOption,
) TaskResult {
	return doTask(ctx, op, dispatchFn, func(ctx context.Context, taskID string) TaskResult {
		return c.WaitForTask(ctx, taskID, waitOpts...)
	})
}

func doTask(
	ctx context.Context,
	op *retry.Operation,
	dispatchFn func() (*string, error),
	waitFn func(ctx context.Context, taskID string) TaskResult,
) TaskResult {
	var result TaskResult

	// A re-dispatch may finish without waiting, so a failed result from an earlier attempt must not leak out.
	dispatch := func() (*string, error) {
		result = TaskResult{}
		return dispatchFn()
	}

	err := op.DoTask(ctx, dispatch, func(ctx context.Context, taskID string) error {
		result = waitFn(ctx, taskID)
		return result.Err()
	})

	switch {
	case err == nil && result.Err() != nil:
		// WithAlreadyDoneTaskCheck matched the retry's task failure
		return TaskOK()
	case err != nil && result.Err() == nil:
		return TaskFailed(err)
	}

	return result
}

// WaitForTask waits for a specific task to complete and returns a TaskResult
// that carries the outcome (error and/or warnings extracted from the task log).
func (c *Client) WaitForTask(ctx context.Context, upid string, opts ...TaskWaitOption) TaskResult {
	errStillRunning := errors.New("still running")

	var lastNoResponseErr error

	options := &taskWaitOptions{}

	for _, opt := range opts {
		opt.apply(options)
	}

	status, err := retrylib.NewWithData[*GetTaskStatusResponseData](
		retrylib.Context(ctx),
		retrylib.RetryIf(func(err error) bool {
			if target, ok := errors.AsType[*api.HTTPError](err); ok {
				if target.Code == http.StatusBadRequest {
					// this is a special case to account for eventual consistency
					// when creating a task -- the task may not be available via status API
					// immediately after creation
					return true
				}

				if options.ignoreStatusCode != 0 && target.Code == options.ignoreStatusCode {
					return true
				}
			}

			// A poll that got no HTTP response (DNS failure, refused or reset connection) says nothing
			// about the task, so poll again until the context ends.
			if urlErr, ok := errors.AsType[*url.Error](err); ok {
				lastNoResponseErr = urlErr

				return true
			}

			return errors.Is(err, errStillRunning)
		}),
		retrylib.LastErrorOnly(true),
		retrylib.UntilSucceeded(),
		retrylib.DelayType(retrylib.FixedDelay),
		retrylib.Delay(time.Second),
	).Do(
		func() (*GetTaskStatusResponseData, error) {
			status, err := c.GetTaskStatus(ctx, upid)
			if err != nil {
				return nil, err
			}

			if status.Status == "running" {
				return nil, errStillRunning
			}

			return status, err
		},
	)
	if errors.Is(err, context.DeadlineExceeded) {
		if lastNoResponseErr != nil {
			return TaskFailed(fmt.Errorf("timeout while waiting for task %q to complete, last status poll failed: %w",
				upid, lastNoResponseErr))
		}

		return TaskFailed(fmt.Errorf("timeout while waiting for task %q to complete", upid))
	}

	if err != nil {
		return TaskFailed(fmt.Errorf("error while waiting for task %q to complete: %w", upid, err))
	}

	if status.ExitCode != "OK" {
		if !options.failOnWarnings &&
			strings.HasPrefix(status.ExitCode, "WARNINGS: ") && !strings.Contains(status.ExitCode, "ERROR") {
			warnings := c.getTaskWarnings(ctx, upid)
			if len(warnings) == 0 {
				warnings = []string{fmt.Sprintf("task %q completed with warnings (exit code: %s)", upid, status.ExitCode)}
			}

			return TaskOKWithWarnings(warnings)
		}

		return c.taskFailedResult(ctx, upid, status.ExitCode)
	}

	return TaskOK()
}

// filterWarnings extracts warning lines from a task log.
func filterWarnings(lines []string) []string {
	var warnings []string

	for _, line := range lines {
		if strings.Contains(line, "WARN:") {
			warnings = append(warnings, line)
		}
	}

	return warnings
}

// getTaskWarnings fetches the task log and returns any warning lines.
// This is best-effort: if the log cannot be fetched, a fallback warning is returned so that
// callers still know the task produced warnings even when the details are unavailable.
// Note: GetTaskLog uses the PVE API default of 50 lines; warnings beyond that will be missed.
func (c *Client) getTaskWarnings(ctx context.Context, upid string) []string {
	lines, err := c.GetTaskLog(ctx, upid)
	if err != nil {
		tflog.Warn(ctx, "failed to fetch task log for warnings", map[string]any{
			"task_id": upid,
			"error":   err.Error(),
		})

		return []string{"task completed with warnings but the task log could not be retrieved"}
	}

	return filterWarnings(lines)
}

// taskFailedResult fetches the task log and returns a TaskResult that includes both the exit code and
// the log output, so users can see what went wrong without checking the Proxmox task history.
func (c *Client) taskFailedResult(ctx context.Context, upid string, exitCode string) TaskResult {
	lines, err := c.GetTaskLog(ctx, upid)
	if err != nil {
		tflog.Warn(ctx, "failed to fetch task log for error details", map[string]any{
			"task_id": upid,
			"error":   err.Error(),
		})

		return TaskFailed(fmt.Errorf("task %q failed to complete with exit code: %s", upid, exitCode))
	}

	if len(lines) == 0 {
		return TaskFailed(fmt.Errorf("task %q failed to complete with exit code: %s", upid, exitCode))
	}

	if warnings := filterWarnings(lines); len(warnings) > 0 {
		// Exclude WARN: lines from the error detail since they are surfaced as separate warning diagnostics.
		nonWarningLines := make([]string, 0, len(lines))

		for _, line := range lines {
			if !strings.Contains(line, "WARN:") {
				nonWarningLines = append(nonWarningLines, line)
			}
		}

		var taskErr error
		if len(nonWarningLines) > 0 {
			taskErr = fmt.Errorf(
				"task %q failed to complete with exit code: %s\ntask log:\n  %s",
				upid, exitCode, strings.Join(nonWarningLines, "\n  "),
			)
		} else {
			taskErr = fmt.Errorf("task %q failed to complete with exit code: %s", upid, exitCode)
		}

		return TaskFailedWithWarnings(taskErr, warnings)
	}

	taskErr := fmt.Errorf(
		"task %q failed to complete with exit code: %s\ntask log:\n  %s",
		upid, exitCode, strings.Join(lines, "\n  "),
	)

	return TaskFailed(taskErr)
}
