//go:build acceptance || all

//testacc:tier=medium
//testacc:resource=pool

/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package pools_test

import (
	"context"
	"fmt"
	"math/rand"
	"regexp"
	"strconv"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/stretchr/testify/require"

	"github.com/bpg/terraform-provider-proxmox/fwprovider/test"
	"github.com/bpg/terraform-provider-proxmox/proxmox/nodes/storage"
	"github.com/bpg/terraform-provider-proxmox/proxmox/pools"
	proxmoxtypes "github.com/bpg/terraform-provider-proxmox/proxmox/types"
)

func TestAccPoolMembershipContainer(t *testing.T) {
	te := test.InitEnvironment(t)

	imageFileName := test.SafeResourceName("img") + "-ubuntu-24.04-standard_24.04-2_amd64.tar.zst"
	accTestContainerID := 100000 + rand.Intn(99999)
	accTestContainerID2 := 100000 + rand.Intn(99999)
	accTestPoolName := test.SafeResourceName("pool")
	accTestPoolName2 := test.SafeResourceName("pool2")

	te.AddTemplateVars(map[string]interface{}{
		"ImageFileName":    imageFileName,
		"TestContainerID":  accTestContainerID,
		"TestContainerID2": accTestContainerID2,
		"TestPoolName":     accTestPoolName,
		"TestPoolName2":    accTestPoolName2,
	})

	err := te.NodeStorageClient().DownloadFileByURL(context.Background(), &storage.DownloadURLPostRequestBody{
		Content:  new("vztmpl"),
		FileName: &imageFileName,
		Node:     &te.NodeName,
		Storage:  &te.DatastoreID,
		URL:      new(fmt.Sprintf("%s/images/system/ubuntu-24.04-standard_24.04-2_amd64.tar.zst", te.ContainerImagesServer)),
	})
	require.NoError(t, err)

	t.Cleanup(func() {
		e := te.NodeStorageClient().DeleteDatastoreFile(context.Background(), fmt.Sprintf("vztmpl/%s", imageFileName)).Err()
		require.NoError(t, e)
	})

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_pool" "test_pool" {
					pool_id = "{{ .TestPoolName }}"
				}

				resource "proxmox_virtual_environment_container" "test_container" {
					node_name = "{{.NodeName}}"
					vm_id     = {{.TestContainerID}}
					disk {
						datastore_id = "local-lvm"
						size         = 4
						mount_options = []
					}
					operating_system {
						template_file_id = "local:vztmpl/{{ .ImageFileName }}"
						type             = "ubuntu"
					}

					initialization {
						hostname = "test"
					}
					started = false
				}
				
				resource "proxmox_pool_membership" "pool_membership" {
					pool_id = proxmox_virtual_environment_pool.test_pool.id
					vm_id = proxmox_virtual_environment_container.test_container.id
				}`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes(
						"proxmox_pool_membership.pool_membership",
						map[string]string{
							"id":      fmt.Sprintf("%s/vm/%d", accTestPoolName, accTestContainerID),
							"pool_id": accTestPoolName,
							"vm_id":   strconv.Itoa(accTestContainerID),
							"type":    "vm",
						},
					),
					testAccCheckPoolContainMember(t, te, accTestPoolName, strconv.Itoa(accTestContainerID), "lxc", true),
				),
			},
			{
				ResourceName:      "proxmox_pool_membership.pool_membership",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// change pool
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_pool" "test_pool" {
					pool_id = "{{ .TestPoolName }}"
				}

				resource "proxmox_virtual_environment_pool" "test_pool-2" {
					pool_id = "{{ .TestPoolName2 }}"
				}

				resource "proxmox_virtual_environment_container" "test_container" {
					node_name = "{{.NodeName}}"
					vm_id     = {{.TestContainerID}}
					disk {
						datastore_id = "local-lvm"
						size         = 4
						mount_options = []
					}
					operating_system {
						template_file_id = "local:vztmpl/{{ .ImageFileName }}"
						type             = "ubuntu"
					}

					initialization {
						hostname = "test"
					}
					started = false
				}
				
				resource "proxmox_pool_membership" "pool_membership" {
					pool_id = proxmox_virtual_environment_pool.test_pool-2.id
					vm_id = proxmox_virtual_environment_container.test_container.id
				}`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes(
						"proxmox_pool_membership.pool_membership",
						map[string]string{
							"id":      fmt.Sprintf("%s/vm/%d", accTestPoolName2, accTestContainerID),
							"pool_id": accTestPoolName2,
							"vm_id":   strconv.Itoa(accTestContainerID),
							"type":    "vm",
						},
					),
					testAccCheckPoolContainMember(t, te, accTestPoolName, strconv.Itoa(accTestContainerID), "lxc", false),
					testAccCheckPoolContainMember(t, te, accTestPoolName2, strconv.Itoa(accTestContainerID), "lxc", true),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(
							"proxmox_pool_membership.pool_membership",
							plancheck.ResourceActionDestroyBeforeCreate,
						),
					},
				},
			},
			{
				// destroy "test-container" and create "test-container-2"
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_pool" "test_pool-2" {
					pool_id = "{{ .TestPoolName2 }}"
				}

				resource "proxmox_virtual_environment_container" "test_container-2" {
					node_name = "{{.NodeName}}"
					vm_id     = {{.TestContainerID2}}
					disk {
						datastore_id = "local-lvm"
						size         = 4
						mount_options = []
					}
					operating_system {
						template_file_id = "local:vztmpl/{{ .ImageFileName }}"
						type             = "ubuntu"
					}

					initialization {
						hostname = "test"
					}
					started = false
				}
				
				resource "proxmox_pool_membership" "pool_membership" {
					pool_id = proxmox_virtual_environment_pool.test_pool-2.id
					vm_id = proxmox_virtual_environment_container.test_container-2.id
				}`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes(
						"proxmox_pool_membership.pool_membership",
						map[string]string{
							"id":      fmt.Sprintf("%s/vm/%d", accTestPoolName2, accTestContainerID2),
							"pool_id": accTestPoolName2,
							"vm_id":   strconv.Itoa(accTestContainerID2),
							"type":    "vm",
						},
					),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(
							"proxmox_pool_membership.pool_membership",
							plancheck.ResourceActionDestroyBeforeCreate,
						),
					},
				},
			},
			{
				// delete membership
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_pool" "test_pool-2" {
					pool_id = "{{ .TestPoolName2 }}"
				}

				resource "proxmox_virtual_environment_container" "test_container-2" {
					node_name = "{{.NodeName}}"
					vm_id     = {{.TestContainerID2}}
					disk {
						datastore_id = "local-lvm"
						size         = 4
						mount_options = []
					}
					operating_system {
						template_file_id = "local:vztmpl/{{ .ImageFileName }}"
						type             = "ubuntu"
					}

					initialization {
						hostname = "test"
					}
					started = false
				}`),
				Check: testAccCheckPoolContainMember(t, te, accTestPoolName2, strconv.Itoa(accTestContainerID2), "lxc", false),
			},
		},
	})
}

func TestAccPoolMembershipVm(t *testing.T) {
	te := test.InitEnvironment(t)
	accTestVmID := 100000 + rand.Intn(99999)
	accTestVmID2 := 100000 + rand.Intn(99999)
	accTestPoolName := test.SafeResourceName("pool")
	accTestPoolName2 := test.SafeResourceName("pool2")

	te.AddTemplateVars(map[string]interface{}{
		"TestVMID":      accTestVmID,
		"TestVMID2":     accTestVmID2,
		"TestPoolName":  accTestPoolName,
		"TestPoolName2": accTestPoolName2,
	})

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_vm" "test_vm1" {
					vm_id = {{.TestVMID}}
					node_name = "{{.NodeName}}"
					started   = false
				}
				
				resource "proxmox_virtual_environment_pool" "test_pool" {
					pool_id = "{{.TestPoolName}}"
				}
				
				resource "proxmox_pool_membership" "pool_membership" {
					pool_id = proxmox_virtual_environment_pool.test_pool.id
					vm_id = proxmox_virtual_environment_vm.test_vm1.id
				}`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes(
						"proxmox_pool_membership.pool_membership",
						map[string]string{
							"id":      fmt.Sprintf("%s/vm/%d", accTestPoolName, accTestVmID),
							"pool_id": accTestPoolName,
							"vm_id":   strconv.Itoa(accTestVmID),
							"type":    "vm",
						},
					),
					testAccCheckPoolContainMember(t, te, accTestPoolName, strconv.Itoa(accTestVmID), "qemu", true),
				),
			},
			{
				ResourceName:      "proxmox_pool_membership.pool_membership",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{ // change pool
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_pool" "test_pool" {
					pool_id = "{{ .TestPoolName }}"
				}

				resource "proxmox_virtual_environment_pool" "test_pool-2" {
					pool_id = "{{ .TestPoolName2 }}"
				}

				resource "proxmox_virtual_environment_vm" "test_vm1" {
					vm_id = {{.TestVMID}}
					node_name = "{{.NodeName}}"
					started   = false
				}
				
				resource "proxmox_pool_membership" "pool_membership" {
					pool_id = proxmox_virtual_environment_pool.test_pool-2.id
					vm_id = proxmox_virtual_environment_vm.test_vm1.id
				}`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes(
						"proxmox_pool_membership.pool_membership",
						map[string]string{
							"id":      fmt.Sprintf("%s/vm/%d", accTestPoolName2, accTestVmID),
							"pool_id": accTestPoolName2,
							"vm_id":   strconv.Itoa(accTestVmID),
							"type":    "vm",
						},
					),
					testAccCheckPoolContainMember(t, te, accTestPoolName, strconv.Itoa(accTestVmID), "qemu", false),
					testAccCheckPoolContainMember(t, te, accTestPoolName2, strconv.Itoa(accTestVmID), "qemu", true),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(
							"proxmox_pool_membership.pool_membership",
							plancheck.ResourceActionDestroyBeforeCreate,
						),
					},
				},
			},
			{ // destroy "test-vm1" and create "test-vm2"
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_pool" "test_pool-2" {
					pool_id = "{{ .TestPoolName2 }}"
				}

				resource "proxmox_virtual_environment_vm" "test_vm2" {
					vm_id = {{.TestVMID2}}
					node_name = "{{.NodeName}}"
					started   = false
				}
				
				resource "proxmox_pool_membership" "pool_membership" {
					pool_id = proxmox_virtual_environment_pool.test_pool-2.id
					vm_id = proxmox_virtual_environment_vm.test_vm2.id
				}`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes(
						"proxmox_pool_membership.pool_membership",
						map[string]string{
							"id":      fmt.Sprintf("%s/vm/%d", accTestPoolName2, accTestVmID2),
							"pool_id": accTestPoolName2,
							"vm_id":   strconv.Itoa(accTestVmID2),
							"type":    "vm",
						},
					),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(
							"proxmox_pool_membership.pool_membership",
							plancheck.ResourceActionDestroyBeforeCreate,
						),
					},
				},
			},
			{ // delete membership
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_pool" "test_pool-2" {
					pool_id = "{{ .TestPoolName2 }}"
				}

				resource "proxmox_virtual_environment_vm" "test_vm2" {
					vm_id = {{.TestVMID2}}
					node_name = "{{.NodeName}}"
					started   = false
				}`),
				Check: testAccCheckPoolContainMember(t, te, accTestPoolName2, strconv.Itoa(accTestVmID2), "qemu", false),
			},
		},
	})
}

func TestAccPoolMembershipStorage(t *testing.T) {
	te := test.InitEnvironment(t)
	accTestPoolName := test.SafeResourceName("pool")
	accTestPoolName2 := test.SafeResourceName("pool2")

	te.AddTemplateVars(map[string]interface{}{
		"TestPoolName":  accTestPoolName,
		"TestPoolName2": accTestPoolName2,
	})

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_pool" "test_pool" {
					pool_id = "{{.TestPoolName}}"
				}
				
				resource "proxmox_pool_membership" "pool_membership" {
					pool_id = proxmox_virtual_environment_pool.test_pool.id
					storage_id = "{{ .DatastoreID }}"
				}`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes(
						"proxmox_pool_membership.pool_membership",
						map[string]string{
							"id":         fmt.Sprintf("%s/storage/%s", accTestPoolName, "local"),
							"pool_id":    accTestPoolName,
							"storage_id": "local",
							"type":       "storage",
						},
					),
					testAccCheckPoolContainMember(t, te, accTestPoolName, "local", "storage", true),
				),
			},
			{
				ResourceName:      "proxmox_pool_membership.pool_membership",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{ // change pool
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_pool" "test_pool" {
					pool_id = "{{ .TestPoolName }}"
				}
				resource "proxmox_virtual_environment_pool" "test_pool-2" {
					pool_id = "{{ .TestPoolName2 }}"
				}
				
				resource "proxmox_pool_membership" "pool_membership" {
					pool_id = proxmox_virtual_environment_pool.test_pool-2.id
					storage_id = "{{ .DatastoreID }}"
				}`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes(
						"proxmox_pool_membership.pool_membership",
						map[string]string{
							"id":         fmt.Sprintf("%s/storage/%s", accTestPoolName2, "local"),
							"pool_id":    accTestPoolName2,
							"storage_id": "local",
							"type":       "storage",
						},
					),
					testAccCheckPoolContainMember(t, te, accTestPoolName2, "local", "storage", true),
					testAccCheckPoolContainMember(t, te, accTestPoolName, "local", "storage", false),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(
							"proxmox_pool_membership.pool_membership",
							plancheck.ResourceActionDestroyBeforeCreate,
						),
					},
				},
			},
			{ // delete membership
				Config: te.RenderConfig(`
				resource "proxmox_virtual_environment_pool" "test_pool-2" {
					pool_id = "{{ .TestPoolName2 }}"
				}`),
				Check: testAccCheckPoolContainMember(t, te, accTestPoolName2, "local", "storage", false),
			},
		},
	})
}

func TestAccPoolMembership_Validators(t *testing.T) {
	t.Parallel()

	te := test.InitEnvironment(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		CheckDestroy:             nil,
		Steps: []resource.TestStep{
			{
				PlanOnly: true,
				Config: `resource "proxmox_pool_membership" "test" {
					pool_id = "test_pool"
					storage_id = "local"
					vm_id = 1234
				}`,
				ExpectError: regexp.MustCompile(`.*Error: Invalid Attribute Combination`),
			},
			{
				PlanOnly: true,
				Config: `resource "proxmox_pool_membership" "test" {
					pool_id = "test_pool"
				}`,
				ExpectError: regexp.MustCompile(`.*Error: Missing Attribute Configuration`),
			},
			{
				PlanOnly: true,
				Config: `resource "proxmox_pool_membership" "test" {
					pool_id = "test_pool"
					vm_id = 1234
				}`,
				ExpectNonEmptyPlan: true,
			},
			{
				PlanOnly: true,
				Config: `resource "proxmox_pool_membership" "test" {
					pool_id = "test_pool"
					storage_id = "local"
				}`,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func checkPoolContainsMember(ctx context.Context, client *pools.Client, poolID, memberID, memberType string) (bool, error) {
	pool, err := client.GetPool(ctx, poolID)
	if err != nil {
		return false, err
	}

	exists := false

	for _, member := range pool.Members {
		switch memberType {
		case "network":
			if member.Type == memberType && member.ID == "network/"+memberID {
				return true, nil
			}
		case "lxc", "qemu":
			if member.VMID != nil && member.Type == memberType && strconv.Itoa(*member.VMID) == memberID {
				exists = true
				break
			}
		case "storage":
			if member.DatastoreID != nil && member.Type == memberType && *member.DatastoreID == memberID {
				exists = true
				break
			}
		}
	}

	return exists, err
}

func testAccCheckPoolContainMember(t *testing.T, te *test.Environment, poolName, memberID, memberType string, shouldExist bool) resource.TestCheckFunc {
	t.Helper()

	return func(state *terraform.State) error {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		exists, poolCheckErr := checkPoolContainsMember(
			ctx,
			te.PoolsClient(),
			poolName,
			memberID,
			memberType,
		)
		require.NoError(t, poolCheckErr, "couldn't get the pool")
		require.Equal(t, shouldExist, exists)

		return nil
	}
}

func TestAccPoolMembershipNetwork(t *testing.T) {
	te := test.InitEnvironment(t)
	poolName := test.SafeResourceName("pool")
	suffix := fmt.Sprintf("%06d", rand.Intn(1000000))
	zone, vnet := "pz"+suffix, "pv"+suffix
	key := fmt.Sprintf("vnet/%s/%s/", zone, vnet)

	base := te.RenderConfig(fmt.Sprintf(`
		resource "proxmox_virtual_environment_pool" "test" { pool_id = "%s" }
		resource "proxmox_sdn_applier" "finalizer" {}
		resource "proxmox_sdn_zone_simple" "test" {
			id = "%s"
			nodes = ["{{.NodeName}}"]
			depends_on = [proxmox_sdn_applier.finalizer]
		}
		resource "proxmox_sdn_vnet" "test" {
			id = "%s"
			zone = proxmox_sdn_zone_simple.test.id
			vlan_aware = true
		}
		resource "proxmox_sdn_applier" "test" { depends_on = [proxmox_sdn_vnet.test] }
	`, poolName, zone, vnet))
	membership := func(name, tag string) string {
		return fmt.Sprintf(`
			resource "proxmox_pool_membership" "%s" {
				pool_id = proxmox_virtual_environment_pool.test.id
				network_id = "%s%s"
				depends_on = [proxmox_sdn_applier.test]
			}
		`, name, key, tag)
	}

	one := base + membership("keep", "43")
	both := one + membership("target", "42")
	const target = "proxmox_pool_membership.target"
	check := func(tag string, exists bool) resource.TestCheckFunc {
		return testAccCheckPoolContainMember(t, te, poolName, key+tag, "network", exists)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: both,
				Check: resource.ComposeTestCheckFunc(check("42", true), check("43", true),
					test.ResourceAttributes(target, map[string]string{
						"id": poolName + "/network/" + key + "42", "network_id": key + "42", "type": "network",
					})),
			},
			{ResourceName: target, ImportState: true, ImportStateVerify: true},
			{
				PreConfig: func() {
					require.NoError(t, te.PoolsClient().UpdatePool(t.Context(), poolName, &pools.PoolUpdateRequestBody{
						Delete: new(proxmoxtypes.CustomBool(true)), Network: new(key + "42"),
					}))
				},
				Config: both,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(target, plancheck.ResourceActionCreate),
					plancheck.ExpectResourceAction("proxmox_pool_membership.keep", plancheck.ResourceActionNoop),
				}},
				Check: resource.ComposeTestCheckFunc(check("42", true), check("43", true)),
			},
			{Config: one, Check: resource.ComposeTestCheckFunc(check("42", false), check("43", true))},
		},
	})
}
