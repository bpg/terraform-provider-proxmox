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
	"regexp"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/stretchr/testify/require"

	"github.com/bpg/terraform-provider-proxmox/fwprovider/test"
	"github.com/bpg/terraform-provider-proxmox/proxmox/nodes/storage"
)

const (
	testOCIImage       = "docker.io/library/hello-world:latest"
	testOCIImageAlpine = "docker.io/library/alpine:latest"
)

func TestAccResourceOCIImage(t *testing.T) {
	t.Parallel()

	te := test.InitEnvironment(t)

	updateFileName := fmt.Sprintf("%d-test_update_image.tar", time.Now().UnixMicro())

	refreshStore := test.SafeResourceName("oci-refresh")
	refreshFileName := fmt.Sprintf("%d-test_refresh_image.tar", time.Now().UnixMicro())
	refreshVolume := refreshStore + ":vztmpl/" + refreshFileName

	te.AddTemplateVars(map[string]interface{}{
		"OCIImage":        testOCIImage,
		"UpdateFileName":  updateFileName,
		"RefreshStore":    refreshStore,
		"RefreshFileName": refreshFileName,
	})

	refreshConfig := te.RenderConfig(`
		resource "proxmox_storage_directory" "refresh" {
			id      = "{{.RefreshStore}}"
			path    = "/var/lib/vz"
			nodes   = ["{{.NodeName}}"]
			content = ["vztmpl"]
		}

		resource "proxmox_oci_image" "refresh" {
			node_name    = "{{.NodeName}}"
			datastore_id = proxmox_storage_directory.refresh.id
			reference    = "{{.OCIImage}}"
			file_name    = "{{.RefreshFileName}}"
		}`)

	// a failed step leaves the datastore disabled, and the post-test destroy then fails
	t.Cleanup(func() {
		_, _ = te.ExecuteNodeCommandsContext(context.Background(), []string{ //nolint:errcheck
			"pvesm set " + refreshStore + " --disable 0 --content vztmpl; " +
				"pvesm free " + refreshVolume + "; " +
				"pvesm remove " + refreshStore + "; true",
		})
	})

	tests := []struct {
		name  string
		steps []resource.TestStep
	}{
		{"missing reference", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_oci_image" "test_image" {
					node_name    = "{{.NodeName}}"
					datastore_id = "{{.DatastoreID}}"
					reference    = ""
				}`),
			ExpectError: regexp.MustCompile(`Attribute reference must match OCI image reference regex`),
		}}},
		{"pull OCI image without file_name", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_oci_image" "test_image" {
					node_name          = "{{.NodeName}}"
					datastore_id       = "{{.DatastoreID}}"
					reference          = "{{.OCIImage}}"
					overwrite_unmanaged = true
				}`),
			Check: resource.ComposeTestCheckFunc(
				test.ResourceAttributes("proxmox_oci_image.test_image", map[string]string{
					"id":                  "local:vztmpl/hello-world_latest.tar",
					"node_name":           te.NodeName,
					"datastore_id":        te.DatastoreID,
					"reference":           testOCIImage,
					"file_name":           "hello-world_latest.tar",
					"upload_timeout":      "600",
					"overwrite":           "true",
					"overwrite_unmanaged": "true",
				}),
				test.ResourceAttributesSet("proxmox_oci_image.test_image", []string{
					"size",
				}),
			),
		}}},
		{"pull OCI image with custom file_name", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_oci_image" "test_custom_name" {
					node_name          = "{{.NodeName}}"
					datastore_id       = "{{.DatastoreID}}"
					reference          = "{{.OCIImage}}"
					file_name          = "custom_hello_world.tar"
					overwrite_unmanaged = true
				}`),
			Check: resource.ComposeTestCheckFunc(
				test.ResourceAttributes("proxmox_oci_image.test_custom_name", map[string]string{
					"id":                  "local:vztmpl/custom_hello_world.tar",
					"node_name":           te.NodeName,
					"datastore_id":        te.DatastoreID,
					"reference":           testOCIImage,
					"file_name":           "custom_hello_world.tar",
					"upload_timeout":      "600",
					"overwrite":           "true",
					"overwrite_unmanaged": "true",
				}),
				test.ResourceAttributesSet("proxmox_oci_image.test_custom_name", []string{
					"size",
				}),
			),
		}}},
		{"invalid file_name without .tar extension", []resource.TestStep{{
			Config: te.RenderConfig(`
				resource "proxmox_oci_image" "test_invalid_name" {
					node_name          = "{{.NodeName}}"
					datastore_id       = "{{.DatastoreID}}"
					reference          = "{{.OCIImage}}"
					file_name          = "invalid_name.txt"
				}`),
			ExpectError: regexp.MustCompile(`file name must end with .tar`),
		}}},
		{"pull & update OCI image", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_oci_image" "test_update" {
					node_name          = "{{.NodeName}}"
					datastore_id       = "{{.DatastoreID}}"
					reference          = "{{.OCIImage}}"
					file_name          = "{{.UpdateFileName}}"
					overwrite_unmanaged = true
				}`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_oci_image.test_update", map[string]string{
						"id":             "local:vztmpl/" + updateFileName,
						"node_name":      te.NodeName,
						"datastore_id":   te.DatastoreID,
						"reference":      testOCIImage,
						"file_name":      updateFileName,
						"upload_timeout": "600",
					}),
					test.ResourceAttributesSet("proxmox_oci_image.test_update", []string{
						"size",
					}),
				),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_oci_image" "test_update" {
					node_name          = "{{.NodeName}}"
					datastore_id       = "{{.DatastoreID}}"
					reference          = "{{.OCIImage}}"
					file_name          = "{{.UpdateFileName}}"
					upload_timeout     = 1200
					overwrite_unmanaged = true
				}`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_oci_image.test_update", map[string]string{
						"id":             "local:vztmpl/" + updateFileName,
						"node_name":      te.NodeName,
						"datastore_id":   te.DatastoreID,
						"reference":      testOCIImage,
						"file_name":      updateFileName,
						"upload_timeout": "1200",
					}),
					test.ResourceAttributesSet("proxmox_oci_image.test_update", []string{
						"size",
					}),
				),
			},
		}},
		{"override behavior", []resource.TestStep{{
			Destroy: false,
			PreConfig: func() {
				ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
				defer cancel()

				fileID := "vztmpl/test_override_image.tar"
				_ = te.NodeStorageClient().DeleteDatastoreFile(ctx, fileID).Err() //nolint: errcheck

				// Pull OCI image outside of Terraform
				filenameWithoutTar := "test_override_image"
				err := te.NodeStorageClient().DownloadOCIImageByReference(ctx, &storage.OCIRegistryPullRequestBody{
					Storage:   new(te.DatastoreID),
					FileName:  &filenameWithoutTar,
					Reference: new(testOCIImage),
				})
				require.NoError(t, err)

				t.Cleanup(func() {
					e := te.NodeStorageClient().DeleteDatastoreFile(context.Background(), fileID).Err()
					require.NoError(t, e)
				})
			},
			Config: te.RenderConfig(`
				resource "proxmox_oci_image" "test_override" {
					node_name           = "{{.NodeName}}"
					datastore_id        = "{{.DatastoreID}}"
					reference           = "{{.OCIImage}}"
					file_name           = "test_override_another.tar"
					overwrite_unmanaged = true
					overwrite           = false
				}`),
			Check: resource.ComposeTestCheckFunc(
				test.ResourceAttributes("proxmox_oci_image.test_override", map[string]string{
					"id":                  "local:vztmpl/test_override_another.tar",
					"node_name":           te.NodeName,
					"datastore_id":        te.DatastoreID,
					"reference":           testOCIImage,
					"file_name":           "test_override_another.tar",
					"overwrite":           "false",
					"overwrite_unmanaged": "true",
				}),
				test.ResourceAttributesSet("proxmox_oci_image.test_override", []string{
					"size",
				}),
			),
		}, {
			Destroy: false,
			PreConfig: func() {
				ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
				defer cancel()

				fileID := "vztmpl/test_override_another.tar"

				// Manually pull a different version to simulate external change
				filenameWithoutTar := "test_override_another"
				_ = te.NodeStorageClient().DeleteDatastoreFile(ctx, fileID).Err() //nolint: errcheck

				err := te.NodeStorageClient().DownloadOCIImageByReference(ctx, &storage.OCIRegistryPullRequestBody{
					Storage:   new(te.DatastoreID),
					FileName:  &filenameWithoutTar,
					Reference: new(testOCIImage),
				})
				require.NoError(t, err)
			},
			Config: te.RenderConfig(`
				resource "proxmox_oci_image" "test_override" {
					node_name           = "{{.NodeName}}"
					datastore_id        = "{{.DatastoreID}}"
					reference           = "{{.OCIImage}}"
					file_name           = "test_override_another.tar"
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
				ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
				defer cancel()

				fileID := "vztmpl/test_override_another.tar"

				// Manually pull a different image to simulate external change with different size
				filenameWithoutTar := "test_override_another"
				_ = te.NodeStorageClient().DeleteDatastoreFile(ctx, fileID).Err() //nolint: errcheck

				err := te.NodeStorageClient().DownloadOCIImageByReference(ctx, &storage.OCIRegistryPullRequestBody{
					Storage:   new(te.DatastoreID),
					FileName:  &filenameWithoutTar,
					Reference: new(testOCIImageAlpine),
				})
				require.NoError(t, err)
			},
			Config: te.RenderConfig(`
				resource "proxmox_oci_image" "test_override" {
					node_name           = "{{.NodeName}}"
					datastore_id        = "{{.DatastoreID}}"
					reference           = "{{.OCIImage}}"
					file_name           = "test_override_another.tar"
					overwrite_unmanaged = true
					overwrite           = true
				}`),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("proxmox_oci_image.test_override", plancheck.ResourceActionDestroyBeforeCreate),
				},
			},
		}}},
		{"refresh removes the image only when PVE confirms it is gone", []resource.TestStep{{
			Config: refreshConfig,
		}, {
			// the content list is filtered by the datastore's content types and no longer returns the image
			PreConfig: func() { te.ExecuteNodeCommands([]string{"pvesm set " + refreshStore + " --content snippets"}) },
			Config:    refreshConfig,
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("proxmox_oci_image.refresh", plancheck.ResourceActionNoop),
				},
			},
		}, {
			PreConfig:   func() { te.ExecuteNodeCommands([]string{"pvesm set " + refreshStore + " --disable 1"}) },
			Config:      refreshConfig,
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`Unable to Read OCI Image`),
		}, {
			PreConfig: func() {
				te.ExecuteNodeCommands([]string{"pvesm set " + refreshStore + " --disable 0", "pvesm free " + refreshVolume})
			},
			Config: refreshConfig,
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("proxmox_oci_image.refresh", plancheck.ResourceActionCreate),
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
