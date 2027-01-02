/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package api

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/avast/retry-go/v5"
	"github.com/google/go-querystring/query"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/logging"

	"github.com/bpg/terraform-provider-proxmox/utils"
)

const (
	basePathJSONAPI = "api2/json"
)

// Client is an interface for performing requests against the Proxmox API.
type Client interface {
	// DoRequest performs a request against the Proxmox API.
	DoRequest(
		ctx context.Context,
		method, path string,
		requestBody, responseBody any,
	) error

	// ExpandPath expands a path relative to the client's base path.
	// For example, if the client is configured for a VM and the
	// path is "firewall/options", the returned path will be
	// "/nodes/<node>/qemu/<vmid>/firewall/options".
	ExpandPath(path string) string

	// IsRoot returns true if the client is configured with the root user.
	IsRoot(ctx context.Context) bool

	// IsRootTicket returns true if the authenticator is configured to use the root directly using a login ticket.
	// (root using token is weaker, cannot change VM arch)
	IsRootTicket(ctx context.Context) bool

	// HTTP returns a lower-level HTTP client.
	HTTP() *http.Client
}

// Connection represents a connection to the Proxmox Virtual Environment API.
type Connection struct {
	endpoint   string
	httpClient *http.Client
}

// NewConnection creates and initializes a Connection instance. The extraHeaders are added to every
// request sent to the endpoint, e.g. to satisfy an authenticating reverse proxy in front of the API.
func NewConnection(endpoint string, insecure bool, minTLS string, extraHeaders map[string]string) (*Connection, error) {
	return NewConnectionWithCA(endpoint, insecure, minTLS, extraHeaders, "")
}

// NewConnectionWithCA restricts this API connection to a PEM trust bundle.
// Empty caFile retains the system trust store.
func NewConnectionWithCA(endpoint string, insecure bool, minTLS string, extraHeaders map[string]string, caFile string) (*Connection, error) {
	u, err := url.ParseRequestURI(endpoint)
	if err != nil {
		return nil, errors.New(
			"you must specify a valid endpoint for the Proxmox Virtual Environment API (valid: https://host:port/)",
		)
	}

	if u.Scheme != "https" {
		return nil, errors.New(
			"you must specify a secure endpoint for the Proxmox Virtual Environment API (valid: https://host:port/)",
		)
	}

	version, err := GetMinTLSVersion(minTLS)
	if err != nil {
		return nil, err
	}

	if err := validateExtraHeaders(extraHeaders); err != nil {
		return nil, err
	}

	roots, err := apiRoots(caFile, insecure)
	if err != nil {
		return nil, err
	}

	var transport http.RoundTripper = &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		// pveproxy closes a keep-alive connection after 5 s idle. Dropping ours sooner keeps a request from being written
		// to a connection the server is closing, which fails with a bare EOF that Go does not retry for a PUT or POST.
		IdleConnTimeout: 3 * time.Second,
		TLSClientConfig: &tls.Config{
			RootCAs: roots,
			// deepcode ignore InsecureTLSConfig: the min TLS version is configurable
			MinVersion:         version,
			InsecureSkipVerify: insecure, //nolint:gosec
		},
	}

	if len(extraHeaders) > 0 {
		transport = &headerTransport{
			next:    transport,
			scheme:  u.Scheme,
			host:    u.Host,
			headers: maps.Clone(extraHeaders),
		}
	}

	// Keep the logging transport outermost: it records request headers, and it has no way of
	// knowing that a user-defined header holds a credential. Use mitmproxy to inspect the wire.
	if logging.IsDebugOrHigher() {
		transport = newLoggingTransport(transport)
	}

	// make sure the path does not contain "/api2/json"
	u.Path = ""

	return &Connection{
		endpoint: strings.TrimRight(u.String(), "/"),
		httpClient: &http.Client{
			Transport:     transport,
			CheckRedirect: rejectEndpointDowngrade(u.Host),
		},
	}, nil
}

// rejectEndpointDowngrade stops a redirect chain that started at the API endpoint from leaving HTTPS: Go keeps the
// Authorization and Cookie headers on a same-host redirect regardless of scheme. Other URLs fetched through the shared
// client carry no credentials and keep the default policy.
func rejectEndpointDowngrade(endpointHost string) func(*http.Request, []*http.Request) error {
	return func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}

		origin := via[0].URL
		if origin.Scheme == "https" && strings.EqualFold(origin.Host, endpointHost) && req.URL.Scheme != "https" {
			return fmt.Errorf("refusing to follow a redirect from the API endpoint to non-HTTPS URL %s", req.URL.Redacted())
		}

		return nil
	}
}

// VirtualEnvironmentClient implements an API client for the Proxmox Virtual Environment API.
type client struct {
	conn *Connection
	auth Authenticator
}

// NewClient creates and initializes a VirtualEnvironmentClient instance.
func NewClient(creds Credentials, conn *Connection) (Client, error) {
	if conn == nil {
		return nil, errors.New("connection must not be nil")
	}

	var auth Authenticator

	var err error

	switch {
	case creds.TokenCredentials != nil:
		auth, err = NewTokenAuthenticator(*creds.TokenCredentials)
	case creds.TicketCredentials != nil:
		auth, err = NewTicketAuthenticator(*creds.TicketCredentials)
	case creds.UserCredentials != nil:
		auth = NewUserAuthenticator(*creds.UserCredentials, conn)
	default:
		return nil, errors.New("must provide either user credentials, an API token, or a ticket")
	}

	if err != nil {
		return nil, fmt.Errorf("failed to create API client: %w", err)
	}

	return &client{
		conn: conn,
		auth: auth,
	}, nil
}

// NewRootTicketClient returns a client that authenticates calls under /nodes/{node}/ with a
// root@pam ticket minted on that node over SSH, and everything else with c's credentials.
//
// The SSH node resolver must keep the unwrapped client: resolving a node address is itself a call
// under /nodes/{node}/ and would recurse.
func NewRootTicketClient(c Client, executor NodeCommandExecutor) (Client, error) {
	inner, ok := c.(*client)
	if !ok {
		return nil, errors.New("the root@pam ticket client can only wrap the default API client")
	}

	if executor.Username() != rootShellUsername {
		return nil, fmt.Errorf(
			"minting a root@pam ticket requires an SSH connection as %q, but the SSH user is %q; "+
				"set the `username` field of the `ssh` block",
			rootShellUsername, executor.Username(),
		)
	}

	return &client{
		conn: inner.conn,
		auth: newRootTicketAuthenticator(inner.auth, executor),
	}, nil
}

// DoRequest performs a HTTP request against a JSON API endpoint.
func (c *client) DoRequest(
	ctx context.Context,
	method, path string,
	requestBody, responseBody any,
) error {
	var reqBodyReader io.Reader

	var reqContentLength *int64

	modifiedPath := path
	reqBodyType := ""

	//nolint:nestif
	if requestBody != nil {
		multipartData, multipart := requestBody.(*MultiPartData)
		pipedBodyReader, pipedBody := requestBody.(*io.PipeReader)

		switch {
		case multipart:
			reqBodyReader = multipartData.Reader
			reqBodyType = fmt.Sprintf("multipart/form-data; boundary=%s", multipartData.Boundary)
			reqContentLength = multipartData.Size
		case pipedBody:
			reqBodyReader = pipedBodyReader
		default:
			v, err := query.Values(requestBody)
			if err != nil {
				return fmt.Errorf("failed to encode HTTP %s request (path: %s) - Reason: %w",
					method,
					modifiedPath,
					err,
				)
			}

			encodedValues := v.Encode()
			if encodedValues != "" {
				if method == http.MethodDelete || method == http.MethodGet || method == http.MethodHead {
					if !strings.Contains(modifiedPath, "?") {
						modifiedPath = fmt.Sprintf("%s?%s", modifiedPath, encodedValues)
					} else {
						modifiedPath = fmt.Sprintf("%s&%s", modifiedPath, encodedValues)
					}
				} else {
					reqBodyReader = bytes.NewBufferString(encodedValues)
					reqBodyType = "application/x-www-form-urlencoded"
				}
			}
		}
	} else {
		reqBodyReader = new(bytes.Buffer)
	}

	req, err := http.NewRequestWithContext(
		ctx,
		method,
		fmt.Sprintf("%s/%s/%s", c.conn.endpoint, basePathJSONAPI, modifiedPath),
		reqBodyReader,
	)
	if err != nil {
		return fmt.Errorf(
			"failed to create HTTP %s request (path: %s) - Reason: %w",
			method,
			modifiedPath,
			err,
		)
	}

	req.Header.Add("Accept", "application/json")

	if reqContentLength != nil {
		req.ContentLength = *reqContentLength
	}

	if reqBodyType != "" {
		req.Header.Add("Content-Type", reqBodyType)
	}

	err = c.auth.AuthenticateRequest(ctx, req)
	if err != nil {
		return fmt.Errorf("failed to authenticate HTTP %s request (path: %s) - Reason: %w",
			method,
			modifiedPath,
			err,
		)
	}

	//nolint:bodyclose
	res, err := retry.NewWithData[*http.Response](
		retry.Context(ctx),
		retry.RetryIf(func(err error) bool {
			if urlErr, ok := errors.AsType[*url.Error](err); ok {
				return strings.ToUpper(urlErr.Op) == http.MethodGet
			}

			return false
		}),
		retry.LastErrorOnly(true),
		retry.Attempts(3),
	).Do(
		func() (*http.Response, error) {
			return c.conn.httpClient.Do(req)
		},
	)
	if err != nil {
		return fmt.Errorf("failed to perform HTTP %s request (path: %s) - Reason: %w",
			method,
			modifiedPath,
			err,
		)
	}

	defer utils.CloseOrLogError(ctx)(res.Body)

	err = validateResponseCode(res)
	if err != nil {
		return err
	}

	//nolint:nestif
	if responseBody != nil {
		err = json.NewDecoder(res.Body).Decode(responseBody)
		if err != nil {
			return fmt.Errorf(
				"failed to decode HTTP %s response (path: %s) - Reason: %w",
				method,
				modifiedPath,
				err,
			)
		}
	} else {
		data, err := io.ReadAll(res.Body)
		if err != nil {
			return fmt.Errorf(
				"failed to read HTTP %s response body (path: %s) - Reason: %w",
				method,
				modifiedPath,
				err,
			)
		}

		if len(data) > 0 {
			dr := dataResponse{}

			if err2 := json.NewDecoder(bytes.NewReader(data)).Decode(&dr); err2 == nil {
				if dr.Data == nil {
					return nil
				}
			}

			tflog.Warn(ctx, "unhandled HTTP response body", map[string]any{
				"data": dr.Data,
			})
		}
	}

	return nil
}

type dataResponse struct {
	Data any `json:"data"`
}

// ExpandPath expands the given path to an absolute path.
func (c *client) ExpandPath(path string) string {
	return path
}

func (c *client) IsRoot(ctx context.Context) bool {
	return c.auth.IsRoot(ctx)
}

func (c *client) IsRootTicket(ctx context.Context) bool {
	return c.auth.IsRootTicket(ctx)
}

func (c *client) HTTP() *http.Client {
	return c.conn.httpClient
}

// validateResponseCode ensures that a response is valid.
func validateResponseCode(res *http.Response) error {
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		msg := strings.TrimPrefix(res.Status, fmt.Sprintf("%d ", res.StatusCode))

		errRes := &ErrorResponseBody{}

		err := json.NewDecoder(res.Body).Decode(errRes)
		if err == nil {
			var errList []string

			if errRes.Errors != nil {
				for k, v := range *errRes.Errors {
					errList = append(errList, fmt.Sprintf("%s: %s", k, strings.TrimRight(v, "\n\r")))
				}
			}

			if errRes.Message != nil && *errRes.Message != "" {
				split := slices.Compact(strings.Split(*errRes.Message, "\n"))
				// skip empty lines and the first line, which is a duplicate of the HTTP status message
				split = slices.DeleteFunc(split, func(s string) bool {
					return len(s) == 0 || strings.HasPrefix(s, msg)
				})
				errList = append(errList, split...)
			}

			if len(errList) > 0 {
				msg = fmt.Sprintf("%s (%s)", msg, strings.Join(errList, " - "))
			}
		}

		httpError := &HTTPError{
			Code:    res.StatusCode,
			Message: msg,
		}

		if res.StatusCode == http.StatusNotFound ||
			(res.StatusCode == http.StatusInternalServerError &&
				(strings.Contains(res.Status, "does not exist") ||
					strings.Contains(msg, "does not exist") ||
					strings.Contains(msg, "no such resource") ||
					strings.Contains(msg, "no such ha") ||
					strings.Contains(msg, "No such file or directory"))) {
			return errors.Join(ErrResourceDoesNotExist, httpError)
		}

		if strings.Contains(msg, "already exists") {
			return errors.Join(ErrResourceAlreadyExists, httpError)
		}

		return httpError
	}

	return nil
}

// GetMinTLSVersion returns the minimum TLS version constant for the given string. If the string is empty,
// the default TLS version is returned. For unsupported TLS versions, an error is returned.
func GetMinTLSVersion(version string) (uint16, error) {
	validVersions := map[string]uint16{
		"":    tls.VersionTLS13,
		"1.3": tls.VersionTLS13,
		"1.2": tls.VersionTLS12,
		"1.1": tls.VersionTLS11,
		"1.0": tls.VersionTLS10,
	}

	if val, ok := validVersions[strings.TrimSpace(version)]; ok {
		return val, nil
	}

	valid := slices.Collect(maps.Keys(validVersions))
	sort.Strings(valid)

	return 0, fmt.Errorf("unsupported minimal TLS version %s, must be one of: %s", version, strings.Join(valid, ", "))
}
