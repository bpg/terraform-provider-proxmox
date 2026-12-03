//go:build acceptance || all

//testacc:tier=heavy
//testacc:resource=vm

/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package test

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/stretchr/testify/require"
)

func TestAccResourceVMCreateNoWorkerUPID(t *testing.T) {
	tests := []struct {
		name   string
		config string
	}{
		{
			name: "sdk vm",
			config: `
			resource "proxmox_virtual_environment_vm" "test" {
				node_name = "{{.NodeName}}"
				vm_id     = {{.TestVMID}}
				name      = "test-create-no-worker"
				started   = false
			}`,
		},
		{
			name: "framework vm",
			config: `
			resource "proxmox_vm" "test" {
				node_name = "{{.NodeName}}"
				id        = {{.TestVMID}}
				name      = "test-create-no-worker"
			}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			te := InitEnvironment(t)
			vmID := 100000 + rand.Intn(99999)
			te.AddTemplateVars(map[string]any{"TestVMID": vmID})

			cleanup := fmt.Sprintf("qm unlock %d && qm destroy %d", vmID, vmID)

			t.Cleanup(func() {
				nodeExecRootCleanup(te, fmt.Sprintf("if [ -e /etc/pve/qemu-server/%d.conf ]; then %s; fi", vmID, cleanup))
			})

			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: te.AccProviders,
				Steps: []resource.TestStep{
					{
						PreConfig:   func() { forceNoWorkerUPID(te) },
						Config:      te.RenderConfig(tt.config),
						ExpectError: regexp.MustCompile(`(?s)got\s+no\s+worker\s+upid.*qm\s+unlock\s+` + fmt.Sprint(vmID)),
					},
					{
						PreConfig: func() { te.ExecuteNodeCommands([]string{stopNoWorkerUPID, cleanup}) },
						Config:    te.RenderConfig(tt.config),
					},
				},
			})
		})
	}
}

func TestAccResourceVMUpdateNoWorkerUPID(t *testing.T) {
	tests := []struct {
		name     string
		resource string
		config   string
	}{
		{
			name:     "sdk vm",
			resource: "proxmox_virtual_environment_vm.test",
			config: `
			resource "proxmox_virtual_environment_vm" "test" {
				node_name   = "{{.NodeName}}"
				name        = "test-update-no-worker"
				description = "{{.Description}}"
				started     = false
			}`,
		},
		{
			name:     "framework vm",
			resource: "proxmox_vm.test",
			config: `
			resource "proxmox_vm" "test" {
				node_name   = "{{.NodeName}}"
				name        = "test-update-no-worker"
				description = "{{.Description}}"
			}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			te := InitEnvironment(t)

			config := func(description string) string {
				te.AddTemplateVars(map[string]any{"Description": description})
				return te.RenderConfig(tt.config)
			}

			logPath := filepath.Join(t.TempDir(), "provider.log")
			t.Setenv("TF_LOG", "WARN")
			t.Setenv("TF_LOG_PATH", logPath)

			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: te.AccProviders,
				Steps: []resource.TestStep{
					{
						Config: config("before"),
					},
					{
						// PVE never runs a worker it failed to start, so the update is sent again and goes through.
						// The signals stop after 1s, which leaves the last attempt spare.
						PreConfig: func() { forceNoWorkerUPIDFor(te, 1) },
						Config:    config("after"),
						Check:     ResourceAttributes(tt.resource, map[string]string{"description": "after"}),
					},
				},
			})

			raw, err := os.ReadFile(logPath)
			require.NoError(t, err)

			log := string(raw)
			require.True(t, strings.Contains(log, "retrying VM config update"), "the update was not retried")
			require.True(t, strings.Contains(log, "got no worker upid"), "the update did not fail with a failed worker start")
		})
	}
}

// stopNoWorkerUPID stops the signals forceNoWorkerUPID started; [s] keeps pkill from matching the shell that runs it.
const stopNoWorkerUPID = "pkill -f 'perl -MTime::HiRe[s]=usleep' || true"

// forceNoWorkerUPID makes the node's next task start fail with "got no worker upid": SIGCHLD interrupts pvedaemon's
// wait for a new worker's UPID. A create can run helper commands before it forks its worker, so every new child of a
// pvedaemon worker in the 2s after the first one gets the signals. Signals sent before any fork fail the request
// before it reaches the task start.
func forceNoWorkerUPID(te *Environment) {
	te.t.Helper()

	forceNoWorkerUPIDFor(te, 2)
}

// forceNoWorkerUPIDFor is forceNoWorkerUPID with the signals lasting the given number of seconds after the first child.
func forceNoWorkerUPIDFor(te *Environment, seconds int) {
	te.t.Helper()

	te.t.Cleanup(func() { nodeExecRootCleanup(te, stopNoWorkerUPID) })

	te.ExecuteNodeCommands([]string{
		`(nohup timeout 60 perl -MTime::HiRes=usleep,time -e '` +
			`sub kids { open(my $f, "<", "/proc/$_[0]/task/$_[0]/children") or return; split " ", <$f> // "" } ` +
			`my %old = map { $_ => 1 } map { kids($_) } @ARGV; my $stop; ` +
			`while (!$stop || time < $stop) { for my $w (@ARGV) { my @new = grep { !$old{$_} } kids($w) or next; ` +
			`$old{$_} = 1 for @new; $stop //= time + ` + fmt.Sprint(seconds) + `; ` +
			`my $end = time + 0.02; while (time < $end) { kill "CHLD", $w; usleep 20 } } }' ` +
			`$(pgrep -f '^pvedaemon worker') >/dev/null 2>&1 </dev/null &)`,
		"sleep 1",
	})
}
