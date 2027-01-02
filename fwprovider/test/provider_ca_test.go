//go:build acceptance || all

//testacc:tier=light
//testacc:resource=misc

/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package test

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// Use the same PEM and endpoint as the caller, including the path through
// each provider. Authentication remains in the test environment.
func TestAccProviderCAFile(t *testing.T) {
	path := os.Getenv("PROXMOX_VE_CA_FILE")
	if path == "" {
		t.Skip("set PROXMOX_VE_CA_FILE to the test endpoint CA bundle")
	}

	te := InitEnvironment(t)
	config := te.RenderConfig(`data "proxmox_virtual_environment_version" "test" {}`)
	explicit := strings.Replace(config, `provider "proxmox" {`, fmt.Sprintf("provider \"proxmox\" {\n ca_file = %q\n", path), 1)
	version := resource.TestCheckResourceAttrSet("data.proxmox_virtual_environment_version.test", "version")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		Steps: []resource.TestStep{
			{Config: config, Check: version},
			{Config: explicit, Check: version},
		},
	})
}
