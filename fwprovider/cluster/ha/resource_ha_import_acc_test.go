//go:build acceptance || all

//testacc:tier=medium
//testacc:resource=ha

/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package ha_test

import (
	"fmt"
	"math/rand"
	"regexp"
	"testing"

	goversion "github.com/hashicorp/go-version"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/stretchr/testify/require"

	"github.com/bpg/terraform-provider-proxmox/fwprovider/test"
	"github.com/bpg/terraform-provider-proxmox/proxmox/version"
)

// TestAccResourceHAImportNonExistent verifies that importing an HA resource, group or rule the cluster does not
// have reports it as non-existent, so Terraform says "Cannot import non-existent remote object".
func TestAccResourceHAImportNonExistent(t *testing.T) {
	te := test.InitEnvironment(t)

	skipIfNoHA(t, te)

	pveVersion, err := (&version.Client{Client: te.Client()}).Version(t.Context())
	require.NoError(t, err)

	// PVE 9 replaced HA groups with HA rules and the groups API no longer exists.
	hasHAGroups := pveVersion.Version.LessThan(goversion.Must(goversion.NewVersion("9.0.0")))

	vmID := 100000 + rand.Intn(99999)
	groupID := fmt.Sprintf("test-missing-group-%d", vmID)
	ruleID := fmt.Sprintf("test-missing-rule-%d", vmID)

	te.AddTemplateVars(map[string]any{
		"TestVMID": vmID,
		"GroupID":  groupID,
		"RuleID":   ruleID,
	})

	tests := []struct {
		name   string
		config string
		addr   string
		id     string
	}{
		{
			name: "haresource",
			config: te.RenderConfig(`
				resource "proxmox_haresource" "test" {
					resource_id = "vm:{{.TestVMID}}"
					state       = "stopped"
				}
			`),
			addr: "proxmox_haresource.test",
			id:   fmt.Sprintf("vm:%d", vmID),
		},
		{
			name: "hagroup",
			config: te.RenderConfig(`
				resource "proxmox_hagroup" "test" {
					group = "{{.GroupID}}"
					nodes = {
						"{{.NodeName}}" = 1
					}
				}
			`),
			addr: "proxmox_hagroup.test",
			id:   groupID,
		},
		{
			name: "harule",
			config: te.RenderConfig(`
				resource "proxmox_harule" "test" {
					rule      = "{{.RuleID}}"
					type      = "node-affinity"
					resources = ["vm:{{.TestVMID}}"]
					nodes = {
						"{{.NodeName}}" = 1
					}
				}
			`),
			addr: "proxmox_harule.test",
			id:   ruleID,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.name == "hagroup" && !hasHAGroups {
				t.Skip("HA groups were replaced by HA rules in Proxmox VE 9")
			}

			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: te.AccProviders,
				Steps: []resource.TestStep{
					{
						Config:        tt.config,
						ResourceName:  tt.addr,
						ImportState:   true,
						ImportStateId: tt.id,
						ExpectError:   regexp.MustCompile(`Cannot import non-existent remote object`),
					},
				},
			})
		})
	}
}
