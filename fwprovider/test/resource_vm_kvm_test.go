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
	"fmt"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccResourceVMKVM(t *testing.T) {
	t.Parallel()

	te := InitEnvironment(t)

	const name = "proxmox_virtual_environment_vm.test"

	var id string

	config := func(started bool) string {
		return te.RenderConfig(fmt.Sprintf(`
			resource "proxmox_virtual_environment_vm" "test" {
				node_name = "{{.NodeName}}"
				name      = "test-kvm"
				kvm       = true
				started   = %t
				on_boot   = false
			}`, started))
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{Config: config(false), Check: resource.ComposeTestCheckFunc(
				captureVMID(name, &id), checkVMStatus(te, &id, "stopped"),
				ResourceAttributes(name, map[string]string{"kvm": "true", "on_boot": "false"}),
			)},
			{RefreshState: true},
			{Config: config(true), Check: checkVMStatus(te, &id, "running")},
			{Config: config(false), Check: checkVMStatus(te, &id, "stopped")},
		},
	})
}

func TestAccResourceVMKVMClone(t *testing.T) {
	t.Parallel()

	te := InitEnvironment(t)
	const name = "proxmox_virtual_environment_vm.clone"

	var id string

	config := func(setting string) string {
		return te.RenderConfig(`
			resource "proxmox_virtual_environment_vm" "source" {
				node_name = "{{.NodeName}}"
				name      = "test-kvm-source"
				kvm       = false
				started   = false
				on_boot   = false
			}

			resource "proxmox_virtual_environment_vm" "clone" {
				node_name = "{{.NodeName}}"
				name      = "test-kvm-clone"
				started   = false
				on_boot   = false
				` + setting + `

				clone {
					vm_id = proxmox_virtual_environment_vm.source.vm_id
				}
			}`)
	}

	check := func(enabled bool) resource.TestCheckFunc {
		return resource.ComposeTestCheckFunc(
			captureVMID(name, &id),
			checkVMStatus(te, &id, "stopped"),
			resource.TestCheckResourceAttr(name, "kvm", strconv.FormatBool(enabled)),
			resource.TestCheckResourceAttrWith(name, "vm_id", func(value string) error {
				vmID, err := strconv.Atoi(value)
				if err != nil {
					return fmt.Errorf("parse clone ID: %w", err)
				}

				vm, err := te.NodeClient().VM(vmID).GetVM(t.Context())
				if err != nil {
					return fmt.Errorf("read clone: %w", err)
				}

				if actual := vm.KVMEnabled == nil || bool(*vm.KVMEnabled); actual != enabled {
					return fmt.Errorf("expected kvm=%t on clone, got %t", enabled, actual)
				}

				return nil
			}),
		)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{Config: config(""), Check: check(false)},
			{RefreshState: true, Check: check(false)},
			{Config: config("kvm = true"), Check: check(true)},
			{Config: config(""), PlanOnly: true},
		},
	})
}
