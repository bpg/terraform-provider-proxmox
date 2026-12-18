//go:build acceptance || all

//testacc:tier=medium
//testacc:resource=vm

/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package test

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/stretchr/testify/require"

	"github.com/bpg/terraform-provider-proxmox/proxmox/cluster"
	"github.com/bpg/terraform-provider-proxmox/proxmox/nodes"
	"github.com/bpg/terraform-provider-proxmox/proxmox/nodes/vms"
	"github.com/bpg/terraform-provider-proxmox/proxmox/types"
	"github.com/bpg/terraform-provider-proxmox/utils"
)

func TestAccResourceVMAdoptMatchingClone(t *testing.T) {
	t.Parallel()

	if utils.GetAnyStringEnv("TF_ACC") == "" {
		t.Skip("Acceptance tests are disabled")
	}

	tests := []struct {
		name                string
		adopt               bool
		matching            bool
		locked              bool
		shouldRecover       bool
		failAfterRecovery   bool
		existingOnOtherNode bool
		desiredOnOtherNode  bool
		requiresMigration   bool
	}{
		{name: "matching description", adopt: true, matching: true, shouldRecover: true},
		{name: "disabled", matching: true},
		{name: "different description", adopt: true},
		{name: "locked", adopt: true, matching: true, locked: true},
		{name: "failed create keeps adopted VM", adopt: true, matching: true, failAfterRecovery: true},
		{name: "wrong node", adopt: true, matching: true, existingOnOtherNode: true},
		{name: "matching clone on target node", adopt: true, matching: true, existingOnOtherNode: true, desiredOnOtherNode: true, shouldRecover: true},
		{name: "recover before migration", adopt: true, matching: true, desiredOnOtherNode: true, requiresMigration: true, shouldRecover: true},
		{name: "recover after migration", adopt: true, matching: true, existingOnOtherNode: true, desiredOnOtherNode: true, requiresMigration: true, shouldRecover: true},
	}

	const config = `
resource "proxmox_virtual_environment_vm" "test" {
  node_name   = "{{.TargetNode}}"
  vm_id       = {{.ExistingVMID}}
  description = "{{.Description}}"
  started     = false
  clone {
    vm_id                         = {{.SourceVMID}}
    node_name                     = "{{.NodeName}}"
    full                          = true
    adopt_on_matching_description = {{.Adopt}}
    {{.AdditionalCloneConfig}}
  }
  {{.AdditionalConfig}}
}`

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			te := InitEnvironment(t)
			if (tt.existingOnOtherNode || tt.desiredOnOtherNode) && te.Node2Name == "" {
				t.Skip("Second node is not available")
			}

			existingNode, desiredNode := te.NodeName, te.NodeName
			if tt.existingOnOtherNode {
				existingNode = te.Node2Name
			}

			if tt.desiredOnOtherNode {
				desiredNode = te.Node2Name
			}

			ctx := context.Background()
			gen := cluster.NewIDGenerator(te.ClusterClient(), cluster.IDGeneratorConfig{RandomIDs: true})

			sourceID, err := gen.NextID(ctx)
			require.NoError(t, err)

			sourceBody := &vms.CreateRequestBody{VMID: sourceID, CPUCores: new(int64(1))}
			additionalCloneConfig := ""

			if tt.requiresMigration {
				for _, node := range []string{te.NodeName, te.Node2Name} {
					storage, err := (&nodes.Client{Client: te.Client(), NodeName: node}).Storage("local-lvm").GetDatastoreStatus(ctx)
					if err != nil || storage.Shared == nil || *storage.Shared {
						t.Skip("Non-shared local-lvm storage is required on both nodes")
					}
				}

				sourceBody.AddCustomStorageDevice("scsi0", vms.CustomStorageDevice{FileVolume: "local-lvm:1"})

				additionalCloneConfig = `datastore_id = "local-lvm"`
			}

			require.NoError(t, te.NodeClient().VM(0).CreateVM(ctx, sourceBody).Err())
			t.Cleanup(func() {
				require.NoError(t, te.NodeClient().VM(sourceID).DeleteVM(ctx, true, true).Err())
			})

			targetID, err := gen.NextID(ctx)
			require.NoError(t, err)

			description := uuid.NewString()

			existingDescription := description
			if !tt.matching {
				existingDescription = uuid.NewString()
			}

			// Create the clone outside Terraform, leaving its VMID absent from state.
			full := types.CustomBool(true)

			cloneBody := &vms.CloneRequestBody{
				VMIDNew: targetID, Description: &existingDescription, FullCopy: &full,
			}
			if existingNode != te.NodeName && !tt.requiresMigration {
				cloneBody.TargetNodeName = &existingNode
			}

			require.NoError(t, te.NodeClient().VM(sourceID).CloneVM(ctx, 1, cloneBody).Err())
			target := (&nodes.Client{Client: te.Client(), NodeName: existingNode}).VM(targetID)
			desiredTarget := (&nodes.Client{Client: te.Client(), NodeName: desiredNode}).VM(targetID)

			t.Cleanup(func() {
				// A migration can leave the test clone on either node.
				for _, node := range []string{te.NodeName, existingNode, desiredNode} {
					candidate := (&nodes.Client{Client: te.Client(), NodeName: node}).VM(targetID)

					current, err := candidate.GetVM(ctx)
					if err != nil || current.Description == nil || *current.Description != existingDescription {
						continue
					}

					if tt.locked {
						skipLock := types.CustomBool(true)
						require.NoError(t, candidate.UpdateVM(ctx, &vms.UpdateRequestBody{Delete: []string{"lock"}, SkipLock: &skipLock}))
					}

					require.NoError(t, candidate.DeleteVM(ctx, true, true).Err())

					break
				}
			})

			if tt.requiresMigration && tt.existingOnOtherNode {
				sourceClone := te.NodeClient().VM(targetID)
				require.NoError(t, sourceClone.WaitForVMConfigUnlock(ctx, true))

				withLocalDisks := types.CustomBool(true)
				storage := "local-lvm"
				require.NoError(t, sourceClone.MigrateVM(ctx, &vms.MigrateRequestBody{
					TargetNode: existingNode, WithLocalDisks: &withLocalDisks, TargetStorage: &storage,
				}).Err())
			}

			require.NoError(t, target.WaitForVMConfigUnlock(ctx, true))

			if tt.locked {
				lock := "backup"
				require.NoError(t, target.UpdateVM(ctx, &vms.UpdateRequestBody{Lock: &lock}))
			}

			before, err := target.GetVM(ctx)
			require.NoError(t, err)

			additionalConfig := ""
			if tt.failAfterRecovery {
				// The clone has already been recovered before its disks are configured.
				additionalConfig = `cpu {
    cores = 2
  }
  disk {
    datastore_id = "nonexistent-clone-storage"
    interface    = "scsi0"
    size         = 1
  }`
			}

			te.AddTemplateVars(map[string]any{
				"SourceVMID": sourceID, "ExistingVMID": targetID,
				"Description": description, "Adopt": tt.adopt,
				"AdditionalConfig":      additionalConfig,
				"AdditionalCloneConfig": additionalCloneConfig,
				"TargetNode":            desiredNode,
			})
			step := resource.TestStep{Config: te.RenderConfig(config)}

			switch {
			case tt.shouldRecover:
				step.Check = resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("proxmox_virtual_environment_vm.test", "vm_id", strconv.Itoa(targetID)),
					func(_ *terraform.State) error {
						after, err := desiredTarget.GetVM(ctx)
						if err != nil {
							return err
						}

						if after.Description == nil || *after.Description != description {
							return fmt.Errorf("recovered VM %d has a different description", targetID)
						}

						if before.VMGenerationID != nil && (after.VMGenerationID == nil || *before.VMGenerationID != *after.VMGenerationID) {
							return fmt.Errorf("VM %d was recreated instead of recovered", targetID)
						}

						return nil
					},
				)
			case tt.failAfterRecovery:
				step.ExpectError = regexp.MustCompile(`(?s)disk update fails:.*nonexistent-clone-storage`)

				t.Cleanup(func() {
					after, err := target.GetVM(ctx)
					require.NoError(t, err, "a failed create must keep the recovered VM")
					require.Equal(t, before.Description, after.Description)
					require.Equal(t, before.VMGenerationID, after.VMGenerationID)
					require.NotNil(t, after.CPUCores)
					require.EqualValues(t, 2, *after.CPUCores, "VM configuration must have changed before the disk error")
				})
			default:
				step.ExpectError = existingIDError

				t.Cleanup(func() {
					after, err := target.GetVM(ctx)
					require.NoError(t, err, "refused clone must remain on PVE")
					require.Equal(t, before, after, "refused clone must remain unchanged")
				})
			}

			resource.ParallelTest(t, resource.TestCase{
				ProtoV6ProviderFactories: te.AccProviders,
				Steps:                    []resource.TestStep{step},
			})
		})
	}
}
