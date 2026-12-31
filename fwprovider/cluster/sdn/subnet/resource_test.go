//go:build acceptance || all

//testacc:tier=heavy
//testacc:resource=sdn

/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package subnet_test

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/config"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/bpg/terraform-provider-proxmox/fwprovider/test"
)

func TestAccResourceSDNSubnet(t *testing.T) {
	te := test.InitEnvironment(t)

	tests := []struct {
		name  string
		steps []resource.TestStep
	}{
		{"basic subnet create", []resource.TestStep{{
			Config: te.RenderConfig(`
			resource "proxmox_sdn_zone_simple" "subnet_zone" {
				id    = "subnetz"
				nodes = ["{{.NodeName}}"]
			}

			resource "proxmox_sdn_vnet" "subnet_vnet" {
				id     = "subnetv"
				zone     = proxmox_sdn_zone_simple.subnet_zone.id
				depends_on = [
					proxmox_sdn_applier.finalizer
				]
			}

			// use variables to test resource validation with interpolated values
			// they are unknown until the plan is applied, so the resource validation should be skipped.
			variable "cidr" {
				type = string
				default = "10.10.0.0/24"
			}

			variable "gateway" {
				type = string
				default = "10.10.0.1"
			}

			resource "proxmox_sdn_subnet" "test_subnet" {
				cidr  = var.cidr
				vnet    = proxmox_sdn_vnet.subnet_vnet.id
				gateway = var.gateway
				depends_on = [
					proxmox_sdn_applier.finalizer
				]
			}

			resource "proxmox_sdn_applier" "test_applier" {
				depends_on = [
					proxmox_sdn_zone_simple.subnet_zone,
					proxmox_sdn_vnet.subnet_vnet,
					proxmox_sdn_subnet.test_subnet
				]
			}

			resource "proxmox_sdn_applier" "finalizer" {}`),
			Check: resource.ComposeTestCheckFunc(
				test.ResourceAttributes("proxmox_sdn_subnet.test_subnet", map[string]string{
					"cidr":    "10.10.0.0/24",
					"vnet":    "subnetv",
					"gateway": "10.10.0.1",
				}),
				test.ResourceAttributesSet("proxmox_sdn_subnet.test_subnet", []string{
					"id",
				}),
			),
		}}},
		{"subnet with dhcp configuration", []resource.TestStep{{
			Config: te.RenderConfig(`
			resource "proxmox_sdn_zone_simple" "dhcp_zone" {
				id    = "dhcpz2"
				nodes = ["{{.NodeName}}"]
			}

			resource "proxmox_sdn_vnet" "dhcp_vnet" {
				id     = "dhcpv"
				zone     = proxmox_sdn_zone_simple.dhcp_zone.id
				depends_on = [
					proxmox_sdn_applier.finalizer
				]
			}

			resource "proxmox_sdn_subnet" "dhcp_subnet" {
				cidr            = "192.168.1.0/24"
				vnet              = proxmox_sdn_vnet.dhcp_vnet.id
				gateway           = "192.168.1.1"
				dhcp_dns_server   = "192.168.1.53"
				snat              = true
				dhcp_range = {
					start_address = "192.168.1.10"
					end_address   = "192.168.1.100"
				}
				depends_on = [
					proxmox_sdn_applier.finalizer
				]
			}

			resource "proxmox_sdn_applier" "dhcp_applier" {
				depends_on = [
					proxmox_sdn_zone_simple.dhcp_zone,
					proxmox_sdn_vnet.dhcp_vnet,
					proxmox_sdn_subnet.dhcp_subnet
				]
			}

			resource "proxmox_sdn_applier" "finalizer" {}`),
			Check: resource.ComposeTestCheckFunc(
				test.ResourceAttributes("proxmox_sdn_subnet.dhcp_subnet", map[string]string{
					"cidr":                     "192.168.1.0/24",
					"vnet":                     "dhcpv",
					"gateway":                  "192.168.1.1",
					"dhcp_dns_server":          "192.168.1.53",
					"snat":                     "true",
					"dhcp_range.start_address": "192.168.1.10",
					"dhcp_range.end_address":   "192.168.1.100",
				}),
			),
		}}},
		{"subnet with dhcp range", []resource.TestStep{{
			Config: te.RenderConfig(`
			resource "proxmox_sdn_zone_simple" "multi_dhcp_zone" {
				id    = "multidh2"
				nodes = ["{{.NodeName}}"]
			}

			resource "proxmox_sdn_vnet" "multi_dhcp_vnet" {
				id     = "multidhv"
				zone   = proxmox_sdn_zone_simple.multi_dhcp_zone.id
				depends_on = [
					proxmox_sdn_applier.finalizer
				]
			}

			resource "proxmox_sdn_subnet" "multi_dhcp_subnet" {
				cidr    = "172.16.0.0/24"
				vnet    = proxmox_sdn_vnet.multi_dhcp_vnet.id
				gateway = "172.16.0.1"
				dhcp_range = {
					start_address = "172.16.0.10"
					end_address   = "172.16.0.50"
				}
				depends_on = [
					proxmox_sdn_applier.finalizer
				]
			}

			resource "proxmox_sdn_applier" "multi_dhcp_applier" {
				depends_on = [
					proxmox_sdn_zone_simple.multi_dhcp_zone,
					proxmox_sdn_vnet.multi_dhcp_vnet,
					proxmox_sdn_subnet.multi_dhcp_subnet
				]
			}

			resource "proxmox_sdn_applier" "finalizer" {}`),
			Check: resource.ComposeTestCheckFunc(
				test.ResourceAttributes("proxmox_sdn_subnet.multi_dhcp_subnet", map[string]string{
					"cidr":                     "172.16.0.0/24",
					"vnet":                     "multidhv",
					"gateway":                  "172.16.0.1",
					"dhcp_range.start_address": "172.16.0.10",
					"dhcp_range.end_address":   "172.16.0.50",
				}),
			),
		}}},
		{"subnet update", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_sdn_zone_simple" "update_subnet_zone" {
					id    = "updatez2"
					nodes = ["{{.NodeName}}"]
				}

				resource "proxmox_sdn_vnet" "update_subnet_vnet" {
					id     = "updatev"
					zone   = proxmox_sdn_zone_simple.update_subnet_zone.id
					depends_on = [
						proxmox_sdn_applier.finalizer
					]
				}

				resource "proxmox_sdn_subnet" "update_subnet" {
					cidr    = "10.20.0.0/24"
					vnet    = proxmox_sdn_vnet.update_subnet_vnet.id
					gateway = "10.20.0.1"
					snat    = false
					depends_on = [
						proxmox_sdn_applier.finalizer
					]
				}

				resource "proxmox_sdn_applier" "update_applier" {
					depends_on = [
						proxmox_sdn_zone_simple.update_subnet_zone,
						proxmox_sdn_vnet.update_subnet_vnet,
						proxmox_sdn_subnet.update_subnet
					]
				}

				resource "proxmox_sdn_applier" "finalizer" {}`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_sdn_subnet.update_subnet", map[string]string{
						"cidr":    "10.20.0.0/24",
						"vnet":    "updatev",
						"gateway": "10.20.0.1",
						"snat":    "false",
					}),
				),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_sdn_zone_simple" "update_subnet_zone" {
					id    = "updatez2"
					nodes = ["{{.NodeName}}"]
				}

				resource "proxmox_sdn_vnet" "update_subnet_vnet" {
					id     = "updatev"
					zone   = proxmox_sdn_zone_simple.update_subnet_zone.id
					depends_on = [
						proxmox_sdn_applier.finalizer
					]
				}

				resource "proxmox_sdn_subnet" "update_subnet" {
					cidr            = "10.20.0.0/24"
					vnet            = proxmox_sdn_vnet.update_subnet_vnet.id
					gateway         = "10.20.0.1"
					snat            = true
					dhcp_dns_server = "10.20.0.53"
					depends_on = [
						proxmox_sdn_applier.finalizer
					]
				}

				resource "proxmox_sdn_applier" "update_applier" {
					depends_on = [
						proxmox_sdn_zone_simple.update_subnet_zone,
						proxmox_sdn_vnet.update_subnet_vnet,
						proxmox_sdn_subnet.update_subnet
					]
				}

				resource "proxmox_sdn_applier" "finalizer" {}`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("proxmox_sdn_subnet.update_subnet", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_sdn_subnet.update_subnet", map[string]string{
						"cidr":            "10.20.0.0/24",
						"vnet":            "updatev",
						"gateway":         "10.20.0.1",
						"snat":            "true",
						"dhcp_dns_server": "10.20.0.53",
					}),
				),
			},
		}},
		{"add dhcp settings in place", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_sdn_zone_simple" "add_dhcp_zone" {
					id    = "adddhz"
					nodes = ["{{.NodeName}}"]
				}

				resource "proxmox_sdn_vnet" "add_dhcp_vnet" {
					id     = "adddhv"
					zone   = proxmox_sdn_zone_simple.add_dhcp_zone.id
					depends_on = [
						proxmox_sdn_applier.finalizer
					]
				}

				resource "proxmox_sdn_subnet" "add_dhcp_subnet" {
					cidr    = "10.90.0.0/24"
					vnet    = proxmox_sdn_vnet.add_dhcp_vnet.id
					gateway = "10.90.0.1"
					snat    = true
					depends_on = [
						proxmox_sdn_applier.finalizer
					]
				}

				resource "proxmox_sdn_applier" "add_dhcp_applier" {
					depends_on = [
						proxmox_sdn_zone_simple.add_dhcp_zone,
						proxmox_sdn_vnet.add_dhcp_vnet,
						proxmox_sdn_subnet.add_dhcp_subnet
					]
				}

				resource "proxmox_sdn_applier" "finalizer" {}`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_sdn_subnet.add_dhcp_subnet", map[string]string{
						"id":      "adddhz-10.90.0.0-24",
						"gateway": "10.90.0.1",
						"snat":    "true",
					}),
				),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_sdn_zone_simple" "add_dhcp_zone" {
					id    = "adddhz"
					nodes = ["{{.NodeName}}"]
				}

				resource "proxmox_sdn_vnet" "add_dhcp_vnet" {
					id     = "adddhv"
					zone   = proxmox_sdn_zone_simple.add_dhcp_zone.id
					depends_on = [
						proxmox_sdn_applier.finalizer
					]
				}

				resource "proxmox_sdn_subnet" "add_dhcp_subnet" {
					cidr    = "10.90.0.0/24"
					vnet    = proxmox_sdn_vnet.add_dhcp_vnet.id
					gateway = "10.90.0.1"
					snat    = true
					dhcp_dns_server = "10.90.0.1"
					dhcp_range = {
						start_address = "10.90.0.32"
						end_address   = "10.90.0.39"
					}
					depends_on = [
						proxmox_sdn_applier.finalizer
					]
				}

				resource "proxmox_sdn_applier" "add_dhcp_applier" {
					depends_on = [
						proxmox_sdn_zone_simple.add_dhcp_zone,
						proxmox_sdn_vnet.add_dhcp_vnet,
						proxmox_sdn_subnet.add_dhcp_subnet
					]
				}

				resource "proxmox_sdn_applier" "finalizer" {}`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("proxmox_sdn_subnet.add_dhcp_subnet", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_sdn_subnet.add_dhcp_subnet", map[string]string{
						"id":                       "adddhz-10.90.0.0-24",
						"gateway":                  "10.90.0.1",
						"snat":                     "true",
						"dhcp_dns_server":          "10.90.0.1",
						"dhcp_range.start_address": "10.90.0.32",
						"dhcp_range.end_address":   "10.90.0.39",
					}),
				),
			},
		}},
		{"minimal subnet create", []resource.TestStep{{
			Config: te.RenderConfig(`
			resource "proxmox_sdn_zone_simple" "minimal_zone" {
				id    = "minimalz"
				nodes = ["{{.NodeName}}"]
			}

			resource "proxmox_sdn_vnet" "minimal_vnet" {
				id     = "minimalv"
				zone   = proxmox_sdn_zone_simple.minimal_zone.id
				depends_on = [
					proxmox_sdn_applier.finalizer
				]
			}

			resource "proxmox_sdn_subnet" "minimal_subnet" {
				cidr = "172.20.0.0/24"
				vnet = proxmox_sdn_vnet.minimal_vnet.id
				depends_on = [
					proxmox_sdn_applier.finalizer
				]
			}

			resource "proxmox_sdn_applier" "minimal_applier" {
				depends_on = [
					proxmox_sdn_zone_simple.minimal_zone,
					proxmox_sdn_vnet.minimal_vnet,
					proxmox_sdn_subnet.minimal_subnet
				]
			}

			resource "proxmox_sdn_applier" "finalizer" {}`),
			Check: resource.ComposeTestCheckFunc(
				test.ResourceAttributes("proxmox_sdn_subnet.minimal_subnet", map[string]string{
					"cidr": "172.20.0.0/24",
					"vnet": "minimalv",
				}),
				test.ResourceAttributesSet("proxmox_sdn_subnet.minimal_subnet", []string{
					"id",
				}),
			),
		}}},
		{"subnet with all attributes", []resource.TestStep{{
			Config: te.RenderConfig(`
			resource "proxmox_sdn_zone_simple" "all_zone" {
				id    = "allzone"
				nodes = ["{{.NodeName}}"]
			}

			resource "proxmox_sdn_vnet" "all_vnet" {
				id     = "allvnet"
				zone   = proxmox_sdn_zone_simple.all_zone.id
				depends_on = [
					proxmox_sdn_applier.finalizer
				]
			}

			resource "proxmox_sdn_subnet" "all_subnet" {
				cidr              = "172.30.0.0/24"
				vnet              = proxmox_sdn_vnet.all_vnet.id
				gateway           = "172.30.0.1"
				dhcp_dns_server   = "172.30.0.53"
				dns_zone_prefix   = "example.com"
				snat              = true
				dhcp_range = {
					start_address = "172.30.0.10"
					end_address   = "172.30.0.50"
				}
				depends_on = [
					proxmox_sdn_applier.finalizer
				]
			}

			resource "proxmox_sdn_applier" "all_applier" {
				depends_on = [
					proxmox_sdn_zone_simple.all_zone,
					proxmox_sdn_vnet.all_vnet,
					proxmox_sdn_subnet.all_subnet
				]
			}

			resource "proxmox_sdn_applier" "finalizer" {}`),
			Check: resource.ComposeTestCheckFunc(
				test.ResourceAttributes("proxmox_sdn_subnet.all_subnet", map[string]string{
					"cidr":                     "172.30.0.0/24",
					"vnet":                     "allvnet",
					"gateway":                  "172.30.0.1",
					"dhcp_dns_server":          "172.30.0.53",
					"dns_zone_prefix":          "example.com",
					"snat":                     "true",
					"dhcp_range.start_address": "172.30.0.10",
					"dhcp_range.end_address":   "172.30.0.50",
				}),
			),
		}}},
		{"subnet with dhcp range updates", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_sdn_zone_simple" "dhcp_update_zone" {
					id    = "dhcpupz"
					nodes = ["{{.NodeName}}"]
				}

				resource "proxmox_sdn_vnet" "dhcp_update_vnet" {
					id     = "dhcpupv"
					zone   = proxmox_sdn_zone_simple.dhcp_update_zone.id
					depends_on = [
						proxmox_sdn_applier.finalizer
					]
				}

				resource "proxmox_sdn_subnet" "dhcp_update_subnet" {
					cidr    = "172.40.0.0/24"
					vnet    = proxmox_sdn_vnet.dhcp_update_vnet.id
					gateway = "172.40.0.1"
					depends_on = [
						proxmox_sdn_applier.finalizer
					]
				}

				resource "proxmox_sdn_applier" "dhcp_update_applier" {
					depends_on = [
						proxmox_sdn_zone_simple.dhcp_update_zone,
						proxmox_sdn_vnet.dhcp_update_vnet,
						proxmox_sdn_subnet.dhcp_update_subnet
					]
				}

				resource "proxmox_sdn_applier" "finalizer" {}`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_sdn_subnet.dhcp_update_subnet", map[string]string{
						"cidr":    "172.40.0.0/24",
						"vnet":    "dhcpupv",
						"gateway": "172.40.0.1",
					}),
				),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_sdn_zone_simple" "dhcp_update_zone" {
					id    = "dhcpupz"
					nodes = ["{{.NodeName}}"]
				}

				resource "proxmox_sdn_vnet" "dhcp_update_vnet" {
					id     = "dhcpupv"
					zone   = proxmox_sdn_zone_simple.dhcp_update_zone.id
					depends_on = [
						proxmox_sdn_applier.finalizer
					]
				}

				resource "proxmox_sdn_subnet" "dhcp_update_subnet" {
					cidr    = "172.40.0.0/24"
					vnet    = proxmox_sdn_vnet.dhcp_update_vnet.id
					gateway = "172.40.0.1"
					dhcp_range = {
						start_address = "172.40.0.10"
						end_address   = "172.40.0.50"
					}
					depends_on = [
						proxmox_sdn_applier.finalizer
					]
				}

				resource "proxmox_sdn_applier" "dhcp_update_applier" {
					depends_on = [
						proxmox_sdn_zone_simple.dhcp_update_zone,
						proxmox_sdn_vnet.dhcp_update_vnet,
						proxmox_sdn_subnet.dhcp_update_subnet
					]
				}

				resource "proxmox_sdn_applier" "finalizer" {}`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_sdn_subnet.dhcp_update_subnet", map[string]string{
						"cidr":                     "172.40.0.0/24",
						"vnet":                     "dhcpupv",
						"gateway":                  "172.40.0.1",
						"dhcp_range.start_address": "172.40.0.10",
						"dhcp_range.end_address":   "172.40.0.50",
					}),
				),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_sdn_zone_simple" "dhcp_update_zone" {
					id    = "dhcpupz"
					nodes = ["{{.NodeName}}"]
				}

				resource "proxmox_sdn_vnet" "dhcp_update_vnet" {
					id     = "dhcpupv"
					zone   = proxmox_sdn_zone_simple.dhcp_update_zone.id
					depends_on = [
						proxmox_sdn_applier.finalizer
					]
				}

				resource "proxmox_sdn_subnet" "dhcp_update_subnet" {
					cidr    = "172.40.0.0/24"
					vnet    = proxmox_sdn_vnet.dhcp_update_vnet.id
					gateway = "172.40.0.1"
					depends_on = [
						proxmox_sdn_applier.finalizer
					]
				}

				resource "proxmox_sdn_applier" "dhcp_update_applier" {
					depends_on = [
						proxmox_sdn_zone_simple.dhcp_update_zone,
						proxmox_sdn_vnet.dhcp_update_vnet,
						proxmox_sdn_subnet.dhcp_update_subnet
					]
				}

				resource "proxmox_sdn_applier" "finalizer" {}`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_sdn_subnet.dhcp_update_subnet", map[string]string{
						"cidr":    "172.40.0.0/24",
						"vnet":    "dhcpupv",
						"gateway": "172.40.0.1",
					}),
				),
			},
		}},
		{"subnet import", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_sdn_zone_simple" "import_subnet_zone" {
					id    = "importz2"
					nodes = ["{{.NodeName}}"]
				}

				resource "proxmox_sdn_vnet" "import_subnet_vnet" {
					id     = "importv"
					zone   = proxmox_sdn_zone_simple.import_subnet_zone.id
					depends_on = [
						proxmox_sdn_applier.finalizer
					]
				}

				resource "proxmox_sdn_subnet" "import_subnet" {
					cidr    = "10.30.0.0/24"
					vnet    = proxmox_sdn_vnet.import_subnet_vnet.id
					gateway = "10.30.0.1"
					depends_on = [
						proxmox_sdn_applier.finalizer
					]
				}

				resource "proxmox_sdn_applier" "import_applier" {
					depends_on = [
						proxmox_sdn_zone_simple.import_subnet_zone,
						proxmox_sdn_vnet.import_subnet_vnet,
						proxmox_sdn_subnet.import_subnet
					]
				}

				resource "proxmox_sdn_applier" "finalizer" {}`),
			},
			{
				ResourceName:      "proxmox_sdn_subnet.import_subnet",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateId:     "importv/importz2-10.30.0.0-24",
			},
		}},
		{"test subnet field deletion", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_sdn_zone_simple" "delete_subnet_zone" {
					id    = "deletesz"
					nodes = ["{{.NodeName}}"]
				}

				resource "proxmox_sdn_vnet" "delete_subnet_vnet" {
					id     = "deletesv"
					zone   = proxmox_sdn_zone_simple.delete_subnet_zone.id
					depends_on = [
						proxmox_sdn_applier.finalizer
					]
				}

				resource "proxmox_sdn_subnet" "delete_subnet" {
					cidr            = "10.50.0.0/24"
					vnet            = proxmox_sdn_vnet.delete_subnet_vnet.id
					gateway         = "10.50.0.1"
					dhcp_dns_server = "10.50.0.53"
					dns_zone_prefix = "test.com"
					snat            = true
					depends_on = [
						proxmox_sdn_applier.finalizer
					]
				}

				resource "proxmox_sdn_applier" "delete_subnet_applier" {
					depends_on = [
						proxmox_sdn_zone_simple.delete_subnet_zone,
						proxmox_sdn_vnet.delete_subnet_vnet,
						proxmox_sdn_subnet.delete_subnet
					]
				}

				resource "proxmox_sdn_applier" "finalizer" {}`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_sdn_subnet.delete_subnet", map[string]string{
						"cidr":            "10.50.0.0/24",
						"vnet":            "deletesv",
						"gateway":         "10.50.0.1",
						"dhcp_dns_server": "10.50.0.53",
						"dns_zone_prefix": "test.com",
						"snat":            "true",
					}),
				),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_sdn_zone_simple" "delete_subnet_zone" {
					id    = "deletesz"
					nodes = ["{{.NodeName}}"]
				}

				resource "proxmox_sdn_vnet" "delete_subnet_vnet" {
					id     = "deletesv"
					zone   = proxmox_sdn_zone_simple.delete_subnet_zone.id
					depends_on = [
						proxmox_sdn_applier.finalizer
					]
				}

				resource "proxmox_sdn_subnet" "delete_subnet" {
					cidr = "10.50.0.0/24"
					vnet = proxmox_sdn_vnet.delete_subnet_vnet.id
					# gateway, dhcp_dns_server, dns_zone_prefix, and snat are removed
					depends_on = [
						proxmox_sdn_applier.finalizer
					]
				}

				resource "proxmox_sdn_applier" "delete_subnet_applier" {
					depends_on = [
						proxmox_sdn_zone_simple.delete_subnet_zone,
						proxmox_sdn_vnet.delete_subnet_vnet,
						proxmox_sdn_subnet.delete_subnet
					]
				}

				resource "proxmox_sdn_applier" "finalizer" {}`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_sdn_subnet.delete_subnet", map[string]string{
						"cidr": "10.50.0.0/24",
						"vnet": "deletesv",
					}),
				),
			},
		}},
		{"test subnet individual field deletion", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_sdn_zone_simple" "delete_individual_subnet_zone" {
					id    = "delisz"
					nodes = ["{{.NodeName}}"]
				}

				resource "proxmox_sdn_vnet" "delete_individual_subnet_vnet" {
					id     = "delisv"
					zone   = proxmox_sdn_zone_simple.delete_individual_subnet_zone.id
					depends_on = [
						proxmox_sdn_applier.finalizer
					]
				}

				resource "proxmox_sdn_subnet" "delete_individual_subnet" {
					cidr            = "10.60.0.0/24"
					vnet            = proxmox_sdn_vnet.delete_individual_subnet_vnet.id
					gateway         = "10.60.0.1"
					dhcp_dns_server = "10.60.0.53"
					dns_zone_prefix = "test.com"
					snat            = true
					depends_on = [
						proxmox_sdn_applier.finalizer
					]
				}

				resource "proxmox_sdn_applier" "delete_individual_subnet_applier" {
					depends_on = [
						proxmox_sdn_zone_simple.delete_individual_subnet_zone,
						proxmox_sdn_vnet.delete_individual_subnet_vnet,
						proxmox_sdn_subnet.delete_individual_subnet
					]
				}

				resource "proxmox_sdn_applier" "finalizer" {}`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_sdn_subnet.delete_individual_subnet", map[string]string{
						"cidr":            "10.60.0.0/24",
						"vnet":            "delisv",
						"gateway":         "10.60.0.1",
						"dhcp_dns_server": "10.60.0.53",
						"dns_zone_prefix": "test.com",
						"snat":            "true",
					}),
				),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_sdn_zone_simple" "delete_individual_subnet_zone" {
					id    = "delisz"
					nodes = ["{{.NodeName}}"]
				}

				resource "proxmox_sdn_vnet" "delete_individual_subnet_vnet" {
					id     = "delisv"
					zone   = proxmox_sdn_zone_simple.delete_individual_subnet_zone.id
					depends_on = [
						proxmox_sdn_applier.finalizer
					]
				}

				resource "proxmox_sdn_subnet" "delete_individual_subnet" {
					cidr = "10.60.0.0/24"
					vnet = proxmox_sdn_vnet.delete_individual_subnet_vnet.id
					# Remove gateway only
					depends_on = [
						proxmox_sdn_applier.finalizer
					]
				}

				resource "proxmox_sdn_applier" "delete_individual_subnet_applier" {
					depends_on = [
						proxmox_sdn_zone_simple.delete_individual_subnet_zone,
						proxmox_sdn_vnet.delete_individual_subnet_vnet,
						proxmox_sdn_subnet.delete_individual_subnet
					]
				}

				resource "proxmox_sdn_applier" "finalizer" {}`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_sdn_subnet.delete_individual_subnet", map[string]string{
						"cidr": "10.60.0.0/24",
						"vnet": "delisv",
					}),
				),
			},
		}},
		{"test subnet multiple field deletion", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_sdn_zone_simple" "delete_multiple_subnet_zone" {
					id    = "delmsz"
					nodes = ["{{.NodeName}}"]
				}

				resource "proxmox_sdn_vnet" "delete_multiple_subnet_vnet" {
					id     = "delmsv"
					zone   = proxmox_sdn_zone_simple.delete_multiple_subnet_zone.id
					depends_on = [
						proxmox_sdn_applier.finalizer
					]
				}

				resource "proxmox_sdn_subnet" "delete_multiple_subnet" {
					cidr            = "10.70.0.0/24"
					vnet            = proxmox_sdn_vnet.delete_multiple_subnet_vnet.id
					gateway         = "10.70.0.1"
					dhcp_dns_server = "10.70.0.53"
					dns_zone_prefix = "example.com"
					snat            = true
					depends_on = [
						proxmox_sdn_applier.finalizer
					]
				}

				resource "proxmox_sdn_applier" "delete_multiple_subnet_applier" {
					depends_on = [
						proxmox_sdn_zone_simple.delete_multiple_subnet_zone,
						proxmox_sdn_vnet.delete_multiple_subnet_vnet,
						proxmox_sdn_subnet.delete_multiple_subnet
					]
				}

				resource "proxmox_sdn_applier" "finalizer" {}`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_sdn_subnet.delete_multiple_subnet", map[string]string{
						"cidr":            "10.70.0.0/24",
						"vnet":            "delmsv",
						"gateway":         "10.70.0.1",
						"dhcp_dns_server": "10.70.0.53",
						"dns_zone_prefix": "example.com",
						"snat":            "true",
					}),
				),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_sdn_zone_simple" "delete_multiple_subnet_zone" {
					id    = "delmsz"
					nodes = ["{{.NodeName}}"]
				}

				resource "proxmox_sdn_vnet" "delete_multiple_subnet_vnet" {
					id     = "delmsv"
					zone   = proxmox_sdn_zone_simple.delete_multiple_subnet_zone.id
					depends_on = [
						proxmox_sdn_applier.finalizer
					]
				}

				resource "proxmox_sdn_subnet" "delete_multiple_subnet" {
					cidr = "10.70.0.0/24"
					vnet = proxmox_sdn_vnet.delete_multiple_subnet_vnet.id
					# Remove gateway, dhcp_dns_server, dns_zone_prefix, and snat
					depends_on = [
						proxmox_sdn_applier.finalizer
					]
				}

				resource "proxmox_sdn_applier" "delete_multiple_subnet_applier" {
					depends_on = [
						proxmox_sdn_zone_simple.delete_multiple_subnet_zone,
						proxmox_sdn_vnet.delete_multiple_subnet_vnet,
						proxmox_sdn_subnet.delete_multiple_subnet
					]
				}

				resource "proxmox_sdn_applier" "finalizer" {}`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_sdn_subnet.delete_multiple_subnet", map[string]string{
						"cidr": "10.70.0.0/24",
						"vnet": "delmsv",
					}),
				),
			},
		}},
		{"test subnet field deletion and re-addition", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_sdn_zone_simple" "delete_readd_subnet_zone" {
					id    = "delrz"
					nodes = ["{{.NodeName}}"]
				}

				resource "proxmox_sdn_vnet" "delete_readd_subnet_vnet" {
					id     = "delrv"
					zone   = proxmox_sdn_zone_simple.delete_readd_subnet_zone.id
					depends_on = [
						proxmox_sdn_applier.finalizer
					]
				}

				resource "proxmox_sdn_subnet" "delete_readd_subnet" {
					cidr            = "10.80.0.0/24"
					vnet            = proxmox_sdn_vnet.delete_readd_subnet_vnet.id
					gateway         = "10.80.0.1"
					dhcp_dns_server = "10.80.0.53"
					snat            = true
					depends_on = [
						proxmox_sdn_applier.finalizer
					]
				}

				resource "proxmox_sdn_applier" "delete_readd_subnet_applier" {
					depends_on = [
						proxmox_sdn_zone_simple.delete_readd_subnet_zone,
						proxmox_sdn_vnet.delete_readd_subnet_vnet,
						proxmox_sdn_subnet.delete_readd_subnet
					]
				}

				resource "proxmox_sdn_applier" "finalizer" {}`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_sdn_subnet.delete_readd_subnet", map[string]string{
						"cidr":            "10.80.0.0/24",
						"vnet":            "delrv",
						"gateway":         "10.80.0.1",
						"dhcp_dns_server": "10.80.0.53",
						"snat":            "true",
					}),
				),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_sdn_zone_simple" "delete_readd_subnet_zone" {
					id    = "delrz"
					nodes = ["{{.NodeName}}"]
				}

				resource "proxmox_sdn_vnet" "delete_readd_subnet_vnet" {
					id     = "delrv"
					zone   = proxmox_sdn_zone_simple.delete_readd_subnet_zone.id
					depends_on = [
						proxmox_sdn_applier.finalizer
					]
				}

				resource "proxmox_sdn_subnet" "delete_readd_subnet" {
					cidr = "10.80.0.0/24"
					vnet = proxmox_sdn_vnet.delete_readd_subnet_vnet.id
					# Remove all optional fields
					depends_on = [
						proxmox_sdn_applier.finalizer
					]
				}

				resource "proxmox_sdn_applier" "delete_readd_subnet_applier" {
					depends_on = [
						proxmox_sdn_zone_simple.delete_readd_subnet_zone,
						proxmox_sdn_vnet.delete_readd_subnet_vnet,
						proxmox_sdn_subnet.delete_readd_subnet
					]
				}

				resource "proxmox_sdn_applier" "finalizer" {}`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_sdn_subnet.delete_readd_subnet", map[string]string{
						"cidr": "10.80.0.0/24",
						"vnet": "delrv",
					}),
				),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_sdn_zone_simple" "delete_readd_subnet_zone" {
					id    = "delrz"
					nodes = ["{{.NodeName}}"]
				}

				resource "proxmox_sdn_vnet" "delete_readd_subnet_vnet" {
					id     = "delrv"
					zone   = proxmox_sdn_zone_simple.delete_readd_subnet_zone.id
					depends_on = [
						proxmox_sdn_applier.finalizer
					]
				}

				resource "proxmox_sdn_subnet" "delete_readd_subnet" {
					cidr            = "10.80.0.0/24"
					vnet            = proxmox_sdn_vnet.delete_readd_subnet_vnet.id
					gateway         = "10.80.0.2"
					dhcp_dns_server = "10.80.0.54"
					snat            = false
					depends_on = [
						proxmox_sdn_applier.finalizer
					]
				}

				resource "proxmox_sdn_applier" "delete_readd_subnet_applier" {
					depends_on = [
						proxmox_sdn_zone_simple.delete_readd_subnet_zone,
						proxmox_sdn_vnet.delete_readd_subnet_vnet,
						proxmox_sdn_subnet.delete_readd_subnet
					]
				}

				resource "proxmox_sdn_applier" "finalizer" {}`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_sdn_subnet.delete_readd_subnet", map[string]string{
						"cidr":            "10.80.0.0/24",
						"vnet":            "delrv",
						"gateway":         "10.80.0.2",
						"dhcp_dns_server": "10.80.0.54",
						"snat":            "false",
					}),
				),
			},
		}},
		{"dhcp dns server outside the subnet with dnsmasq dhcp", []resource.TestStep{
			{
				Config: te.RenderConfig(`
				resource "proxmox_sdn_zone_simple" "dns_outside_zone" {
					id    = "dnsoutz"
					nodes = ["{{.NodeName}}"]
					dhcp  = "dnsmasq"
					ipam  = "pve"
				}

				resource "proxmox_sdn_vnet" "dns_outside_vnet" {
					id     = "dnsoutv"
					zone   = proxmox_sdn_zone_simple.dns_outside_zone.id
					depends_on = [
						proxmox_sdn_applier.finalizer
					]
				}

				resource "proxmox_sdn_subnet" "dns_outside_subnet" {
					cidr            = "10.100.0.0/20"
					vnet            = proxmox_sdn_vnet.dns_outside_vnet.id
					gateway         = "10.100.0.1"
					snat            = true
					dhcp_dns_server = "9.9.9.9"
					dhcp_range = {
						start_address = "10.100.0.10"
						end_address   = "10.100.15.250"
					}
					depends_on = [
						proxmox_sdn_applier.finalizer
					]
				}

				resource "proxmox_sdn_applier" "dns_outside_applier" {
					depends_on = [
						proxmox_sdn_zone_simple.dns_outside_zone,
						proxmox_sdn_vnet.dns_outside_vnet,
						proxmox_sdn_subnet.dns_outside_subnet
					]
				}

				resource "proxmox_sdn_applier" "finalizer" {}`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_sdn_subnet.dns_outside_subnet", map[string]string{
						"cidr":            "10.100.0.0/20",
						"gateway":         "10.100.0.1",
						"dhcp_dns_server": "9\\.9\\.9\\.9",
					}),
					checkSubnetDHCPDNSServer(te, "dnsoutv", "dnsoutz-10.100.0.0-20", "9.9.9.9"),
				),
			},
			{
				Config: te.RenderConfig(`
				resource "proxmox_sdn_zone_simple" "dns_outside_zone" {
					id    = "dnsoutz"
					nodes = ["{{.NodeName}}"]
					dhcp  = "dnsmasq"
					ipam  = "pve"
				}

				resource "proxmox_sdn_vnet" "dns_outside_vnet" {
					id     = "dnsoutv"
					zone   = proxmox_sdn_zone_simple.dns_outside_zone.id
					depends_on = [
						proxmox_sdn_applier.finalizer
					]
				}

				resource "proxmox_sdn_subnet" "dns_outside_subnet" {
					cidr            = "10.100.0.0/20"
					vnet            = proxmox_sdn_vnet.dns_outside_vnet.id
					gateway         = "10.100.0.1"
					snat            = true
					dhcp_dns_server = "1.1.1.1"
					dhcp_range = {
						start_address = "10.100.0.10"
						end_address   = "10.100.15.250"
					}
					depends_on = [
						proxmox_sdn_applier.finalizer
					]
				}

				resource "proxmox_sdn_applier" "dns_outside_applier" {
					depends_on = [
						proxmox_sdn_zone_simple.dns_outside_zone,
						proxmox_sdn_vnet.dns_outside_vnet,
						proxmox_sdn_subnet.dns_outside_subnet
					]
				}

				resource "proxmox_sdn_applier" "finalizer" {}`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_sdn_subnet.dns_outside_subnet", map[string]string{
						"cidr":            "10.100.0.0/20",
						"gateway":         "10.100.0.1",
						"dhcp_dns_server": "1\\.1\\.1\\.1",
					}),
					checkSubnetDHCPDNSServer(te, "dnsoutv", "dnsoutz-10.100.0.0-20", "1.1.1.1"),
				),
			},
			{
				ResourceName:      "proxmox_sdn_subnet.dns_outside_subnet",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateId:     "dnsoutv/dnsoutz-10.100.0.0-20",
			},
		}},
		{"dhcp dns server outside the subnet minimal", []resource.TestStep{{
			Config: te.RenderConfig(`
			resource "proxmox_sdn_zone_simple" "dns_minimal_zone" {
				id    = "dnsminz"
				nodes = ["{{.NodeName}}"]
			}

			resource "proxmox_sdn_vnet" "dns_minimal_vnet" {
				id     = "dnsminv"
				zone   = proxmox_sdn_zone_simple.dns_minimal_zone.id
				depends_on = [
					proxmox_sdn_applier.finalizer
				]
			}

			resource "proxmox_sdn_subnet" "dns_minimal_subnet" {
				cidr            = "10.60.0.0/24"
				vnet            = proxmox_sdn_vnet.dns_minimal_vnet.id
				dhcp_dns_server = "192.168.1.53"
				depends_on = [
					proxmox_sdn_applier.finalizer
				]
			}

			resource "proxmox_sdn_applier" "dns_minimal_applier" {
				depends_on = [
					proxmox_sdn_zone_simple.dns_minimal_zone,
					proxmox_sdn_vnet.dns_minimal_vnet,
					proxmox_sdn_subnet.dns_minimal_subnet
				]
			}

			resource "proxmox_sdn_applier" "finalizer" {}`),
			Check: checkSubnetDHCPDNSServer(te, "dnsminv", "dnsminz-10.60.0.0-24", "192.168.1.53"),
		}}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: te.AccProviders,
				Steps:                    tt.steps,
			})
		})
	}
}

func checkSubnetDHCPDNSServer(te *test.Environment, vnetID, subnetID, expected string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		subnet, err := te.ClusterClient().SDNVnets(vnetID).Subnets().GetSubnet(context.Background(), subnetID)
		if err != nil {
			return fmt.Errorf("failed to read subnet %s: %w", subnetID, err)
		}

		if subnet.DHCPDNSServer == nil || *subnet.DHCPDNSServer != expected {
			return fmt.Errorf("expected dhcp-dns-server %q on %s, got %v", expected, subnetID, subnet.DHCPDNSServer)
		}

		return nil
	}
}

func TestAccResourceSDNSubnetValidation(t *testing.T) {
	t.Parallel()

	te := test.InitEnvironment(t)

	tests := []struct {
		name   string
		config string
		error  string
	}{
		{
			"invalid subnet cidr",
			`
			resource "proxmox_sdn_zone_simple" "validation_zone" {
				id    = "validz3"
				nodes = ["{{.NodeName}}"]
			}

			resource "proxmox_sdn_vnet" "validation_vnet" {
				id     = "validv3"
				zone   = proxmox_sdn_zone_simple.validation_zone.id
			}

			resource "proxmox_sdn_subnet" "validation_subnet" {
				cidr = "invalid-cidr"
				vnet = proxmox_sdn_vnet.validation_vnet.id
			}`,
			"invalid CIDR address",
		},
		{
			"gateway outside subnet",
			`
			resource "proxmox_sdn_zone_simple" "gateway_zone" {
				id    = "gatewz3"
				nodes = ["{{.NodeName}}"]
			}

			resource "proxmox_sdn_vnet" "gateway_vnet" {
				id     = "gatewv3"
				zone   = proxmox_sdn_zone_simple.gateway_zone.id
			}

			resource "proxmox_sdn_subnet" "gateway_subnet" {
				cidr    = "10.40.0.0/24"
				vnet    = proxmox_sdn_vnet.gateway_vnet.id
				gateway = "192.168.1.1"
			}`,
			"192.168.1.1 must be within the subnet 10.40.0.0/24",
		},
		{
			"dhcp range outside subnet",
			`
			resource "proxmox_sdn_zone_simple" "dhcp_range_zone" {
				id    = "dhcprng3"
				nodes = ["{{.NodeName}}"]
			}

			resource "proxmox_sdn_vnet" "dhcp_range_vnet" {
				id     = "dhcprng3"
				zone   = proxmox_sdn_zone_simple.dhcp_range_zone.id
			}

			resource "proxmox_sdn_subnet" "dhcp_range_subnet" {
				cidr = "10.50.0.0/24"
				vnet = proxmox_sdn_vnet.dhcp_range_vnet.id
				dhcp_range = {
					start_address = "192.168.1.10"
					end_address   = "192.168.1.20"
				}
			}`,
			"End address 192.168.1.20 must be within the subnet 10.50.0.0/24",
		},
		{
			"dhcp range start after end",
			`
			resource "proxmox_sdn_zone_simple" "dhcp_order_zone" {
				id    = "dhcpordz"
				nodes = ["{{.NodeName}}"]
			}

			resource "proxmox_sdn_vnet" "dhcp_order_vnet" {
				id     = "dhcpordv"
				zone   = proxmox_sdn_zone_simple.dhcp_order_zone.id
			}

			resource "proxmox_sdn_subnet" "dhcp_order_subnet" {
				cidr = "10.70.0.0/24"
				vnet = proxmox_sdn_vnet.dhcp_order_vnet.id
				dhcp_range = {
					start_address = "10.70.0.50"
					end_address   = "10.70.0.10"
				}
			}`,
			"10.70.0.50 must be less than or equal to end address 10.70.0.10",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: te.AccProviders,
				Steps: []resource.TestStep{
					{
						Config:      te.RenderConfig(tt.config),
						ExpectError: regexp.MustCompile(tt.error),
					},
				},
			})
		})
	}
}

func TestAccResourceSDNSubnetDHCPRangeVariable(t *testing.T) {
	te := test.InitEnvironment(t)

	cfg := te.RenderConfig(`
	variable "dhcp_range" {
		type = object({
			start_address = string
			end_address   = string
		})
		default = null
	}

	resource "proxmox_sdn_zone_simple" "dhcp_var_zone" {
		id    = "dhcpvarz"
		nodes = ["{{.NodeName}}"]
		depends_on = [
			proxmox_sdn_applier.finalizer
		]
	}

	resource "proxmox_sdn_vnet" "dhcp_var_vnet" {
		id   = "dhcpvarv"
		zone = proxmox_sdn_zone_simple.dhcp_var_zone.id
	}

	resource "proxmox_sdn_subnet" "dhcp_var_subnet" {
		cidr       = "172.41.0.0/24"
		vnet       = proxmox_sdn_vnet.dhcp_var_vnet.id
		gateway    = "172.41.0.1"
		dhcp_range = var.dhcp_range
	}

	resource "proxmox_sdn_applier" "dhcp_var_applier" {
		depends_on = [
			proxmox_sdn_subnet.dhcp_var_subnet
		]
	}

	resource "proxmox_sdn_applier" "finalizer" {}`)

	noRange := test.NoResourceAttributesSet("proxmox_sdn_subnet.dhcp_var_subnet", []string{
		"dhcp_range.start_address",
		"dhcp_range.end_address",
	})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check:  noRange,
			},
			{
				Config:          cfg,
				ConfigVariables: dhcpRangeVariable("172.41.0.10", "172.41.0.50"),
				Check: test.ResourceAttributes("proxmox_sdn_subnet.dhcp_var_subnet", map[string]string{
					"dhcp_range.start_address": "172.41.0.10",
					"dhcp_range.end_address":   "172.41.0.50",
				}),
			},
			{
				Config: cfg,
				Check:  noRange,
			},
		},
	})
}

func TestUnitResourceSDNSubnet_DHCPRangeVariable(t *testing.T) {
	t.Parallel()

	te := test.InitEnvironment(t)

	tests := []struct {
		name      string
		variables config.Variables
		error     string
	}{
		{"null", nil, ""},
		{"valid range", dhcpRangeVariable("10.10.1.10", "10.10.1.50"), ""},
		{
			"start address outside subnet",
			dhcpRangeVariable("10.10.0.10", "10.10.1.50"),
			`Start address 10\.10\.0\.10 must be within the subnet`,
		},
		{
			"end address outside subnet",
			dhcpRangeVariable("10.10.1.10", "10.10.2.50"),
			`End address 10\.10\.2\.50 must be within the subnet`,
		},
		{
			"start address after end address",
			dhcpRangeVariable("10.10.1.50", "10.10.1.10"),
			`Start address 10\.10\.1\.50 must be less than or equal to end address`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			step := resource.TestStep{
				Config: te.RenderConfig(`
				variable "dhcp_range" {
					type = object({
						start_address = string
						end_address   = string
					})
					default = null
				}

				resource "proxmox_sdn_subnet" "dhcp_var_subnet" {
					cidr       = "10.10.1.0/24"
					vnet       = "dhcpvarv"
					gateway    = "10.10.1.1"
					dhcp_range = var.dhcp_range
				}`),
				ConfigVariables:    tt.variables,
				PlanOnly:           true,
				ExpectNonEmptyPlan: tt.error == "",
			}

			if tt.error != "" {
				step.ExpectError = regexp.MustCompile(tt.error)
			}

			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: te.AccProviders,
				Steps:                    []resource.TestStep{step},
			})
		})
	}
}

func dhcpRangeVariable(start, end string) config.Variables {
	return config.Variables{
		"dhcp_range": config.ObjectVariable(map[string]config.Variable{
			"start_address": config.StringVariable(start),
			"end_address":   config.StringVariable(end),
		}),
	}
}
