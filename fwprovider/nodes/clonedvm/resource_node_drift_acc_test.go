//go:build acceptance || all

//testacc:tier=heavy
//testacc:resource=vm

/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package clonedvm_test

import (
	"context"
	"math/rand"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/stretchr/testify/require"

	"github.com/bpg/terraform-provider-proxmox/fwprovider/test"
	"github.com/bpg/terraform-provider-proxmox/proxmox/nodes/vms"
	proxmoxtypes "github.com/bpg/terraform-provider-proxmox/proxmox/types"
)

// migrateVMOutOfBand moves a stopped VM with the API directly, simulating an HA rebalance.
func migrateVMOutOfBand(t *testing.T, te *test.Environment, vmID int, targetNode string) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	body := &vms.MigrateRequestBody{
		TargetNode:     targetNode,
		WithLocalDisks: proxmoxtypes.CustomBool(true).Pointer(),
	}

	err := te.NodeClient().VM(vmID).MigrateVM(ctx, body).Err()
	require.NoError(t, err, "out-of-band migration to %s must succeed", targetNode)
}

const clonedVMNodeDrift = `
	resource "proxmox_cloned_vm" "drift" {
		id        = {{.ClonedVMID}}
		node_name = "{{.NodeName}}"
		name      = "fwk-cloned-drift"
		started   = false

		clone = {
			source_vm_id = proxmox_virtual_environment_vm.template_vm.vm_id
			full         = true
		}
`

func TestAccResourceClonedVMNodeDrift(t *testing.T) {
	if test.InitEnvironment(t).Node2Name == "" {
		t.Skip("PROXMOX_VE_ACC_NODE_2_NAME must be set")
	}

	imageFileID := test.InitEnvironment(t).DownloadCloudImage()

	// With node_name ignored, a VM moved by HA keeps being managed instead of being planned for creation.
	t.Run("IgnoredNodeChangeKeepsManaging", func(t *testing.T) {
		te := test.InitEnvironment(t)
		vmID := 100000 + rand.Intn(99999)
		te.AddTemplateVars(map[string]any{"ImageFileID": imageFileID, "ClonedVMID": vmID})

		config := te.RenderConfig(templateWithOneNet + clonedVMNodeDrift + `
		lifecycle {
			ignore_changes = [node_name]
		}
	}`)

		resource.Test(t, resource.TestCase{
			ProtoV6ProviderFactories: te.AccProviders,
			Steps: []resource.TestStep{
				{
					Config: config,
				},
				{
					PreConfig: func() {
						migrateVMOutOfBand(t, te, vmID, te.Node2Name)
					},
					Config:             config,
					PlanOnly:           true,
					ExpectNonEmptyPlan: false,
				},
				{
					Config: config,
					Check:  resource.TestCheckResourceAttr("proxmox_cloned_vm.drift", "node_name", te.Node2Name),
				},
			},
		})
	})

	// Without ignore_changes, a moved VM is replaced on the declared node, not planned as a bare create
	// that collides on the VM ID.
	t.Run("DeclaredNodeReplaces", func(t *testing.T) {
		te := test.InitEnvironment(t)
		vmID := 100000 + rand.Intn(99999)
		te.AddTemplateVars(map[string]any{"ImageFileID": imageFileID, "ClonedVMID": vmID})

		config := te.RenderConfig(templateWithOneNet + clonedVMNodeDrift + `
	}`)

		resource.Test(t, resource.TestCase{
			ProtoV6ProviderFactories: te.AccProviders,
			Steps: []resource.TestStep{
				{
					Config: config,
				},
				{
					PreConfig: func() {
						migrateVMOutOfBand(t, te, vmID, te.Node2Name)
					},
					Config: config,
					ConfigPlanChecks: resource.ConfigPlanChecks{
						PreApply: []plancheck.PlanCheck{
							plancheck.ExpectResourceAction("proxmox_cloned_vm.drift", plancheck.ResourceActionDestroyBeforeCreate),
						},
					},
					Check: resource.TestCheckResourceAttr("proxmox_cloned_vm.drift", "node_name", te.NodeName),
				},
			},
		})
	})
}
