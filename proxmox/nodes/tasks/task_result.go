/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package tasks

// TaskResult holds the outcome of a Proxmox task, including any warnings
// from the task log. This allows callers to surface warnings as Terraform
// diagnostics rather than silently ignoring them.
//
// The zero value is a valid successful result with no warnings.
type TaskResult struct {
	upid     string
	warnings []string
	err      error
}

// TaskOK returns a successful result with no warnings.
func TaskOK() TaskResult {
	return TaskResult{}
}

// TaskFailed returns a result with an error and no warnings.
func TaskFailed(err error) TaskResult {
	return TaskResult{err: err}
}

// TaskOKWithWarnings returns a successful result that carries warning lines
// from the task log.
func TaskOKWithWarnings(warnings []string) TaskResult {
	return TaskResult{warnings: warnings}
}

// TaskFailedWithWarnings returns a result with both an error and warning lines.
func TaskFailedWithWarnings(err error, warnings []string) TaskResult {
	return TaskResult{err: err, warnings: warnings}
}

// UPID returns the exact identifier supplied for the final wait, including
// when the wait failed. An empty string means there was no identifier for
// this attempt. It does not imply that the request had no effect.
func (r TaskResult) UPID() string {
	return r.upid
}

// WithError returns a copy with a new error, retaining the task identity
// and any warnings across follow-up checks.
func (r TaskResult) WithError(err error) TaskResult {
	r.err = err
	return r
}

// Err returns the error if the task failed, or nil on success.
func (r TaskResult) Err() error {
	return r.err
}

// HasWarnings returns true if the task produced warning lines.
func (r TaskResult) HasWarnings() bool {
	return len(r.warnings) > 0
}

// Warnings returns the warning lines from the task log.
func (r TaskResult) Warnings() []string {
	return r.warnings
}

// DiagnosticAccumulator can accumulate error and warning diagnostics.
// This interface is satisfied by the Terraform Plugin Framework's diag.Diagnostics (via pointer).
type DiagnosticAccumulator interface {
	AddError(summary, detail string)
	AddWarning(summary, detail string)
}

// AddDiags adds the TaskResult's error and warnings to a DiagnosticAccumulator.
// The summary is used as the diagnostic summary for both errors and warnings.
// Returns true if the result contains an error.
func (r TaskResult) AddDiags(diags DiagnosticAccumulator, summary string) bool {
	if r.err != nil {
		diags.AddError(summary, r.err.Error())
	}

	for _, w := range r.warnings {
		diags.AddWarning(summary, w)
	}

	return r.err != nil
}

// AddDiagsAsWarnings adds both errors and warnings from the TaskResult as warning-level diagnostics.
// Use this when the operation's failure is non-fatal (e.g., stop/shutdown during delete).
func (r TaskResult) AddDiagsAsWarnings(diags DiagnosticAccumulator, summary string) {
	if r.err != nil {
		diags.AddWarning(summary, r.err.Error())
	}

	for _, w := range r.warnings {
		diags.AddWarning(summary, w)
	}
}
