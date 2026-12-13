/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package resource

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bpg/terraform-provider-proxmox/proxmox/api"
	"github.com/bpg/terraform-provider-proxmox/proxmox/cluster"
	"github.com/bpg/terraform-provider-proxmox/proxmox/ssh"
	"github.com/bpg/terraform-provider-proxmox/proxmoxtf"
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

type stubSSHClient struct {
	ssh.Client
}

const (
	testFileVolID       = "local:snippets/snippet.yaml"
	testFileContentType = "snippets"
)

func newTestFileReadConfig(t *testing.T) proxmoxtf.ProviderConfiguration {
	t.Helper()

	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodGet, r.Method)
		w.Header().Set("Content-Type", "application/json")

		switch r.URL.Path {
		case "/api2/json/nodes":
			_, err := fmt.Fprint(w, `{"data":[{"node":"pve","status":"online"}]}`)
			assert.NoError(t, err)
		case "/api2/json/nodes/pve/storage/local/content":
			_, err := fmt.Fprintf(w, `{"data":[{"volid":%q,"content":%q}]}`, testFileVolID, testFileContentType)
			assert.NoError(t, err)
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)

	conn, err := api.NewConnection(server.URL, true, "", nil)
	require.NoError(t, err)

	creds, err := api.NewCredentials("", "", "", "user@pve!token=abcd", "", "")
	require.NoError(t, err)

	apiClient, err := api.NewClient(creds, conn)
	require.NoError(t, err)

	cfg, err := proxmoxtf.NewProviderConfiguration(apiClient, stubSSHClient{}, t.TempDir(), cluster.IDGeneratorConfig{})
	require.NoError(t, err)

	return cfg
}

func newTestFileResourceData(t *testing.T, sourcePath string) *schema.ResourceData {
	t.Helper()

	d := schema.TestResourceDataRaw(t, File().Schema, map[string]any{
		mkResourceVirtualEnvironmentFileContentType: testFileContentType,
		mkResourceVirtualEnvironmentFileDatastoreID: "local",
		mkResourceVirtualEnvironmentFileNodeName:    "pve",
		mkResourceVirtualEnvironmentFileSourceFile: []any{
			map[string]any{
				mkResourceVirtualEnvironmentFileSourceFilePath:    sourcePath,
				mkResourceVirtualEnvironmentFileSourceFileChanged: false,
			},
		},
	})
	d.SetId(testFileVolID)

	return d
}

func TestFileReadSourceFileChanged(t *testing.T) {
	t.Parallel()

	diffForPath := func(t *testing.T, d *schema.ResourceData, srcPath string, cfg proxmoxtf.ProviderConfiguration) *terraform.InstanceDiff {
		t.Helper()

		diff, err := File().Diff(t.Context(), d.State(), terraform.NewResourceConfigRaw(map[string]any{
			mkResourceVirtualEnvironmentFileContentType: testFileContentType,
			mkResourceVirtualEnvironmentFileDatastoreID: "local",
			mkResourceVirtualEnvironmentFileNodeName:    "pve",
			mkResourceVirtualEnvironmentFileSourceFile: []any{
				map[string]any{
					mkResourceVirtualEnvironmentFileSourceFilePath: srcPath,
				},
			},
		}), cfg)
		require.NoError(t, err)

		return diff
	}

	t.Run("detects local file modification and triggers replacement diff", func(t *testing.T) {
		t.Parallel()

		cfg := newTestFileReadConfig(t)
		srcPath := filepath.Join(t.TempDir(), "snippet.yaml")
		initialTime := time.Date(2026, time.January, 10, 12, 0, 0, 0, time.UTC)

		require.NoError(t, os.WriteFile(srcPath, []byte("initial"), 0o600))
		require.NoError(t, os.Chtimes(srcPath, initialTime, initialTime))

		d := newTestFileResourceData(t, srcPath)

		// Initial read after create populates baseline metadata with changed=false.
		diags := fileRead(t.Context(), d, cfg)
		require.Falsef(t, diags.HasError(), "unexpected diagnostics: %v", diags)
		assert.False(t, d.Get("source_file.0.changed").(bool))
		assert.Equal(t, initialTime.Format(time.RFC3339), d.Get(mkResourceVirtualEnvironmentFileFileModificationDate))
		assert.Equal(t, len("initial"), d.Get(mkResourceVirtualEnvironmentFileFileSize))

		initialTag := d.Get(mkResourceVirtualEnvironmentFileFileTag).(string)
		assert.NotEmpty(t, initialTag)

		// Unchanged file keeps changed=false on a fresh ResourceData hydrated from state.
		d = File().Data(d.State())
		diags = fileRead(t.Context(), d, cfg)
		require.Falsef(t, diags.HasError(), "unexpected diagnostics: %v", diags)
		assert.False(t, d.Get("source_file.0.changed").(bool))
		assert.True(t, diffForPath(t, d, srcPath, cfg).Empty(), "expected no diff when local file is unchanged")

		// Modifying the local file sets changed=true and preserves baseline metadata across refreshes.
		updatedTime := initialTime.Add(5 * time.Minute)

		require.NoError(t, os.WriteFile(srcPath, []byte("updated content"), 0o600))
		require.NoError(t, os.Chtimes(srcPath, updatedTime, updatedTime))

		d = File().Data(d.State())
		diags = fileRead(t.Context(), d, cfg)
		require.Falsef(t, diags.HasError(), "unexpected diagnostics: %v", diags)
		assert.True(t, d.Get("source_file.0.changed").(bool))
		assert.Equal(t, initialTime.Format(time.RFC3339), d.Get(mkResourceVirtualEnvironmentFileFileModificationDate))
		assert.Equal(t, len("initial"), d.Get(mkResourceVirtualEnvironmentFileFileSize))
		assert.Equal(t, initialTag, d.Get(mkResourceVirtualEnvironmentFileFileTag))

		// Repeated refresh remains idempotent (changed stays true until recreate).
		d = File().Data(d.State())
		diags = fileRead(t.Context(), d, cfg)
		require.Falsef(t, diags.HasError(), "unexpected diagnostics: %v", diags)
		assert.True(t, d.Get("source_file.0.changed").(bool))

		// Verify Terraform SDKv2 plans a replacement driven by source_file.0.changed.
		diff := diffForPath(t, d, srcPath, cfg)
		require.NotNil(t, diff)
		assert.True(t, diff.RequiresNew(), "expected changed source_file to force resource replacement")

		changedAttrDiff, ok := diff.Attributes["source_file.0.changed"]
		require.True(t, ok, "expected diff on source_file.0.changed")
		assert.True(t, changedAttrDiff.RequiresNew)

		// Reverting the local file back to baseline clears changed back to false with an empty diff.
		require.NoError(t, os.WriteFile(srcPath, []byte("initial"), 0o600))
		require.NoError(t, os.Chtimes(srcPath, initialTime, initialTime))

		d = File().Data(d.State())
		diags = fileRead(t.Context(), d, cfg)
		require.Falsef(t, diags.HasError(), "unexpected diagnostics: %v", diags)
		assert.False(t, d.Get("source_file.0.changed").(bool))
		assert.True(t, diffForPath(t, d, srcPath, cfg).Empty(), "expected no diff after reverting local file")
	})

	t.Run("detects modification of empty local file", func(t *testing.T) {
		t.Parallel()

		cfg := newTestFileReadConfig(t)
		srcPath := filepath.Join(t.TempDir(), "snippet.yaml")
		initialTime := time.Date(2026, time.January, 10, 12, 0, 0, 0, time.UTC)

		require.NoError(t, os.WriteFile(srcPath, nil, 0o600))
		require.NoError(t, os.Chtimes(srcPath, initialTime, initialTime))

		d := newTestFileResourceData(t, srcPath)

		diags := fileRead(t.Context(), d, cfg)
		require.Falsef(t, diags.HasError(), "unexpected diagnostics: %v", diags)
		assert.False(t, d.Get("source_file.0.changed").(bool))
		assert.Equal(t, 0, d.Get(mkResourceVirtualEnvironmentFileFileSize))

		updatedTime := initialTime.Add(time.Minute)

		require.NoError(t, os.WriteFile(srcPath, []byte("non-empty"), 0o600))
		require.NoError(t, os.Chtimes(srcPath, updatedTime, updatedTime))

		d = File().Data(d.State())
		diags = fileRead(t.Context(), d, cfg)
		require.Falsef(t, diags.HasError(), "unexpected diagnostics: %v", diags)
		assert.True(t, d.Get("source_file.0.changed").(bool))
	})

	t.Run("does not mark deleted local file as changed and preserves baseline", func(t *testing.T) {
		t.Parallel()

		cfg := newTestFileReadConfig(t)
		srcPath := filepath.Join(t.TempDir(), "snippet.yaml")
		initialTime := time.Date(2026, time.January, 10, 12, 0, 0, 0, time.UTC)

		require.NoError(t, os.WriteFile(srcPath, []byte("initial"), 0o600))
		require.NoError(t, os.Chtimes(srcPath, initialTime, initialTime))

		d := newTestFileResourceData(t, srcPath)

		diags := fileRead(t.Context(), d, cfg)
		require.Falsef(t, diags.HasError(), "unexpected diagnostics: %v", diags)
		assert.False(t, d.Get("source_file.0.changed").(bool))

		initialTag := d.Get(mkResourceVirtualEnvironmentFileFileTag).(string)

		require.NoError(t, os.Remove(srcPath))

		d = File().Data(d.State())
		diags = fileRead(t.Context(), d, cfg)
		require.Falsef(t, diags.HasError(), "unexpected diagnostics: %v", diags)
		assert.False(t, d.Get("source_file.0.changed").(bool))
		assert.Equal(t, initialTime.Format(time.RFC3339), d.Get(mkResourceVirtualEnvironmentFileFileModificationDate))
		assert.Equal(t, len("initial"), d.Get(mkResourceVirtualEnvironmentFileFileSize))
		assert.Equal(t, initialTag, d.Get(mkResourceVirtualEnvironmentFileFileTag))
	})

	t.Run("detects remote URL change with ETag only", func(t *testing.T) {
		t.Parallel()

		cfg := newTestFileReadConfig(t)

		var etag atomic.Pointer[string]

		v1 := `"v1"`
		v2 := `"v2"`

		etag.Store(&v1)

		urlServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, http.MethodHead, r.Method)
			w.Header().Set("ETag", *etag.Load())
			w.WriteHeader(http.StatusOK)
		}))
		t.Cleanup(urlServer.Close)

		srcURL := urlServer.URL + "/snippet.yaml"
		d := newTestFileResourceData(t, srcURL)

		diags := fileRead(t.Context(), d, cfg)
		require.Falsef(t, diags.HasError(), "unexpected diagnostics: %v", diags)
		assert.False(t, d.Get("source_file.0.changed").(bool))
		assert.Equal(t, "v1", d.Get(mkResourceVirtualEnvironmentFileFileTag))

		// Unchanged remote ETag keeps changed=false.
		d = File().Data(d.State())
		diags = fileRead(t.Context(), d, cfg)
		require.Falsef(t, diags.HasError(), "unexpected diagnostics: %v", diags)
		assert.False(t, d.Get("source_file.0.changed").(bool))

		// Updated remote ETag marks changed=true, preserves baseline tag, and forces replacement.
		etag.Store(&v2)

		d = File().Data(d.State())
		diags = fileRead(t.Context(), d, cfg)
		require.Falsef(t, diags.HasError(), "unexpected diagnostics: %v", diags)
		assert.True(t, d.Get("source_file.0.changed").(bool))
		assert.Equal(t, "v1", d.Get(mkResourceVirtualEnvironmentFileFileTag))
		assert.True(t, diffForPath(t, d, srcURL, cfg).RequiresNew())
	})

	t.Run("preserves baseline metadata when reading source fails", func(t *testing.T) {
		t.Parallel()

		cfg := newTestFileReadConfig(t)

		urlServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, http.MethodHead, r.Method)
			w.Header().Set("ETag", `"v1"`)
			w.WriteHeader(http.StatusOK)
		}))

		d := newTestFileResourceData(t, urlServer.URL+"/snippet.yaml")

		diags := fileRead(t.Context(), d, cfg)
		require.Falsef(t, diags.HasError(), "unexpected diagnostics: %v", diags)
		assert.False(t, d.Get("source_file.0.changed").(bool))
		assert.Equal(t, "v1", d.Get(mkResourceVirtualEnvironmentFileFileTag))

		urlServer.Close()

		d = File().Data(d.State())
		diags = fileRead(t.Context(), d, cfg)
		require.True(t, diags.HasError(), "expected error diagnostic when HEAD request fails")
		assert.False(t, d.Get("source_file.0.changed").(bool))
		assert.Equal(t, "v1", d.Get(mkResourceVirtualEnvironmentFileFileTag))
	})
}
