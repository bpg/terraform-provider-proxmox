/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package resource

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/stretchr/testify/require"

	"github.com/bpg/terraform-provider-proxmox/proxmox/api"
	"github.com/bpg/terraform-provider-proxmox/proxmox/nodes"
	"github.com/bpg/terraform-provider-proxmox/proxmox/nodes/vms"
	"github.com/bpg/terraform-provider-proxmox/proxmox/types"
	"github.com/bpg/terraform-provider-proxmox/proxmoxtf/resource/vm/disk"
	"github.com/bpg/terraform-provider-proxmox/proxmoxtf/resource/vm/network"
	"github.com/bpg/terraform-provider-proxmox/proxmoxtf/test"
)

// TestVMInstantiation tests whether the VM instance can be instantiated.
func TestVMInstantiation(t *testing.T) {
	t.Parallel()

	r := VM()
	if r == nil {
		t.Fatalf("Cannot instantiate VM")
	}
}

func TestVMChangedOrRemovedSlotsFromValues(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		oldValue       []any
		newValue       []any
		slotKey        string
		fallbackPrefix string
		expected       []string
	}{
		{
			name: "hostpci removal",
			oldValue: []any{
				map[string]any{mkHostPCIDevice: "hostpci0", mkHostPCIDeviceID: "0000:81:00.0"},
			},
			newValue:       []any{},
			slotKey:        mkHostPCIDevice,
			fallbackPrefix: "hostpci",
			expected:       []string{"hostpci0"},
		},
		{
			name: "hostpci same slot replacement",
			oldValue: []any{
				map[string]any{mkHostPCIDevice: "hostpci0", mkHostPCIDeviceID: "0000:81:00.0"},
			},
			newValue: []any{
				map[string]any{mkHostPCIDevice: "hostpci0", mkHostPCIDeviceID: "0000:82:00.0"},
			},
			slotKey:        mkHostPCIDevice,
			fallbackPrefix: "hostpci",
			expected:       []string{"hostpci0"},
		},
		{
			name: "hostpci addition only",
			oldValue: []any{
				map[string]any{mkHostPCIDevice: "hostpci0", mkHostPCIDeviceID: "0000:81:00.0"},
			},
			newValue: []any{
				map[string]any{mkHostPCIDevice: "hostpci0", mkHostPCIDeviceID: "0000:81:00.0"},
				map[string]any{mkHostPCIDevice: "hostpci1", mkHostPCIDeviceID: "0000:82:00.0"},
			},
			slotKey:        mkHostPCIDevice,
			fallbackPrefix: "hostpci",
			expected:       []string{},
		},
		{
			name: "usb positional replacement",
			oldValue: []any{
				map[string]any{mkHostUSBDevice: "1234:0001"},
				map[string]any{mkHostUSBDevice: "1234:0002"},
			},
			newValue: []any{
				map[string]any{mkHostUSBDevice: "1234:0001"},
				map[string]any{mkHostUSBDevice: "1234:0003"},
			},
			slotKey:        "",
			fallbackPrefix: "usb",
			expected:       []string{"usb1"},
		},
		{
			name: "numa removal keeps configured slot",
			oldValue: []any{
				map[string]any{mkNUMADevice: "numa2", mkNUMACPUIDs: "0;1", mkNUMAMemory: 1024},
			},
			newValue:       []any{},
			slotKey:        mkNUMADevice,
			fallbackPrefix: "numa",
			expected:       []string{"numa2"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			actual := vmChangedOrRemovedSlotsFromValues(tt.oldValue, tt.newValue, tt.slotKey, tt.fallbackPrefix)

			require.Equal(t, tt.expected, actual)
		})
	}
}

func TestVMAppendMissingDeviceDeletesKeepsConfiguredNonSequentialSlots(t *testing.T) {
	t.Parallel()

	configuredDevices := map[string]struct{}{
		"hostpci5": {},
	}
	preMigrationDeletePlan := vmPreMigrationDeletePlan{
		set: map[string]struct{}{
			"hostpci3": {},
		},
	}

	actual := vmAppendMissingDeviceDeletes(nil, "hostpci", 8, configuredDevices, preMigrationDeletePlan)

	require.Equal(t, []string{"hostpci0", "hostpci1", "hostpci2", "hostpci4", "hostpci6", "hostpci7"}, actual)
}

func TestVMGetNumaDeviceObjectsKeepsConfiguredNonSequentialSlot(t *testing.T) {
	t.Parallel()

	resourceData := schema.TestResourceDataRaw(t, VM().Schema, map[string]any{
		mkNUMA: []any{
			map[string]any{
				mkNUMADevice:        "numa5",
				mkNUMACPUIDs:        "0;1",
				mkNUMAHostNodeNames: "0",
				mkNUMAMemory:        1024,
				mkNUMAPolicy:        "preferred",
			},
		},
	})

	actual := vmGetNumaDeviceObjects(resourceData)

	require.Len(t, actual, 1)
	require.Contains(t, actual, 5)
	require.NotContains(t, actual, 0)
	require.Equal(t, []string{"0", "1"}, actual[5].CPUIDs)
	require.NotNil(t, actual[5].Memory)
	require.Equal(t, 1024, *actual[5].Memory)
	require.NotNil(t, actual[5].HostNodeNames)
	require.Equal(t, []string{"0"}, *actual[5].HostNodeNames)
	require.NotNil(t, actual[5].Policy)
	require.Equal(t, "preferred", *actual[5].Policy)
}

// TestVMSchema tests the VM schema.
func TestVMSchema(t *testing.T) {
	t.Parallel()

	s := VM().Schema

	test.AssertRequiredArguments(t, s, []string{
		mkNodeName,
	})

	test.AssertOptionalArguments(t, s, []string{
		mkACPI,
		mkAgent,
		mkAudioDevice,
		mkBIOS,
		mkBootOrder,
		mkCDROM,
		mkClone,
		mkCPU,
		mkDescription,
		disk.MkDisk,
		mkEFIDisk,
		mkInitialization,
		mkHostPCI,
		mkHostUSB,
		mkKeyboardLayout,
		mkKVMArguments,
		mkMachine,
		mkMemory,
		mkName,
		network.MkNetworkDevice,
		mkOperatingSystem,
		mkPoolID,
		mkSerialDevice,
		mkStarted,
		mkTabletDevice,
		mkTemplate,
		mkVirtiofs,
		mkVMID,
		mkSCSIHardware,
	})

	test.AssertValueTypes(t, s, map[string]schema.ValueType{
		mkACPI:            schema.TypeBool,
		mkAgent:           schema.TypeList,
		mkAudioDevice:     schema.TypeList,
		mkBIOS:            schema.TypeString,
		mkBootOrder:       schema.TypeList,
		mkCDROM:           schema.TypeList,
		mkCPU:             schema.TypeList,
		mkDescription:     schema.TypeString,
		disk.MkDisk:       schema.TypeList,
		mkEFIDisk:         schema.TypeList,
		mkHostPCI:         schema.TypeList,
		mkHostUSB:         schema.TypeList,
		mkInitialization:  schema.TypeList,
		mkKeyboardLayout:  schema.TypeString,
		mkKVMArguments:    schema.TypeString,
		mkMachine:         schema.TypeString,
		mkMemory:          schema.TypeList,
		mkName:            schema.TypeString,
		mkOperatingSystem: schema.TypeList,
		mkPoolID:          schema.TypeString,
		mkSerialDevice:    schema.TypeList,
		mkStarted:         schema.TypeBool,
		mkTabletDevice:    schema.TypeBool,
		mkTemplate:        schema.TypeBool,
		mkVirtiofs:        schema.TypeList,
		mkVMID:            schema.TypeInt,
		mkSCSIHardware:    schema.TypeString,
	})

	agentSchema := test.AssertNestedSchemaExistence(t, s, mkAgent)

	test.AssertOptionalArguments(t, agentSchema, []string{
		mkAgentEnabled,
		mkAgentTimeout,
		mkAgentTrim,
		mkAgentType,
	})

	test.AssertValueTypes(t, agentSchema, map[string]schema.ValueType{
		mkAgentEnabled: schema.TypeBool,
		mkAgentTrim:    schema.TypeBool,
		mkAgentType:    schema.TypeString,
	})

	audioDeviceSchema := test.AssertNestedSchemaExistence(t, s, mkAudioDevice)

	test.AssertOptionalArguments(t, audioDeviceSchema, []string{
		mkAudioDeviceDevice,
		mkAudioDeviceDriver,
	})

	test.AssertValueTypes(t, audioDeviceSchema, map[string]schema.ValueType{
		mkAudioDeviceDevice: schema.TypeString,
		mkAudioDeviceDriver: schema.TypeString,
	})

	cdromSchema := test.AssertNestedSchemaExistence(t, s, mkCDROM)

	test.AssertOptionalArguments(t, cdromSchema, []string{
		mkCDROMEnabled,
		mkCDROMFileID,
	})

	test.AssertValueTypes(t, cdromSchema, map[string]schema.ValueType{
		mkCDROMEnabled: schema.TypeBool,
		mkCDROMFileID:  schema.TypeString,
	})

	cloneSchema := test.AssertNestedSchemaExistence(t, s, mkClone)

	test.AssertRequiredArguments(t, cloneSchema, []string{
		mkCloneVMID,
	})

	test.AssertOptionalArguments(t, cloneSchema, []string{
		mkCloneDatastoreID,
		mkCloneNodeName,
	})

	test.AssertValueTypes(t, cloneSchema, map[string]schema.ValueType{
		mkCloneDatastoreID: schema.TypeString,
		mkCloneNodeName:    schema.TypeString,
		mkCloneVMID:        schema.TypeInt,
	})

	cpuSchema := test.AssertNestedSchemaExistence(t, s, mkCPU)

	test.AssertOptionalArguments(t, cpuSchema, []string{
		mkCPUArchitecture,
		mkCPUCores,
		mkCPUFlags,
		mkCPUHotplugged,
		mkCPUNUMA,
		mkCPUSockets,
		mkCPUType,
		mkCPUUnits,
	})

	test.AssertValueTypes(t, cpuSchema, map[string]schema.ValueType{
		mkCPUArchitecture: schema.TypeString,
		mkCPUCores:        schema.TypeInt,
		mkCPUFlags:        schema.TypeList,
		mkCPUHotplugged:   schema.TypeInt,
		mkCPUNUMA:         schema.TypeBool,
		mkCPUSockets:      schema.TypeInt,
		mkCPUType:         schema.TypeString,
		mkCPUUnits:        schema.TypeInt,
	})

	efiDiskSchema := test.AssertNestedSchemaExistence(t, s, mkEFIDisk)

	test.AssertOptionalArguments(t, efiDiskSchema, []string{
		mkEFIDiskDatastoreID,
		mkEFIDiskFileFormat,
		mkEFIDiskType,
	})

	test.AssertValueTypes(t, efiDiskSchema, map[string]schema.ValueType{
		mkEFIDiskDatastoreID: schema.TypeString,
		mkEFIDiskFileFormat:  schema.TypeString,
		mkEFIDiskType:        schema.TypeString,
	})

	initializationSchema := test.AssertNestedSchemaExistence(
		t,
		s,
		mkInitialization,
	)

	test.AssertOptionalArguments(t, initializationSchema, []string{
		mkInitializationDatastoreID,
		mkInitializationInterface,
		mkInitializationFileFormat,
		mkInitializationDNS,
		mkInitializationIPConfig,
		mkInitializationUpgrade,
		mkInitializationUserAccount,
	})

	test.AssertValueTypes(t, initializationSchema, map[string]schema.ValueType{
		mkInitializationDatastoreID: schema.TypeString,
		mkInitializationInterface:   schema.TypeString,
		mkInitializationFileFormat:  schema.TypeString,
		mkInitializationDNS:         schema.TypeList,
		mkInitializationIPConfig:    schema.TypeList,
		mkInitializationUpgrade:     schema.TypeBool,
		mkInitializationUserAccount: schema.TypeList,
	})
	test.AssertListMaxItems(t, initializationSchema, mkInitializationIPConfig, network.MaxNetworkDevices)

	test.AssertListMaxItems(t, s, mkHostUSB, maxResourceVirtualEnvironmentVMHostUSBDevices)

	hostPCISchema := test.AssertNestedSchemaExistence(t, s, mkHostPCI)

	test.AssertOptionalArguments(t, hostPCISchema, []string{
		mkHostPCIDeviceMDev,
		mkHostPCIDevicePCIE,
		mkHostPCIDeviceROMBAR,
		mkHostPCIDeviceROMFile,
		mkHostPCIDeviceXVGA,
	})

	test.AssertValueTypes(t, hostPCISchema, map[string]schema.ValueType{
		mkHostPCIDevice:        schema.TypeString,
		mkHostPCIDeviceMDev:    schema.TypeString,
		mkHostPCIDevicePCIE:    schema.TypeBool,
		mkHostPCIDeviceROMBAR:  schema.TypeBool,
		mkHostPCIDeviceROMFile: schema.TypeString,
		mkHostPCIDeviceXVGA:    schema.TypeBool,
	})

	hostUSBSchema := test.AssertNestedSchemaExistence(t, s, mkHostUSB)

	test.AssertOptionalArguments(t, hostUSBSchema, []string{
		mkHostUSBDeviceMapping,
	})

	test.AssertValueTypes(t, hostUSBSchema, map[string]schema.ValueType{
		mkHostUSBDevice:     schema.TypeString,
		mkHostUSBDeviceUSB3: schema.TypeBool,
	})

	initializationDNSSchema := test.AssertNestedSchemaExistence(
		t,
		initializationSchema,
		mkInitializationDNS,
	)

	test.AssertOptionalArguments(t, initializationDNSSchema, []string{
		mkInitializationDNSDomain,
		mkInitializationDNSServers,
	})

	test.AssertValueTypes(t, initializationDNSSchema, map[string]schema.ValueType{
		mkInitializationDNSDomain:  schema.TypeString,
		mkInitializationDNSServers: schema.TypeList,
	})

	initializationIPConfigSchema := test.AssertNestedSchemaExistence(
		t,
		initializationSchema,
		mkInitializationIPConfig,
	)

	test.AssertOptionalArguments(t, initializationIPConfigSchema, []string{
		mkInitializationIPConfigIPv4,
		mkInitializationIPConfigIPv6,
	})

	test.AssertValueTypes(t, initializationIPConfigSchema, map[string]schema.ValueType{
		mkInitializationIPConfigIPv4: schema.TypeList,
		mkInitializationIPConfigIPv6: schema.TypeList,
	})

	initializationIPConfigIPv4Schema := test.AssertNestedSchemaExistence(
		t,
		initializationIPConfigSchema,
		mkInitializationIPConfigIPv4,
	)

	test.AssertOptionalArguments(t, initializationIPConfigIPv4Schema, []string{
		mkInitializationIPConfigIPv4Address,
		mkInitializationIPConfigIPv4Gateway,
	})

	test.AssertValueTypes(t, initializationIPConfigIPv4Schema, map[string]schema.ValueType{
		mkInitializationIPConfigIPv4Address: schema.TypeString,
		mkInitializationIPConfigIPv4Gateway: schema.TypeString,
	})

	initializationIPConfigIPv6Schema := test.AssertNestedSchemaExistence(
		t,
		initializationIPConfigSchema,
		mkInitializationIPConfigIPv6,
	)

	test.AssertOptionalArguments(t, initializationIPConfigIPv6Schema, []string{
		mkInitializationIPConfigIPv6Address,
		mkInitializationIPConfigIPv6Gateway,
	})

	test.AssertValueTypes(t, initializationIPConfigIPv6Schema, map[string]schema.ValueType{
		mkInitializationIPConfigIPv6Address: schema.TypeString,
		mkInitializationIPConfigIPv6Gateway: schema.TypeString,
	})

	initializationUserAccountSchema := test.AssertNestedSchemaExistence(
		t,
		initializationSchema,
		mkInitializationUserAccount,
	)

	test.AssertOptionalArguments(t, initializationUserAccountSchema, []string{
		mkInitializationUserAccountKeys,
		mkInitializationUserAccountPassword,
		mkInitializationUserAccountUsername,
	})

	test.AssertValueTypes(t, initializationUserAccountSchema, map[string]schema.ValueType{
		mkInitializationUserAccountKeys:     schema.TypeList,
		mkInitializationUserAccountPassword: schema.TypeString,
		mkInitializationUserAccountUsername: schema.TypeString,
	})

	memorySchema := test.AssertNestedSchemaExistence(t, s, mkMemory)

	test.AssertOptionalArguments(t, memorySchema, []string{
		mkMemoryDedicated,
		mkMemoryFloating,
		mkMemoryShared,
	})

	test.AssertValueTypes(t, memorySchema, map[string]schema.ValueType{
		mkMemoryDedicated: schema.TypeInt,
		mkMemoryFloating:  schema.TypeInt,
		mkMemoryShared:    schema.TypeInt,
	})

	numaSchema := test.AssertNestedSchemaExistence(t, s, mkNUMA)

	test.AssertOptionalArguments(t, numaSchema, []string{
		mkNUMAHostNodeNames,
		mkNUMAPolicy,
	})

	test.AssertValueTypes(t, numaSchema, map[string]schema.ValueType{
		mkNUMADevice:        schema.TypeString,
		mkNUMACPUIDs:        schema.TypeString,
		mkNUMAMemory:        schema.TypeInt,
		mkNUMAHostNodeNames: schema.TypeString,
		mkNUMAPolicy:        schema.TypeString,
	})

	operatingSystemSchema := test.AssertNestedSchemaExistence(
		t,
		s,
		mkOperatingSystem,
	)

	test.AssertOptionalArguments(t, operatingSystemSchema, []string{
		mkOperatingSystemType,
	})

	test.AssertValueTypes(t, operatingSystemSchema, map[string]schema.ValueType{
		mkOperatingSystemType: schema.TypeString,
	})

	serialDeviceSchema := test.AssertNestedSchemaExistence(
		t,
		s,
		mkSerialDevice,
	)

	test.AssertOptionalArguments(t, serialDeviceSchema, []string{
		mkSerialDeviceDevice,
	})

	test.AssertValueTypes(t, serialDeviceSchema, map[string]schema.ValueType{
		mkSerialDeviceDevice: schema.TypeString,
	})

	virtiofsSchema := test.AssertNestedSchemaExistence(t, s, mkVirtiofs)

	test.AssertOptionalArguments(t, virtiofsSchema, []string{
		mkVirtiofsCache,
		mkVirtiofsDirectIO,
		mkVirtiofsExposeACL,
		mkVirtiofsExposeXAttr,
	})

	test.AssertValueTypes(t, virtiofsSchema, map[string]schema.ValueType{
		mkVirtiofsMapping:     schema.TypeString,
		mkVirtiofsCache:       schema.TypeString,
		mkVirtiofsDirectIO:    schema.TypeBool,
		mkVirtiofsExposeACL:   schema.TypeBool,
		mkVirtiofsExposeXAttr: schema.TypeBool,
	})

	vgaSchema := test.AssertNestedSchemaExistence(t, s, mkVGA)

	test.AssertOptionalArguments(t, vgaSchema, []string{
		mkVGAMemory,
		mkVGAType,
	})

	test.AssertValueTypes(t, vgaSchema, map[string]schema.ValueType{
		mkVGAMemory: schema.TypeInt,
		mkVGAType:   schema.TypeString,
	})
}

func TestHotplugContains(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		hotplug string
		feature string
		want    bool
	}{
		{"empty string disables all", "", "memory", false},
		{"zero disables all", "0", "memory", false},
		{"one enables all", "1", "memory", true},
		{"one enables cpu", "1", "cpu", true},
		{"feature present", "disk,network,memory", "memory", true},
		{"feature absent", "disk,network,usb", "memory", false},
		{"single feature match", "memory", "memory", true},
		{"single feature no match", "cpu", "memory", false},
		{"default proxmox value", "disk,network,usb", "cpu", false},
		{"cpu in list", "disk,cpu,network", "cpu", true},
		{"pve default includes disk", "network,disk,usb", "disk", true},
		{"pve default includes network", "network,disk,usb", "network", true},
		{"pve default includes usb", "network,disk,usb", "usb", true},
		{"pve default excludes cpu", "network,disk,usb", "cpu", false},
		{"pve default excludes memory", "network,disk,usb", "memory", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := hotplugContains(tt.hotplug, tt.feature)
			require.Equal(t, tt.want, got)
		})
	}
}

func Test_parseImportIDWIthNodeName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name             string
		value            string
		valid            bool
		expectedNodeName string
		expectedID       string
	}{
		{"empty", "", false, "", ""},
		{"missing slash", "invalid", false, "", ""},
		{"valid", "host/id", true, "host", "id"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			nodeName, id, err := parseImportIDWithNodeName(tt.value)

			if !tt.valid {
				require.Error(t, err)
				return
			}

			require.NoError(t, err)
			require.Equal(t, tt.expectedNodeName, nodeName)
			require.Equal(t, tt.expectedID, id)
		})
	}
}

func TestVMCloudInitPasswordDiffSuppress(t *testing.T) {
	t.Parallel()

	initializationSchema := test.AssertNestedSchemaExistence(t, VM().Schema, mkInitialization)
	userAccountSchema := test.AssertNestedSchemaExistence(t, initializationSchema, mkInitializationUserAccount)
	suppress := userAccountSchema[mkInitializationUserAccountPassword].DiffSuppressFunc

	require.NotNil(t, suppress)

	tests := []struct {
		name     string
		state    string
		config   string
		expected bool
	}{
		{"masked state, no configured password", MaskedPassword, "", true},
		{"masked state, configured password (legacy state migrates)", MaskedPassword, "secret", false},
		{"kept state, changed password", "secret", "other", false},
		{"kept state, same password", "secret", "secret", false},
		{"empty state, configured password", "", "secret", false},
		{"empty state, no password", "", "", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			require.Equal(t, tt.expected, suppress(mkInitializationUserAccountPassword, tt.state, tt.config, nil))
		})
	}
}

func TestVMAppendRemovedIPConfigDeletes(t *testing.T) {
	t.Parallel()

	ipConfig := func(address string) map[string]any {
		return map[string]any{
			mkInitializationIPConfigIPv4: []any{
				map[string]any{mkInitializationIPConfigIPv4Address: address},
			},
		}
	}

	initialization := func(ipConfigs ...any) []any {
		return []any{map[string]any{mkInitializationIPConfig: ipConfigs}}
	}

	// emitted mimics the entries produced by vmGetCloudInitConfig: empty entries have no content.
	addr := func(address string) vms.CustomCloudInitIPConfig {
		return vms.CustomCloudInitIPConfig{IPv4: &address}
	}
	empty := vms.CustomCloudInitIPConfig{}
	gateway := func(gw string) vms.CustomCloudInitIPConfig {
		return vms.CustomCloudInitIPConfig{GatewayIPv6: &gw}
	}

	two := initialization(ipConfig("dhcp"), ipConfig("10.0.0.2/24"))

	tests := []struct {
		name     string
		old      []any
		new      []vms.CustomCloudInitIPConfig
		del      []string
		plan     vmPreMigrationDeletePlan
		expected []string
	}{
		{"removed from the end", two, []vms.CustomCloudInitIPConfig{addr("dhcp")}, nil, vmPreMigrationDeletePlan{}, []string{"ipconfig1"}},
		{"removed from the middle", initialization(ipConfig("a"), ipConfig("b"), ipConfig("c")), []vms.CustomCloudInitIPConfig{addr("a"), addr("c")}, nil, vmPreMigrationDeletePlan{}, []string{"ipconfig2"}},
		{"first emptied, list not shortened", two, []vms.CustomCloudInitIPConfig{empty, addr("10.0.0.2/24")}, nil, vmPreMigrationDeletePlan{}, []string{"ipconfig0"}},
		{"last emptied, list not shortened", two, []vms.CustomCloudInitIPConfig{addr("dhcp"), empty}, nil, vmPreMigrationDeletePlan{}, []string{"ipconfig1"}},
		{"gateway only entry is kept", two, []vms.CustomCloudInitIPConfig{gateway("fe80::1"), addr("dhcp")}, nil, vmPreMigrationDeletePlan{}, nil},
		{"all removed, block kept", two, nil, nil, vmPreMigrationDeletePlan{}, []string{"ipconfig0", "ipconfig1"}},
		{"initialization block removed", initialization(ipConfig("dhcp")), nil, nil, vmPreMigrationDeletePlan{}, []string{"ipconfig0"}},
		{"unchanged", initialization(ipConfig("dhcp")), []vms.CustomCloudInitIPConfig{addr("10.0.0.2/24")}, nil, vmPreMigrationDeletePlan{}, nil},
		{"list grows", initialization(ipConfig("dhcp")), []vms.CustomCloudInitIPConfig{addr("dhcp"), addr("10.0.0.2/24")}, nil, vmPreMigrationDeletePlan{}, nil},
		{"nothing before", []any{}, []vms.CustomCloudInitIPConfig{addr("dhcp")}, nil, vmPreMigrationDeletePlan{}, nil},
		{"keeps existing deletes", two, []vms.CustomCloudInitIPConfig{addr("dhcp")}, []string{"usb0"}, vmPreMigrationDeletePlan{}, []string{"usb0", "ipconfig1"}},
		{
			"skips already planned delete",
			two,
			[]vms.CustomCloudInitIPConfig{addr("dhcp")},
			nil,
			vmPreMigrationDeletePlan{set: map[string]struct{}{"ipconfig1": {}}},
			nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			actual := vmAppendRemovedIPConfigDeletes(tt.del, tt.old, tt.new, tt.plan)

			require.Equal(t, tt.expected, actual)
		})
	}
}

func TestVMDiskMoveRequiresShutdown(t *testing.T) {
	t.Parallel()

	device := func(datastoreID string, sizeGB int64, cache string) *vms.CustomStorageDevice {
		return &vms.CustomStorageDevice{
			FileVolume:  datastoreID + ":vm-100-disk-0",
			DatastoreID: &datastoreID,
			Size:        types.DiskSizeFromGigabytes(sizeGB),
			Cache:       &cache,
		}
	}

	tests := []struct {
		name     string
		iface    string
		oldDisk  *vms.CustomStorageDevice
		newDisk  *vms.CustomStorageDevice
		expected bool
	}{
		{"scsi datastore only", "scsi0", device("local-lvm", 8, "none"), device("tank", 8, "none"), false},
		{"scsi datastore and size", "scsi0", device("local-lvm", 8, "none"), device("tank", 16, "none"), false},
		{"virtio datastore only", "virtio0", device("local-lvm", 8, "none"), device("tank", 8, "none"), false},
		{"sata datastore only", "sata1", device("local-lvm", 8, "none"), device("tank", 8, "none"), false},
		{"ide datastore only", "ide1", device("local-lvm", 8, "none"), device("tank", 8, "none"), false},
		{"scsi datastore and cache", "scsi0", device("local-lvm", 8, "none"), device("tank", 8, "writeback"), true},
		{"efi disk", "efidisk0", device("local-lvm", 1, "none"), device("tank", 1, "none"), false},
		{"tpm state", "tpmstate0", device("local-lvm", 1, "none"), device("tank", 1, "none"), true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			require.Equal(t, tt.expected, vmDiskMoveRequiresShutdown(tt.iface, tt.oldDisk, tt.newDisk))
		})
	}
}

func TestVMHasPendingChange(t *testing.T) {
	t.Parallel()

	one := 1
	pending := []vms.PendingConfigItem{
		{Key: "scsi0", Value: "local-lvm:vm-100-disk-0", Pending: "local-lvm:vm-100-disk-0,cache=writeback"},
		{Key: "scsi1", Value: "local-lvm:vm-100-disk-1"},
		{Key: "scsi2", Value: "local-lvm:vm-100-disk-2", Delete: &one},
	}

	require.True(t, vmHasPendingChange(pending, "scsi0"))
	require.False(t, vmHasPendingChange(pending, "scsi1"))
	require.True(t, vmHasPendingChange(pending, "scsi2"))
	require.False(t, vmHasPendingChange(pending, "efidisk0"))
}

func TestVMPowerTrackerEnsureStopped(t *testing.T) {
	t.Parallel()

	const testUPID = "UPID:pve:00001234:00005678:AABBCCDD:qmshutdown:100:root@pam:"

	tests := []struct {
		name              string
		configData        map[string]any
		wantShutdownCalls int32
		wantStopCalls     int32
	}{
		{
			name:              "acpi explicitly enabled with agent disabled uses shutdown",
			configData:        map[string]any{"agent": "0", "acpi": 1},
			wantShutdownCalls: 1,
			wantStopCalls:     0,
		},
		{
			name:              "acpi omitted defaults to enabled and uses shutdown",
			configData:        map[string]any{"agent": "0"},
			wantShutdownCalls: 1,
			wantStopCalls:     0,
		},
		{
			name:              "acpi disabled and agent disabled falls back to stop",
			configData:        map[string]any{"agent": "0", "acpi": 0},
			wantShutdownCalls: 0,
			wantStopCalls:     1,
		},
		{
			name:              "agent enabled with acpi disabled uses shutdown",
			configData:        map[string]any{"agent": "1", "acpi": 0},
			wantShutdownCalls: 1,
			wantStopCalls:     0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var stopped atomic.Bool
			var shutdownCalls atomic.Int32
			var stopCalls atomic.Int32

			mux := http.NewServeMux()
			mux.HandleFunc("GET /api2/json/nodes/pve/qemu/100/status/current", func(w http.ResponseWriter, _ *http.Request) {
				status := "running"
				if stopped.Load() {
					status = "stopped"
				}

				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"data": map[string]any{"status": status, "vmid": 100},
				})
			})
			mux.HandleFunc("GET /api2/json/nodes/pve/qemu/100/config", func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{"data": tt.configData})
			})
			mux.HandleFunc("POST /api2/json/nodes/pve/qemu/100/status/shutdown", func(w http.ResponseWriter, _ *http.Request) {
				shutdownCalls.Add(1)
				stopped.Store(true)
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{"data": testUPID})
			})
			mux.HandleFunc("POST /api2/json/nodes/pve/qemu/100/status/stop", func(w http.ResponseWriter, _ *http.Request) {
				stopCalls.Add(1)
				stopped.Store(true)
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{"data": testUPID})
			})
			mux.HandleFunc("GET /api2/json/nodes/pve/tasks/"+testUPID+"/status", func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"data": map[string]any{"status": "stopped", "exitstatus": "OK"},
				})
			})

			server := httptest.NewTLSServer(mux)
			defer server.Close()

			conn, err := api.NewConnection(server.URL, true, "", nil)
			require.NoError(t, err)

			creds, err := api.NewCredentials("", "", "", "user@pve!token=test", "", "")
			require.NoError(t, err)

			client, err := api.NewClient(creds, conn)
			require.NoError(t, err)

			vmAPI := (&nodes.Client{Client: client, NodeName: "pve"}).VM(100)
			d := schema.TestResourceDataRaw(t, VM().Schema, map[string]any{})
			tracker := &vmPowerTracker{}

			diags := tracker.EnsureStopped(t.Context(), vmAPI, d)
			require.False(t, diags.HasError(), "unexpected diagnostics: %v", diags)
			require.True(t, tracker.stoppedByProvider)
			require.Equal(t, tt.wantShutdownCalls, shutdownCalls.Load())
			require.Equal(t, tt.wantStopCalls, stopCalls.Load())
		})
	}
}
