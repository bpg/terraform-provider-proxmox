# ADR-005: Error Handling Patterns

## Status

Accepted

## Date

2026-02-04 (retroactive documentation)

## Context

The provider has a three-layer architecture (HTTP client → domain client → resource) and each layer handles errors differently. Without documented conventions, error message formats diverge across resources — the codebase currently mixes "Unable to", "Error", "Failed to", "Could not", and "Cannot" prefixes. Contributors need a single pattern to follow.

Additionally, retry behavior for transient failures, async task polling, and resource state waiting needs clear guidance.

## Decision

### Error Message Format

User-facing diagnostic summaries (the first argument to `resp.Diagnostics.AddError`) **must** use the format:

```text
"Unable to [Action] [Resource]"
```

Where `[Action]` is a CRUD verb and `[Resource]` identifies the Proxmox object.

> **Note:** Legacy resources still use other prefixes ("Error", "Failed to", "Could not"). All **new code** must use the `"Unable to"` format. Legacy resources will be migrated over time.

Standard summaries for the resource lifecycle:

| Operation                     | Summary Format                               | Example                                    |
| ----------------------------- | -------------------------------------------- | ------------------------------------------ |
| Create                        | `"Unable to Create [Resource]"`              | `"Unable to Create SDN VNet"`              |
| Read-back after create        | `"Unable to Read [Resource] After Creation"` | `"Unable to Read SDN VNet After Creation"` |
| Read                          | `"Unable to Read [Resource]"`                | `"Unable to Read SDN VNet"`                |
| Update                        | `"Unable to Update [Resource]"`              | `"Unable to Update SDN VNet"`              |
| Read-back after update        | `"Unable to Read [Resource] After Update"`   | `"Unable to Read SDN VNet After Update"`   |
| Delete                        | `"Unable to Delete [Resource]"`              | `"Unable to Delete SDN VNet"`              |
| Import                        | `"Unable to Import [Resource]"`              | `"Unable to Import SDN VNet"`              |
| Not found (import/datasource) | `"[Resource] Not Found"`                     | `"SDN VNet Not Found"`                     |

When the resource name or ID is available, include it in the summary using `fmt.Sprintf` (e.g., `fmt.Sprintf("Unable to Read SDN VNet %q", id)`). Domain clients do not consistently include the resource identity in their error messages, so the summary is the only reliable place for it.

The detail string (second argument) should be `err.Error()`, which carries the full error chain from the API layer.

### Task Result Diagnostics

`tasks.TaskResult.AddDiags(diags, summary)` and `AddDiagsAsWarnings(diags, summary)` (`proxmox/nodes/tasks/task_result.go`) pass `summary` straight through to `diags.AddError` / `AddWarning`. The `"Unable to [Action] [Resource]"` format therefore applies to those call sites exactly as it does to direct `AddError` calls:

```go
vmAPI.CreateVM(ctx, body).AddDiags(diags, fmt.Sprintf("Unable to Create VM %d", id))
vmStop(ctx, vmAPI).AddDiagsAsWarnings(diags, fmt.Sprintf("Unable to Stop VM %d", id))
```

`AddDiagsAsWarnings` exists for deliberately non-fatal task failures (e.g. a best-effort stop before delete) — the severity is downgraded by the caller's choice, but the operation still failed, so the `"Unable to"` prefix still applies.

A format conformance sweep that greps only `AddError(` misses these call sites — audit all four shapes:

```bash
grep -nE 'AddError\(|AddWarning\(|AddDiags\(|AddDiagsAsWarnings\(' fwprovider/...
```

### Diagnostic Severity

Use `resp.Diagnostics.AddError()` for all failures that prevent the operation from completing. **Do not use `resp.Diagnostics.AddWarning()`** for API errors — if the operation failed, it's an error, not a warning.

Warnings are acceptable only for non-fatal informational messages, such as deprecation notices emitted by the schema framework itself. Resource CRUD methods should not emit warnings.

### Read-Back After Create and Update

After a successful Create or Update API call, **always read back the resource from the API** before setting state. Never save the plan directly to state.

```go
// Create: after successful API call
data, err := r.client.GetResource(ctx, id)
if err != nil {
    resp.Diagnostics.AddError("Unable to Read [Resource] After Creation", err.Error())
    return
}

readModel := &model{}
readModel.fromAPI(id, data)
resp.Diagnostics.Append(resp.State.Set(ctx, readModel)...)
```

The same pattern applies to Update — read back and use `"Unable to Read [Resource] After Update"` as the error summary.

**Why this matters:**

- The Proxmox API may normalize values (e.g., trimming whitespace, canonicalizing paths)
- Computed fields are only available from the API response, not the plan
- Server-side defaults for Optional+Computed fields must be captured
- Saving plan data directly creates state drift that is only detected on the next refresh

### Three-Layer Error Architecture

Errors flow through three layers. Each layer adds context while preserving the original error for inspection.

#### Layer 1: HTTP Client (`proxmox/api/`)

The base API client (`client.go`) handles HTTP-level concerns:

- Returns `HTTPError{Code, Message}` for non-2xx responses
- Parses the Proxmox error response body to extract field-level errors and messages
- Joins `ErrResourceDoesNotExist` sentinel with the `HTTPError` for 404 responses and 500 responses containing "does not exist"

```go
// Sentinel errors
const ErrNoDataObjectInResponse Error = "the server did not include a data object in the response"
const ErrResourceDoesNotExist Error = "the requested resource does not exist"

// For not-found cases, both errors are joined so callers can check either:
// This happens for HTTP 404 AND for HTTP 500 responses containing "does not exist":
errors.Join(ErrResourceDoesNotExist, &HTTPError{Code: 404, Message: "..."})
errors.Join(ErrResourceDoesNotExist, &HTTPError{Code: 500, Message: "...does not exist..."})
```

**Not-found string matching is deliberately case-sensitive**, matching the exact case of the upstream emitter: PVE Perl plugins emit lowercase (`does not exist`, `no such resource`); libc-derived strings passed through tools like qemu-img, rbd, or lvm are capitalized (`No such file or directory`, i.e. `strerror(ENOENT)`). Do not broaden the matcher to case-insensitive "for robustness" — once an error is classified as `ErrResourceDoesNotExist`, retry loops short-circuit and call sites downgrade to "resource gone" semantics, so a too-broad match silently misclassifies recoverable transient errors. When adding a pattern, identify its emitter (PVE Perl source, or a libc passthrough) and match that exact case. When the not-found signal is domain-specific (Ceph pools, qemu-img output, …), translate it at the domain client's call site instead of widening the central matcher — see `isUnrecognizedPoolErr` in `proxmox/nodes/ceph/pool/` for the reference.

#### Layer 2: Domain Client (`proxmox/{domain}/`)

Domain client methods wrap errors with operational context using `fmt.Errorf` and the `%w` verb to preserve the error chain:

```go
func (c *Client) GetZone(ctx context.Context, id string) (*ZoneData, error) {
    resBody := &struct{ Data *ZoneData `json:"data"` }{}
    err := c.DoRequest(ctx, http.MethodGet, c.ExpandPath(id), nil, resBody)
    if err != nil {
        return nil, fmt.Errorf("error reading SDN zone %s: %w", id, err)
    }

    if resBody.Data == nil {
        return nil, api.ErrNoDataObjectInResponse
    }

    return resBody.Data, nil
}
```

#### Layer 3: Resource (`fwprovider/`)

Resources check sentinel errors to determine behavior, then convert remaining errors to Terraform diagnostics:

**Read — remove from state after confirming resource absence:**

Use the resource's own GET endpoint to check whether it exists. See [Confirming Resource Absence](#confirming-resource-absence) for cases where a list lookup is inconclusive.

```go
data, err := r.client.SDNVnets(state.ID.ValueString()).GetVnet(ctx)
if err != nil {
    if errors.Is(err, api.ErrResourceDoesNotExist) {
        resp.State.RemoveResource(ctx)
        return
    }

    resp.Diagnostics.AddError(fmt.Sprintf("Unable to Read SDN VNet %q", state.ID.ValueString()), err.Error())
    return
}

readModel := &model{}
readModel.fromAPI(state.ID.ValueString(), data)
resp.Diagnostics.Append(resp.State.Set(ctx, readModel)...)
```

**Delete — ignore already-gone resources:**

```go
err := r.client.SDNVnets(state.ID.ValueString()).DeleteVnet(ctx)
if err != nil && !errors.Is(err, api.ErrResourceDoesNotExist) {
    resp.Diagnostics.AddError("Unable to Delete SDN VNet", err.Error())
}
```

**Import/Datasource — report not-found as an error:**

```go
if errors.Is(err, api.ErrResourceDoesNotExist) {
    resp.Diagnostics.AddError("SDN VNet Not Found",
        fmt.Sprintf("SDN VNet with ID '%s' was not found", req.ID))
    return
}
```

### State Set Error Propagation

Every call to `resp.State.Set(ctx, ...)` **must** be wrapped in `resp.Diagnostics.Append()`:

```go
// Correct: errors from State.Set are propagated
resp.Diagnostics.Append(resp.State.Set(ctx, readModel)...)
```

**Never** use a bare `resp.State.Set()` call:

```go
// WRONG: errors from State.Set are silently discarded
resp.State.Set(ctx, &plan)
```

If `State.Set` fails (e.g., due to a type mismatch between the model struct and the schema), the error will be silently lost. Terraform will report success while the state is incomplete or corrupted.

### Confirming Resource Absence

In a resource Read, call `resp.State.RemoveResource(ctx)` only when the target's own GET returns an error that matches `api.ErrResourceDoesNotExist`. Use list, search, and cluster-wide endpoints to locate objects. A missing list entry is inconclusive because permissions can hide objects and cluster data can lag. If the object-specific lookup fails for another reason, return a diagnostic and retain the prior state.

- **VM lookup:** `GET /cluster/resources?type=vm` can briefly omit a VM created on another node. The SDK VM Read checks `GET /nodes/{node}/qemu/{vmid}/config` on the discovered node, or on the node recorded in state when the list misses the VM.
- **Bridge lookup:** `GET /nodes/{node}/network` can omit a configured bridge when the caller has neither effective `SDN.Audit` nor `SDN.Use` access for it. This SDN permission filter applies only to `bridge` and `OVSBridge` entries. The object-specific `GET /nodes/{node}/network/{iface}` checks `Sys.Audit` on the node. Translate its HTTP 400 `iface` parameter error `interface does not exist` to `api.ErrResourceDoesNotExist` in the domain client while preserving the original error. See [`asInterfaceNotFound`](../../proxmox/nodes/network.go) for the HTTP 400 check, case-sensitive message match, and `errors.Join` pattern. Preserve other HTTP 400 responses and permission failures as errors.
- **Datastore file lookup:** `GET /nodes/{node}/storage/{storage}/content?content={type}` returns only the content types enabled on the storage, so it omits a file whose type was removed from the storage's `content`. After a list that succeeded without the file, check `GET /nodes/{node}/storage/{storage}/content/{volume}`. On file-based storages PVE reports a missing volume as HTTP 500 `volume_size_info on '<volid>' failed - no format`, which the domain client translates to `api.ErrResourceDoesNotExist` (see [`asVolumeNotFound`](../../proxmox/nodes/storage/content.go)). This GET does not activate the storage and answers the same way when the storage is offline, so never use it without the list: a failed list returns a diagnostic and retains the prior state. Use it only to confirm existence and keep the `size` from state: it reports a different size than the list for some files (512 against 3 bytes for a 3-byte ISO).

Some objects have no GET of their own and exist only as entries in a list, for example an ACL entry in `GET /access/acl`. For these the list is the only evidence there is: remove the resource from state when the list call succeeds and omits the entry. A failed list call is never evidence of absence, so return a diagnostic and retain the prior state.

### Datasource Error Handling

Datasources differ from resources in their error handling for not-found scenarios:

| Scenario         | Resource Behavior                                                                         | Datasource Behavior                                                            |
| ---------------- | ----------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------ |
| Target not found | `resp.State.RemoveResource(ctx)` after [confirming absence](#confirming-resource-absence) | `resp.Diagnostics.AddError("[Resource] Not Found", ...)` (configuration error) |
| Read source      | `req.State.Get(ctx, &state)`                                                              | `req.Config.Get(ctx, &config)`                                                 |
| Configure type   | `config.Resource`                                                                         | `config.DataSource`                                                            |

**A datasource must never call `resp.State.RemoveResource(ctx)`.** If the queried resource does not exist, this is a configuration error — the user specified an invalid ID. Return an error diagnostic instead:

```go
if errors.Is(err, api.ErrResourceDoesNotExist) {
    resp.Diagnostics.AddError("[Resource] Not Found",
        fmt.Sprintf("[Resource] with ID '%s' was not found", id))
    return
}
```

After a successful Read, all Computed attributes must have a known value — null means "unknown" which is only valid during planning. Convert nil API pointers to sensible defaults: `""` for strings, `false` for bools, empty collections for sets/maps.

For list datasources that return collections (e.g., `proxmox_backup_jobs`), an empty result set is valid and should not produce an error.

### Error Inspection

Use standard Go error inspection:

| Need                | Method                                                     |
| ------------------- | ---------------------------------------------------------- |
| Check for sentinel  | `errors.Is(err, api.ErrResourceDoesNotExist)`              |
| Extract HTTP status | `errors.As(err, &httpError)` then inspect `httpError.Code` |
| Add context         | `fmt.Errorf("context: %w", err)`                           |

### Retry Policies

Retry logic is centralized in the `proxmox/retry/` package, which provides three operation constructors:

| Constructor           | Use Case                                                                | Attempts  | Backoff     | Method   |
| --------------------- | ----------------------------------------------------------------------- | --------- | ----------- | -------- |
| `NewTaskOperation`    | Async UPID-based tasks (create, clone, delete, start, VM config update) | 3         | Exponential | `DoTask` |
| `NewAPICallOperation` | Synchronous blocking API calls (e.g. container PUT /config)             | 3         | Exponential | `Do`     |
| `NewPollOperation`    | Wait-for-condition loops (status, config unlock)                        | Unlimited | Fixed (1s)  | `DoPoll` |

Key behaviors of `DoTask`:

- `dispatchFn` is retried according to `WithRetryIf`
- A failed task (`waitFn` error) is not re-dispatched, since it may have done partial work. The exception is a
  lock timeout (`IsLockTimeout`): PVE gave up waiting for the lock before running the task, so it is re-dispatched
  regardless of `WithRetryIf`
- retry-go v5 honors `Unrecoverable` only in its default `RetryIf`, so `DoTask` checks `IsRecoverable` itself in
  the custom predicate. Any new code that combines `RetryIf` with `Unrecoverable` must do the same
- `nil` taskID with `nil` error means "already done" (e.g., "already running", or a VM config update that finished
  inside `background_delay`) — skips the wait
- `WithAlreadyDoneCheck` means success only on a retry that follows a failed dispatch. On a first attempt, or after a
  dispatch that went through, a matching error is PVE refusing the request (e.g. the VM ID is taken), so it is
  returned without a retry, even when `WithRetryIf` matches it
- `WithAlreadyDoneCheck` matches dispatch errors only. A retry whose task fails is still a failure, since a
  generic "already exists" there usually comes from storage (a leftover volume), not from the object itself
- `WithAlreadyDoneTaskCheck` covers APIs that only check for existing state inside the task (e.g. Ceph MDS
  create). It matches the task failure of a retry that follows a failed dispatch, and its predicate must name the
  object, not just "already exists"

VM creation (`CreateVM`) retries a failed dispatch only on `IsLockTimeout`. A proxy timeout may hide an accepted
POST. An occupied ID on a second attempt cannot establish ownership of the VM, even after a lock timeout. Do not
use `WithAlreadyDoneCheck` for this operation. Require a nonempty task ID before waiting for the create task.

VM config update (`UpdateVM`) is a task, not a synchronous call. PVE runs `PUT /config` for a VM inside the HTTP
request and drops the request after 30 seconds while the update carries on. `POST /config` runs the same update in a
worker. The provider sends it with `background_delay`, so PVE waits a few seconds for the worker inside the request:

- The worker finishes in that time: PVE returns no task ID and there is nothing to wait for
- The worker fails in that time: PVE answers with an HTTP error (`failed to update VM <id>: ...`). This is a dispatch
  error, so `WithRetryIf` decides whether it is retried
- Otherwise PVE returns the task ID and the provider waits for the task

Do not send the `POST` without `background_delay`. The worker of a quick update then exits during a later request and
can make that request's own worker start fail with "got no worker upid". Containers have only the synchronous `PUT`.

Common retry predicates:

| Predicate               | Matches                                        |
| ----------------------- | ---------------------------------------------- |
| `IsTransientAPIError`   | HTTP 5xx, "got no worker upid", "got timeout"  |
| `ErrorContains(substr)` | Error message contains substring               |
| `IsLockTimeout`         | PVE `lock_file` / `cfs_lock` lock wait timeout |
| `IsNoWorkerUPID`        | "got no worker upid" (task failed to start)    |

"got no worker upid" means PVE never ran the task's code. Retrying it is safe when the API call writes nothing
before it starts the task, as with a VM config update or a disk resize. It is not safe for the calls listed below.

Do not retry on:

- 4xx client errors (except specific known-transient messages)
- `ErrResourceDoesNotExist` (unless polling for creation)
- Authentication failures (401, 403)
- "got no worker upid" on a VM create, container create or container clone. PVE has already written the new guest's
  config with `lock: create` (and locked the clone source), so the retry only finds that config. For VMs, report the
  error and direct the operator to check the task history and ownership before cleanup. For containers, include
  the existing `pct unlock` and `pct destroy` instructions

> **Delete predicate trap:** `ErrResourceDoesNotExist` can arrive via HTTP 500 (not just 404) because `proxmox/api/client.go` uses `errors.Join(ErrResourceDoesNotExist, httpError)` for 500 responses containing "does not exist". This means `IsTransientAPIError` alone will match these errors (it checks for 5xx). Delete operations must use a combined predicate:
>
> ```go
> retry.WithRetryIf(func(err error) bool {
>     return retry.IsTransientAPIError(err) && !errors.Is(err, api.ErrResourceDoesNotExist)
> })
> ```

## Consequences

### Positive

- Consistent error messages across all resources
- Error chain preserved for debugging (`err.Error()` includes all layers)
- Sentinel errors enable correct Read/Delete behavior without string matching
- Retry policies prevent flaky behavior from transient failures

### Negative

- Existing resources using other formats ("Error", "Failed to", etc.) should be migrated over time
- The `errors.Join` pattern for not-found detection relies on string matching in the HTTP layer for 500 responses

### Common Mistakes

- Using string matching (`strings.Contains(err.Error(), "not found")`) instead of `errors.Is(err, api.ErrResourceDoesNotExist)`.
- Returning errors from Delete when the resource is already gone — check `errors.Is(err, api.ErrResourceDoesNotExist)` first.
- Using `"Error"`, `"Failed to"`, or `"Could not"` prefixes in new code — use `"Unable to [Action] [Resource]"`.
- Wrapping errors with `fmt.Errorf("...: %v", err)` instead of `%w` — breaks error chain inspection.
- Forgetting `resp.State.RemoveResource(ctx)` in Read after the resource's own GET confirms absence. See [Confirming Resource Absence](#confirming-resource-absence).
- Removing a resource from state after a miss from a list, search, or cluster-wide endpoint. Check the resource's own GET endpoint first. See [Confirming Resource Absence](#confirming-resource-absence).
- Using `IsTransientAPIError` alone as a delete retry predicate — it will retry on `ErrResourceDoesNotExist` when it arrives via HTTP 500. Always combine with `!errors.Is(err, api.ErrResourceDoesNotExist)`. See [Retry Policies](#retry-policies).
- Saving `plan` directly to state after Create (`resp.State.Set(ctx, &plan)`) — always read back from the API. See [Read-Back After Create and Update](#read-back-after-create-and-update).
- Using bare `resp.State.Set()` without wrapping in `resp.Diagnostics.Append()` — silently discards state serialization errors. See [State Set Error Propagation](#state-set-error-propagation).
- Calling `resp.State.RemoveResource(ctx)` in a datasource Read — datasources must error on not-found, not remove state. See [Datasource Error Handling](#datasource-error-handling).
- Auditing summary format by grepping `AddError(` only — `TaskResult.AddDiags` / `AddDiagsAsWarnings` carry summaries too. See [Task Result Diagnostics](#task-result-diagnostics).
- Making the not-found string matching case-insensitive, or adding a pattern without checking which case the emitter produces. See [Layer 1](#layer-1-http-client-proxmoxapi).

## References

- [Reference Examples](reference-examples.md) — error handling in CRUD methods
- [ADR-002: API Client Structure](002-api-client-structure.md) — domain client layer errors
- [ADR-004: Schema Design Conventions](004-schema-design-conventions.md) — model conversion patterns
- `proxmox/api/errors.go` — sentinel error definitions
- `proxmox/api/client.go` — HTTP error wrapping
