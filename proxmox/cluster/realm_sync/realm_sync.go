/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package realm_sync

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/bpg/terraform-provider-proxmox/proxmox/api"
)

// List retrieves all realm sync jobs, sorted by ID.
func (c *Client) List(ctx context.Context) ([]*GetResponseData, error) {
	resBody := &ListResponseBody{}

	err := c.DoRequest(ctx, http.MethodGet, c.ExpandPath(""), nil, resBody)
	if err != nil {
		return nil, fmt.Errorf("error listing realm sync jobs: %w", err)
	}

	if resBody.Data == nil {
		return nil, api.ErrNoDataObjectInResponse
	}

	sort.Slice(resBody.Data, func(i, j int) bool {
		return resBody.Data[i].ID < resBody.Data[j].ID
	})

	return resBody.Data, nil
}

// Get retrieves a single realm sync job by ID.
func (c *Client) Get(ctx context.Context, id string) (*GetResponseData, error) {
	resBody := &GetResponseBody{}

	err := c.DoRequest(ctx, http.MethodGet, c.ExpandPath(url.PathEscape(id)), nil, resBody)
	if err != nil {
		if isNoSuchJobErr(err) {
			err = errors.Join(api.ErrResourceDoesNotExist, err)
		}

		return nil, fmt.Errorf("error reading realm sync job: %w", err)
	}

	if resBody.Data == nil {
		return nil, api.ErrNoDataObjectInResponse
	}

	return resBody.Data, nil
}

// Create creates a new realm sync job. PVE expects the job id in the request
// URL rather than in the body.
func (c *Client) Create(ctx context.Context, id string, data *CreateRequestBody) error {
	err := c.DoRequest(ctx, http.MethodPost, c.ExpandPath(url.PathEscape(id)), data, nil)
	if err != nil {
		return fmt.Errorf("error creating realm sync job: %w", err)
	}

	return nil
}

// Update updates an existing realm sync job.
func (c *Client) Update(ctx context.Context, id string, data *UpdateRequestBody) error {
	err := c.DoRequest(ctx, http.MethodPut, c.ExpandPath(url.PathEscape(id)), data, nil)
	if err != nil {
		return fmt.Errorf("error updating realm sync job: %w", err)
	}

	return nil
}

// Delete deletes a realm sync job.
func (c *Client) Delete(ctx context.Context, id string) error {
	err := c.DoRequest(ctx, http.MethodDelete, c.ExpandPath(url.PathEscape(id)), nil, nil)
	if err != nil {
		if isNoSuchJobErr(err) {
			err = errors.Join(api.ErrResourceDoesNotExist, err)
		}

		return fmt.Errorf("error deleting realm sync job: %w", err)
	}

	return nil
}

// isNoSuchJobErr matches the "No such job '<id>'" parameter error that PVE returns
// (HTTP 400 for a read, HTTP 500 for a delete) when the realm sync job does not exist.
// It is a local copy of the matcher in proxmox/cluster/backup to keep this package
// self-contained; share it across both clients in a follow-up if desired.
func isNoSuchJobErr(err error) bool {
	var httpErr *api.HTTPError
	if !errors.As(err, &httpErr) {
		return false
	}

	return strings.Contains(httpErr.Message, "No such job '")
}
