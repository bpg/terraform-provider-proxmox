/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package api

import (
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPrivateAPITrust(t *testing.T) {
	t.Parallel()

	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	path := filepath.Join(t.TempDir(), "roots.pem")
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	require.NoError(t, os.WriteFile(path, cert, 0o600))

	call := func(file string) error {
		conn, err := NewConnectionWithCA(server.URL, false, "", nil, file)
		require.NoError(t, err)
		c, err := NewClient(Credentials{TokenCredentials: &TokenCredentials{APIToken: "user@pve!tok=secret"}}, conn)
		require.NoError(t, err)

		return c.DoRequest(t.Context(), http.MethodGet, "version", nil, nil)
	}

	require.NoError(t, call(path))
	require.Error(t, call(""), "a second connection must not inherit trust")

	_, err := NewConnectionWithCA(server.URL, true, "", nil, path)
	require.Error(t, err)

	for _, bad := range []string{"", "garbage", "-----BEGIN CERTIFICATE-----\nwrong\n" + string(cert), string(cert) + "unrelated data"} {
		require.NoError(t, os.WriteFile(path, []byte(bad), 0o600))

		_, err = NewConnectionWithCA(server.URL, false, "", nil, path)
		require.ErrorContains(t, err, "only trusted PEM certificates")
	}

	_, err = NewConnectionWithCA(server.URL, false, "", nil, t.TempDir())
	require.Error(t, err)
}
