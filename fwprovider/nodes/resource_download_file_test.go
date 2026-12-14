//go:build acceptance || all

//testacc:tier=heavy
//testacc:resource=file

/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package nodes_test

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/stretchr/testify/require"

	"github.com/bpg/terraform-provider-proxmox/fwprovider/test"
	"github.com/bpg/terraform-provider-proxmox/proxmox/api"
	"github.com/bpg/terraform-provider-proxmox/proxmox/nodes/storage"
	"github.com/bpg/terraform-provider-proxmox/proxmox/ssh"
	"github.com/bpg/terraform-provider-proxmox/proxmox/types"
	"github.com/bpg/terraform-provider-proxmox/utils"
)

func TestAccResourceDownloadFile(t *testing.T) {
	te := test.InitEnvironment(t)

	fileServer := test.NewTestFileServer(t)
	if fileServer == nil {
		t.Skip("PROXMOX_VE_ACC_TEST_FILE_SERVER_IP not set - skipping download file test")
	}

	content := []byte("asd")
	fakeFileISO := fileServer.AddFile("/fake_file.iso", "fake_file.iso", content)
	fakeFileQCOW2 := fileServer.AddFile("/fake_file.qcow2", "fake_file.qcow2", content)
	checksum := fileServer.GetFileSHA256("/fake_file.iso")

	refreshStore := test.SafeResourceName("dl-refresh")
	refreshFile := refreshStore + ".iso"
	offlineStore := refreshStore + "-off"

	te.AddTemplateVars(map[string]interface{}{
		"FakeFileISO":   fakeFileISO,
		"FakeFileQCOW2": fakeFileQCOW2,
		"Checksum":      checksum,
		"RefreshStore":  refreshStore,
		"RefreshFile":   refreshFile,
	})

	refreshConfig := te.RenderConfig(`
		resource "proxmox_storage_directory" "refresh" {
			id      = "{{.RefreshStore}}"
			path    = "/var/lib/vz"
			nodes   = ["{{.NodeName}}"]
			content = ["iso"]
		}

		resource "proxmox_download_file" "refresh" {
			content_type = "iso"
			node_name    = "{{.NodeName}}"
			datastore_id = proxmox_storage_directory.refresh.id
			url          = "{{.FakeFileISO}}"
			file_name    = "{{.RefreshFile}}"
		}`)

	// contentListRequests lists the datastore's content and returns how many requests pveproxy logged for it
	contentListRequests := func(store, wantErr string) int {
		count := func() int {
			out := te.ExecuteNodeCommands([]string{"grep -c '/storage/" + store + "/content' /var/log/pveproxy/access.log || true"})

			n, err := strconv.Atoi(strings.TrimSpace(out))
			require.NoError(t, err)

			return n
		}

		before := count()

		_, err := te.NodeClient().Storage(store).ListDatastoreFiles(t.Context(), nil)
		require.ErrorContains(t, err, wantErr)

		return count() - before
	}

	tests := []struct {
		name  string
		steps []resource.TestStep
	}{
		{"missing url", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_download_file" "qcow2_image" {
					content_type       = "iso"
					node_name          = "{{.NodeName}}"
					datastore_id       = "{{.DatastoreID}}"
					file_name          = "fake_qcow2_file.img"
					url                =  ""
				  }`),
			ExpectError: regexp.MustCompile(`Attribute url must match HTTP URL regex`),
		}}},
		{"download qcow2 file to iso storage", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_download_file" "qcow2_image" {
					content_type       = "iso"
					node_name          = "{{.NodeName}}"
					datastore_id       = "{{.DatastoreID}}"
					file_name          = "fake_qcow2_file.img"
					url                =  "{{.FakeFileQCOW2}}"
					checksum           = "{{.Checksum}}"
					checksum_algorithm = "sha256"
					overwrite_unmanaged = true
				  }`),
			Check: resource.ComposeTestCheckFunc(
				test.ResourceAttributes("proxmox_download_file.qcow2_image", map[string]string{
					"id":                 "local:iso/fake_qcow2_file.img",
					"content_type":       "iso",
					"node_name":          te.NodeName,
					"datastore_id":       te.DatastoreID,
					"url":                fakeFileQCOW2,
					"file_name":          "fake_qcow2_file.img",
					"upload_timeout":     "600",
					"size":               "3",
					"verify":             "true",
					"checksum":           checksum,
					"checksum_algorithm": "sha256",
				}),
				test.NoResourceAttributesSet("proxmox_download_file.qcow2_image", []string{
					"decompression_algorithm",
				}),
			),
		}}},
		{"download qcow2 file to import storage", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_download_file" "qcow2_image" {
					content_type       = "import"
					node_name          = "{{.NodeName}}"
					datastore_id       = "{{.DatastoreID}}"
					file_name          = "fake_qcow2_file.qcow2"
					url                =  "{{.FakeFileQCOW2}}"
					checksum           = "{{.Checksum}}"
					checksum_algorithm = "sha256"
					overwrite_unmanaged = true
				  }`),
			// the details says "Image is not in qcow2 format", but we can't assert that
			ExpectError: regexp.MustCompile(`Error downloading file from url`),
		}}},
		{"download & update iso file", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_download_file" "iso_image" {
					content_type = "iso"
					node_name    = "{{.NodeName}}"
					datastore_id = "{{.DatastoreID}}"
					url          = "{{.FakeFileISO}}"
					overwrite_unmanaged = true
				  }`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_download_file.iso_image", map[string]string{
						"id":             "local:iso/fake_file.iso",
						"node_name":      te.NodeName,
						"datastore_id":   te.DatastoreID,
						"url":            fakeFileISO,
						"file_name":      "fake_file.iso",
						"upload_timeout": "600",
						"size":           "3",
						"verify":         "true",
					}),
					test.NoResourceAttributesSet("proxmox_download_file.iso_image", []string{
						"checksum",
						"checksum_algorithm",
						"decompression_algorithm",
					}),
				),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_download_file" "iso_image" {
					content_type   = "iso"
					node_name      = "{{.NodeName}}"
					datastore_id   = "{{.DatastoreID}}"
					file_name      = "fake_iso_file.img"
					url            = "{{.FakeFileISO}}"
					upload_timeout = 10000
					overwrite_unmanaged = true
				  }`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_download_file.iso_image", map[string]string{
						"id":             "local:iso/fake_iso_file.img",
						"content_type":   "iso",
						"node_name":      te.NodeName,
						"datastore_id":   te.DatastoreID,
						"url":            fakeFileISO,
						"file_name":      "fake_iso_file.img",
						"upload_timeout": "10000",
						"size":           "3",
						"verify":         "true",
					}),
					test.NoResourceAttributesSet("proxmox_download_file.iso_image", []string{
						"checksum",
						"checksum_algorithm",
						"decompression_algorithm",
					}),
				),
			},
		}},
		{"import existing file", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_download_file" "import_image" {
					content_type        = "iso"
					node_name           = "{{.NodeName}}"
					datastore_id        = "{{.DatastoreID}}"
					file_name           = "fake_import_file.iso"
					url                 = "{{.FakeFileISO}}"
					overwrite_unmanaged = true
				}`),
				Check: test.ResourceAttributes("proxmox_download_file.import_image", map[string]string{
					"id":        "local:iso/fake_import_file.iso",
					"node_name": te.NodeName,
					"size":      "3",
				}),
			},
			{
				ResourceName:      "proxmox_download_file.import_image",
				ImportState:       true,
				ImportStateId:     te.NodeName + "/" + te.DatastoreID + ":iso/fake_import_file.iso",
				ImportStateVerify: false,
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if len(states) != 1 {
						return fmt.Errorf("expected 1 state, got %d", len(states))
					}

					want := map[string]string{
						"id":           "local:iso/fake_import_file.iso",
						"node_name":    te.NodeName,
						"datastore_id": te.DatastoreID,
						"content_type": "iso",
						"file_name":    "fake_import_file.iso",
						"size":         "3",
					}
					for k, v := range want {
						if got := states[0].Attributes[k]; got != v {
							return fmt.Errorf("attribute %q: expected %q, got %q", k, v, got)
						}
					}

					return nil
				},
			},
			{
				ResourceName:  "proxmox_download_file.import_image",
				ImportState:   true,
				ImportStateId: "local:iso/fake_import_file.iso",
				ExpectError:   regexp.MustCompile(`Unexpected Import Identifier`),
			},
		}},
		{"override file", []resource.TestStep{{
			Destroy: false,
			PreConfig: func() {
				ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
				defer cancel()

				_ = te.NodeStorageClient().DeleteDatastoreFile(ctx, "iso/fake_file.iso").Err() //nolint: errcheck

				err := te.NodeStorageClient().DownloadFileByURL(ctx, &storage.DownloadURLPostRequestBody{
					Content:  new("iso"),
					FileName: new("fake_file.iso"),
					Node:     new(te.NodeName),
					Storage:  new(te.DatastoreID),
					URL:      new(fakeFileISO),
					Verify:   new(types.CustomBool(false)),
				})
				require.NoError(t, err)

				t.Cleanup(func() {
					e := te.NodeStorageClient().DeleteDatastoreFile(context.Background(), "iso/fake_file.iso").Err()
					require.NoError(t, e)
				})
			},
			Config: te.RenderConfig(`
				resource "proxmox_download_file" "iso_image3" {
					content_type        = "iso"
					node_name           = "{{.NodeName}}"
					datastore_id        = "{{.DatastoreID}}"
					url 		        = "{{.FakeFileISO}}"
					file_name           = "fake_iso_file3.iso"
					overwrite_unmanaged = true
					overwrite           = false
				  }`),
			Check: resource.ComposeTestCheckFunc(
				test.ResourceAttributes("proxmox_download_file.iso_image3", map[string]string{
					"id":           "local:iso/fake_iso_file3.iso",
					"content_type": "iso",
					"node_name":    te.NodeName,
					"datastore_id": te.DatastoreID,
					"url":          fakeFileISO,
					"file_name":    "fake_iso_file3.iso",
					"size":         "3",
					"verify":       "true",
				}),
				test.NoResourceAttributesSet("proxmox_download_file.iso_image3", []string{
					"checksum",
					"checksum_algorithm",
					"decompression_algorithm",
				}),
			),
		}, {
			Destroy: false,
			PreConfig: func() {
				isoFile := strings.ReplaceAll(createFile(t, "fake_iso_file3.iso", "updated iso").Name(), `\`, `/`)
				uploadIsoFile(t, isoFile)
			},
			Config: te.RenderConfig(`
				resource "proxmox_download_file" "iso_image3" {
					content_type        = "iso"
					node_name           = "{{.NodeName}}"
					datastore_id        = "{{.DatastoreID}}"
					url 		        = "{{.FakeFileISO}}"
					file_name           = "fake_iso_file3.iso"
					overwrite_unmanaged = true
					overwrite           = false
				}`),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectEmptyPlan(),
				},
			},
		}, {
			PreConfig: func() {
				isoFile := strings.ReplaceAll(createFile(t, "fake_iso_file3.iso", "updated iso again").Name(), `\`, `/`)
				uploadIsoFile(t, isoFile)
			},
			Config: te.RenderConfig(`
				resource "proxmox_download_file" "iso_image3" {
					content_type        = "iso"
					node_name           = "{{.NodeName}}"
					datastore_id        = "{{.DatastoreID}}"
					url 		        = "{{.FakeFileISO}}"
					file_name           = "fake_iso_file3.iso"
					overwrite_unmanaged = true
					overwrite           = true
				}`),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("proxmox_download_file.iso_image3", plancheck.ResourceActionDestroyBeforeCreate),
				},
			},
		}}},
		{"refresh keeps the file while its datastore is unavailable", []resource.TestStep{{
			PreConfig: func() {
				// a failed step leaves the datastore disabled: the destroy then fails and leaves it and the file on the node
				t.Cleanup(func() {
					// best effort; after a successful destroy there is nothing left to remove
					_, err := te.ExecuteNodeCommandsContext(context.Background(), []string{
						"rm -f /var/lib/vz/template/iso/" + refreshFile,
						"if grep -q '^nfs: " + offlineStore + "$' /etc/pve/storage.cfg; then pvesm remove " + offlineStore + "; fi",
						"if grep -q '^dir: " + refreshStore + "$' /etc/pve/storage.cfg; then pvesm set " +
							refreshStore + " --disable 0 && pvesm remove " + refreshStore + "; fi",
					})
					if err != nil {
						t.Logf("cleanup: failed to remove datastore %s: %v", refreshStore, err)
					}
				})
			},
			Config: refreshConfig,
		}, {
			// the content list is filtered by the datastore's content types and no longer returns the file
			PreConfig: func() { te.ExecuteNodeCommands([]string{"pvesm set " + refreshStore + " --content snippets"}) },
			Config:    refreshConfig,
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("proxmox_download_file.refresh", plancheck.ResourceActionNoop),
				},
			},
		}, {
			PreConfig: func() {
				te.ExecuteNodeCommands([]string{
					"pvesm set " + refreshStore + " --disable 1",
					// nothing answers NFS on the node itself, so the connection probe fails at once
					"pvesm add nfs " + offlineStore + " --server 127.0.0.1 --export /nonexistent --content iso --disable 1",
					"pvesm set " + offlineStore + " --disable 0",
				})

				require.Equal(t, 1, contentListRequests(refreshStore, "is disabled"))
				require.Equal(t, 3, contentListRequests(offlineStore, "is not online"))

				te.ExecuteNodeCommands([]string{"pvesm remove " + offlineStore})
			},
			Config:      refreshConfig,
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`Unable to Read Download File`),
		}, {
			PreConfig: func() { te.ExecuteNodeCommands([]string{"pvesm set " + refreshStore + " --disable 0"}) },
			Config:    refreshConfig,
			PlanOnly:  true,
		}, {
			// the available datastore no longer lists the file: the next apply downloads it again
			PreConfig: func() {
				err := te.NodeClient().Storage(refreshStore).DeleteDatastoreFile(context.Background(), "iso/"+refreshFile).Err()
				require.NoError(t, err)
			},
			Config: refreshConfig,
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("proxmox_download_file.refresh", plancheck.ResourceActionCreate),
				},
			},
		}}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resource.ParallelTest(t, resource.TestCase{
				ProtoV6ProviderFactories: te.AccProviders,
				Steps:                    tt.steps,
			})
		})
	}
}

func uploadIsoFile(t *testing.T, fileName string) {
	t.Helper()

	endpoint := utils.GetAnyStringEnv("PROXMOX_VE_ENDPOINT")
	u, err := url.ParseRequestURI(endpoint)
	require.NoError(t, err)

	sshAgent := utils.GetAnyBoolEnv("PROXMOX_VE_SSH_AGENT")
	sshUsername := utils.GetAnyStringEnv("PROXMOX_VE_SSH_USERNAME")
	sshPassword := utils.GetAnyStringEnv("PROXMOX_VE_SSH_PASSWORD")
	sshAgentSocket := utils.GetAnyStringEnv("SSH_AUTH_SOCK", "PROXMOX_VE_SSH_AUTH_SOCK")
	sshAgentForwarding := utils.GetAnyBoolEnv("PROXMOX_VE_SSH_AGENT_FORWARDING")
	sshPrivateKey := utils.GetAnyStringEnv("PROXMOX_VE_SSH_PRIVATE_KEY")
	sshPort := utils.GetAnyIntEnv("PROXMOX_VE_ACC_NODE_SSH_PORT")
	sshClient, err := ssh.NewClient(
		sshUsername, sshPassword, sshAgent, sshAgentSocket, sshAgentForwarding, sshPrivateKey,
		"", "", "",
		&nodeResolver{
			node: ssh.ProxmoxNode{
				Address: u.Hostname(),
				Port:    int32(sshPort),
			},
		},
	)
	require.NoError(t, err)

	f, err := os.Open(fileName)
	require.NoError(t, err)

	defer func(f *os.File) {
		_ = f.Close()
	}(f)

	fname := filepath.Base(fileName)
	err = sshClient.NodeStreamUpload(context.Background(), "pve", "/var/lib/vz/template",
		&api.FileUploadRequest{
			ContentType: "iso",
			FileName:    fname,
			File:        f,
		})
	require.NoError(t, err)
}

type nodeResolver struct {
	node ssh.ProxmoxNode
}

func (c *nodeResolver) Resolve(_ context.Context, _ string) (ssh.ProxmoxNode, error) {
	return c.node, nil
}

func createFile(t *testing.T, namePattern string, content string) *os.File {
	t.Helper()

	f, err := os.Create(path.Join(os.TempDir(), namePattern))
	require.NoError(t, err)

	_, err = f.WriteString(content)
	require.NoError(t, err)

	defer func(f *os.File) {
		_ = f.Close()
	}(f)

	t.Cleanup(func() {
		_ = os.Remove(f.Name())
	})

	return f
}
