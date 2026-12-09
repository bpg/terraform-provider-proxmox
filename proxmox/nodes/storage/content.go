/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package storage

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"

	retrygo "github.com/avast/retry-go/v5"

	"github.com/bpg/terraform-provider-proxmox/proxmox/api"
	"github.com/bpg/terraform-provider-proxmox/proxmox/nodes/tasks"
	"github.com/bpg/terraform-provider-proxmox/proxmox/retry"
)

// DeleteDatastoreFile deletes a file in a datastore, waiting for the async
// deletion task to complete.
func (c *Client) DeleteDatastoreFile(
	ctx context.Context,
	volumeID string,
) tasks.TaskResult {
	op := retry.NewTaskOperation("storage delete file",
		retry.WithRetryIf(func(err error) bool {
			return retry.IsTransientAPIError(err) && !errors.Is(err, api.ErrResourceDoesNotExist)
		}),
	)

	return c.Tasks().DoTask(ctx, op,
		func() (*string, error) { return c.DeleteDatastoreFileAsync(ctx, volumeID) },
	)
}

// DeleteDatastoreFileAsync deletes a file in a datastore asynchronously.
func (c *Client) DeleteDatastoreFileAsync(
	ctx context.Context,
	volumeID string,
) (*string, error) {
	resBody := &DeleteDatastoreFileResponseBody{}

	err := c.DoRequest(
		ctx,
		http.MethodDelete,
		c.ExpandPath(fmt.Sprintf("content/%s", url.PathEscape(volumeID))),
		nil,
		resBody,
	)
	if err != nil {
		return nil, fmt.Errorf("error deleting file %s from datastore %s: %w", volumeID, c.StorageName, err)
	}

	// nil data means the delete completed synchronously (no task to wait for).
	return resBody.TaskID, nil
}

// ListDatastoreFiles retrieves a list of the files in a datastore.
// contentType is optional and filters the results by content type (e.g., "iso", "vztmpl", "backup").
// If contentType is nil, all files in the datastore are returned (unfiltered).
func (c *Client) ListDatastoreFiles(
	ctx context.Context,
	contentType *string,
) ([]*DatastoreFileListResponseData, error) {
	return c.listContent(ctx, &DatastoreFileListRequestBody{ContentType: contentType})
}

// ListVMImages retrieves the disk images in a datastore that PVE reports as owned by the given VM.
func (c *Client) ListVMImages(ctx context.Context, vmID int) ([]*DatastoreFileListResponseData, error) {
	return c.listContent(ctx, &DatastoreFileListRequestBody{
		ContentType: new(ContentTypeImages),
		VMID:        &vmID,
	})
}

const maxOfflineListAttempts = 3

func (c *Client) listContent(
	ctx context.Context,
	reqBody *DatastoreFileListRequestBody,
) ([]*DatastoreFileListResponseData, error) {
	resBody := &DatastoreFileListResponseBody{}

	offlineAttempts := 0

	err := retrygo.New(
		retrygo.Context(ctx),
		retrygo.RetryIf(func(err error) bool {
			var httpError *api.HTTPError
			if errors.As(err, &httpError) && httpError.Code == http.StatusForbidden {
				return false
			}

			// PVE reads "disabled" from storage.cfg, so the answer cannot change between attempts.
			if strings.Contains(err.Error(), fmt.Sprintf("storage '%s' is disabled", c.StorageName)) {
				return false
			}

			// "not online" is one failed connection probe: a few attempts absorb a blip.
			if strings.Contains(err.Error(), fmt.Sprintf("storage '%s' is not online", c.StorageName)) {
				offlineAttempts++

				return offlineAttempts < maxOfflineListAttempts
			}

			return !errors.Is(err, api.ErrResourceDoesNotExist)
		}),
		retrygo.LastErrorOnly(true),
	).Do(
		func() error {
			return c.DoRequest(ctx, http.MethodGet, c.ExpandPath("content"), reqBody, resBody)
		},
	)
	if err != nil {
		return nil, fmt.Errorf("error listing files from datastore %s: %w", c.StorageName, err)
	}

	if resBody.Data == nil {
		return nil, api.ErrNoDataObjectInResponse
	}

	sort.Slice(resBody.Data, func(i, j int) bool {
		return resBody.Data[i].VolumeID < resBody.Data[j].VolumeID
	})

	return resBody.Data, nil
}

// GetDatastoreFile get a file details in a datastore.
func (c *Client) GetDatastoreFile(
	ctx context.Context,
	volumeID string,
) (*DatastoreFileGetResponseData, error) {
	resBody := &DatastoreFileGetResponseBody{}

	err := c.DoRequest(
		ctx,
		http.MethodGet,
		c.ExpandPath(
			fmt.Sprintf(
				"content/%s",
				url.PathEscape(volumeID),
			),
		),
		nil,
		resBody,
	)
	if err != nil {
		return nil, fmt.Errorf("error get file %s from datastore %s: %w", volumeID, c.StorageName, asVolumeNotFound(err))
	}

	if resBody.Data == nil {
		return nil, api.ErrNoDataObjectInResponse
	}

	return resBody.Data, nil
}

// asVolumeNotFound marks PVE's missing-volume response on file-based storages as api.ErrResourceDoesNotExist. PVE
// answers with a 500 the shared matcher does not map. It answers the same for an offline storage, so this is proof of
// absence only after a content list that succeeded.
func asVolumeNotFound(err error) error {
	var httpErr *api.HTTPError
	if errors.As(err, &httpErr) && httpErr.Code == http.StatusInternalServerError &&
		strings.Contains(httpErr.Message, "volume_size_info on ") && strings.Contains(httpErr.Message, "failed - no format") {
		return errors.Join(api.ErrResourceDoesNotExist, err)
	}

	return err
}
