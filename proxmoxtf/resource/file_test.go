/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package resource

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bpg/terraform-provider-proxmox/proxmoxtf/test"
)

// TestFileInstantiation tests whether the File instance can be instantiated.
func TestFileInstantiation(t *testing.T) {
	t.Parallel()

	s := File()
	if s == nil {
		t.Fatalf("Cannot instantiate File")
	}
}

// TestFileSchema tests the File schema.
func TestFileSchema(t *testing.T) {
	t.Parallel()

	s := File().Schema

	test.AssertRequiredArguments(t, s, []string{
		mkResourceVirtualEnvironmentFileDatastoreID,
		mkResourceVirtualEnvironmentFileNodeName,
	})

	test.AssertOptionalArguments(t, s, []string{
		mkResourceVirtualEnvironmentFileContentType,
		mkResourceVirtualEnvironmentFileSourceFile,
		mkResourceVirtualEnvironmentFileFileMode,
		mkResourceVirtualEnvironmentFileSourceRaw,
		mkResourceVirtualEnvironmentFileTimeoutUpload,
		mkResourceVirtualEnvironmentFileUploadMode,
	})

	test.AssertComputedAttributes(t, s, []string{
		mkResourceVirtualEnvironmentFileFileModificationDate,
		mkResourceVirtualEnvironmentFileFileName,
		mkResourceVirtualEnvironmentFileFileSize,
		mkResourceVirtualEnvironmentFileFileTag,
	})

	test.AssertValueTypes(t, s, map[string]schema.ValueType{
		mkResourceVirtualEnvironmentFileContentType:          schema.TypeString,
		mkResourceVirtualEnvironmentFileDatastoreID:          schema.TypeString,
		mkResourceVirtualEnvironmentFileFileModificationDate: schema.TypeString,
		mkResourceVirtualEnvironmentFileFileName:             schema.TypeString,
		mkResourceVirtualEnvironmentFileFileMode:             schema.TypeString,
		mkResourceVirtualEnvironmentFileFileSize:             schema.TypeInt,
		mkResourceVirtualEnvironmentFileFileTag:              schema.TypeString,
		mkResourceVirtualEnvironmentFileNodeName:             schema.TypeString,
		mkResourceVirtualEnvironmentFileSourceFile:           schema.TypeList,
		mkResourceVirtualEnvironmentFileSourceRaw:            schema.TypeList,
		mkResourceVirtualEnvironmentFileTimeoutUpload:        schema.TypeInt,
		mkResourceVirtualEnvironmentFileUploadMode:           schema.TypeString,
	})

	sourceFileSchema := test.AssertNestedSchemaExistence(t, s, mkResourceVirtualEnvironmentFileSourceFile)

	test.AssertRequiredArguments(t, sourceFileSchema, []string{
		mkResourceVirtualEnvironmentFileSourceFilePath,
	})

	test.AssertOptionalArguments(t, sourceFileSchema, []string{
		mkResourceVirtualEnvironmentFileSourceFileChanged,
		mkResourceVirtualEnvironmentFileSourceFileChecksum,
		mkResourceVirtualEnvironmentFileSourceFileFileName,
		mkResourceVirtualEnvironmentFileSourceFileInsecure,
	})

	test.AssertValueTypes(t, sourceFileSchema, map[string]schema.ValueType{
		mkResourceVirtualEnvironmentFileSourceFileChanged:  schema.TypeBool,
		mkResourceVirtualEnvironmentFileSourceFileChecksum: schema.TypeString,
		mkResourceVirtualEnvironmentFileSourceFileFileName: schema.TypeString,
		mkResourceVirtualEnvironmentFileSourceFileInsecure: schema.TypeBool,
		mkResourceVirtualEnvironmentFileSourceFilePath:     schema.TypeString,
	})

	sourceRawSchema := test.AssertNestedSchemaExistence(t, s, mkResourceVirtualEnvironmentFileSourceRaw)

	test.AssertRequiredArguments(t, sourceRawSchema, []string{
		mkResourceVirtualEnvironmentFileSourceRawData,
		mkResourceVirtualEnvironmentFileSourceRawFileName,
	})

	test.AssertOptionalArguments(t, sourceRawSchema, []string{
		mkResourceVirtualEnvironmentFileSourceRawResize,
	})

	test.AssertValueTypes(t, sourceRawSchema, map[string]schema.ValueType{
		mkResourceVirtualEnvironmentFileSourceRawData:     schema.TypeString,
		mkResourceVirtualEnvironmentFileSourceRawFileName: schema.TypeString,
		mkResourceVirtualEnvironmentFileSourceRawResize:   schema.TypeInt,
	})
}

func Test_fileParseVolumeID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		id      string
		want    fileVolumeID
		wantErr bool
	}{
		{"empty", "", fileVolumeID{}, true},
		{"missing datastore", "iso/file.ido", fileVolumeID{}, true},
		{"missing type", "local:/file.ido", fileVolumeID{}, true},
		{"missing file", "local:iso", fileVolumeID{}, true},
		{"missing file", "local:iso/", fileVolumeID{}, true},
		{"valid iso", "local:iso/file.iso", fileVolumeID{
			datastoreID: "local",
			contentType: "iso",
			fileName:    "file.iso",
		}, false},
		{"valid import", "local:import/file.qcow2", fileVolumeID{
			datastoreID: "local",
			contentType: "import",
			fileName:    "file.qcow2",
		}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := fileParseVolumeID(tt.id)
			if (err != nil) != tt.wantErr {
				t.Errorf("fileParseVolumeID() error = %v, wantErr %v", err, tt.wantErr)
				return
			}

			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("fileParseVolumeID() got = %v, want %v", got, tt.want)
			}
		})
	}
}

func Test_fileParseImportID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		id      string
		node    string
		volID   fileVolumeID
		wantErr bool
	}{
		{"empty", "", "", fileVolumeID{}, true},
		{"missing node", "local:iso/file.iso", "", fileVolumeID{}, true},
		{"missing node 2", "/local:iso/file.iso", "", fileVolumeID{}, true},
		{
			"valid", "pve/local:iso/file.iso",
			"pve",
			fileVolumeID{
				datastoreID: "local",
				contentType: "iso",
				fileName:    "file.iso",
			},
			false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			node, volID, err := fileParseImportID(tt.id)
			if (err != nil) != tt.wantErr {
				t.Errorf("fileParseImportID() error = %v, wantErr %v", err, tt.wantErr)
				return
			}

			if node != tt.node {
				t.Errorf("fileParseImportID() got node = %v, want %v", node, tt.node)
			}

			if !reflect.DeepEqual(volID, tt.volID) {
				t.Errorf("fileParseImportID() got volID = %v, want %v", volID, tt.volID)
			}
		})
	}
}

func Test_fileGetSourceFileName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		raw     map[string]any
		want    string
		wantErr string
	}{
		{
			name: "explicit raw file name",
			raw:  map[string]any{"source_raw": []any{map[string]any{"data": "x", "file_name": "a.yaml"}}},
			want: "a.yaml",
		},
		{
			name: "name derived from a local path",
			raw:  map[string]any{"source_file": []any{map[string]any{"path": "/tmp/dir/b.yaml"}}},
			want: "b.yaml",
		},
		{
			name: "name derived from a URL is percent-decoded",
			raw:  map[string]any{"source_file": []any{map[string]any{"path": "https://host/dir/c%3Bd.yaml"}}},
			want: "c;d.yaml",
		},
		{
			name:    "derived name with whitespace is rejected",
			raw:     map[string]any{"source_file": []any{map[string]any{"path": "https://host/my%20config.yaml"}}},
			wantErr: "whitespace",
		},
		{
			name:    "derived parent directory name is rejected",
			raw:     map[string]any{"source_file": []any{map[string]any{"path": "/tmp/.."}}},
			wantErr: "plain file name",
		},
		{
			name:    "empty raw file name is rejected",
			raw:     map[string]any{"source_raw": []any{map[string]any{"data": "x", "file_name": ""}}},
			wantErr: "plain file name",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			d := schema.TestResourceDataRaw(t, File().Schema, tt.raw)

			got, err := fileGetSourceFileName(d)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("expected error containing %q, got %v", tt.wantErr, err)
				}

				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if *got != tt.want {
				t.Fatalf("expected %q, got %q", tt.want, *got)
			}
		})
	}
}

func Test_fileAttributesChangedSince(t *testing.T) {
	t.Parallel()

	// an empty local file: the size is 0, but the date and the tag are recorded
	empty := fileAttributes{modificationDate: "2026-01-10T12:00:00Z", size: 0, tag: "69623f40-0"}

	tests := []struct {
		name string
		last fileAttributes
		cur  fileAttributes
		want bool
	}{
		{"both missing", fileAttributes{}, fileAttributes{}, false},
		{"nothing recorded", fileAttributes{}, empty, false},
		{"source is gone", empty, fileAttributes{}, false},
		{"unchanged empty local file", empty, empty, false},
		{
			"empty local file gets content",
			empty,
			fileAttributes{modificationDate: "2026-01-10T12:01:00Z", size: 12, tag: "69623f43c-c"},
			true,
		},
		{
			"local file becomes empty",
			fileAttributes{modificationDate: "2026-01-10T12:01:00Z", size: 12, tag: "69623f43c-c"},
			empty,
			true,
		},
		{
			"unchanged URL with Last-Modified only",
			fileAttributes{modificationDate: "2026-01-10T12:00:00Z", size: 12},
			fileAttributes{modificationDate: "2026-01-10T12:00:00Z", size: 12},
			false,
		},
		{
			"changed URL with Last-Modified only",
			fileAttributes{modificationDate: "2026-01-10T12:00:00Z", size: 12},
			fileAttributes{modificationDate: "2026-01-10T13:00:00Z", size: 14},
			true,
		},
		{
			"URL with ETag and Content-Length only",
			fileAttributes{size: 12, tag: "v1"},
			fileAttributes{size: 14, tag: "v2"},
			false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := tt.cur.changedSince(tt.last); got != tt.want {
				t.Errorf("changedSince() got = %v, want %v", got, tt.want)
			}
		})
	}
}

func Test_readFile(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "source")

	err := os.WriteFile(path, nil, 0o600)
	require.NoError(t, err)

	modified := time.Date(2026, time.January, 10, 12, 0, 0, 0, time.UTC)
	require.NoError(t, os.Chtimes(path, modified, modified))

	empty, err := readFile(context.Background(), path)
	require.NoError(t, err)
	assert.Equal(t, fileAttributes{modificationDate: "2026-01-10T12:00:00Z", size: 0, tag: "69623f40-0"}, empty)

	err = os.WriteFile(path, []byte("#cloud-config\n"), 0o600)
	require.NoError(t, err)
	require.NoError(t, os.Chtimes(path, modified.Add(time.Minute), modified.Add(time.Minute)))

	filled, err := readFile(context.Background(), path)
	require.NoError(t, err)
	assert.True(t, filled.changedSince(empty), "an empty local file that got content is a change")

	err = os.WriteFile(path, nil, 0o600)
	require.NoError(t, err)
	require.NoError(t, os.Chtimes(path, modified.Add(2*time.Minute), modified.Add(2*time.Minute)))

	cleared, err := readFile(context.Background(), path)
	require.NoError(t, err)
	assert.True(t, cleared.changedSince(filled), "a local file that became empty is a change")

	missing, err := readFile(context.Background(), filepath.Join(t.TempDir(), "missing"))
	require.NoError(t, err)
	assert.False(t, missing.changedSince(cleared), "a local file that is gone is not a change")
}

func Test_readURL(t *testing.T) {
	t.Parallel()

	var (
		mu           sync.Mutex
		lastModified = "Sat, 10 Jan 2026 12:00:00 GMT"
		etag         = ""
		content      = "#cloud-config\n"
	)

	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()

		if lastModified != "" {
			w.Header().Set("Last-Modified", lastModified)
		}

		if etag != "" {
			w.Header().Set("ETag", etag)
		}

		http.ServeContent(w, r, "cloud-config.yaml", time.Time{}, strings.NewReader(content))
	}))
	t.Cleanup(source.Close)

	read := func() fileAttributes {
		t.Helper()

		attrs, err := readURL(source.Client())(context.Background(), source.URL)
		require.NoError(t, err)

		return attrs
	}

	update := func(date, tag, body string) {
		t.Helper()

		mu.Lock()
		defer mu.Unlock()

		lastModified, etag, content = date, tag, body
	}

	withLastModified := read()
	assert.Equal(t, fileAttributes{modificationDate: "2026-01-10T12:00:00Z", size: int64(len(content)), tag: ""}, withLastModified)

	update("Sat, 10 Jan 2026 13:00:00 GMT", "", "#cloud-config\nhostname: updated\n")

	changed := read()
	assert.True(t, changed.changedSince(withLastModified), "a URL with Last-Modified only is compared")

	update("", `"v1"`, "#cloud-config\nhostname: updated\n")

	tagOnly := read()
	assert.Equal(t, fileAttributes{modificationDate: "", size: int64(len(content)), tag: "v1"}, tagOnly)
	assert.False(t, tagOnly.changedSince(changed), "a URL without Last-Modified is not compared")
}
