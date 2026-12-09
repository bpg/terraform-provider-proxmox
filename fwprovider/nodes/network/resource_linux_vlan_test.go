//go:build acceptance || all

//testacc:tier=heavy
//testacc:resource=network

/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package network_test

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"testing"

	"github.com/brianvoe/gofakeit/v7"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/bpg/terraform-provider-proxmox/fwprovider/test"
)

const (
	accTestLinuxVLANName = "proxmox_network_linux_vlan.test"
)

func TestAccResourceLinuxVLAN(t *testing.T) {
	te := test.InitEnvironment(t)

	iface := os.Getenv("PROXMOX_VE_ACC_IFACE_NAME")
	if iface == "" {
		iface = "ens18"
	}

	vlan1 := gofakeit.Number(10, 4094)
	customName := fmt.Sprintf("iface_%s", gofakeit.LetterN(6))
	vlan2 := gofakeit.Number(10, 4094)
	ipV4cidr := fmt.Sprintf("%s/24", gofakeit.IPv4Address())

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			// Create and Read testing
			{
				Config: te.RenderConfig(testAccResourceLinuxVLANCreatedConfig(iface, vlan1)),
				Check:  testAccResourceLinuxVLANCreatedCheck(iface, vlan1),
			},
			// ImportState testing
			{
				ResourceName:      accTestLinuxVLANName,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"timeout_reload",
				},
			},
			// Create and Read with a custom name
			{
				Config: te.RenderConfig(testAccResourceLinuxVLANCustomNameCreatedConfig(customName, iface, vlan2)),
				Check:  testAccResourceLinuxVLANCustomNameCreatedCheck(customName, iface, vlan2),
				// PVE API is unreliable. Sometimes it returns a wrong VLAN ID for this second interface.
				SkipFunc: func() (bool, error) {
					return true, nil
				},
			},
			// Update testing
			{
				Config: te.RenderConfig(testAccResourceLinuxVLANUpdatedConfig(iface, vlan1, ipV4cidr)),
				Check:  testAccResourceLinuxVLANUpdatedCheck(iface, vlan1, ipV4cidr),
			},
			// Update testing (remove addresses)
			{
				Config: te.RenderConfig(testAccResourceLinuxVLANAddressRemovedConfig(iface, vlan1)),
				Check:  testAccResourceLinuxVLANAddressRemovedCheck(iface, vlan1),
			},
		},
	})
}

func testAccResourceLinuxVLANCreatedConfig(iface string, vlan int) string {
	return fmt.Sprintf(`
	resource "proxmox_network_linux_vlan" "test" {
		comment = "created by terraform"
		mtu = 1499
		name = "%s.%d"
		node_name = "{{.NodeName}}"
		timeout_reload = 60
	}
	`, iface, vlan)
}

func testAccResourceLinuxVLANCreatedCheck(iface string, vlan int) resource.TestCheckFunc {
	return resource.ComposeTestCheckFunc(
		resource.TestCheckResourceAttr(accTestLinuxVLANName, "comment", "created by terraform"),
		resource.TestCheckResourceAttr(accTestLinuxVLANName, "interface", iface),
		resource.TestCheckResourceAttr(accTestLinuxVLANName, "name", fmt.Sprintf("%s.%d", iface, vlan)),
		resource.TestCheckResourceAttr(accTestLinuxVLANName, "vlan", strconv.Itoa(vlan)),
		resource.TestCheckResourceAttr(accTestLinuxVLANName, "timeout_reload", "60"),
		resource.TestCheckResourceAttrSet(accTestLinuxVLANName, "id"),
	)
}

func testAccResourceLinuxVLANCustomNameCreatedConfig(name string, iface string, vlan int) string {
	return fmt.Sprintf(`
	resource "proxmox_network_linux_vlan" "%s" {
		comment = "created by terraform"
		interface = "%s"
		mtu = 1499
		name = "%s"
		node_name = "{{.NodeName}}"
		timeout_reload = 60
		vlan = %d
	}
	`, name, iface, name, vlan)
}

func testAccResourceLinuxVLANCustomNameCreatedCheck(name string, iface string, vlan int) resource.TestCheckFunc {
	resourceName := fmt.Sprintf("proxmox_network_linux_vlan.%s", name)

	return resource.ComposeTestCheckFunc(
		resource.TestCheckResourceAttr(resourceName, "comment", "created by terraform"),
		resource.TestCheckResourceAttr(resourceName, "interface", iface),
		resource.TestCheckResourceAttr(resourceName, "name", name),
		resource.TestCheckResourceAttr(resourceName, "vlan", strconv.Itoa(vlan)),
		resource.TestCheckResourceAttr(resourceName, "timeout_reload", "60"),
		resource.TestCheckResourceAttrSet(resourceName, "id"),
	)
}

func testAccResourceLinuxVLANUpdatedConfig(iface string, vlan int, ipV4cidr string) string {
	return fmt.Sprintf(`
	resource "proxmox_network_linux_vlan" "test" {
		address = "%s"
		address6 = "FE80:0000:0000:0000:0202:B3FF:FE1E:8329/64"
		comment = "updated by terraform"
		name = "%s.%d"
		node_name = "{{.NodeName}}"
		timeout_reload = 60
	}
	`, ipV4cidr, iface, vlan)
}

func testAccResourceLinuxVLANUpdatedCheck(iface string, vlan int, ipV4cidr string) resource.TestCheckFunc {
	return resource.ComposeTestCheckFunc(
		resource.TestCheckResourceAttr(accTestLinuxVLANName, "address", ipV4cidr),
		resource.TestCheckResourceAttr(accTestLinuxVLANName, "address6", "FE80:0000:0000:0000:0202:B3FF:FE1E:8329/64"),
		resource.TestCheckResourceAttr(accTestLinuxVLANName, "comment", "updated by terraform"),
		resource.TestCheckResourceAttr(accTestLinuxVLANName, "interface", iface),
		resource.TestCheckResourceAttr(accTestLinuxVLANName, "name", fmt.Sprintf("%s.%d", iface, vlan)),
		resource.TestCheckResourceAttr(accTestLinuxVLANName, "vlan", strconv.Itoa(vlan)),
		resource.TestCheckResourceAttr(accTestLinuxVLANName, "timeout_reload", "60"),
		resource.TestCheckNoResourceAttr(accTestLinuxVLANName, "mtu"),
		resource.TestCheckResourceAttrSet(accTestLinuxVLANName, "id"),
	)
}

func testAccResourceLinuxVLANAddressRemovedConfig(iface string, vlan int) string {
	return fmt.Sprintf(`
	resource "proxmox_network_linux_vlan" "test" {
		comment = "updated by terraform"
		name = "%s.%d"
		node_name = "{{.NodeName}}"
		timeout_reload = 60
	}
	`, iface, vlan)
}

func testAccResourceLinuxVLANAddressRemovedCheck(iface string, vlan int) resource.TestCheckFunc {
	return resource.ComposeTestCheckFunc(
		test.NoResourceAttributesSet(accTestLinuxVLANName, []string{
			"address",
			"address6",
			"gateway",
			"gateway6",
			"mtu",
		}),
		test.ResourceAttributes(accTestLinuxVLANName, map[string]string{
			"comment":   "updated by terraform",
			"interface": iface,
			"name":      fmt.Sprintf("%s.%d", iface, vlan),
			"vlan":      strconv.Itoa(vlan),
		}),
		test.ResourceAttributesSet(accTestLinuxVLANName, []string{
			"id",
		}),
	)
}

func TestAccResourceLinuxVLANAutostart(t *testing.T) {
	te := test.InitEnvironment(t)

	parent := os.Getenv("PROXMOX_VE_ACC_IFACE_NAME")
	if parent == "" {
		parent = "ens18"
	}

	iface := fmt.Sprintf("%s.%d", parent, gofakeit.Number(10, 4094))
	ipV4cidr := fmt.Sprintf("%s/24", gofakeit.IPv4Address())

	config := func(autostart bool) string {
		return te.RenderConfig(fmt.Sprintf(`
		resource "proxmox_network_linux_vlan" "test" {
			name           = "%s"
			node_name      = "{{.NodeName}}"
			address        = "%s"
			autostart      = %t
			timeout_reload = 60
		}`, iface, ipV4cidr, autostart))
	}

	check := func(autostart bool) resource.TestCheckFunc {
		return resource.ComposeTestCheckFunc(
			test.ResourceAttributes(accTestLinuxVLANName, map[string]string{
				"address":   ipV4cidr,
				"autostart": strconv.FormatBool(autostart),
			}),
			checkInterfaceAutostart(te, iface, autostart),
		)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: config(false),
				Check:  check(false),
			},
			{
				ResourceName:      accTestLinuxVLANName,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"timeout_reload",
				},
			},
			{
				Config: config(true),
				Check:  check(true),
			},
			{
				Config: config(false),
				Check:  check(false),
			},
		},
	})
}

func TestAccResourceLinuxVLANReload(t *testing.T) {
	te := test.InitEnvironment(t)

	parent := os.Getenv("PROXMOX_VE_ACC_IFACE_NAME")
	if parent == "" {
		parent = "ens18"
	}

	vlan := gofakeit.Number(10, 4094)
	iface := fmt.Sprintf("%s.%d", parent, vlan)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(fmt.Sprintf(`
				resource "proxmox_network_linux_vlan" "test" {
					name      = "%s"
					node_name = "{{.NodeName}}"
					reload    = false
				}`, iface)),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_network_linux_vlan.test", map[string]string{
						"reload": "false",
					}),
					checkInterfaceActive(te, iface, false),
				),
			},
			{
				Config: te.RenderConfig(fmt.Sprintf(`
				resource "proxmox_network_linux_vlan" "test" {
					name      = "%s"
					node_name = "{{.NodeName}}"
					reload    = true
				}`, iface)),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_network_linux_vlan.test", map[string]string{
						"reload": "true",
					}),
					checkInterfaceActive(te, iface, true),
				),
			},
		},
	})
}

func TestAccResourceLinuxVLANStagedDestroy(t *testing.T) {
	te := test.InitEnvironment(t)

	parent := os.Getenv("PROXMOX_VE_ACC_IFACE_NAME")
	if parent == "" {
		parent = "ens18"
	}

	vlan := gofakeit.Number(10, 4094)
	iface := fmt.Sprintf("%s.%d", parent, vlan)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		CheckDestroy:             checkStagedDestroy(te),
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(fmt.Sprintf(`
				resource "proxmox_network_linux_vlan" "test" {
					name      = "%s"
					node_name = "{{.NodeName}}"
				}`, iface)),
				Check: resource.ComposeTestCheckFunc(
					checkInterfaceActive(te, iface, true),
					checkNodePendingChanges(te, false),
				),
			},
			{
				Config: te.RenderConfig(fmt.Sprintf(`
				resource "proxmox_network_linux_vlan" "test" {
					name      = "%s"
					node_name = "{{.NodeName}}"
					reload    = false
				}`, iface)),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_network_linux_vlan.test", map[string]string{
						"reload": "false",
					}),
					checkInterfaceActive(te, iface, true),
					checkNodePendingChanges(te, false),
				),
			},
		},
	})
}

func TestAccResourceLinuxVLANCreateRollsBackOnReadMiss(t *testing.T) {
	te := test.InitEnvironment(t)

	parent := os.Getenv("PROXMOX_VE_ACC_IFACE_NAME")
	if parent == "" {
		parent = "ens18"
	}

	iface := fmt.Sprintf("%s.%d", parent, gofakeit.Number(10, 4094))
	cleanupStagedInterface(t, te, iface)

	endpoint := newInterfaceListDropProxy(t, iface)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(fmt.Sprintf(`
				resource "proxmox_network_linux_vlan" "test_rollback" {
					name           = "%s"
					node_name      = "{{.NodeName}}"
					timeout_reload = 60
				}
				`, iface), test.WithInsecureEndpoint(endpoint)),
				ExpectError: regexp.MustCompile(`not found after creation`),
			},
		},
	})

	requireInterfaceNotStaged(t, te, iface)
}
