/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package api

import (
	"bytes"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io"
	"os"
)

// Limit reads to regular files and keep certificate data out of diagnostics.
func apiRoots(file string, insecure bool) (*x509.CertPool, error) {
	if file == "" {
		return nil, nil //nolint:nilnil // tls.Config.RootCAs uses nil to select system trust.
	}

	if insecure {
		return nil, errors.New("ca_file requires TLS verification. Disable insecure mode")
	}

	const limit = 4 << 20

	info, err := os.Stat(file)
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("ca_file must point to a readable PEM file of at most 4 MiB")
	}

	f, err := os.Open(file)
	if err != nil {
		return nil, errors.New("cannot open ca_file")
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(data) > limit {
		return nil, errors.New("cannot read ca_file within the 4 MiB limit")
	}

	return parseAPIRoots(data)
}

func parseAPIRoots(data []byte) (*x509.CertPool, error) {
	pool := x509.NewCertPool()
	invalid := errors.New("ca_file must contain only trusted PEM certificates")

	data = bytes.TrimSpace(data)
	if len(data) == 0 {
		return nil, invalid
	}

	for len(data) > 0 {
		block, rest := pem.Decode(data)
		if block == nil || block.Type != "CERTIFICATE" || len(block.Headers) > 0 ||
			!bytes.HasPrefix(data, []byte("-----BEGIN CERTIFICATE-----")) ||
			bytes.Count(data[:len(data)-len(rest)], []byte("-----BEGIN ")) != 1 {
			return nil, invalid
		}

		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, invalid
		}

		pool.AddCert(cert)

		data = bytes.TrimSpace(rest)
	}

	return pool, nil
}
