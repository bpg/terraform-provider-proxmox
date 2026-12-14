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
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/bpg/terraform-provider-proxmox/fwprovider/test"
)

// skipUnlessOVS skips the test unless PROXMOX_VE_ACC_OVS is set and every named variable has a value, and returns
// the values in order.
func skipUnlessOVS(t *testing.T, vars ...string) []string {
	t.Helper()

	if os.Getenv("PROXMOX_VE_ACC_OVS") == "" {
		t.Skip("skipping: PROXMOX_VE_ACC_OVS must be set on a node with openvswitch-switch installed")
	}

	values := make([]string, 0, len(vars))

	for _, v := range vars {
		value := os.Getenv(v)
		if value == "" {
			t.Skipf("skipping: %s must be set to a free eth-type interface (see TestAccResourceLinuxBond)", v)
		}

		values = append(values, value)
	}

	return values
}

// checkOVSBridgePorts asserts the bridge's `ovs_ports` on the node, whatever the provider reports in `ports`.
func checkOVSBridgePorts(te *test.Environment, bridge string, want ...string) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		iface, err := te.NodeClient().GetNetworkInterface(context.Background(), bridge)
		if err != nil {
			return fmt.Errorf("reading bridge %q: %w", bridge, err)
		}

		var got []string

		if iface.OVSPorts != nil {
			got = strings.Fields(*iface.OVSPorts)
		}

		slices.Sort(got)

		want = slices.Clone(want)
		slices.Sort(want)

		if !slices.Equal(got, want) {
			return fmt.Errorf("bridge %q: ovs_ports = %v, want %v", bridge, got, want)
		}

		return nil
	}
}

// checkInterfaceType asserts the type PVE reports for an interface, e.g. that an internal port is still an
// OVSIntPort after the bridge was updated.
func checkInterfaceType(te *test.Environment, name, want string) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		iface, err := te.NodeClient().GetNetworkInterface(context.Background(), name)
		if err != nil {
			return fmt.Errorf("reading interface %q: %w", name, err)
		}

		if iface.Type != want {
			return fmt.Errorf("interface %q: type = %q, want %q", name, iface.Type, want)
		}

		return nil
	}
}
