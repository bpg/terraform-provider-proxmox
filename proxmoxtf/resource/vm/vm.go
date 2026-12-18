/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package resource

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/customdiff"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"

	"github.com/bpg/terraform-provider-proxmox/proxmox"
	"github.com/bpg/terraform-provider-proxmox/proxmox/api"
	"github.com/bpg/terraform-provider-proxmox/proxmox/cluster"
	haresources "github.com/bpg/terraform-provider-proxmox/proxmox/cluster/ha/resources"
	"github.com/bpg/terraform-provider-proxmox/proxmox/nodes/tasks"
	"github.com/bpg/terraform-provider-proxmox/proxmox/nodes/vms"
	"github.com/bpg/terraform-provider-proxmox/proxmox/pools"
	"github.com/bpg/terraform-provider-proxmox/proxmox/retry"
	"github.com/bpg/terraform-provider-proxmox/proxmox/types"
	"github.com/bpg/terraform-provider-proxmox/proxmoxtf"
	sdkresource "github.com/bpg/terraform-provider-proxmox/proxmoxtf/resource"
	"github.com/bpg/terraform-provider-proxmox/proxmoxtf/resource/validators"
	"github.com/bpg/terraform-provider-proxmox/proxmoxtf/resource/vm/disk"
	"github.com/bpg/terraform-provider-proxmox/proxmoxtf/resource/vm/network"
	"github.com/bpg/terraform-provider-proxmox/proxmoxtf/structure"
	"github.com/bpg/terraform-provider-proxmox/utils"
)

const (
	dvRebootAfterCreation    = false
	dvRebootAfterUpdate      = true
	dvOnBoot                 = true
	dvACPI                   = true
	dvAgentEnabled           = false
	dvAgentTimeout           = "15m"
	dvAgentTrim              = false
	dvAgentType              = "virtio"
	dvAgentWaitForIPDisabled = false
	dvAMDSEVType             = "std"
	dvAMDSEVAllowSMT         = true
	dvAMDSEVKernelHashes     = false
	dvAMDSEVNoDebug          = false
	dvAMDSEVNoKeySharing     = false
	dvAudioDeviceDevice      = "intel-hda"
	dvAudioDeviceDriver      = "spice"
	dvAudioDeviceEnabled     = true
	dvBIOS                   = "seabios"
	dvCDROMEnabled           = false
	dvCDROMFileID            = ""
	dvCDROMInterface         = "ide3"
	dvCloneDatastoreID       = ""
	dvCloneNodeName          = ""
	dvCloneFull              = true
	dvCloneRetries           = 1
	dvCPUArchitecture        = ""
	dvCPUCores               = 1
	dvCPUHotplugged          = 0
	dvCPULimit               = float64(0)
	dvCPUNUMA                = false
	dvCPUSockets             = 1
	dvCPUType                = "qemu64"
	dvCPUAffinity            = ""
	dvDescription            = ""

	// dvHotplug is the Proxmox VE default hotplug value.
	// When hotplug is not explicitly configured, PVE uses "network,disk,usb".
	// See: https://pve.proxmox.com/wiki/Manual:_qm.conf
	dvHotplug = "network,disk,usb"

	dvEFIDiskDatastoreID                = "local-lvm"
	dvEFIDiskFileFormat                 = "raw"
	dvEFIDiskType                       = "2m"
	dvEFIDiskPreEnrolledKeys            = false
	dvTPMStateDatastoreID               = "local-lvm"
	dvTPMStateVersion                   = "v2.0"
	dvInitializationDatastoreID         = "local-lvm"
	dvInitializationInterface           = ""
	dvInitializationDNSDomain           = ""
	dvInitializationIPConfigIPv4Address = ""
	dvInitializationIPConfigIPv4Gateway = ""
	dvInitializationIPConfigIPv6Address = ""
	dvInitializationIPConfigIPv6Gateway = ""
	dvInitializationUserAccountPassword = ""
	dvKeyboardLayout                    = "en-us"
	dvKVMArguments                      = ""
	dvMachineType                       = ""
	dvMemoryDedicated                   = 512
	dvMemoryFloating                    = 0
	dvMemoryShared                      = 0
	dvMemoryHugepages                   = ""
	dvMemoryKeepHugepages               = false
	dvMigrate                           = false
	dvName                              = ""

	dvOperatingSystemType              = "other"
	dvPoolID                           = ""
	dvProtection                       = false
	dvRNGMaxBytes                      = 1024
	dvRNGPeriod                        = 1000
	dvSerialDeviceDevice               = "socket"
	dvSMBIOSFamily                     = ""
	dvSMBIOSManufacturer               = ""
	dvSMBIOSProduct                    = ""
	dvSMBIOSSKU                        = ""
	dvSMBIOSSerial                     = ""
	dvSMBIOSVersion                    = ""
	dvStarted                          = true
	dvStartupOrder                     = -1
	dvStartupUpDelay                   = -1
	dvStartupDownDelay                 = -1
	dvTabletDevice                     = true
	dvTemplate                         = false
	dvTimeoutClone                     = 1800
	dvTimeoutCreate                    = 1800
	dvTimeoutMigrate                   = 1800
	dvTimeoutReboot                    = 1800
	dvTimeoutShutdownVM                = 1800
	dvTimeoutStartVM                   = 1800
	dvTimeoutStopVM                    = 300
	dvTimeoutMoveDisk                  = 1800
	dvVGAClipboard                     = ""
	dvVGAMemory                        = 16
	dvVGAType                          = "std"
	dvVirtiofsCache                    = "auto"
	dvVirtiofsDirectIo                 = false
	dvVirtiofsExposeAcl                = false
	dvVirtiofsExposeXattr              = false
	dvSCSIHardware                     = "virtio-scsi-pci"
	dvStopOnDestroy                    = false
	dvPurgeOnDestroy                   = true
	dvDeleteUnreferencedDisksOnDestroy = true
	dvHookScript                       = ""
	dvWatchdogModel                    = "i6300esb"
	dvWatchdogAction                   = "none"

	maxResourceVirtualEnvironmentVMAudioDevices  = 1
	maxResourceVirtualEnvironmentVMSerialDevices = 4
	// see /usr/share/perl5/PVE/QemuServer/PCI.pm.
	maxResourceVirtualEnvironmentVMHostPCIDevices = 16
	// see /usr/share/perl5/PVE/QemuServer/USB.pm: "our $MAX_USB_DEVICES = 14".
	maxResourceVirtualEnvironmentVMHostUSBDevices = 14
	// hardcoded /usr/share/perl5/PVE/QemuServer/Memory.pm: "our $MAX_NUMA = 8".
	maxResourceVirtualEnvironmentVMNUMADevices  = 8
	maxResourceVirtualEnvironmentVirtiofsShares = 8

	mkRebootAfterCreation    = "reboot"
	mkRebootAfterUpdate      = "reboot_after_update"
	mkOnBoot                 = "on_boot"
	mkBootOrder              = "boot_order"
	mkACPI                   = "acpi"
	mkAgent                  = "agent"
	mkAgentEnabled           = "enabled"
	mkAgentTimeout           = "timeout"
	mkAgentTrim              = "trim"
	mkAgentType              = "type"
	mkAgentWaitForIP         = "wait_for_ip"
	mkAgentWaitForIPDisabled = "disabled"
	mkAgentWaitForIPIPv4     = "ipv4"
	mkAgentWaitForIPIPv6     = "ipv6"
	mkAMDSEV                 = "amd_sev"
	mkAMDSEVType             = "type"
	mkAMDSEVAllowSMT         = "allow_smt"
	mkAMDSEVKernelHashes     = "kernel_hashes"
	mkAMDSEVNoDebug          = "no_debug"
	mkAMDSEVNoKeySharing     = "no_key_sharing"
	mkAudioDevice            = "audio_device"
	mkAudioDeviceDevice      = "device"
	mkAudioDeviceDriver      = "driver"
	mkAudioDeviceEnabled     = "enabled"
	mkBIOS                   = "bios"
	mkCDROM                  = "cdrom"
	mkCDROMEnabled           = "enabled"
	mkCDROMFileID            = "file_id"
	mkCDROMInterface         = "interface"
	mkClone                  = "clone"
	mkCloneRetries           = "retries"
	mkCloneDatastoreID       = "datastore_id"
	mkCloneNodeName          = "node_name"
	mkCloneVMID              = "vm_id"
	mkCloneFull              = "full"
	mkCloneAdoptDescription  = "adopt_on_matching_description"
	mkCPU                    = "cpu"
	mkCPUArchitecture        = "architecture"
	mkCPUCores               = "cores"
	mkCPUFlags               = "flags"
	mkCPUHotplugged          = "hotplugged"
	mkCPULimit               = "limit"
	mkCPUNUMA                = "numa"
	mkCPUSockets             = "sockets"
	mkCPUType                = "type"
	mkCPUUnits               = "units"
	mkCPUAffinity            = "affinity"
	mkDescription            = "description"

	mkNUMA              = "numa"
	mkNUMADevice        = "device"
	mkNUMACPUIDs        = "cpus"
	mkNUMAHostNodeNames = "hostnodes"
	mkNUMAMemory        = "memory"
	mkNUMAPolicy        = "policy"

	mkEFIDisk                           = "efi_disk"
	mkEFIDiskDatastoreID                = "datastore_id"
	mkEFIDiskFileFormat                 = "file_format"
	mkEFIDiskType                       = "type"
	mkEFIDiskPreEnrolledKeys            = "pre_enrolled_keys"
	mkTPMState                          = "tpm_state"
	mkTPMStateDatastoreID               = "datastore_id"
	mkTPMStateVersion                   = "version"
	mkHostPCI                           = "hostpci"
	mkHostPCIDevice                     = "device"
	mkHostPCIDeviceID                   = "id"
	mkHostPCIDeviceMapping              = "mapping"
	mkHostPCIDeviceMDev                 = "mdev"
	mkHostPCIDevicePCIE                 = "pcie"
	mkHostPCIDeviceROMBAR               = "rombar"
	mkHostPCIDeviceROMFile              = "rom_file"
	mkHostPCIDeviceXVGA                 = "xvga"
	mkHotplug                           = "hotplug"
	mkInitialization                    = "initialization"
	mkInitializationDatastoreID         = "datastore_id"
	mkInitializationInterface           = "interface"
	mkInitializationFileFormat          = "file_format"
	mkInitializationDNS                 = "dns"
	mkInitializationDNSDomain           = "domain"
	mkInitializationDNSServers          = "servers"
	mkInitializationIPConfig            = "ip_config"
	mkInitializationIPConfigIPv4        = "ipv4"
	mkInitializationIPConfigIPv4Address = "address"
	mkInitializationIPConfigIPv4Gateway = "gateway"
	mkInitializationIPConfigIPv6        = "ipv6"
	mkInitializationIPConfigIPv6Address = "address"
	mkInitializationIPConfigIPv6Gateway = "gateway"
	mkInitializationType                = "type"
	mkInitializationUpgrade             = "upgrade"
	mkInitializationUserAccount         = "user_account"
	mkInitializationUserAccountKeys     = "keys"
	mkInitializationUserAccountPassword = "password"
	mkInitializationUserAccountUsername = "username"
	mkInitializationUserDataFileID      = "user_data_file_id"
	mkInitializationVendorDataFileID    = "vendor_data_file_id"
	mkInitializationNetworkDataFileID   = "network_data_file_id"
	mkInitializationMetaDataFileID      = "meta_data_file_id"

	mkKeyboardLayout      = "keyboard_layout"
	mkKVMArguments        = "kvm_arguments"
	mkMachine             = "machine"
	mkMemory              = "memory"
	mkMemoryDedicated     = "dedicated"
	mkMemoryFloating      = "floating"
	mkMemoryShared        = "shared"
	mkMemoryHugepages     = "hugepages"
	mkMemoryKeepHugepages = "keep_hugepages"
	mkMigrate             = "migrate"
	mkName                = "name"

	mkNodeName                         = "node_name"
	mkOperatingSystem                  = "operating_system"
	mkOperatingSystemType              = "type"
	mkPoolID                           = "pool_id"
	mkProtection                       = "protection"
	mkRNG                              = "rng"
	mkRNGSource                        = "source"
	mkRNGMaxBytes                      = "max_bytes"
	mkRNGPeriod                        = "period"
	mkSerialDevice                     = "serial_device"
	mkSerialDeviceDevice               = "device"
	mkSMBIOS                           = "smbios"
	mkSMBIOSFamily                     = "family"
	mkSMBIOSManufacturer               = "manufacturer"
	mkSMBIOSProduct                    = "product"
	mkSMBIOSSKU                        = "sku"
	mkSMBIOSSerial                     = "serial"
	mkSMBIOSUUID                       = "uuid"
	mkSMBIOSVersion                    = "version"
	mkStarted                          = "started"
	mkStartup                          = "startup"
	mkStartupOrder                     = "order"
	mkStartupUpDelay                   = "up_delay"
	mkStartupDownDelay                 = "down_delay"
	mkTabletDevice                     = "tablet_device"
	mkTags                             = "tags"
	mkTemplate                         = "template"
	mkTimeoutClone                     = "timeout_clone"
	mkTimeoutCreate                    = "timeout_create"
	mkTimeoutMigrate                   = "timeout_migrate" // this is essentially a "timeout_update", needs to be refactored
	mkTimeoutReboot                    = "timeout_reboot"
	mkTimeoutShutdownVM                = "timeout_shutdown_vm"
	mkTimeoutStartVM                   = "timeout_start_vm"
	mkTimeoutStopVM                    = "timeout_stop_vm"
	mkTimeoutMoveDisk                  = "timeout_move_disk"
	mkHostUSB                          = "usb"
	mkHostUSBDevice                    = "host"
	mkHostUSBDeviceMapping             = "mapping"
	mkHostUSBDeviceUSB3                = "usb3"
	mkVGA                              = "vga"
	mkVGAClipboard                     = "clipboard"
	mkVGAMemory                        = "memory"
	mkVGAType                          = "type"
	mkVMID                             = "vm_id"
	mkSCSIHardware                     = "scsi_hardware"
	mkHookScriptFileID                 = "hook_script_file_id"
	mkStopOnDestroy                    = "stop_on_destroy"
	mkPurgeOnDestroy                   = "purge_on_destroy"
	mkDeleteUnreferencedDisksOnDestroy = "delete_unreferenced_disks_on_destroy"
	mkVirtiofs                         = "virtiofs"
	mkVirtiofsMapping                  = "mapping"
	mkVirtiofsCache                    = "cache"
	mkVirtiofsDirectIO                 = "direct_io"
	mkVirtiofsExposeACL                = "expose_acl"
	mkVirtiofsExposeXAttr              = "expose_xattr"
	mkWatchdog                         = "watchdog"
	// a workaround for the lack of proper support of default and undefined values in SDK.
	mkWatchdogEnabled = "enabled"
	mkWatchdogModel   = "model"
	mkWatchdogAction  = "action"
)

// MaskedPassword represents a value that PVE returns instead of the configured ciuser password when we read the
// VM config back, and we store this value in the state.
// I don't want to change this "security feature" at the moment to avoid breaking change, but
// the provider should avoid overriding config / state in general. Instead, the state encryption feature should
// be used for data protection.
const MaskedPassword = "**********"

// VM returns a resource that manages VMs.
func VM() *schema.Resource {
	s := map[string]*schema.Schema{
		mkRebootAfterCreation: {
			Type:        schema.TypeBool,
			Description: "Whether to reboot VM after creation",
			Optional:    true,
			Default:     dvRebootAfterCreation,
		},
		mkRebootAfterUpdate: {
			Type: schema.TypeBool,
			Description: "Whether the provider may automatically reboot or power off the VM during update " +
				"operations when required to apply changes. If false, updates that require taking the VM " +
				"offline fail instead of being applied automatically. Changes that are applied successfully " +
				"but still need a later manual reboot emit a warning instead.",
			Optional: true,
			Default:  dvRebootAfterUpdate,
		},
		mkOnBoot: {
			Type:        schema.TypeBool,
			Description: "Start VM on Node boot",
			Optional:    true,
			Default:     dvOnBoot,
		},
		mkBootOrder: {
			Type:        schema.TypeList,
			Description: "The guest will attempt to boot from devices in the order they appear here",
			Optional:    true,
			Computed:    true,
			Elem:        &schema.Schema{Type: schema.TypeString},
		},
		mkACPI: {
			Type:        schema.TypeBool,
			Description: "Whether to enable ACPI",
			Optional:    true,
			Default:     dvACPI,
		},
		mkAgent: {
			Type:        schema.TypeList,
			Description: "The QEMU agent configuration",
			Optional:    true,
			DefaultFunc: func() (any, error) {
				return []any{
					map[string]any{
						mkAgentEnabled: dvAgentEnabled,
						mkAgentTimeout: dvAgentTimeout,
						mkAgentTrim:    dvAgentTrim,
						mkAgentType:    dvAgentType,
					},
				}, nil
			},
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					mkAgentEnabled: {
						Type:        schema.TypeBool,
						Description: "Whether to enable the QEMU agent",
						Optional:    true,
						Default:     dvAgentEnabled,
					},
					mkAgentTimeout: {
						Type:             schema.TypeString,
						Description:      "The maximum amount of time to wait for data from the QEMU agent to become available",
						Optional:         true,
						Default:          dvAgentTimeout,
						ValidateDiagFunc: TimeoutValidator(),
					},
					mkAgentTrim: {
						Type:        schema.TypeBool,
						Description: "Whether to enable the FSTRIM feature in the QEMU agent",
						Optional:    true,
						Default:     dvAgentTrim,
					},
					mkAgentType: {
						Type:             schema.TypeString,
						Description:      "The QEMU agent interface type",
						Optional:         true,
						Default:          dvAgentType,
						ValidateDiagFunc: QEMUAgentTypeValidator(),
					},
					mkAgentWaitForIP: {
						Type:        schema.TypeList,
						Description: "Configuration for waiting for specific IP address types",
						Optional:    true,
						MaxItems:    1,
						MinItems:    0,
						Elem: &schema.Resource{
							Schema: AddWaitForIPFilterSchema(map[string]*schema.Schema{
								mkAgentWaitForIPDisabled: {
									Type:        schema.TypeBool,
									Description: "Disable waiting for the agent to report an IP address; set to true to skip the lookup entirely",
									Optional:    true,
									Default:     dvAgentWaitForIPDisabled,
								},
								mkAgentWaitForIPIPv4: {
									Type:        schema.TypeBool,
									Description: "Wait for at least one IPv4 address (non-loopback, non-link-local unless allowed by `cidrs`)",
									Optional:    true,
									Default:     false,
								},
								mkAgentWaitForIPIPv6: {
									Type:        schema.TypeBool,
									Description: "Wait for at least one IPv6 address (non-loopback, non-link-local unless allowed by `cidrs`)",
									Optional:    true,
									Default:     false,
								},
							}),
						},
					},
				},
			},
			MaxItems: 1,
			MinItems: 0,
		},
		mkAMDSEV: {
			Type:        schema.TypeList,
			Description: "Secure Encrypted Virtualization (SEV) features by AMD CPUs",
			Optional:    true,
			ForceNew:    true,
			DefaultFunc: func() (any, error) {
				return []any{}, nil
			},
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					mkAMDSEVType: {
						Type: schema.TypeString,
						Description: "Enable standard SEV with type=std or enable experimental SEV-ES with the es option" +
							"or enable experimental SEV-SNP with the snp option.",
						Optional:         true,
						Default:          dvAMDSEVType,
						ValidateDiagFunc: AMDSEVTypeValidator(),
					},
					mkAMDSEVAllowSMT: {
						Type:        schema.TypeBool,
						Description: "Sets policy bit to allow Simultaneous Multi Threading (SMT) (Ignored unless for SEV-SNP)",
						Optional:    true,
						Default:     dvAMDSEVAllowSMT,
					},
					mkAMDSEVKernelHashes: {
						Type:        schema.TypeBool,
						Description: "Add kernel hashes to guest firmware for measured linux kernel launch",
						Optional:    true,
						Default:     dvAMDSEVKernelHashes,
					},
					mkAMDSEVNoDebug: {
						Type:        schema.TypeBool,
						Description: "Sets policy bit to disallow debugging of guest",
						Optional:    true,
						Default:     dvAMDSEVNoDebug,
					},
					mkAMDSEVNoKeySharing: {
						Type:        schema.TypeBool,
						Description: "Sets policy bit to disallow key sharing with other guests (Ignored for SEV-SNP)",
						Optional:    true,
						Default:     dvAMDSEVNoKeySharing,
					},
				},
			},
			MaxItems: 1,
			MinItems: 0,
		},
		mkKVMArguments: {
			Type:        schema.TypeString,
			Description: "The args implementation",
			Optional:    true,
			Default:     dvKVMArguments,
		},
		mkAudioDevice: {
			Type:        schema.TypeList,
			Description: "The audio devices",
			Optional:    true,
			DefaultFunc: func() (any, error) {
				return []any{}, nil
			},
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					mkAudioDeviceDevice: {
						Type:             schema.TypeString,
						Description:      "The device",
						Optional:         true,
						Default:          dvAudioDeviceDevice,
						ValidateDiagFunc: AudioDeviceValidator(),
					},
					mkAudioDeviceDriver: {
						Type:             schema.TypeString,
						Description:      "The driver",
						Optional:         true,
						Default:          dvAudioDeviceDriver,
						ValidateDiagFunc: AudioDriverValidator(),
					},
					mkAudioDeviceEnabled: {
						Type:        schema.TypeBool,
						Description: "Whether to enable the audio device",
						Optional:    true,
						Default:     dvAudioDeviceEnabled,
					},
				},
			},
			MaxItems: maxResourceVirtualEnvironmentVMAudioDevices,
			MinItems: 0,
		},
		mkBIOS: {
			Type:             schema.TypeString,
			Description:      "The BIOS implementation",
			Optional:         true,
			Default:          dvBIOS,
			ValidateDiagFunc: BIOSValidator(),
		},
		mkCDROM: {
			Type:        schema.TypeList,
			Description: "The CDROM drive",
			Optional:    true,
			DefaultFunc: func() (any, error) {
				return []any{
					map[string]any{
						mkCDROMFileID:    dvCDROMFileID,
						mkCDROMInterface: dvCDROMInterface,
					},
				}, nil
			},
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					mkCDROMEnabled: {
						Type:        schema.TypeBool,
						Description: "Whether to enable the CDROM drive",
						Optional:    true,
						Default:     dvCDROMEnabled,
						Deprecated: "Remove this attribute's configuration as it is no longer used and the attribute will " +
							"be removed in the next version of the provider. Set `file_id` to `none` to leave the CDROM drive empty.",
					},
					mkCDROMFileID: {
						Type:        schema.TypeString,
						Description: "The file id",
						Optional:    true,
						Default:     dvCDROMFileID,
						ValidateDiagFunc: validation.AnyDiag(
							validation.ToDiagFunc(validation.StringInSlice([]string{"none", "cdrom"}, false)),
							validators.FileID(),
						),
					},
					mkCDROMInterface: {
						Type:             schema.TypeString,
						Description:      "The CDROM interface",
						Optional:         true,
						Default:          dvCDROMInterface,
						ValidateDiagFunc: CDROMInterfaceValidator(),
					},
				},
			},
			MaxItems: 1,
			MinItems: 0,
		},
		mkClone: {
			Type:        schema.TypeList,
			Description: "The cloning configuration",
			Optional:    true,
			DefaultFunc: func() (any, error) {
				return []any{}, nil
			},
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					mkCloneRetries: {
						Type:        schema.TypeInt,
						Description: "The number of Retries to create a clone",
						Optional:    true,
						ForceNew:    true,
						Default:     dvCloneRetries,
					},
					mkCloneDatastoreID: {
						Type:        schema.TypeString,
						Description: "The ID of the target datastore",
						Optional:    true,
						ForceNew:    true,
						Default:     dvCloneDatastoreID,
					},
					mkCloneNodeName: {
						Type:        schema.TypeString,
						Description: "The name of the source node",
						Optional:    true,
						ForceNew:    true,
						Default:     dvCloneNodeName,
					},
					mkCloneVMID: {
						Type:             schema.TypeInt,
						Description:      "The ID of the source VM",
						Required:         true,
						ForceNew:         true,
						ValidateDiagFunc: VMIDValidator(),
					},
					mkCloneFull: {
						Type:        schema.TypeBool,
						Description: "The Clone Type, create a Full Clone (true) or a linked Clone (false)",
						Optional:    true,
						ForceNew:    true,
						Default:     dvCloneFull,
					},
					mkCloneAdoptDescription: {
						Type:        schema.TypeBool,
						Description: "Recover a previously cloned VM with the same VM ID and unique description when it is unlocked and on the expected node",
						Optional:    true,
						Default:     false,
					},
				},
			},
			MaxItems: 1,
			MinItems: 0,
		},
		mkCPU: {
			Type:        schema.TypeList,
			Description: "The CPU allocation",
			Optional:    true,
			DefaultFunc: func() (any, error) {
				return []any{
					map[string]any{
						mkCPUArchitecture: dvCPUArchitecture,
						mkCPUCores:        dvCPUCores,
						mkCPUFlags:        []any{},
						mkCPUHotplugged:   dvCPUHotplugged,
						mkCPULimit:        dvCPULimit,
						mkCPUNUMA:         dvCPUNUMA,
						mkCPUSockets:      dvCPUSockets,
						mkCPUType:         dvCPUType,
						mkCPUUnits:        0,
						mkCPUAffinity:     dvCPUAffinity,
					},
				}, nil
			},
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					mkCPUArchitecture: {
						Type:             schema.TypeString,
						Description:      "The CPU architecture",
						Optional:         true,
						Default:          dvCPUArchitecture,
						ValidateDiagFunc: CPUArchitectureValidator(),
					},
					mkCPUCores: {
						Type:             schema.TypeInt,
						Description:      "The number of CPU cores",
						Optional:         true,
						Default:          dvCPUCores,
						ValidateDiagFunc: validation.ToDiagFunc(validation.IntBetween(1, 2304)),
					},
					mkCPUFlags: {
						Type:        schema.TypeList,
						Description: "The CPU flags",
						Optional:    true,
						DefaultFunc: func() (any, error) {
							return []any{}, nil
						},
						Elem: &schema.Schema{Type: schema.TypeString},
					},
					mkCPUHotplugged: {
						Type:             schema.TypeInt,
						Description:      "The number of hotplugged vCPUs",
						Optional:         true,
						Default:          dvCPUHotplugged,
						ValidateDiagFunc: validation.ToDiagFunc(validation.IntBetween(0, 2304)),
					},
					mkCPULimit: {
						Type:        schema.TypeFloat,
						Description: "Limit of CPU usage",
						Optional:    true,
						Default:     dvCPULimit,
						ValidateDiagFunc: validation.ToDiagFunc(
							validation.FloatBetween(0, 128),
						),
					},
					mkCPUNUMA: {
						Type:        schema.TypeBool,
						Description: "Enable/disable NUMA.",
						Optional:    true,
						Default:     dvCPUNUMA,
					},
					mkCPUSockets: {
						Type:             schema.TypeInt,
						Description:      "The number of CPU sockets",
						Optional:         true,
						Default:          dvCPUSockets,
						ValidateDiagFunc: validation.ToDiagFunc(validation.IntBetween(1, 16)),
					},
					mkCPUType: {
						Type:        schema.TypeString,
						Description: "The emulated CPU type",
						Optional:    true,
						Default:     dvCPUType,
					},
					mkCPUUnits: {
						Type:        schema.TypeInt,
						Description: "The CPU units",
						Optional:    true,
						Computed:    true,
						ValidateDiagFunc: validation.ToDiagFunc(
							validation.IntBetween(1, 262144),
						),
					},
					mkCPUAffinity: {
						Type:             schema.TypeString,
						Description:      "The CPU affinity",
						Optional:         true,
						Default:          dvCPUAffinity,
						ValidateDiagFunc: CPUAffinityValidator(),
					},
				},
			},
			MaxItems: 1,
			MinItems: 0,
		},
		mkDescription: {
			Type:        schema.TypeString,
			Description: "The description",
			Optional:    true,
			Default:     dvDescription,
			StateFunc: func(i any) string {
				// PVE always adds a newline to the description, so we have to do the same,
				// also taking in account the CLRF case (Windows)
				// Unlike container, VM description does not have trailing "\n"
				if i.(string) != "" {
					return strings.ReplaceAll(strings.TrimSpace(i.(string)), "\r\n", "\n")
				}

				return ""
			},
		},
		mkEFIDisk: {
			Type:        schema.TypeList,
			Description: "The efidisk device",
			Optional:    true,
			DefaultFunc: func() (any, error) {
				return []any{}, nil
			},
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					mkEFIDiskDatastoreID: {
						Type:        schema.TypeString,
						Description: "The datastore id",
						Optional:    true,
						Default:     dvEFIDiskDatastoreID,
					},
					mkEFIDiskFileFormat: {
						Type:             schema.TypeString,
						Description:      "The file format",
						Optional:         true,
						Computed:         true,
						ValidateDiagFunc: validators.FileFormat(),
					},
					mkEFIDiskType: {
						Type:        schema.TypeString,
						Description: "Size and type of the OVMF EFI disk",
						Optional:    true,
						Default:     dvEFIDiskType,
						ValidateDiagFunc: validation.ToDiagFunc(validation.StringInSlice([]string{
							"2m",
							"4m",
						}, true)),
					},
					mkEFIDiskPreEnrolledKeys: {
						Type: schema.TypeBool,
						Description: "Use an EFI vars template with distribution-specific and Microsoft Standard " +
							"keys enrolled, if used with efi type=`4m`.",
						Optional: true,
						Default:  dvEFIDiskPreEnrolledKeys,
					},
				},
			},
			MaxItems: 1,
			MinItems: 0,
		},
		mkTPMState: {
			Type:        schema.TypeList,
			Description: "The tpmstate device",
			Optional:    true,
			DefaultFunc: func() (any, error) {
				return []any{}, nil
			},
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					mkTPMStateDatastoreID: {
						Type:        schema.TypeString,
						Description: "Datastore ID",
						Optional:    true,
						Default:     dvTPMStateDatastoreID,
					},
					mkTPMStateVersion: {
						Type:        schema.TypeString,
						Description: "TPM version",
						Optional:    true,
						Default:     dvTPMStateVersion,
						ValidateDiagFunc: validation.ToDiagFunc(validation.StringInSlice([]string{
							"v1.2",
							"v2.0",
						}, true)),
					},
				},
			},
			MaxItems: 1,
			MinItems: 0,
		},
		mkInitialization: {
			Type:        schema.TypeList,
			Description: "The cloud-init configuration",
			Optional:    true,
			DefaultFunc: func() (any, error) {
				return []any{}, nil
			},
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					mkInitializationDatastoreID: {
						Type:        schema.TypeString,
						Description: "The datastore id",
						Optional:    true,
						Default:     dvInitializationDatastoreID,
					},
					mkInitializationInterface: {
						Type:             schema.TypeString,
						Description:      "The IDE interface on which the CloudInit drive will be added",
						Optional:         true,
						Default:          dvInitializationInterface,
						ValidateDiagFunc: CloudInitInterfaceValidator(),
						DiffSuppressFunc: func(_, _, newValue string, _ *schema.ResourceData) bool {
							return newValue == ""
						},
					},
					mkInitializationFileFormat: {
						Type:             schema.TypeString,
						Description:      "The file format",
						Optional:         true,
						Computed:         true,
						ValidateDiagFunc: validators.FileFormat(),
					},
					mkInitializationDNS: {
						Type:        schema.TypeList,
						Description: "The DNS configuration",
						Optional:    true,
						DefaultFunc: func() (any, error) {
							return []any{}, nil
						},
						Elem: &schema.Resource{
							Schema: map[string]*schema.Schema{
								mkInitializationDNSDomain: {
									Type:        schema.TypeString,
									Description: "The DNS search domain",
									Optional:    true,
									Default:     dvInitializationDNSDomain,
								},
								mkInitializationDNSServers: {
									Type:        schema.TypeList,
									Description: "The list of DNS servers",
									Optional:    true,
									Elem:        &schema.Schema{Type: schema.TypeString, ValidateFunc: validation.IsIPAddress},
									MinItems:    0,
								},
							},
						},
						MaxItems: 1,
						MinItems: 0,
					},
					mkInitializationIPConfig: {
						Type:        schema.TypeList,
						Description: "The IP configuration",
						Optional:    true,
						DefaultFunc: func() (any, error) {
							return []any{}, nil
						},
						Elem: &schema.Resource{
							Schema: map[string]*schema.Schema{
								mkInitializationIPConfigIPv4: {
									Type:        schema.TypeList,
									Description: "The IPv4 configuration",
									Optional:    true,
									DefaultFunc: func() (any, error) {
										return []any{}, nil
									},
									Elem: &schema.Resource{
										Schema: map[string]*schema.Schema{
											mkInitializationIPConfigIPv4Address: {
												Type:        schema.TypeString,
												Description: "The IPv4 address",
												Optional:    true,
												Default:     dvInitializationIPConfigIPv4Address,
											},
											mkInitializationIPConfigIPv4Gateway: {
												Type:        schema.TypeString,
												Description: "The IPv4 gateway",
												Optional:    true,
												Default:     dvInitializationIPConfigIPv4Gateway,
											},
										},
									},
									MaxItems: 1,
									MinItems: 0,
								},
								mkInitializationIPConfigIPv6: {
									Type:        schema.TypeList,
									Description: "The IPv6 configuration",
									Optional:    true,
									DefaultFunc: func() (any, error) {
										return []any{}, nil
									},
									Elem: &schema.Resource{
										Schema: map[string]*schema.Schema{
											mkInitializationIPConfigIPv6Address: {
												Type:        schema.TypeString,
												Description: "The IPv6 address",
												Optional:    true,
												Default:     dvInitializationIPConfigIPv6Address,
											},
											mkInitializationIPConfigIPv6Gateway: {
												Type:        schema.TypeString,
												Description: "The IPv6 gateway",
												Optional:    true,
												Default:     dvInitializationIPConfigIPv6Gateway,
											},
										},
									},
									MaxItems: 1,
									MinItems: 0,
								},
							},
						},
						MaxItems: network.MaxNetworkDevices,
						MinItems: 0,
					},
					mkInitializationUserAccount: {
						Type:        schema.TypeList,
						Description: "The user account configuration",
						Optional:    true,
						DefaultFunc: func() (any, error) {
							return []any{}, nil
						},
						Elem: &schema.Resource{
							Schema: map[string]*schema.Schema{
								mkInitializationUserAccountKeys: {
									Type:        schema.TypeList,
									Description: "The SSH keys",
									Optional:    true,
									Elem:        &schema.Schema{Type: schema.TypeString},
								},
								mkInitializationUserAccountPassword: {
									Type:        schema.TypeString,
									Description: "The SSH password",
									Optional:    true,
									Sensitive:   true,
									Default:     dvInitializationUserAccountPassword,
									DiffSuppressFunc: func(_, oldVal, newVal string, _ *schema.ResourceData) bool {
										// PVE never returns the password, so a masked state value with no configured
										// password stays unmanaged; a configured value against the mask is a real change.
										masked := len(oldVal) > 0 && strings.ReplaceAll(oldVal, "*", "") == ""

										return masked && newVal == ""
									},
								},
								mkInitializationUserAccountUsername: {
									Type:        schema.TypeString,
									Description: "The SSH username",
									Optional:    true,
								},
							},
						},
						MaxItems: 1,
						MinItems: 0,
					},
					mkInitializationUserDataFileID: {
						Type:             schema.TypeString,
						Description:      "The ID of a file containing custom user data",
						Optional:         true,
						Computed:         true,
						ForceNew:         true,
						ValidateDiagFunc: validators.FileID(),
					},
					mkInitializationVendorDataFileID: {
						Type:             schema.TypeString,
						Description:      "The ID of a file containing vendor data",
						Optional:         true,
						Computed:         true,
						ForceNew:         true,
						ValidateDiagFunc: validators.FileID(),
					},
					mkInitializationNetworkDataFileID: {
						Type:             schema.TypeString,
						Description:      "The ID of a file containing network config",
						Optional:         true,
						Computed:         true,
						ForceNew:         true,
						ValidateDiagFunc: validators.FileID(),
					},
					mkInitializationMetaDataFileID: {
						Type:             schema.TypeString,
						Description:      "The ID of a file containing meta data config",
						Optional:         true,
						Computed:         true,
						ForceNew:         true,
						ValidateDiagFunc: validators.FileID(),
					},
					mkInitializationType: {
						Type:             schema.TypeString,
						Description:      "The cloud-init configuration format",
						Optional:         true,
						Computed:         true,
						ForceNew:         true,
						ValidateDiagFunc: CloudInitTypeValidator(),
					},
					mkInitializationUpgrade: {
						Type: schema.TypeBool,
						Description: "Whether to do an automatic package upgrade after the first boot" +
							" (defaults to `true` in Proxmox)." +
							" Setting this is only allowed for `root@pam` authenticated user.",
						Optional: true,
						Computed: true,
					},
				},
			},
			MaxItems: 1,
			MinItems: 0,
		},
		mkHostPCI: {
			Type:        schema.TypeList,
			Description: "The Host PCI devices mapped to the VM",
			Optional:    true,
			ForceNew:    false,
			DefaultFunc: func() (any, error) {
				return []any{}, nil
			},
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					mkHostPCIDevice: {
						Type:        schema.TypeString,
						Description: "The PCI device name for Proxmox, in form of 'hostpciX' where X is a sequential number from 0 to 3",
						Required:    true,
					},
					mkHostPCIDeviceID: {
						Type: schema.TypeString,
						Description: "The PCI ID of the device, for example 0000:00:1f.0 (or 0000:00:1f.0;0000:00:1f.1 for multiple " +
							"device functions, or 0000:00:1f for all functions). Use either this or mapping.",
						Optional: true,
					},
					mkHostPCIDeviceMapping: {
						Type:        schema.TypeString,
						Description: "The resource mapping name of the device, for example gpu. Use either this or id.",
						Optional:    true,
					},
					mkHostPCIDeviceMDev: {
						Type:        schema.TypeString,
						Description: "The the mediated device to use",
						Optional:    true,
					},
					mkHostPCIDevicePCIE: {
						Type: schema.TypeBool,
						Description: "Tells Proxmox VE to use a PCIe or PCI port. Some guests/device combination require PCIe rather " +
							"than PCI. PCIe is only available for q35 machine types.",
						Optional: true,
					},
					mkHostPCIDeviceROMBAR: {
						Type:        schema.TypeBool,
						Description: "Makes the firmware ROM visible for the guest. Default is true",
						Optional:    true,
					},
					mkHostPCIDeviceROMFile: {
						Type:        schema.TypeString,
						Description: "A path to a ROM file for the device to use. This is a relative path under /usr/share/kvm/",
						Optional:    true,
					},
					mkHostPCIDeviceXVGA: {
						Type: schema.TypeBool,
						Description: "Marks the PCI(e) device as the primary GPU of the VM. With this enabled, " +
							"the vga configuration argument will be ignored.",
						Optional: true,
					},
				},
			},
			MaxItems: maxResourceVirtualEnvironmentVMHostPCIDevices,
		},
		mkHostUSB: {
			Type:        schema.TypeList,
			Description: "The Host USB devices mapped to the VM",
			Optional:    true,
			ForceNew:    false,
			DefaultFunc: func() (any, error) {
				return []any{}, nil
			},
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					mkHostUSBDevice: {
						Type:        schema.TypeString,
						Description: "The USB device ID for Proxmox, in form of '<MANUFACTURER>:<ID>'",
						Optional:    true,
					},
					mkHostUSBDeviceMapping: {
						Type:        schema.TypeString,
						Description: "The resource mapping name of the device, for example usbdisk. Use either this or id.",
						Optional:    true,
					},
					mkHostUSBDeviceUSB3: {
						Type:        schema.TypeBool,
						Description: "Makes the USB device a USB3 device for the machine. Default is false",
						Optional:    true,
					},
				},
			},
			MaxItems: maxResourceVirtualEnvironmentVMHostUSBDevices,
		},
		mkHotplug: {
			Type: schema.TypeString,
			Description: "Selectively enable hotplug features. Use `0` to disable, `1` to enable all. " +
				"Valid features: `disk`, `network`, `usb`, `memory`, `cpu`. " +
				"Memory hotplug requires NUMA to be enabled.",
			Optional:         true,
			Computed:         true,
			ValidateDiagFunc: HotplugValidator(),
			DiffSuppressFunc: func(_, oldValue, newValue string, _ *schema.ResourceData) bool {
				if oldValue == "0" || oldValue == "1" || newValue == "0" || newValue == "1" {
					return oldValue == newValue
				}

				oldParts := strings.Split(oldValue, ",")
				newParts := strings.Split(newValue, ",")

				slices.Sort(oldParts)
				slices.Sort(newParts)

				return slices.Equal(oldParts, newParts)
			},
		},
		mkKeyboardLayout: {
			Type:             schema.TypeString,
			Description:      "The keyboard layout",
			Optional:         true,
			Default:          dvKeyboardLayout,
			ValidateDiagFunc: KeyboardLayoutValidator(),
		},
		mkMachine: {
			Type:             schema.TypeString,
			Description:      "The VM machine type, either default `pc` or `q35`",
			Optional:         true,
			Default:          dvMachineType,
			ValidateDiagFunc: MachineTypeValidator(),
		},
		mkMemory: {
			Type:        schema.TypeList,
			Description: "The memory allocation",
			Optional:    true,
			DefaultFunc: func() (any, error) {
				return []any{
					map[string]any{
						mkMemoryDedicated:     dvMemoryDedicated,
						mkMemoryFloating:      dvMemoryFloating,
						mkMemoryShared:        dvMemoryShared,
						mkMemoryHugepages:     dvMemoryHugepages,
						mkMemoryKeepHugepages: dvMemoryKeepHugepages,
					},
				}, nil
			},
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					mkMemoryDedicated: {
						Type:        schema.TypeInt,
						Description: "The dedicated memory in megabytes",
						Optional:    true,
						Default:     dvMemoryDedicated,
						ValidateDiagFunc: validation.ToDiagFunc(
							validation.IntBetween(64, 268435456),
						),
					},
					mkMemoryFloating: {
						Type:        schema.TypeInt,
						Description: "The floating memory in megabytes (balloon)",
						Optional:    true,
						Default:     dvMemoryFloating,
						ValidateDiagFunc: validation.ToDiagFunc(
							validation.IntBetween(0, 268435456),
						),
					},
					mkMemoryShared: {
						Type:        schema.TypeInt,
						Description: "The shared memory in megabytes",
						Optional:    true,
						Default:     dvMemoryShared,
						ValidateDiagFunc: validation.ToDiagFunc(
							validation.IntBetween(0, 268435456),
						),
					},
					mkMemoryHugepages: {
						Type:         schema.TypeString,
						Description:  "Enable/disable hugepages memory",
						Optional:     true,
						Default:      dvMemoryHugepages,
						RequiredWith: []string{"cpu.0.numa"},
						ValidateDiagFunc: validation.ToDiagFunc(validation.StringInSlice([]string{
							"1024",
							"2",
							"any",
						}, true)),
					},
					mkMemoryKeepHugepages: {
						Type:         schema.TypeBool,
						Description:  "Hugepages will not be deleted after VM shutdown and can be used for subsequent starts",
						Optional:     true,
						Default:      dvMemoryKeepHugepages,
						RequiredWith: []string{"cpu.0.numa"},
					},
				},
			},
			MaxItems: 1,
			MinItems: 0,
		},
		mkName: {
			Type:             schema.TypeString,
			Description:      "The name of the VM. Must be a valid DNS name.",
			Optional:         true,
			Default:          dvName,
			ValidateDiagFunc: HostnameValidator(),
		},
		mkNodeName: {
			Type:         schema.TypeString,
			Description:  "The node name",
			Required:     true,
			ValidateFunc: validation.StringIsNotEmpty,
		},
		mkNUMA: {
			Type:        schema.TypeList,
			Description: "The NUMA topology",
			Optional:    true,
			ForceNew:    false,
			DefaultFunc: func() (any, error) {
				return []any{}, nil
			},
			DiffSuppressFunc:      structure.SuppressIfListsOfMapsAreEqualIgnoringOrderByKey(mkNUMADevice),
			DiffSuppressOnRefresh: true,
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					mkNUMADevice: {
						Type:         schema.TypeString,
						Description:  "Numa node device ID",
						Optional:     false,
						Required:     true,
						RequiredWith: []string{"cpu.0.numa"},
						ValidateDiagFunc: validation.ToDiagFunc(validation.StringMatch(
							regexp.MustCompile(`^numa\d+$`),
							"numa node device ID must be in the format 'numaX' where X is a number",
						)),
					},
					mkNUMACPUIDs: {
						Type:             schema.TypeString,
						Description:      "CPUs accessing this NUMA node",
						Optional:         false,
						Required:         true,
						RequiredWith:     []string{"cpu.0.numa"},
						ValidateDiagFunc: RangeSemicolonValidator(),
					},
					mkNUMAMemory: {
						Type:         schema.TypeInt,
						Description:  "Amount of memory this NUMA node provides",
						Optional:     false,
						Required:     true,
						RequiredWith: []string{"cpu.0.numa"},
						ValidateDiagFunc: validation.ToDiagFunc(
							validation.IntBetween(64, 268435456),
						),
					},
					mkNUMAHostNodeNames: {
						Type:             schema.TypeString,
						Description:      "Host NUMA nodes to use",
						Optional:         true,
						RequiredWith:     []string{"cpu.0.numa"},
						ValidateDiagFunc: RangeSemicolonValidator(),
					},
					mkNUMAPolicy: {
						Type:        schema.TypeString,
						Description: "NUMA policy",
						Optional:    true,
						Default:     "preferred",
						ValidateDiagFunc: validation.ToDiagFunc(validation.StringInSlice([]string{
							"bind",
							"interleave",
							"preferred",
						}, true)),
					},
				},
			},
		},
		mkMigrate: {
			Type:        schema.TypeBool,
			Description: "Whether to migrate the VM on node change instead of re-creating it",
			Optional:    true,
			Default:     dvMigrate,
		},
		mkOperatingSystem: {
			Type:        schema.TypeList,
			Description: "The operating system configuration",
			Optional:    true,
			DefaultFunc: func() (any, error) {
				return []any{
					map[string]any{
						mkOperatingSystemType: dvOperatingSystemType,
					},
				}, nil
			},
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					mkOperatingSystemType: {
						Type:             schema.TypeString,
						Description:      "The type",
						Optional:         true,
						Default:          dvOperatingSystemType,
						ValidateDiagFunc: OperatingSystemTypeValidator(),
					},
				},
			},
			MaxItems: 1,
			MinItems: 0,
		},
		mkPoolID: {
			Type:        schema.TypeString,
			Description: "The ID of the pool to assign the virtual machine to",
			Optional:    true,
			Default:     dvPoolID,
			DiffSuppressFunc: func(k, oldVal, newVal string, d *schema.ResourceData) bool {
				return newVal == "" && oldVal != ""
			},
		},
		mkProtection: {
			Type:        schema.TypeBool,
			Description: "Sets the protection flag of the VM. This will disable the remove VM and remove disk operations",
			Optional:    true,
			Default:     dvProtection,
		},
		mkRNG: {
			Type:        schema.TypeList,
			Description: "The RNG configuration",
			Optional:    true,
			DefaultFunc: func() (any, error) {
				return []any{}, nil
			},
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					mkRNGSource: {
						Type: schema.TypeString,
						Description: "The file on the host to gather entropy from. " +
							"In most cases, `/dev/urandom` should be preferred over `/dev/random` " +
							"to avoid entropy-starvation issues on the host.",
						ValidateFunc: validation.StringIsNotEmpty,
						Required:     true,
					},
					mkRNGMaxBytes: {
						Type: schema.TypeInt,
						Description: "Maximum bytes of entropy allowed to get injected into the guest every `period` " +
							"milliseconds. Prefer a lower value when using `/dev/random` as source.",
						Optional:         true,
						Computed:         true,
						ValidateDiagFunc: validation.ToDiagFunc(validation.IntAtLeast(1)),
					},
					mkRNGPeriod: {
						Type: schema.TypeInt,
						Description: "Every `period` milliseconds the entropy-injection quota is reset, " +
							"allowing the guest to retrieve another `max_bytes` of entropy.",
						Optional:         true,
						Computed:         true,
						ValidateDiagFunc: validation.ToDiagFunc(validation.IntAtLeast(1)),
					},
				},
			},
		},
		mkSerialDevice: {
			Type:        schema.TypeList,
			Description: "The serial devices",
			Optional:    true,
			DefaultFunc: func() (any, error) {
				return []any{
					map[string]any{
						mkSerialDeviceDevice: dvSerialDeviceDevice,
					},
				}, nil
			},
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					mkSerialDeviceDevice: {
						Type:             schema.TypeString,
						Description:      "The device",
						Optional:         true,
						Default:          dvSerialDeviceDevice,
						ValidateDiagFunc: SerialDeviceValidator(),
					},
				},
			},
			MaxItems: maxResourceVirtualEnvironmentVMSerialDevices,
			MinItems: 0,
		},
		mkSMBIOS: {
			Type:        schema.TypeList,
			Description: "Specifies SMBIOS (type1) settings for the VM",
			Optional:    true,
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					mkSMBIOSFamily: {
						Type:        schema.TypeString,
						Description: "Sets SMBIOS family string",
						Optional:    true,
						Default:     dvSMBIOSFamily,
					},
					mkSMBIOSManufacturer: {
						Type:        schema.TypeString,
						Description: "Sets SMBIOS manufacturer",
						Optional:    true,
						Default:     dvSMBIOSManufacturer,
					},
					mkSMBIOSProduct: {
						Type:        schema.TypeString,
						Description: "Sets SMBIOS product ID",
						Optional:    true,
						Default:     dvSMBIOSProduct,
					},
					mkSMBIOSSerial: {
						Type:        schema.TypeString,
						Description: "Sets SMBIOS serial number",
						Optional:    true,
						Default:     dvSMBIOSSerial,
					},
					mkSMBIOSSKU: {
						Type:        schema.TypeString,
						Description: "Sets SMBIOS SKU",
						Optional:    true,
						Default:     dvSMBIOSSKU,
					},
					mkSMBIOSUUID: {
						Type:        schema.TypeString,
						Description: "Sets SMBIOS UUID",
						Optional:    true,
						Computed:    true,
					},
					mkSMBIOSVersion: {
						Type:        schema.TypeString,
						Description: "Sets SMBIOS version",
						Optional:    true,
						Default:     dvSMBIOSVersion,
					},
				},
			},
			MaxItems: 1,
			MinItems: 0,
		},
		mkStarted: {
			Type:        schema.TypeBool,
			Description: "Whether to start the virtual machine",
			Optional:    true,
			Default:     dvStarted,
			DiffSuppressFunc: func(_, _, _ string, d *schema.ResourceData) bool {
				return d.Get(mkTemplate).(bool)
			},
		},
		mkStartup: {
			Type:        schema.TypeList,
			Description: "Defines startup and shutdown behavior of the VM",
			Optional:    true,
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					mkStartupOrder: {
						Type:        schema.TypeInt,
						Description: "A non-negative number defining the general startup order",
						Optional:    true,
						Default:     dvStartupOrder,
					},
					mkStartupUpDelay: {
						Type:        schema.TypeInt,
						Description: "A non-negative number defining the delay in seconds before the next VM is started",
						Optional:    true,
						Default:     dvStartupUpDelay,
					},
					mkStartupDownDelay: {
						Type: schema.TypeInt,
						Description: "A non-negative number defining the shutdown timeout in seconds. When the node stops all guests " +
							"(e.g. on host shutdown), Proxmox VE waits this long for the VM to shut down " +
							"before stopping it. It is also the default timeout for a shutdown of this VM that doesn't set one",
						Optional: true,
						Default:  dvStartupDownDelay,
					},
				},
			},
			MaxItems: 1,
			MinItems: 0,
		},
		mkTabletDevice: {
			Type:        schema.TypeBool,
			Description: "Whether to enable the USB tablet device",
			Optional:    true,
			Default:     dvTabletDevice,
		},
		mkTags: {
			Type:        schema.TypeList,
			Description: "Tags of the virtual machine. This is only meta information.",
			Optional:    true,
			Elem: &schema.Schema{
				Type:         schema.TypeString,
				ValidateFunc: validation.StringIsNotEmpty,
			},
			DiffSuppressFunc:      structure.SuppressIfListsAreEqualIgnoringOrder,
			DiffSuppressOnRefresh: true,
		},
		mkTemplate: {
			Type: schema.TypeBool,
			Description: "Whether the VM should be a template. Setting this from false to true converts an " +
				"existing VM to a template in place. Converting a template back to a regular VM is not supported.",
			Optional: true,
			Default:  dvTemplate,
		},
		mkTimeoutClone: {
			Type:        schema.TypeInt,
			Description: "Clone VM timeout",
			Optional:    true,
			Default:     dvTimeoutClone,
		},
		mkTimeoutCreate: {
			Type:        schema.TypeInt,
			Description: "Create VM timeout",
			Optional:    true,
			Default:     dvTimeoutCreate,
		},
		mkTimeoutMoveDisk: {
			Type:        schema.TypeInt,
			Description: "Disk move timeout",
			Optional:    true,
			Default:     dvTimeoutMoveDisk,
			Deprecated: "This field is deprecated and will be removed in a future release. " +
				"An overall operation timeout (timeout_create / timeout_clone / timeout_migrate) is used instead.",
		},
		mkTimeoutMigrate: {
			Type:        schema.TypeInt,
			Description: "Migrate VM timeout",
			Optional:    true,
			Default:     dvTimeoutMigrate,
		},
		mkTimeoutReboot: {
			Type:        schema.TypeInt,
			Description: "Reboot timeout",
			Optional:    true,
			Default:     dvTimeoutReboot,
		},
		mkTimeoutShutdownVM: {
			Type:        schema.TypeInt,
			Description: "Shutdown timeout",
			Optional:    true,
			Default:     dvTimeoutShutdownVM,
		},
		mkTimeoutStartVM: {
			Type:        schema.TypeInt,
			Description: "Start VM timeout",
			Optional:    true,
			Default:     dvTimeoutStartVM,
		},
		mkTimeoutStopVM: {
			Type:        schema.TypeInt,
			Description: "Stop VM timeout",
			Optional:    true,
			Default:     dvTimeoutStopVM,
		},
		mkVGA: {
			Type:        schema.TypeList,
			Description: "The VGA configuration",
			Optional:    true,
			Computed:    true,
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					mkVGAClipboard: {
						Type:        schema.TypeString,
						Description: "Enable clipboard support. Set to `vnc` to enable clipboard support for VNC.",
						Optional:    true,
						Default:     dvVGAClipboard,
						ValidateDiagFunc: validation.ToDiagFunc(validation.StringInSlice([]string{
							"",
							"vnc",
						}, true)),
					},
					mkVGAMemory: {
						Type:             schema.TypeInt,
						Description:      "The VGA memory in megabytes (4-512 MB)",
						Optional:         true,
						Default:          dvVGAMemory,
						ValidateDiagFunc: VGAMemoryValidator(),
					},
					mkVGAType: {
						Type:             schema.TypeString,
						Description:      "The VGA type",
						Optional:         true,
						Default:          dvVGAType,
						ValidateDiagFunc: VGATypeValidator(),
					},
				},
			},
			MaxItems: 1,
			MinItems: 0,
		},
		mkVirtiofs: {
			Type:        schema.TypeList,
			Description: "Virtiofs share configuration",
			Optional:    true,
			DefaultFunc: func() (any, error) {
				return []any{}, nil
			},
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					mkVirtiofsMapping: {
						Type:         schema.TypeString,
						Description:  "Directory mapping identifier",
						Required:     true,
						ValidateFunc: validation.StringIsNotEmpty,
					},
					mkVirtiofsCache: {
						Type:             schema.TypeString,
						Description:      "The caching mode",
						Optional:         true,
						Default:          dvVirtiofsCache,
						ValidateDiagFunc: VirtiofsCacheValidator(),
					},
					mkVirtiofsDirectIO: {
						Type:        schema.TypeBool,
						Description: "Whether to allow direct io",
						Optional:    true,
						Default:     dvVirtiofsDirectIo,
					},
					mkVirtiofsExposeACL: {
						Type:        schema.TypeBool,
						Description: "Enable POSIX ACLs, implies xattr support",
						Optional:    true,
						Default:     dvVirtiofsExposeAcl,
					},
					mkVirtiofsExposeXAttr: {
						Type:        schema.TypeBool,
						Description: "Enable support for extended attributes",
						Optional:    true,
						Default:     dvVirtiofsExposeXattr,
					},
				},
			},
			MaxItems: maxResourceVirtualEnvironmentVirtiofsShares,
			MinItems: 0,
		},
		mkVMID: {
			Type:        schema.TypeInt,
			Description: "The VM identifier",
			Optional:    true,
			Computed:    true,
			// "ForceNew: true" handled in CustomizeDiff, making sure VMs with legacy configs with vm_id = -1
			// do not require re-creation.
			ValidateDiagFunc: VMIDValidator(),
		},
		mkSCSIHardware: {
			Type:             schema.TypeString,
			Description:      "The SCSI hardware type",
			Optional:         true,
			Default:          dvSCSIHardware,
			ValidateDiagFunc: SCSIHardwareValidator(),
		},
		mkHookScriptFileID: {
			Type:        schema.TypeString,
			Description: "A hook script",
			Optional:    true,
			Default:     dvHookScript,
		},
		mkStopOnDestroy: {
			Type:        schema.TypeBool,
			Description: "Whether to stop rather than shutdown on VM destroy",
			Optional:    true,
			Default:     dvStopOnDestroy,
		},
		mkPurgeOnDestroy: {
			Type:        schema.TypeBool,
			Description: "Whether to purge the VM from backup configurations on destroy",
			Optional:    true,
			Default:     dvPurgeOnDestroy,
		},
		mkDeleteUnreferencedDisksOnDestroy: {
			Type:        schema.TypeBool,
			Description: "Whether to delete unreferenced disks on destroy",
			Optional:    true,
			Default:     dvDeleteUnreferencedDisksOnDestroy,
		},
		mkWatchdog: {
			Type:        schema.TypeList,
			Description: "The watchdog configuration",
			Optional:    true,
			DefaultFunc: func() (any, error) {
				return []any{
					map[string]any{
						mkWatchdogAction:  dvWatchdogAction,
						mkWatchdogEnabled: false,
						mkWatchdogModel:   dvWatchdogModel,
					},
				}, nil
			},
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					mkWatchdogAction: {
						Type:        schema.TypeString,
						Description: "The watchdog action",
						Optional:    true,
						Default:     dvWatchdogAction,
						ValidateDiagFunc: validation.ToDiagFunc(validation.StringInSlice([]string{
							"debug",
							"none",
							"pause",
							"poweroff",
							"reset",
							"shutdown",
						}, true)),
					},
					mkWatchdogEnabled: {
						Type:        schema.TypeBool,
						Description: "Whether the watchdog is enabled",
						Optional:    true,
						Default:     false,
					},
					mkWatchdogModel: {
						Type:        schema.TypeString,
						Description: "The watchdog model",
						Optional:    true,
						Default:     dvWatchdogModel,
						ValidateDiagFunc: validation.ToDiagFunc(validation.StringInSlice([]string{
							"i6300esb",
							"ib700",
						}, true)),
					},
				},
			},
			MaxItems: 1,
			MinItems: 0,
		},
	}

	structure.MergeSchema(s, disk.Schema())
	structure.MergeSchema(s, network.Schema())

	return &schema.Resource{
		Schema:        s,
		CreateContext: vmCreate,
		ReadContext:   vmRead,
		UpdateContext: vmUpdate,
		DeleteContext: vmDelete,
		CustomizeDiff: customdiff.All(
			customdiff.All(network.CustomizeDiff()...),
			initializationInterfaceCollisionDiff,
			WaitForIPFilterDiff(mkAgent+".0."+mkAgentWaitForIP),
			customdiff.ForceNewIf(
				mkVMID,
				func(_ context.Context, d *schema.ResourceDiff, _ any) bool {
					if !d.HasChange(mkVMID) {
						return false
					}

					newValue := d.Get(mkVMID)

					// 'vm_id' is ForceNew, except when changing 'vm_id' to existing correct id
					// (automatic fix from -1 to actual vm_id must not re-create VM)
					return strconv.Itoa(newValue.(int)) != d.Id()
				},
			),
			customdiff.ForceNewIf(
				mkNodeName,
				func(_ context.Context, d *schema.ResourceDiff, _ any) bool {
					if !d.HasChange(mkNodeName) {
						return false
					}

					return !d.Get(mkMigrate).(bool)
				},
			),
			forceNewOnTPMVersionChange,
			forceNewOnEFIDiskTypeChange,
		),
		Importer: &schema.ResourceImporter{
			StateContext: func(_ context.Context, d *schema.ResourceData, _ any) ([]*schema.ResourceData, error) {
				node, id, err := parseImportIDWithNodeName(d.Id())
				if err != nil {
					return nil, err
				}

				d.SetId(id)

				err = d.Set(mkNodeName, node)
				if err != nil {
					return nil, fmt.Errorf("failed setting state during import: %w", err)
				}

				return []*schema.ResourceData{d}, nil
			},
		},
	}
}

func forceNewOnTPMVersionChange(ctx context.Context, d *schema.ResourceDiff, _ any) error {
	if !d.HasChange(mkTPMState) {
		return nil
	}

	oldValue, newValue := d.GetChange(mkTPMState)

	oldList, ok := oldValue.([]any)
	if !ok {
		return fmt.Errorf("unexpected type for old %s value: %T", mkTPMState, oldValue)
	}

	newList, ok := newValue.([]any)
	if !ok {
		return fmt.Errorf("unexpected type for new %s value: %T", mkTPMState, newValue)
	}

	if len(oldList) == 0 || len(newList) == 0 {
		return nil
	}

	oldBlock, ok := oldList[0].(map[string]any)
	if !ok {
		return fmt.Errorf("unexpected type for old %s block: %T", mkTPMState, oldList[0])
	}

	newBlock, ok := newList[0].(map[string]any)
	if !ok {
		return fmt.Errorf("unexpected type for new %s block: %T", mkTPMState, newList[0])
	}

	if oldBlock == nil || newBlock == nil {
		return nil
	}

	oldVersion, _ := oldBlock[mkTPMStateVersion].(string)
	newVersion, _ := newBlock[mkTPMStateVersion].(string)

	if oldVersion == "" || newVersion == "" || oldVersion == newVersion {
		return nil
	}

	attrPath := fmt.Sprintf("%s.0.%s", mkTPMState, mkTPMStateVersion)

	if err := d.ForceNew(attrPath); err != nil {
		tflog.Warn(ctx, "unable to require tpm_state version replacement", map[string]any{
			"attribute": attrPath,
			"error":     err,
		})
	}

	if err := d.ForceNew(mkTPMState); err != nil {
		tflog.Warn(ctx, "unable to require tpm_state replacement", map[string]any{
			"attribute": mkTPMState,
			"error":     err,
		})
	}

	return nil
}

func forceNewOnEFIDiskTypeChange(ctx context.Context, d *schema.ResourceDiff, _ any) error {
	if !d.HasChange(mkEFIDisk) {
		return nil
	}

	oldValue, newValue := d.GetChange(mkEFIDisk)

	oldList, ok := oldValue.([]any)
	if !ok {
		return fmt.Errorf("unexpected type for old %s value: %T", mkEFIDisk, oldValue)
	}

	newList, ok := newValue.([]any)
	if !ok {
		return fmt.Errorf("unexpected type for new %s value: %T", mkEFIDisk, newValue)
	}

	// Adding or removing an EFI disk should not force replacement.
	if len(oldList) == 0 || len(newList) == 0 {
		return nil
	}

	oldBlock, ok := oldList[0].(map[string]any)
	if !ok {
		return fmt.Errorf("unexpected type for old %s block: %T", mkEFIDisk, oldList[0])
	}

	newBlock, ok := newList[0].(map[string]any)
	if !ok {
		return fmt.Errorf("unexpected type for new %s block: %T", mkEFIDisk, newList[0])
	}

	if oldBlock == nil || newBlock == nil {
		return nil
	}

	oldType, _ := oldBlock[mkEFIDiskType].(string)
	newType, _ := newBlock[mkEFIDiskType].(string)

	if oldType == "" || newType == "" || oldType == newType {
		return nil
	}

	attrPath := fmt.Sprintf("%s.0.%s", mkEFIDisk, mkEFIDiskType)

	if err := d.ForceNew(attrPath); err != nil {
		tflog.Warn(ctx, "unable to require efi_disk type replacement", map[string]any{
			"attribute": attrPath,
			"error":     err,
		})
	}

	return nil
}

func vmCreate(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	clone := d.Get(mkClone).([]any)

	// reset the default timeout for the create operation
	ctx = context.WithoutCancel(ctx)

	if len(clone) > 0 {
		return vmCreateClone(ctx, d, m)
	}

	return vmCreateCustom(ctx, d, m)
}

// Check for an existing CloudInit IDE drive. If no such drive is found, return the specified `defaultValue`.
func findExistingCloudInitDrive(vmConfig *vms.GetResponseData, vmID int, defaultValue string) (string, *vms.CustomStorageDevice) {
	devs := vmConfig.StorageDevices.Filter(func(device *vms.CustomStorageDevice) bool {
		return device.IsCloudInitDrive(vmID)
	})

	for iface, device := range devs {
		return iface, device
	}

	return defaultValue, nil
}

// findExistingCDROM returns the first (sorted) interface holding a non-cloud-init CD-ROM, or "" if there is none.
func findExistingCDROM(vmConfig *vms.GetResponseData, vmID int) string {
	devs := vmConfig.StorageDevices.Filter(func(device *vms.CustomStorageDevice) bool {
		return device.Media != nil && *device.Media == "cdrom" && !device.IsCloudInitDrive(vmID)
	})

	ifaces := slices.Sorted(maps.Keys(devs))
	if len(ifaces) == 0 {
		return ""
	}

	return ifaces[0]
}

// Return a pointer to the storage device configuration based on a name. The device name is assumed to be a
// valid ide, sata, or scsi interface name.
func getStorageDevice(vmConfig *vms.GetResponseData, deviceName string) *vms.CustomStorageDevice {
	if dev, ok := vmConfig.StorageDevices[deviceName]; ok {
		return dev
	}

	return nil
}

// Delete IDE interfaces that can then be used for CloudInit. The first interface will always
// be deleted. The second will be deleted only if it isn't empty and isn't the same as the
// first.
func deleteIdeDrives(ctx context.Context, vmAPI *vms.Client, itf1 string, itf2 string) diag.Diagnostics {
	ddUpdateBody := &vms.UpdateRequestBody{}
	ddUpdateBody.Delete = append(ddUpdateBody.Delete, itf1)
	tflog.Debug(ctx, fmt.Sprintf("Deleting IDE interface '%s'", itf1))

	if itf2 != "" && itf2 != itf1 {
		ddUpdateBody.Delete = append(ddUpdateBody.Delete, itf2)
		tflog.Debug(ctx, fmt.Sprintf("Deleting IDE interface '%s'", itf2))
	}

	e := vmAPI.UpdateVM(ctx, ddUpdateBody)
	if e != nil {
		return diag.FromErr(e)
	}

	return nil
}

// Start the VM, then wait for it to actually start; it may not be started immediately if running in HA mode.
func vmStart(ctx context.Context, vmAPI *vms.Client, d *schema.ResourceData) diag.Diagnostics {
	tflog.Debug(ctx, "Starting VM")

	startTimeoutSec := d.Get(mkTimeoutStartVM).(int)

	ctx, cancel := context.WithTimeout(ctx, time.Duration(startTimeoutSec)*time.Second)
	defer cancel()

	diags := sdkresource.TaskResultDiags(vmAPI.StartVM(ctx, startTimeoutSec), "VM start")
	if diags.HasError() {
		return diags
	}

	return append(diags, diag.FromErr(vmAPI.WaitForVMStatus(ctx, "running"))...)
}

// shutdownForceStopGrace is how long PVE may take to kill a VM that did not shut down within the shutdown timeout.
const shutdownForceStopGrace = 30 * time.Second

// Shutdown the VM, then wait for it to actually shut down (it may not be shut down immediately if
// running in HA mode).
func vmShutdown(ctx context.Context, vmAPI *vms.Client, d *schema.ResourceData) diag.Diagnostics {
	tflog.Debug(ctx, "Shutting down VM")

	forceStop := types.CustomBool(true)
	shutdownTimeoutSec := d.Get(mkTimeoutShutdownVM).(int)

	// PVE force-stops the VM only after its own timeout runs out, so wait a bit longer than that
	ctx, cancel := context.WithTimeout(ctx, time.Duration(shutdownTimeoutSec)*time.Second+shutdownForceStopGrace)
	defer cancel()

	diags := sdkresource.TaskResultDiags(vmAPI.ShutdownVM(ctx, &vms.ShutdownRequestBody{
		ForceStop: &forceStop,
		Timeout:   &shutdownTimeoutSec,
	}), "VM shutdown")
	if diags.HasError() {
		return diags
	}

	return append(diags, diag.FromErr(vmAPI.WaitForVMStatus(ctx, "stopped"))...)
}

// Forcefully stop the VM, then wait for it to actually stop.
func vmStop(ctx context.Context, vmAPI *vms.Client, d *schema.ResourceData) diag.Diagnostics {
	tflog.Debug(ctx, "Stopping VM")

	stopTimeout := d.Get(mkTimeoutStopVM).(int)

	ctx, cancel := context.WithTimeout(ctx, time.Duration(stopTimeout)*time.Second)
	defer cancel()

	diags := sdkresource.TaskResultDiags(vmAPI.StopVM(ctx), "VM stop")
	if diags.HasError() {
		return diags
	}

	return append(diags, diag.FromErr(vmAPI.WaitForVMStatus(ctx, "stopped"))...)
}

type vmPowerTracker struct {
	// VM was stopped during the update by the provider
	stoppedByProvider bool
	// reboot_after_update warning was already emitted for this operation
	rebootAfterUpdateWarningEmitted bool
}

// EnsureStopped ensures the VM is stopped, shutting it down if it's running.
func (t *vmPowerTracker) EnsureStopped(ctx context.Context, vmAPI *vms.Client, d *schema.ResourceData) diag.Diagnostics {
	vmStatus, err := vmAPI.GetVMStatus(ctx)
	if err != nil {
		return diag.FromErr(err)
	}

	if vmStatus == nil || vmStatus.Status == "stopped" {
		return nil
	}

	agentEnabled, diags := isAgentEnabled(ctx, vmAPI)
	if diags.HasError() {
		return diags
	}

	if agentEnabled {
		diags = append(diags, vmShutdown(ctx, vmAPI, d)...)
		if diags.HasError() {
			return diags
		}
	} else {
		diags = append(diags, vmStop(ctx, vmAPI, d)...)
		if diags.HasError() {
			return diags
		}
	}

	t.stoppedByProvider = true

	return diags
}

// EnsureRunning ensures the VM is running, starting it if it's stopped.
func (t *vmPowerTracker) EnsureRunning(ctx context.Context, vmAPI *vms.Client, d *schema.ResourceData) diag.Diagnostics {
	vmStatus, err := vmAPI.GetVMStatus(ctx)
	if err != nil {
		return diag.FromErr(err)
	}

	if vmStatus == nil || vmStatus.Status != "stopped" {
		return nil
	}

	diags := vmStart(ctx, vmAPI, d)
	if diags.HasError() {
		return diags
	}

	return diags
}

func rebootAfterUpdateDisabledWarning(power *vmPowerTracker) diag.Diagnostics {
	if power != nil && power.rebootAfterUpdateWarningEmitted {
		return nil
	}

	if power != nil {
		power.rebootAfterUpdateWarningEmitted = true
	}

	return []diag.Diagnostic{{
		Severity: diag.Warning,
		Summary: "a reboot is required to apply configuration changes, but automatic " +
			"reboots are disabled by 'reboot_after_update = false'. Please reboot the VM manually.",
	}}
}

func rebootAfterUpdateDisabledError(operation string) diag.Diagnostics {
	return diag.Errorf(
		"cannot %s while the VM is running because this change requires the VM to be powered off, "+
			"but automatic power-offs/reboots are disabled by 'reboot_after_update = false'",
		operation,
	)
}

// Restarts a VM that is currently running. If already stopped, this is a no-op.
// Prefer API reboot when agent is available; otherwise do stop+start.
func vmRestartRunning(
	ctx context.Context,
	vmAPI *vms.Client,
	d *schema.ResourceData,
	power *vmPowerTracker,
) diag.Diagnostics {
	vmStatus, err := vmAPI.GetVMStatus(ctx)
	if err != nil {
		return diag.FromErr(err)
	}

	if vmStatus == nil || vmStatus.Status == "stopped" {
		return nil
	}

	agentEnabled, diags := isAgentEnabled(ctx, vmAPI)
	if diags.HasError() {
		return diags
	}

	if agentEnabled {
		rebootTimeoutSec := d.Get(mkTimeoutReboot).(int)

		rebootCtx, cancel := context.WithTimeout(ctx, time.Duration(rebootTimeoutSec)*time.Second)
		defer cancel()

		tflog.Debug(ctx, "Waiting for QEMU guest agent to become ready before reboot")

		if err := vmAPI.WaitForAgentReady(rebootCtx); err != nil {
			return diag.FromErr(err)
		}

		rebootDiags := sdkresource.TaskResultDiags(vmAPI.RebootVMAndWaitForRunning(ctx, rebootTimeoutSec), "VM reboot")
		if rebootDiags.HasError() {
			return rebootDiags
		}

		return rebootDiags
	}

	if power == nil {
		power = &vmPowerTracker{}
	}

	diags = append(diags, power.EnsureStopped(ctx, vmAPI, d)...)
	if diags.HasError() {
		return diags
	}

	diags = append(diags, power.EnsureRunning(ctx, vmAPI, d)...)
	if diags.HasError() {
		return diags
	}

	return diags
}

type vmPowerOffForPendingChangesResult struct {
	handledOffline  bool
	blockedByPolicy bool
	diags           diag.Diagnostics
}

// Powers off a running VM when restart-required pending changes need to be applied
// before further update operations. Final desired power state is handled later.
// Callers decide whether a blocked policy result should become a hard apply error
// (change cannot proceed without taking the VM offline) or a warning
// (change was applied, but a later manual reboot is still needed).
func vmPowerOffForPendingChanges(
	ctx context.Context,
	vmAPI *vms.Client,
	d *schema.ResourceData,
	template bool,
	restartRequired bool,
	power *vmPowerTracker,
) vmPowerOffForPendingChangesResult {
	if template || !restartRequired {
		return vmPowerOffForPendingChangesResult{}
	}

	vmStatus, err := vmAPI.GetVMStatus(ctx)
	if err != nil {
		return vmPowerOffForPendingChangesResult{
			diags: diag.FromErr(err),
		}
	}

	if vmStatus == nil {
		return vmPowerOffForPendingChangesResult{
			diags: diag.Errorf("unable to determine the current VM power state"),
		}
	}

	if vmStatus.Status == "stopped" || power.stoppedByProvider {
		return vmPowerOffForPendingChangesResult{handledOffline: true}
	}

	canReboot := d.Get(mkRebootAfterUpdate).(bool)
	if !canReboot {
		return vmPowerOffForPendingChangesResult{
			blockedByPolicy: true,
			diags:           rebootAfterUpdateDisabledWarning(power),
		}
	}

	diags := power.EnsureStopped(ctx, vmAPI, d)
	if diags.HasError() {
		return vmPowerOffForPendingChangesResult{
			diags: diags,
		}
	}

	return vmPowerOffForPendingChangesResult{
		handledOffline: true,
		diags:          diags,
	}
}

// Finalize the VM power state after all update operations are done.
//   - Templates must always be stopped.
//   - If the VM is stopped but should be started, we start it.
//   - If started changed to false and the VM is still running, we stop it.
//   - If a restart is required and the VM stayed running the entire time, we reboot it
//     (or emit a warning if reboot_after_update is false).
func vmFinalizePowerState(
	ctx context.Context,
	vmAPI *vms.Client,
	d *schema.ResourceData,
	template bool,
	startedDesired bool,
	restartRequired bool,
	power *vmPowerTracker,
	startedChanged bool,
) diag.Diagnostics {
	// Templates must be stopped.
	if template {
		diags := power.EnsureStopped(ctx, vmAPI, d)
		if diags.HasError() {
			return diags
		}

		return diags
	}

	vmStatus, err := vmAPI.GetVMStatus(ctx)
	if err != nil {
		return diag.FromErr(err)
	}

	currentlyStopped := vmStatus != nil && vmStatus.Status == "stopped"
	wasStoppedAtAnyPoint := power.stoppedByProvider || currentlyStopped

	if startedDesired {
		if currentlyStopped {
			diags := power.EnsureRunning(ctx, vmAPI, d)
			if diags.HasError() {
				return diags
			}

			return diags
		}
	} else {
		if startedChanged && !currentlyStopped {
			diags := power.EnsureStopped(ctx, vmAPI, d)
			if diags.HasError() {
				return diags
			}

			return diags
		}

		return nil
	}

	// VM is running and should remain running.
	// Only reboot if the VM stayed running while applying changes.
	if restartRequired && !wasStoppedAtAnyPoint {
		canReboot := d.Get(mkRebootAfterUpdate).(bool)
		if !canReboot {
			return rebootAfterUpdateDisabledWarning(power)
		}

		diags := vmRestartRunning(ctx, vmAPI, d, power)
		if diags.HasError() {
			return diags
		}

		return diags
	}

	return nil
}

//nolint:nonamedreturns // Deferred clone recovery must preserve the VM on every error return.
func vmCreateClone(ctx context.Context, d *schema.ResourceData, m any) (createDiags diag.Diagnostics) {
	cloneTimeoutSec := d.Get(mkTimeoutClone).(int)

	ctx, cancel := context.WithTimeout(ctx, time.Duration(cloneTimeoutSec)*time.Second)
	defer cancel()

	config := m.(proxmoxtf.ProviderConfiguration)

	client, e := config.GetClient()
	if e != nil {
		return diag.FromErr(e)
	}

	clone := d.Get(mkClone).([]any)
	cloneBlock := clone[0].(map[string]any)
	cloneRetries := cloneBlock[mkCloneRetries].(int)
	cloneDatastoreID := cloneBlock[mkCloneDatastoreID].(string)
	cloneNodeName := cloneBlock[mkCloneNodeName].(string)
	cloneVMID := cloneBlock[mkCloneVMID].(int)
	cloneFull := cloneBlock[mkCloneFull].(bool)
	adoptOnMatchingDescription := cloneBlock[mkCloneAdoptDescription].(bool)

	description := d.Get(mkDescription).(string)
	name := d.Get(mkName).(string)
	tags := d.Get(mkTags).([]any)
	nodeName := d.Get(mkNodeName).(string)
	poolID := d.Get(mkPoolID).(string)
	vmIDUntyped, hasVMID := d.GetOk(mkVMID)
	vmID := vmIDUntyped.(int)

	if adoptOnMatchingDescription && (!hasVMID || vmID < 100 || vmID == cloneVMID || strings.TrimSpace(description) == "") {
		return diag.Errorf("clone.adopt_on_matching_description requires an explicit target vm_id different from the source VM ID " +
			"and a non-empty, unique description")
	}

	if !hasVMID {
		vmIDNew, err := config.GetIDGenerator().NextID(ctx)
		if err != nil {
			return diag.FromErr(err)
		}

		vmID = vmIDNew

		err = d.Set(mkVMID, vmID)
		if err != nil {
			return diag.FromErr(err)
		}
	}

	fullCopy := types.CustomBool(cloneFull)

	cloneBody := &vms.CloneRequestBody{
		FullCopy: &fullCopy,
		VMIDNew:  vmID,
	}

	if cloneDatastoreID != "" {
		cloneBody.TargetStorage = &cloneDatastoreID
	}

	if description != "" {
		cloneBody.Description = &description
	}

	if name != "" {
		cloneBody.Name = &name
	}

	if poolID != "" {
		cloneBody.PoolID = &poolID
	}

	var cloneDiags diag.Diagnostics

	var adopted bool
	defer func() {
		if adopted && createDiags.HasError() {
			// A failed create must not taint a VM that an earlier create left behind.
			// Leave it outside state so the next create can recover it again.
			d.SetId("")

			createDiags = append(createDiags, diag.Diagnostic{
				Severity: diag.Warning,
				Summary:  "Recovered clone left in place",
				Detail:   fmt.Sprintf("VM %d was recovered by matching its description. The VM is kept for a future retry.", vmID),
			})
		}
	}()

	cloneVM := func(sourceNode, destinationNode string) (diag.Diagnostics, string) {
		var opts []retry.Option
		if adoptOnMatchingDescription {
			// Do not accept a collision implicitly after a failed dispatch. Every
			// collision must pass the same explicit ownership check.
			opts = append(opts, retry.WithAlreadyDoneCheck(nil), retry.WithRetryIf(func(err error) bool {
				return !vmCloneTargetExists(err, vmID) && retry.IsTransientAPIError(err)
			}))
		}

		result := client.Node(sourceNode).VM(cloneVMID).CloneVM(ctx, cloneRetries, cloneBody, opts...)
		if adoptOnMatchingDescription && vmCloneTargetExists(result.Err(), vmID) {
			if recoveredNode := vmMatchingCloneNode(ctx, client, vmID, description, destinationNode, nodeName); recoveredNode != "" {
				adopted = true
				diags := sdkresource.TaskResultDiags(tasks.TaskOKWithWarnings(result.Warnings()), "VM clone")
				// Preserve task warnings while replacing the collision error with a recovery warning.
				return append(diags, diag.Diagnostic{
					Severity: diag.Warning,
					Summary:  "Recovered existing clone",
					Detail:   fmt.Sprintf("VM %d on node %s matches the unique clone description and has no lock.", vmID, recoveredNode),
				}), recoveredNode
			}
		}

		return sdkresource.TaskResultDiags(result, "VM clone"), destinationNode
	}

	if cloneNodeName != "" && cloneNodeName != nodeName {
		// Check if any used datastores of the source VM are not shared
		vmConfig, err := client.Node(cloneNodeName).VM(cloneVMID).GetVM(ctx)
		if err != nil {
			return diag.FromErr(err)
		}

		datastores := getDiskDatastores(vmConfig)

		onlySharedDatastores := true

		for _, datastore := range datastores {
			datastoreStatus, err2 := client.Node(cloneNodeName).Storage(datastore).GetDatastoreStatus(ctx)
			if err2 != nil {
				return diag.FromErr(err2)
			}

			if datastoreStatus.Shared != nil && !*datastoreStatus.Shared {
				onlySharedDatastores = false
				break
			}
		}

		if onlySharedDatastores {
			// If the source and the target node are not the same, only clone directly to the target node if
			//  all used datastores in the source VM are shared. Directly cloning to non-shared storage
			//  on a different node is currently not supported by proxmox.
			cloneBody.TargetNodeName = &nodeName

			cloneDiags, _ = cloneVM(cloneNodeName, nodeName)
			if cloneDiags.HasError() {
				return cloneDiags
			}
		} else { //nolint:wsl
			// If the source and the target node are not the same and any used datastore in the source VM is
			//  not shared, clone to the source node and then migrate to the target node. This is a workaround
			//  for missing functionality in the proxmox api as recommended per
			//  https://forum.proxmox.com/threads/500-cant-clone-to-non-shared-storage-local.49078/#post-229727

			// Temporarily clone to local node
			var clonedOn string

			cloneDiags, clonedOn = cloneVM(cloneNodeName, cloneNodeName)
			if cloneDiags.HasError() {
				return cloneDiags
			}

			// A previous create may already have completed the migration.
			if clonedOn != nodeName {
				// Wait for the virtual machine to be created and its configuration lock to be released before migrating.
				err = client.Node(cloneNodeName).VM(vmID).WaitForVMConfigUnlock(ctx, true)
				if err != nil {
					return diag.FromErr(err)
				}

				// Migrate to target node
				withLocalDisks := types.CustomBool(true)
				migrateBody := &vms.MigrateRequestBody{
					TargetNode:     nodeName,
					WithLocalDisks: &withLocalDisks,
				}

				if cloneDatastoreID != "" {
					migrateBody.TargetStorage = &cloneDatastoreID
				}

				migrateResult := client.Node(cloneNodeName).VM(vmID).MigrateVM(ctx, migrateBody)

				cloneDiags = append(cloneDiags, sdkresource.TaskResultDiags(migrateResult, "VM migrate")...)
				if cloneDiags.HasError() {
					return cloneDiags
				}
			}
		}
	} else {
		cloneDiags, _ = cloneVM(nodeName, nodeName)
		if cloneDiags.HasError() {
			return cloneDiags
		}
	}

	d.SetId(strconv.Itoa(vmID))

	vmAPI := client.Node(nodeName).VM(vmID)

	// Wait for the virtual machine to be created and its configuration lock to be released.
	e = vmAPI.WaitForVMConfigUnlock(ctx, true)
	if e != nil {
		return diag.FromErr(e)
	}

	// Now that the virtual machine has been cloned, we need to perform some modifications.
	audioDevices := vmGetAudioDeviceList(d)

	acpi := types.CustomBool(d.Get(mkACPI).(bool))
	agent := d.Get(mkAgent).([]any)
	amdsev := d.Get(mkAMDSEV).([]any)
	bios := d.Get(mkBIOS).(string)
	cdrom := d.Get(mkCDROM).([]any)
	cpu := d.Get(mkCPU).([]any)
	hostPCI := d.Get(mkHostPCI).([]any)
	hostUSB := d.Get(mkHostUSB).([]any)
	initialization := d.Get(mkInitialization).([]any)
	keyboardLayout := d.Get(mkKeyboardLayout).(string)
	kvmArguments := d.Get(mkKVMArguments).(string)
	machine := d.Get(mkMachine).(string)
	memory := d.Get(mkMemory).([]any)
	numa := d.Get(mkNUMA).([]any)
	onBoot := types.CustomBool(d.Get(mkOnBoot).(bool))
	operatingSystem := d.Get(mkOperatingSystem).([]any)
	protection := types.CustomBool(d.Get(mkProtection).(bool))
	scsiHardware := d.Get(mkSCSIHardware).(string)
	serialDevice := d.Get(mkSerialDevice).([]any)
	tabletDevice := types.CustomBool(d.Get(mkTabletDevice).(bool))
	template := d.Get(mkTemplate).(bool)
	vga := d.Get(mkVGA).([]any)
	virtiofs := d.Get(mkVirtiofs).([]any)
	watchdog := d.Get(mkWatchdog).([]any)

	updateBody := &vms.UpdateRequestBody{
		AudioDevices: audioDevices,
	}

	ideDevices := vms.CustomStorageDevices{}

	var del []string

	if !acpi {
		updateBody.ACPI = &acpi
	}

	if len(agent) > 0 && agent[0] != nil {
		agentBlock := agent[0].(map[string]any)

		agentEnabled := types.CustomBool(
			agentBlock[mkAgentEnabled].(bool),
		)
		agentTrim := types.CustomBool(agentBlock[mkAgentTrim].(bool))
		agentType := agentBlock[mkAgentType].(string)

		updateBody.Agent = &vms.CustomAgent{
			Enabled:         &agentEnabled,
			TrimClonedDisks: &agentTrim,
			Type:            &agentType,
		}
	}

	if len(amdsev) > 0 && amdsev[0] != nil {
		amdsevBlock := amdsev[0].(map[string]any)

		amdsevType := amdsevBlock[mkAMDSEVType].(string)
		amdsevAllowSMT := types.CustomBool(
			amdsevBlock[mkAMDSEVAllowSMT].(bool),
		)
		amdsevKernelHashes := types.CustomBool(
			amdsevBlock[mkAMDSEVKernelHashes].(bool),
		)
		amdsevNoDebug := types.CustomBool(
			amdsevBlock[mkAMDSEVNoDebug].(bool),
		)
		amdsevNoKeySharing := types.CustomBool(
			amdsevBlock[mkAMDSEVNoKeySharing].(bool),
		)

		updateBody.AMDSEV = &vms.CustomAMDSEV{
			Type:         amdsevType,
			AllowSMT:     &amdsevAllowSMT,
			KernelHashes: &amdsevKernelHashes,
			NoDebug:      &amdsevNoDebug,
			NoKeySharing: &amdsevNoKeySharing,
		}
	}

	if kvmArguments != dvKVMArguments {
		updateBody.KVMArguments = &kvmArguments
	}

	if bios != dvBIOS {
		updateBody.BIOS = &bios
	}

	if machine != dvMachineType {
		updateBody.Machine = &machine
	}

	if scsiHardware != dvSCSIHardware {
		updateBody.SCSIHardware = &scsiHardware
	}

	if len(cdrom) > 0 && cdrom[0] != nil {
		cdromBlock := cdrom[0].(map[string]any)

		cdromFileID := cdromBlock[mkCDROMFileID].(string)
		cdromInterface := cdromBlock[mkCDROMInterface].(string)

		if cdromFileID == "" {
			cdromFileID = "cdrom"
		}

		cdromMedia := "cdrom"

		ideDevices[cdromInterface] = &vms.CustomStorageDevice{
			FileVolume: cdromFileID,
			Media:      &cdromMedia,
		}
	}

	if len(cpu) > 0 && cpu[0] != nil {
		cpuBlock := cpu[0].(map[string]any)

		cpuArchitecture := cpuBlock[mkCPUArchitecture].(string)
		cpuCores := cpuBlock[mkCPUCores].(int)
		cpuFlags := cpuBlock[mkCPUFlags].([]any)
		cpuHotplugged := cpuBlock[mkCPUHotplugged].(int)
		cpuLimit := cpuBlock[mkCPULimit].(float64)
		cpuNUMA := types.CustomBool(cpuBlock[mkCPUNUMA].(bool))
		cpuSockets := cpuBlock[mkCPUSockets].(int)
		cpuType := cpuBlock[mkCPUType].(string)
		cpuUnits := cpuBlock[mkCPUUnits].(int)
		cpuAffinity := cpuBlock[mkCPUAffinity].(string)

		cpuFlagsConverted := make([]string, len(cpuFlags))

		for fi, flag := range cpuFlags {
			cpuFlagsConverted[fi] = flag.(string)
		}

		if err := setCPUArchitecture(ctx, cpuArchitecture, client, updateBody); err != nil {
			return diag.FromErr(err)
		}

		updateBody.CPUCores = new(int64(cpuCores))
		updateBody.CPUEmulation = &vms.CustomCPUEmulation{
			Flags: &cpuFlagsConverted,
			Type:  cpuType,
		}
		updateBody.NUMAEnabled = &cpuNUMA
		updateBody.CPUSockets = new(int64(cpuSockets))

		if cpuAffinity != "" {
			updateBody.CPUAffinity = &cpuAffinity
		}

		if cpuHotplugged > 0 {
			updateBody.VirtualCPUCount = new(int64(cpuHotplugged))
		}

		if cpuLimit > 0 {
			updateBody.CPULimit = &cpuLimit
		}

		if cpuUnits > 0 {
			updateBody.CPUUnits = new(int64(cpuUnits))
		}
	}

	vmConfig, err := vmAPI.GetVM(ctx)
	if err != nil {
		return diag.FromErr(err)
	}

	if len(initialization) > 0 && initialization[0] != nil {
		tflog.Trace(ctx, "Preparing the CloudInit configuration")

		initializationBlock := initialization[0].(map[string]any)
		initializationDatastoreID := initializationBlock[mkInitializationDatastoreID].(string)
		initializationInterface := initializationBlock[mkInitializationInterface].(string)
		initializationFileFormat := initializationBlock[mkInitializationFileFormat].(string)

		existingInterface, _ := findExistingCloudInitDrive(vmConfig, vmID, "ide2")
		if initializationInterface == "" {
			initializationInterface = existingInterface
		}

		tflog.Trace(ctx, fmt.Sprintf("CloudInit IDE interface is '%s'", initializationInterface))

		initializationFileVolume := fmt.Sprintf("%s:cloudinit", initializationDatastoreID)

		device := &vms.CustomStorageDevice{
			FileVolume: initializationFileVolume,
		}

		if initializationFileFormat != "" {
			device.Format = &initializationFileFormat
		}

		ideDevices[initializationInterface] = device

		if err := deleteIdeDrives(ctx, vmAPI, initializationInterface, existingInterface); err != nil {
			return err
		}

		updateBody.CloudInitConfig = vmGetCloudInitConfig(d)

		// The cloud-init file ids are ForceNew, so a clone is the only place where a value inherited from
		// the template can be cleared. See vmCloneCicustomDeletes for what an explicit clear removes.
		if updateBody.CloudInitConfig != nil {
			del = vmCloneCicustomDeletes(
				del,
				vmConfig.CloudInitFiles,
				updateBody.CloudInitConfig.Files,
				vmCloudInitFilesExplicitlyCleared(d.GetRawConfig()),
			)
		}
	}

	if len(hostPCI) > 0 {
		updateBody.PCIDevices = vmGetHostPCIDeviceObjects(d)
	}

	if len(numa) > 0 {
		updateBody.NUMADevices = vmGetNumaDeviceObjects(d)
	}

	if len(hostUSB) > 0 {
		updateBody.USBDevices = vmGetHostUSBDeviceObjects(d)
	}

	if len(cdrom) > 0 || len(initialization) > 0 {
		for iface, dev := range ideDevices {
			updateBody.AddCustomStorageDevice(iface, *dev)
		}
	}

	// Only set hotplug if explicitly configured, otherwise let PVE use its default
	if hotplugValue, ok := d.GetOk(mkHotplug); ok {
		updateBody.Hotplug = strings.Split(hotplugValue.(string), ",")
	}

	if keyboardLayout != dvKeyboardLayout {
		updateBody.KeyboardLayout = &keyboardLayout
	}

	if len(memory) > 0 && memory[0] != nil {
		memoryBlock := memory[0].(map[string]any)

		memoryDedicated := memoryBlock[mkMemoryDedicated].(int)
		memoryFloating := memoryBlock[mkMemoryFloating].(int)
		memoryShared := memoryBlock[mkMemoryShared].(int)
		hugepages := memoryBlock[mkMemoryHugepages].(string)
		keepHugepages := types.CustomBool(memoryBlock[mkMemoryKeepHugepages].(bool))

		updateBody.DedicatedMemory = &memoryDedicated
		updateBody.FloatingMemory = &memoryFloating

		if memoryShared > 0 {
			memorySharedName := fmt.Sprintf("vm-%d-ivshmem", vmID)

			updateBody.SharedMemory = &vms.CustomSharedMemory{
				Name: &memorySharedName,
				Size: memoryShared,
			}
		}

		if hugepages != "" {
			updateBody.Hugepages = &hugepages
		}

		if keepHugepages {
			updateBody.KeepHugepages = &keepHugepages
		}
	}

	networkDevice := d.Get(network.MkNetworkDevice).([]any)
	if len(networkDevice) > 0 {
		updateBody.NetworkDevices, err = network.GetNetworkDeviceObjects(d)
		if err != nil {
			return diag.FromErr(err)
		}

		for i, ni := range updateBody.NetworkDevices {
			if !ni.Enabled {
				del = append(del, fmt.Sprintf("net%d", i))
			}
		}

		for i := len(updateBody.NetworkDevices); i < network.MaxNetworkDevices; i++ {
			del = append(del, fmt.Sprintf("net%d", i))
		}
	}

	if len(operatingSystem) > 0 && operatingSystem[0] != nil {
		operatingSystemBlock := operatingSystem[0].(map[string]any)
		operatingSystemType := operatingSystemBlock[mkOperatingSystemType].(string)

		updateBody.OSType = &operatingSystemType
	}

	if len(serialDevice) > 0 {
		updateBody.SerialDevices = vmGetSerialDeviceList(d)

		for i := len(updateBody.SerialDevices); i < maxResourceVirtualEnvironmentVMSerialDevices; i++ {
			del = append(del, fmt.Sprintf("serial%d", i))
		}
	}

	updateBody.StartOnBoot = &onBoot

	// Apply an explicit boot order to the clone; when empty, preserve the source VM's order.
	if bootOrder := d.Get(mkBootOrder).([]any); len(bootOrder) > 0 {
		bootOrderConverted := make([]string, len(bootOrder))
		for i, device := range bootOrder {
			bootOrderConverted[i] = device.(string)
		}

		updateBody.Boot = &vms.CustomBoot{
			Order: &bootOrderConverted,
		}
	}

	updateBody.SMBIOS = vmGetSMBIOS(d)

	updateBody.StartupOrder = vmGetStartupOrder(d)

	if !tabletDevice {
		updateBody.TabletDeviceEnabled = &tabletDevice
	}

	if protection {
		updateBody.DeletionProtection = &protection
	}

	if len(tags) > 0 {
		tagString := vmGetTagsString(d)
		updateBody.Tags = &tagString
	}

	if len(vga) > 0 {
		vgaDevice := vmGetVGADeviceObject(d)
		updateBody.VGADevice = vgaDevice
	}

	if len(virtiofs) > 0 {
		virtiofsShares := vmGetVirtiofsShares(d)
		updateBody.VirtiofsShares = virtiofsShares
	}

	hookScript := d.Get(mkHookScriptFileID).(string)

	// Writing hookscript requires a root@pam password session (API tokens get HTTP 500): keep the inherited one.
	if len(hookScript) > 0 {
		if vmConfig.HookScript == nil || *vmConfig.HookScript != hookScript {
			updateBody.HookScript = &hookScript
		}
	}

	if len(watchdog) > 0 && watchdog[0] != nil {
		watchdogBlock := watchdog[0].(map[string]any)

		watchdogEnabled := types.CustomBool(
			watchdogBlock[mkWatchdogEnabled].(bool),
		)
		if watchdogEnabled {
			watchdogAction := watchdogBlock[mkWatchdogAction].(string)
			watchdogModel := watchdogBlock[mkWatchdogModel].(string)

			updateBody.WatchdogDevice = &vms.CustomWatchdogDevice{
				Action: &watchdogAction,
				Model:  &watchdogModel,
			}
		}
	}

	updateBody.Delete = del

	e = vmAPI.UpdateVM(ctx, updateBody)
	if e != nil {
		return diag.FromErr(e)
	}

	vmConfig, e = vmAPI.GetVM(ctx)
	if e != nil {
		if errors.Is(e, api.ErrResourceDoesNotExist) {
			d.SetId("")
			return nil
		}

		return diag.FromErr(e)
	}

	clonedDiskInfo := vmConfig.StorageDevices

	planDisks, e := disk.GetDiskDeviceObjects(d, VM(), nil) // from the resource config
	if e != nil {
		return diag.FromErr(e)
	}

	cloneDiags = append(cloneDiags, disk.UpdateClone(ctx, planDisks, clonedDiskInfo, vmAPI)...)
	if cloneDiags.HasError() {
		return cloneDiags
	}

	efiDisk := d.Get(mkEFIDisk).([]any)
	efiDiskInfo := vmGetEfiDisk(d, nil) // from the resource config

	for i := range efiDisk {
		diskBlock := efiDisk[i].(map[string]any)
		diskInterface := "efidisk0"
		dataStoreID := diskBlock[mkEFIDiskDatastoreID].(string)
		efiType := diskBlock[mkEFIDiskType].(string)

		currentDiskInfo := vmConfig.EFIDisk
		configuredDiskInfo := efiDiskInfo

		if currentDiskInfo == nil {
			diskUpdateBody := &vms.UpdateRequestBody{}

			diskUpdateBody.EFIDisk = configuredDiskInfo

			e = vmAPI.UpdateVM(ctx, diskUpdateBody)
			if e != nil {
				return diag.FromErr(e)
			}

			continue
		}

		// the efitype is either "2m" or "4m"
		// so it's kinda resizing, but with 2 fixed sizes it treated as a "type" by PVE
		// default is "2m", hence this elaborated check.
		if (currentDiskInfo.Type != nil && efiType != *currentDiskInfo.Type) ||
			(currentDiskInfo.Type == nil && efiType != dvEFIDiskType) {
			return diag.Errorf(
				"changing the EFI disk type (4m / 2m) is not supported",
			)
		}

		deleteOriginalDisk := types.CustomBool(true)

		diskMoveBody := &vms.MoveDiskRequestBody{
			DeleteOriginalDisk: &deleteOriginalDisk,
			Disk:               diskInterface,
			TargetStorage:      dataStoreID,
		}

		moveDisk := false

		if dataStoreID != "" {
			moveDisk = true

			if clonedDiskInfo[diskInterface] != nil {
				fileIDParts := strings.Split(clonedDiskInfo[diskInterface].FileVolume, ":")
				moveDisk = dataStoreID != fileIDParts[0]
			}
		}

		if moveDisk {
			cloneDiags = append(cloneDiags, sdkresource.TaskResultDiags(vmAPI.MoveVMDisk(ctx, diskMoveBody), "VM disk move")...)
			if cloneDiags.HasError() {
				return cloneDiags
			}
		}
	}

	tpmState := d.Get(mkTPMState).([]any)
	tpmStateInfo := vmGetTPMState(d, nil) // from the resource config

	for i := range tpmState {
		diskBlock := tpmState[i].(map[string]any)
		diskInterface := "tpmstate0"
		dataStoreID := diskBlock[mkTPMStateDatastoreID].(string)

		currentTPMState := vmConfig.TPMState
		configuredTPMStateInfo := tpmStateInfo

		if currentTPMState == nil {
			diskUpdateBody := &vms.UpdateRequestBody{}

			diskUpdateBody.TPMState = configuredTPMStateInfo

			e = vmAPI.UpdateVM(ctx, diskUpdateBody)
			if e != nil {
				return diag.FromErr(e)
			}

			continue
		}

		deleteOriginalDisk := types.CustomBool(true)

		diskMoveBody := &vms.MoveDiskRequestBody{
			DeleteOriginalDisk: &deleteOriginalDisk,
			Disk:               diskInterface,
			TargetStorage:      dataStoreID,
		}

		moveDisk := false

		if dataStoreID != "" {
			moveDisk = true

			if clonedDiskInfo[diskInterface] != nil {
				fileIDParts := strings.Split(clonedDiskInfo[diskInterface].FileVolume, ":")
				moveDisk = dataStoreID != fileIDParts[0]
			}
		}

		if moveDisk {
			cloneDiags = append(cloneDiags, sdkresource.TaskResultDiags(vmAPI.MoveVMDisk(ctx, diskMoveBody), "VM disk move")...)
			if cloneDiags.HasError() {
				return cloneDiags
			}
		}
	}

	if template {
		tflog.Info(ctx, fmt.Sprintf("Converting cloned VM %d to template", vmID))

		cloneDiags = append(cloneDiags, sdkresource.TaskResultDiags(vmAPI.ConvertToTemplate(ctx), "VM convert to template")...)
		if cloneDiags.HasError() {
			return cloneDiags
		}
	}

	return append(cloneDiags, vmCreateStart(ctx, d, m)...)
}

func setCPUArchitecture(
	ctx context.Context,
	cpuArchitecture string,
	client proxmox.Client,
	updateBody *vms.UpdateRequestBody,
) error {
	// Only the root account is allowed to change the CPU architecture.
	if cpuArchitecture != "" {
		if client.API().IsRootTicket(ctx) {
			updateBody.CPUArchitecture = &cpuArchitecture
		} else {
			return errors.New("the `cpu.architecture` can only be set by the root account. " +
				"Please switch to the root account or remove the `cpu.architecture` from the VM configuration")
		}
	}

	return nil
}

func vmCreateCustom(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	createTimeoutSec := d.Get(mkTimeoutCreate).(int)

	ctx, cancel := context.WithTimeout(ctx, time.Duration(createTimeoutSec)*time.Second)
	defer cancel()

	config := m.(proxmoxtf.ProviderConfiguration)

	client, err := config.GetClient()
	if err != nil {
		return diag.FromErr(err)
	}

	resource := VM()

	acpi := types.CustomBool(d.Get(mkACPI).(bool))

	agentBlock, err := structure.GetSchemaBlock(
		resource,
		d,
		[]string{mkAgent},
		0,
		true,
	)
	if err != nil {
		return diag.FromErr(err)
	}

	agentEnabled := types.CustomBool(
		agentBlock[mkAgentEnabled].(bool),
	)
	agentTrim := types.CustomBool(agentBlock[mkAgentTrim].(bool))
	agentType := agentBlock[mkAgentType].(string)

	amdsev := vmGetAMDSEVObject(d)

	kvmArguments := d.Get(mkKVMArguments).(string)

	audioDevices := vmGetAudioDeviceList(d)

	bios := d.Get(mkBIOS).(string)

	cdromFileID := ""
	cdromInterface := ""

	cdrom := d.Get(mkCDROM).([]any)
	if len(cdrom) > 0 {
		cdromBlock := cdrom[0].(map[string]any)
		cdromFileID = cdromBlock[mkCDROMFileID].(string)
		cdromInterface = cdromBlock[mkCDROMInterface].(string)

		if cdromFileID == "" {
			cdromFileID = "cdrom"
		}
	}

	initializationFileVolume := ""
	initializationInterface := ""
	initializationFileFormat := ""

	cpuBlock, err := structure.GetSchemaBlock(
		resource,
		d,
		[]string{mkCPU},
		0,
		true,
	)
	if err != nil {
		return diag.FromErr(err)
	}

	cpuArchitecture := cpuBlock[mkCPUArchitecture].(string)
	cpuCores := cpuBlock[mkCPUCores].(int)
	cpuFlags := cpuBlock[mkCPUFlags].([]any)
	cpuHotplugged := cpuBlock[mkCPUHotplugged].(int)
	cpuLimit := cpuBlock[mkCPULimit].(float64)
	cpuSockets := cpuBlock[mkCPUSockets].(int)
	cpuNUMA := types.CustomBool(cpuBlock[mkCPUNUMA].(bool))
	cpuType := cpuBlock[mkCPUType].(string)
	cpuUnits := cpuBlock[mkCPUUnits].(int)
	cpuAffinity := cpuBlock[mkCPUAffinity].(string)

	description := d.Get(mkDescription).(string)

	var efiDisk *vms.CustomEFIDisk

	efiDiskBlock := d.Get(mkEFIDisk).([]any)
	if len(efiDiskBlock) > 0 && efiDiskBlock[0] != nil {
		block := efiDiskBlock[0].(map[string]any)

		datastoreID, _ := block[mkEFIDiskDatastoreID].(string)
		fileFormat, _ := block[mkEFIDiskFileFormat].(string)
		efiType, _ := block[mkEFIDiskType].(string)
		preEnrolledKeys := types.CustomBool(block[mkEFIDiskPreEnrolledKeys].(bool))

		if fileFormat == "" {
			fileFormat = dvEFIDiskFileFormat
		}

		efiDisk = &vms.CustomEFIDisk{
			Type:            &efiType,
			FileVolume:      fmt.Sprintf("%s:1", datastoreID),
			Format:          &fileFormat,
			PreEnrolledKeys: &preEnrolledKeys,
		}
	}

	tpmState := vmGetTPMState(d, nil)
	if tpmState != nil && (tpmState.Version == nil || *tpmState.Version == "") {
		tpmState.Version = new(dvTPMStateVersion)
	}

	rng := vmGetRNGDevice(d)

	initializationConfig := vmGetCloudInitConfig(d)
	initializationAttr := d.Get(mkInitialization)

	if initializationConfig != nil && initializationAttr != nil {
		initialization := initializationAttr.([]any)

		initializationBlock := initialization[0].(map[string]any)
		initializationDatastoreID := initializationBlock[mkInitializationDatastoreID].(string)
		initializationFileFormat = initializationBlock[mkInitializationFileFormat].(string)

		initializationFileVolume = fmt.Sprintf("%s:cloudinit", initializationDatastoreID)

		initializationInterface = initializationBlock[mkInitializationInterface].(string)
		if initializationInterface == "" {
			initializationInterface = "ide2"
		}
	}

	pciDeviceObjects := vmGetHostPCIDeviceObjects(d)

	numaDeviceObjects := vmGetNumaDeviceObjects(d)

	usbDeviceObjects := vmGetHostUSBDeviceObjects(d)

	keyboardLayout := d.Get(mkKeyboardLayout).(string)

	memoryBlock, err := structure.GetSchemaBlock(
		resource,
		d,
		[]string{mkMemory},
		0,
		true,
	)
	if err != nil {
		return diag.FromErr(err)
	}

	memoryDedicated := memoryBlock[mkMemoryDedicated].(int)
	memoryFloating := memoryBlock[mkMemoryFloating].(int)
	memoryShared := memoryBlock[mkMemoryShared].(int)
	memoryHugepages := memoryBlock[mkMemoryHugepages].(string)
	memoryKeepHugepages := types.CustomBool(memoryBlock[mkMemoryKeepHugepages].(bool))

	machine := d.Get(mkMachine).(string)
	name := d.Get(mkName).(string)
	tags := d.Get(mkTags).([]any)

	networkDeviceObjects, err := network.GetNetworkDeviceObjects(d)
	if err != nil {
		return diag.FromErr(err)
	}

	nodeName := d.Get(mkNodeName).(string)

	operatingSystem, err := structure.GetSchemaBlock(
		resource,
		d,
		[]string{mkOperatingSystem},
		0,
		true,
	)
	if err != nil {
		return diag.FromErr(err)
	}

	operatingSystemType := operatingSystem[mkOperatingSystemType].(string)

	poolID := d.Get(mkPoolID).(string)
	protection := types.CustomBool(d.Get(mkProtection).(bool))

	serialDevices := vmGetSerialDeviceList(d)

	smbios := vmGetSMBIOS(d)

	startupOrder := vmGetStartupOrder(d)

	onBoot := types.CustomBool(d.Get(mkOnBoot).(bool))
	tabletDevice := types.CustomBool(d.Get(mkTabletDevice).(bool))
	template := types.CustomBool(false)

	virtiofsShares := vmGetVirtiofsShares(d)
	vgaDevice := vmGetVGADeviceObject(d)

	vmIDUntyped, hasVMID := d.GetOk(mkVMID)
	vmID := vmIDUntyped.(int)

	if !hasVMID {
		vmIDNew, e := config.GetIDGenerator().NextID(ctx)
		if e != nil {
			return diag.FromErr(e)
		}

		vmID = vmIDNew

		e = d.Set(mkVMID, vmID)
		if e != nil {
			return diag.FromErr(e)
		}
	}

	diskDeviceObjects, err := disk.GetDiskDeviceObjects(d, resource, nil)
	if err != nil {
		return diag.FromErr(err)
	}

	var bootOrderConverted []string
	bootOrder := d.Get(mkBootOrder).([]any)

	if len(bootOrder) == 0 {
		if cdromInterface != "" {
			bootOrderConverted = []string{cdromInterface}
		}

		if _, ok := diskDeviceObjects["ide0"]; ok {
			bootOrderConverted = append(bootOrderConverted, "ide0")
		}

		if _, ok := diskDeviceObjects["sata0"]; ok {
			bootOrderConverted = append(bootOrderConverted, "sata0")
		}

		if _, ok := diskDeviceObjects["scsi0"]; ok {
			bootOrderConverted = append(bootOrderConverted, "scsi0")
		}

		if _, ok := diskDeviceObjects["virtio0"]; ok {
			bootOrderConverted = append(bootOrderConverted, "virtio0")
		}

		if networkDeviceObjects != nil {
			bootOrderConverted = append(bootOrderConverted, "net0")
		}
	} else {
		bootOrderConverted = make([]string, len(bootOrder))
		for i, device := range bootOrder {
			bootOrderConverted[i] = device.(string)
		}
	}

	cpuFlagsConverted := make([]string, len(cpuFlags))
	for fi, flag := range cpuFlags {
		cpuFlagsConverted[fi] = flag.(string)
	}

	cdromMedia := "cdrom"

	if initializationInterface != "" {
		device := &vms.CustomStorageDevice{
			FileVolume: initializationFileVolume,
		}

		if initializationFileFormat != "" {
			device.Format = &initializationFileFormat
		}

		diskDeviceObjects[initializationInterface] = device
	}

	if cdromInterface != "" {
		diskDeviceObjects[cdromInterface] = &vms.CustomStorageDevice{
			FileVolume: cdromFileID,
			Media:      &cdromMedia,
		}
	}

	var memorySharedObject *vms.CustomSharedMemory

	if memoryShared > 0 {
		memorySharedName := fmt.Sprintf("vm-%d-ivshmem", vmID)
		memorySharedObject = &vms.CustomSharedMemory{
			Name: &memorySharedName,
			Size: memoryShared,
		}
	}

	scsiHardware := d.Get(mkSCSIHardware).(string)

	var watchdogObject *vms.CustomWatchdogDevice

	watchdogBlock, err := structure.GetSchemaBlock(
		resource,
		d,
		[]string{mkWatchdog},
		0,
		true,
	)
	if err != nil {
		return diag.FromErr(err)
	}

	watchdogEnabled := types.CustomBool(
		watchdogBlock[mkWatchdogEnabled].(bool),
	)
	if watchdogEnabled {
		watchdogAction := watchdogBlock[mkWatchdogAction].(string)
		watchdogModel := watchdogBlock[mkWatchdogModel].(string)

		watchdogObject = &vms.CustomWatchdogDevice{
			Action: &watchdogAction,
			Model:  &watchdogModel,
		}
	}

	createBody := &vms.CreateRequestBody{
		ACPI: &acpi,
		Agent: &vms.CustomAgent{
			Enabled:         &agentEnabled,
			TrimClonedDisks: &agentTrim,
			Type:            &agentType,
		},
		AMDSEV:       amdsev,
		AudioDevices: audioDevices,
		BIOS:         &bios,
		Boot: &vms.CustomBoot{
			Order: &bootOrderConverted,
		},
		CloudInitConfig: initializationConfig,
		CPUCores:        new(int64(cpuCores)),
		CPUEmulation: &vms.CustomCPUEmulation{
			Flags: &cpuFlagsConverted,
			Type:  cpuType,
		},
		CPUSockets:           new(int64(cpuSockets)),
		DedicatedMemory:      &memoryDedicated,
		DeletionProtection:   &protection,
		EFIDisk:              efiDisk,
		TPMState:             tpmState,
		FloatingMemory:       &memoryFloating,
		KeyboardLayout:       &keyboardLayout,
		NetworkDevices:       networkDeviceObjects,
		NUMAEnabled:          &cpuNUMA,
		NUMADevices:          numaDeviceObjects,
		OSType:               &operatingSystemType,
		PCIDevices:           pciDeviceObjects,
		RNGDevice:            rng,
		SCSIHardware:         &scsiHardware,
		SerialDevices:        serialDevices,
		SharedMemory:         memorySharedObject,
		StartOnBoot:          &onBoot,
		SMBIOS:               smbios,
		StartupOrder:         startupOrder,
		TabletDeviceEnabled:  &tabletDevice,
		Template:             &template,
		USBDevices:           usbDeviceObjects,
		VirtiofsShares:       virtiofsShares,
		VGADevice:            vgaDevice,
		VMID:                 vmID,
		WatchdogDevice:       watchdogObject,
		CustomStorageDevices: diskDeviceObjects,
	}

	if err = setCPUArchitecture(ctx, cpuArchitecture, client, createBody); err != nil {
		return diag.FromErr(err)
	}

	if cpuHotplugged > 0 {
		createBody.VirtualCPUCount = new(int64(cpuHotplugged))
	}

	// Only set hotplug if explicitly configured, otherwise let PVE use its default
	if hotplugValue, ok := d.GetOk(mkHotplug); ok {
		createBody.Hotplug = strings.Split(hotplugValue.(string), ",")
	}

	if cpuLimit > 0 {
		createBody.CPULimit = &cpuLimit
	}

	if cpuUnits > 0 {
		createBody.CPUUnits = new(int64(cpuUnits))
	}

	if cpuAffinity != "" {
		createBody.CPUAffinity = &cpuAffinity
	}

	if description != "" {
		createBody.Description = &description
	}

	if len(tags) > 0 {
		tagsString := vmGetTagsString(d)
		createBody.Tags = &tagsString
	}

	if kvmArguments != "" {
		createBody.KVMArguments = &kvmArguments
	}

	if machine != "" {
		createBody.Machine = &machine
	}

	if memoryHugepages != "" {
		createBody.Hugepages = &memoryHugepages
	}

	if memoryKeepHugepages {
		createBody.KeepHugepages = &memoryKeepHugepages
	}

	if name != "" {
		createBody.Name = &name
	}

	if poolID != "" {
		createBody.PoolID = &poolID
	}

	hookScript := d.Get(mkHookScriptFileID).(string)
	if len(hookScript) > 0 {
		createBody.HookScript = &hookScript
	}

	customDiags := sdkresource.TaskResultDiags(client.Node(nodeName).VM(0).CreateVM(ctx, createBody), "VM create")
	if customDiags.HasError() {
		return customDiags
	}

	d.SetId(strconv.Itoa(vmID))

	customDiags = append(customDiags, disk.CreateCustomDisks(ctx, client, nodeName, vmID, diskDeviceObjects)...)
	if customDiags.HasError() {
		return customDiags
	}

	resizeDisks := diskDeviceObjects.Filter(func(device *vms.CustomStorageDevice) bool {
		return device.ImportFrom != nil && *device.ImportFrom != ""
	})
	if len(resizeDisks) > 0 {
		tflog.Info(ctx, "Resizing disks after VM creation")

		for idev, device := range resizeDisks {
			tflog.Info(ctx, fmt.Sprintf("VM %d: Resizing disk %s", vmID, idev))

			customDiags = append(customDiags, sdkresource.TaskResultDiags(client.Node(nodeName).VM(vmID).ResizeVMDisk(ctx, &vms.ResizeDiskRequestBody{
				Size: *device.Size,
				Disk: idev,
			}), "VM disk resize")...)
			if customDiags.HasError() {
				return customDiags
			}
		}
	}

	// Convert to template if requested
	if d.Get(mkTemplate).(bool) {
		tflog.Info(ctx, fmt.Sprintf("Converting VM %d to template", vmID))

		customDiags = append(customDiags, sdkresource.TaskResultDiags(client.Node(nodeName).VM(vmID).ConvertToTemplate(ctx), "VM convert to template")...)
		if customDiags.HasError() {
			return customDiags
		}
	}

	return append(customDiags, vmCreateStart(ctx, d, m)...)
}

func vmCreateStart(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	started := d.Get(mkStarted).(bool)
	template := d.Get(mkTemplate).(bool)
	reboot := d.Get(mkRebootAfterCreation).(bool)

	if !started || template {
		return vmRead(ctx, d, m)
	}

	config := m.(proxmoxtf.ProviderConfiguration)

	client, err := config.GetClient()
	if err != nil {
		return diag.FromErr(err)
	}

	nodeName := d.Get(mkNodeName).(string)

	vmID, err := strconv.Atoi(d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	vmAPI := client.Node(nodeName).VM(vmID)

	power := &vmPowerTracker{}
	var createDiags diag.Diagnostics

	// Start the virtual machine and wait for it to reach a running state before continuing.
	createDiags = append(createDiags, power.EnsureRunning(ctx, vmAPI, d)...)
	if createDiags.HasError() {
		return createDiags
	}

	if reboot {
		createDiags = append(createDiags, vmRestartRunning(ctx, vmAPI, d, power)...)
		if createDiags.HasError() {
			return createDiags
		}
	}

	createDiags = append(createDiags, vmRead(ctx, d, m)...)

	return createDiags
}

func vmGetAMDSEVObject(d *schema.ResourceData) *vms.CustomAMDSEV {
	var amdsev *vms.CustomAMDSEV

	amdsevBlock := d.Get(mkAMDSEV).([]any)
	if len(amdsevBlock) > 0 && amdsevBlock[0] != nil {
		block := amdsevBlock[0].(map[string]any)

		amdsevType := block[mkAMDSEVType].(string)
		amdsevAllowSMT := types.CustomBool(
			block[mkAMDSEVAllowSMT].(bool),
		)
		amdsevKernelHashes := types.CustomBool(
			block[mkAMDSEVKernelHashes].(bool),
		)
		amdsevNoDebug := types.CustomBool(
			block[mkAMDSEVNoDebug].(bool),
		)
		amdsevNoKeySharing := types.CustomBool(
			block[mkAMDSEVNoKeySharing].(bool),
		)

		amdsev = &vms.CustomAMDSEV{
			Type:         amdsevType,
			AllowSMT:     &amdsevAllowSMT,
			KernelHashes: &amdsevKernelHashes,
			NoDebug:      &amdsevNoDebug,
			NoKeySharing: &amdsevNoKeySharing,
		}
	}

	return amdsev
}

func vmGetAudioDeviceList(d *schema.ResourceData) vms.CustomAudioDevices {
	devices := d.Get(mkAudioDevice).([]any)
	list := make(vms.CustomAudioDevices, len(devices))

	for i, v := range devices {
		block := v.(map[string]any)

		device, _ := block[mkAudioDeviceDevice].(string)
		driver, _ := block[mkAudioDeviceDriver].(string)
		enabled, _ := block[mkAudioDeviceEnabled].(bool)

		list[i].Device = device
		list[i].Driver = &driver
		list[i].Enabled = enabled
	}

	return list
}

func vmGetCloudInitConfig(d *schema.ResourceData) *vms.CustomCloudInitConfig {
	initialization := d.Get(mkInitialization).([]any)

	if len(initialization) == 0 || initialization[0] == nil {
		return nil
	}

	var initializationConfig *vms.CustomCloudInitConfig

	initializationBlock := initialization[0].(map[string]any)
	initializationConfig = &vms.CustomCloudInitConfig{}
	initializationDNS := initializationBlock[mkInitializationDNS].([]any)

	if len(initializationDNS) > 0 && initializationDNS[0] != nil {
		initializationDNSBlock := initializationDNS[0].(map[string]any)
		domain := initializationDNSBlock[mkInitializationDNSDomain].(string)

		if domain != "" {
			initializationConfig.SearchDomain = &domain
		}

		servers := initializationDNSBlock[mkInitializationDNSServers].([]any)

		if len(servers) > 0 {
			nameserver := strings.Join(utils.ConvertToStringSlice(servers), " ")

			initializationConfig.Nameserver = &nameserver
		}
	}

	initializationIPConfig := initializationBlock[mkInitializationIPConfig].([]any)
	initializationConfig.IPConfig = make([]vms.CustomCloudInitIPConfig, len(initializationIPConfig))

	for i, c := range initializationIPConfig {
		if c == nil {
			continue
		}

		configBlock := c.(map[string]any)
		ipv4 := configBlock[mkInitializationIPConfigIPv4].([]any)

		if len(ipv4) > 0 && ipv4[0] != nil {
			ipv4Block := ipv4[0].(map[string]any)
			ipv4Address := ipv4Block[mkInitializationIPConfigIPv4Address].(string)

			if ipv4Address != "" {
				initializationConfig.IPConfig[i].IPv4 = &ipv4Address
			}

			ipv4Gateway := ipv4Block[mkInitializationIPConfigIPv4Gateway].(string)

			if ipv4Gateway != "" {
				initializationConfig.IPConfig[i].GatewayIPv4 = &ipv4Gateway
			}
		}

		ipv6 := configBlock[mkInitializationIPConfigIPv6].([]any)

		if len(ipv6) > 0 && ipv6[0] != nil {
			ipv6Block := ipv6[0].(map[string]any)
			ipv6Address := ipv6Block[mkInitializationIPConfigIPv6Address].(string)

			if ipv6Address != "" {
				initializationConfig.IPConfig[i].IPv6 = &ipv6Address
			}

			ipv6Gateway := ipv6Block[mkInitializationIPConfigIPv6Gateway].(string)

			if ipv6Gateway != "" {
				initializationConfig.IPConfig[i].GatewayIPv6 = &ipv6Gateway
			}
		}
	}

	initializationUserAccount := initializationBlock[mkInitializationUserAccount].([]any)

	if len(initializationUserAccount) > 0 && initializationUserAccount[0] != nil {
		initializationUserAccountBlock := initializationUserAccount[0].(map[string]any)
		keys := initializationUserAccountBlock[mkInitializationUserAccountKeys].([]any)

		if len(keys) > 0 {
			sshKeys := make(vms.CustomCloudInitSSHKeys, len(keys))

			for i, k := range keys {
				if k != nil {
					sshKeys[i] = k.(string)
				}
			}

			initializationConfig.SSHKeys = &sshKeys
		}

		password := initializationUserAccountBlock[mkInitializationUserAccountPassword].(string)
		if password != "" && password != MaskedPassword {
			initializationConfig.Password = &password
		}

		username := initializationUserAccountBlock[mkInitializationUserAccountUsername].(string)
		if username != "" {
			initializationConfig.Username = &username
		}
	}

	initializationUserDataFileID := initializationBlock[mkInitializationUserDataFileID].(string)
	if initializationUserDataFileID != "" {
		initializationConfig.Files = &vms.CustomCloudInitFiles{
			UserVolume: &initializationUserDataFileID,
		}
	}

	initializationVendorDataFileID := initializationBlock[mkInitializationVendorDataFileID].(string)
	if initializationVendorDataFileID != "" {
		if initializationConfig.Files == nil {
			initializationConfig.Files = &vms.CustomCloudInitFiles{}
		}

		initializationConfig.Files.VendorVolume = &initializationVendorDataFileID
	}

	initializationNetworkDataFileID := initializationBlock[mkInitializationNetworkDataFileID].(string)
	if initializationNetworkDataFileID != "" {
		if initializationConfig.Files == nil {
			initializationConfig.Files = &vms.CustomCloudInitFiles{}
		}

		initializationConfig.Files.NetworkVolume = &initializationNetworkDataFileID
	}

	initializationMetaDataFileID := initializationBlock[mkInitializationMetaDataFileID].(string)
	if initializationMetaDataFileID != "" {
		if initializationConfig.Files == nil {
			initializationConfig.Files = &vms.CustomCloudInitFiles{}
		}

		initializationConfig.Files.MetaVolume = &initializationMetaDataFileID
	}

	initializationType := initializationBlock[mkInitializationType].(string)
	if initializationType != "" {
		initializationConfig.Type = &initializationType
	}

	if d.IsNewResource() {
		// Create: GetOkExists correctly detects "user never set this" because state is empty.
		//nolint:staticcheck
		if v, ok := d.GetOkExists(fmt.Sprintf("%s.0.%s", mkInitialization, mkInitializationUpgrade)); ok {
			upgrade := types.CustomBool(v.(bool))
			initializationConfig.Upgrade = &upgrade
		}
	} else {
		// Update: only send ciupgrade when the upgrade field itself changed, not when other
		// initialization fields change. This protects non-root users from HTTP 500 errors
		// caused by spurious ciupgrade=1 being sent due to the Read-path default.
		upgradePath := fmt.Sprintf("%s.0.%s", mkInitialization, mkInitializationUpgrade)
		if d.HasChange(upgradePath) {
			upgrade := types.CustomBool(d.Get(upgradePath).(bool))
			initializationConfig.Upgrade = &upgrade
		}
	}

	return initializationConfig
}

func vmGetEfiDisk(d *schema.ResourceData, disk []any) *vms.CustomEFIDisk {
	var efiDisk []any

	if disk != nil {
		efiDisk = disk
	} else {
		efiDisk = d.Get(mkEFIDisk).([]any)
	}

	var efiDiskConfig *vms.CustomEFIDisk

	if len(efiDisk) > 0 && efiDisk[0] != nil {
		efiDiskConfig = &vms.CustomEFIDisk{}

		block := efiDisk[0].(map[string]any)
		datastoreID, _ := block[mkEFIDiskDatastoreID].(string)
		fileFormat, _ := block[mkEFIDiskFileFormat].(string)
		efiType, _ := block[mkEFIDiskType].(string)
		preEnrolledKeys := types.CustomBool(block[mkEFIDiskPreEnrolledKeys].(bool))

		if fileFormat == "" {
			fileFormat = dvEFIDiskFileFormat
		}

		// use the special syntax STORAGE_ID:SIZE_IN_GiB to allocate a new volume.
		// NB SIZE_IN_GiB is ignored, see docs for more info.
		efiDiskConfig.FileVolume = fmt.Sprintf("%s:1", datastoreID)
		efiDiskConfig.Format = &fileFormat
		efiDiskConfig.Type = &efiType
		efiDiskConfig.PreEnrolledKeys = &preEnrolledKeys
	}

	return efiDiskConfig
}

// vmEfiDiskDatastoreChanged returns true if the EFI disk datastore_id changed.
func vmEfiDiskDatastoreChanged(d *schema.ResourceData) bool {
	oldValue, newValue := d.GetChange(mkEFIDisk)

	oldList, _ := oldValue.([]any)
	newList, _ := newValue.([]any)

	if len(oldList) == 0 || len(newList) == 0 || oldList[0] == nil || newList[0] == nil {
		return false
	}

	oldBlock, _ := oldList[0].(map[string]any)
	newBlock, _ := newList[0].(map[string]any)

	return oldBlock[mkEFIDiskDatastoreID] != newBlock[mkEFIDiskDatastoreID]
}

// vmTPMStateDatastoreChanged returns true if the TPM state datastore_id changed.
func vmTPMStateDatastoreChanged(d *schema.ResourceData) bool {
	oldValue, newValue := d.GetChange(mkTPMState)

	oldList, _ := oldValue.([]any)
	newList, _ := newValue.([]any)

	if len(oldList) == 0 || len(newList) == 0 || oldList[0] == nil || newList[0] == nil {
		return false
	}

	oldBlock, _ := oldList[0].(map[string]any)
	newBlock, _ := newList[0].(map[string]any)

	return oldBlock[mkTPMStateDatastoreID] != newBlock[mkTPMStateDatastoreID]
}

func vmGetEfiDiskAsStorageDevice(d *schema.ResourceData, disk []any) (*vms.CustomStorageDevice, error) {
	efiDisk := vmGetEfiDisk(d, disk)

	var storageDevice *vms.CustomStorageDevice

	if efiDisk != nil {
		datastoreID, _, _ := strings.Cut(efiDisk.FileVolume, ":")

		storageDevice = &vms.CustomStorageDevice{
			FileVolume:  efiDisk.FileVolume,
			Format:      efiDisk.Format,
			DatastoreID: &datastoreID,
		}

		if efiDisk.Type != nil {
			ds, err := types.ParseDiskSize(*efiDisk.Type)
			if err != nil {
				return nil, fmt.Errorf("invalid efi disk type: %s", err.Error())
			}

			storageDevice.Size = &ds
		}
	}

	return storageDevice, nil
}

func vmGetTPMState(d *schema.ResourceData, disk []any) *vms.CustomTPMState {
	var tpmState []any

	if disk != nil {
		tpmState = disk
	} else {
		tpmState = d.Get(mkTPMState).([]any)
	}

	var tpmStateConfig *vms.CustomTPMState

	if len(tpmState) > 0 && tpmState[0] != nil {
		tpmStateConfig = &vms.CustomTPMState{}

		block := tpmState[0].(map[string]any)
		datastoreID, _ := block[mkTPMStateDatastoreID].(string)
		version, _ := block[mkTPMStateVersion].(string)

		// use the special syntax STORAGE_ID:SIZE_IN_GiB to allocate a new volume.
		// NB SIZE_IN_GiB is ignored, see docs for more info.
		tpmStateConfig.FileVolume = fmt.Sprintf("%s:1", datastoreID)
		tpmStateConfig.Version = &version
	}

	return tpmStateConfig
}

func vmGetTPMStateAsStorageDevice(d *schema.ResourceData, disk []any) *vms.CustomStorageDevice {
	tpmState := vmGetTPMState(d, disk)

	var storageDevice *vms.CustomStorageDevice

	if tpmState != nil {
		datastoreID, _, _ := strings.Cut(tpmState.FileVolume, ":")
		storageDevice = &vms.CustomStorageDevice{
			FileVolume:  tpmState.FileVolume,
			DatastoreID: &datastoreID,
		}
	}

	return storageDevice
}

func vmGetRNGDevice(d *schema.ResourceData) *vms.CustomRNGDevice {
	rngBlock := d.Get(mkRNG).([]any)

	var rng *vms.CustomRNGDevice

	if len(rngBlock) > 0 && rngBlock[0] != nil {
		block := rngBlock[0].(map[string]any)

		source := getStringFromBlock(block, mkRNGSource, "")

		maxBytes := getIntFromBlock(block, mkRNGMaxBytes, 0)
		if maxBytes == 0 {
			maxBytes = dvRNGMaxBytes
		}

		period := getIntFromBlock(block, mkRNGPeriod, 0)
		if period == 0 {
			period = dvRNGPeriod
		}

		rng = &vms.CustomRNGDevice{
			Source:   source,
			MaxBytes: &maxBytes,
			Period:   &period,
		}
	}

	return rng
}

func vmGetHostPCIDeviceObjects(d *schema.ResourceData) vms.CustomPCIDevices {
	pciDevice := d.Get(mkHostPCI).([]any)
	pciDeviceObjects := make(vms.CustomPCIDevices, len(pciDevice))

	for _, pciDeviceEntry := range pciDevice {
		block := pciDeviceEntry.(map[string]any)

		deviceName := block[mkHostPCIDevice].(string)
		ids, _ := block[mkHostPCIDeviceID].(string)
		mdev, _ := block[mkHostPCIDeviceMDev].(string)
		pcie := types.CustomBool(block[mkHostPCIDevicePCIE].(bool))
		rombar := types.CustomBool(
			block[mkHostPCIDeviceROMBAR].(bool),
		)
		romfile, _ := block[mkHostPCIDeviceROMFile].(string)
		xvga := types.CustomBool(block[mkHostPCIDeviceXVGA].(bool))
		mapping, _ := block[mkHostPCIDeviceMapping].(string)

		device := vms.CustomPCIDevice{
			PCIExpress: &pcie,
			ROMBAR:     &rombar,
			XVGA:       &xvga,
		}

		if ids != "" {
			dIDs := strings.Split(ids, ";")
			device.DeviceIDs = &dIDs
		}

		if mdev != "" {
			device.MDev = &mdev
		}

		if romfile != "" {
			device.ROMFile = &romfile
		}

		if mapping != "" {
			device.Mapping = &mapping
		}

		pciDeviceObjects[deviceName] = &device
	}

	return pciDeviceObjects
}

func vmGetNumaDeviceObjects(d *schema.ResourceData) vms.CustomNUMADevices {
	numaNode := d.Get(mkNUMA).([]any)
	numaNodeObjects := make(vms.CustomNUMADevices, len(numaNode))

	for i, numaNodeEntry := range numaNode {
		block := numaNodeEntry.(map[string]any)

		deviceName := block[mkNUMADevice].(string)
		ids := block[mkNUMACPUIDs].(string)
		hostNodes := getStringFromBlock(block, mkNUMAHostNodeNames, "")
		memory := getIntFromBlock(block, mkNUMAMemory, 0)
		policy := getStringFromBlock(block, mkNUMAPolicy, "")

		device := vms.CustomNUMADevice{
			Memory: &memory,
			Policy: &policy,
		}

		if ids != "" {
			dIDs := strings.Split(ids, ";")
			device.CPUIDs = dIDs
		}

		if hostNodes != "" {
			dHostNodes := strings.Split(hostNodes, ";")
			device.HostNodeNames = &dHostNodes
		}

		if strings.HasPrefix(deviceName, "numa") {
			deviceID, err := strconv.Atoi(deviceName[4:])
			if err == nil {
				numaNodeObjects[deviceID] = device

				continue
			}
		}

		numaNodeObjects[i] = device
	}

	return numaNodeObjects
}

func vmGetHostUSBDeviceObjects(d *schema.ResourceData) vms.CustomUSBDevices {
	usbDevice := d.Get(mkHostUSB).([]any)
	usbDeviceObjects := make(vms.CustomUSBDevices, len(usbDevice))

	for i, usbDeviceEntry := range usbDevice {
		block := usbDeviceEntry.(map[string]any)

		host, _ := block[mkHostUSBDevice].(string)
		usb3 := types.CustomBool(block[mkHostUSBDeviceUSB3].(bool))
		mapping, _ := block[mkHostUSBDeviceMapping].(string)

		device := vms.CustomUSBDevice{
			USB3: &usb3,
		}

		if host != "" {
			device.HostDevice = &host
		}

		if mapping != "" {
			device.Mapping = &mapping
		}

		usbDeviceObjects[i] = device
	}

	return usbDeviceObjects
}

func vmGetSerialDeviceList(d *schema.ResourceData) vms.CustomSerialDevices {
	device := d.Get(mkSerialDevice).([]any)
	list := make(vms.CustomSerialDevices, len(device))

	for i, v := range device {
		block := v.(map[string]any)

		device, _ := block[mkSerialDeviceDevice].(string)

		list[i] = device
	}

	return list
}

func vmGetSMBIOS(d *schema.ResourceData) *vms.CustomSMBIOS {
	smbiosSections := d.Get(mkSMBIOS).([]any)

	if len(smbiosSections) > 0 && smbiosSections[0] != nil {
		smbiosBlock := smbiosSections[0].(map[string]any)
		b64 := types.CustomBool(true)
		family, _ := smbiosBlock[mkSMBIOSFamily].(string)
		manufacturer, _ := smbiosBlock[mkSMBIOSManufacturer].(string)
		product, _ := smbiosBlock[mkSMBIOSProduct].(string)
		serial, _ := smbiosBlock[mkSMBIOSSerial].(string)
		sku, _ := smbiosBlock[mkSMBIOSSKU].(string)
		version, _ := smbiosBlock[mkSMBIOSVersion].(string)
		uid, _ := smbiosBlock[mkSMBIOSUUID].(string)

		smbios := vms.CustomSMBIOS{
			Base64: &b64,
		}

		if family != "" {
			v := base64.StdEncoding.EncodeToString([]byte(family))
			smbios.Family = &v
		}

		if manufacturer != "" {
			v := base64.StdEncoding.EncodeToString([]byte(manufacturer))
			smbios.Manufacturer = &v
		}

		if product != "" {
			v := base64.StdEncoding.EncodeToString([]byte(product))
			smbios.Product = &v
		}

		if serial != "" {
			v := base64.StdEncoding.EncodeToString([]byte(serial))
			smbios.Serial = &v
		}

		if sku != "" {
			v := base64.StdEncoding.EncodeToString([]byte(sku))
			smbios.SKU = &v
		}

		if version != "" {
			v := base64.StdEncoding.EncodeToString([]byte(version))
			smbios.Version = &v
		}

		if uid != "" {
			smbios.UUID = &uid
		}

		if smbios.UUID == nil || *smbios.UUID == "" {
			smbios.UUID = new(uuid.New().String())
		}

		return &smbios
	}

	return nil
}

func vmGetStartupOrder(d *schema.ResourceData) *vms.CustomStartupOrder {
	startup := d.Get(mkStartup).([]any)

	if len(startup) > 0 && startup[0] != nil {
		startupBlock := startup[0].(map[string]any)
		startupOrder := startupBlock[mkStartupOrder].(int)
		startupUpDelay := startupBlock[mkStartupUpDelay].(int)
		startupDownDelay := startupBlock[mkStartupDownDelay].(int)

		order := vms.CustomStartupOrder{}

		if startupUpDelay >= 0 {
			order.Up = &startupUpDelay
		}

		if startupDownDelay >= 0 {
			order.Down = &startupDownDelay
		}

		if startupOrder >= 0 {
			order.Order = &startupOrder
		}

		return &order
	}

	return nil
}

func vmGetTagsString(d *schema.ResourceData) string {
	var sanitizedTags []string

	tags := d.Get(mkTags).([]any)
	for _, tag := range tags {
		sanitizedTag := strings.TrimSpace(tag.(string))
		if len(sanitizedTag) > 0 {
			sanitizedTags = append(sanitizedTags, sanitizedTag)
		}
	}

	sort.Strings(sanitizedTags)

	return strings.Join(sanitizedTags, ";")
}

func vmGetVirtiofsShares(d *schema.ResourceData) vms.CustomVirtiofsShares {
	virtiofs := d.Get(mkVirtiofs).([]any)
	virtiofsShares := make(vms.CustomVirtiofsShares, len(virtiofs))

	for i, virtiofsShare := range virtiofs {
		block := virtiofsShare.(map[string]any)

		mapping, _ := block[mkVirtiofsMapping].(string)
		cache, _ := block[mkVirtiofsCache].(string)
		directIO := types.CustomBool(block[mkVirtiofsDirectIO].(bool))
		exposeACL := types.CustomBool(block[mkVirtiofsExposeACL].(bool))
		exposeXAttr := types.CustomBool(block[mkVirtiofsExposeXAttr].(bool))

		share := vms.CustomVirtiofsShare{
			DirId:       mapping,
			DirectIo:    &directIO,
			ExposeAcl:   &exposeACL,
			ExposeXattr: &exposeXAttr,
		}

		if cache != "" {
			share.Cache = &cache
		}

		if share.ExposeAcl != nil && *share.ExposeAcl && share.ExposeXattr == nil {
			bv := types.CustomBool(true)
			share.ExposeXattr = &bv
		}

		virtiofsShares[fmt.Sprintf("virtiofs%d", i)] = &share
	}

	return virtiofsShares
}

func vmGetVGADeviceObject(d *schema.ResourceData) *vms.CustomVGADevice {
	vga := d.Get(mkVGA).([]any)
	if len(vga) > 0 && vga[0] != nil {
		vgaBlock := vga[0].(map[string]any)
		vgaClipboard := vgaBlock[mkVGAClipboard].(string)
		vgaMemory := vgaBlock[mkVGAMemory].(int)

		vgaType := vgaBlock[mkVGAType].(string)

		vgaDevice := &vms.CustomVGADevice{}

		if vgaClipboard != "" {
			vgaDevice.Clipboard = &vgaClipboard
		}

		if vgaMemory > 0 {
			vgaDevice.Memory = new(int64(vgaMemory))
		}

		if vgaType != "" {
			vgaDevice.Type = &vgaType
		}

		return vgaDevice
	}

	return nil
}

//nolint:unparam // defaultValue parameter is kept for API consistency and future flexibility
func getIntFromBlock(block map[string]any, key string, defaultValue int) int {
	if val, ok := block[key].(int); ok {
		return val
	}

	return defaultValue
}

//nolint:unparam // defaultValue parameter is kept for API consistency and future flexibility
func getStringFromBlock(block map[string]any, key string, defaultValue string) string {
	if val, ok := block[key].(string); ok {
		return val
	}

	return defaultValue
}

func getBoolFromBlock(block map[string]any, key string) bool {
	if val, ok := block[key].(bool); ok {
		return val
	}

	return false
}

// hotplugContains checks whether a specific feature is enabled in a hotplug setting string.
// Handles special values: "" and "0" mean nothing is hotpluggable, "1" means everything is.
func hotplugContains(hotplug, feature string) bool {
	if hotplug == "" || hotplug == "0" {
		return false
	}

	if hotplug == "1" {
		return true
	}

	for f := range strings.SplitSeq(hotplug, ",") {
		if strings.TrimSpace(f) == feature {
			return true
		}
	}

	return false
}

// isHotpluggable reads the hotplug setting from resource data and checks whether a feature is enabled.
func isHotpluggable(d *schema.ResourceData, feature string) bool {
	hotplug, ok := d.GetOk(mkHotplug)
	if !ok {
		// When hotplug is not explicitly configured, PVE defaults to "network,disk,usb".
		return hotplugContains(dvHotplug, feature)
	}

	return hotplugContains(hotplug.(string), feature)
}

func isAgentConfigEnabled(vmConfig *vms.GetResponseData) bool {
	return vmConfig != nil && vmConfig.Agent != nil && vmConfig.Agent.Enabled != nil && bool(*vmConfig.Agent.Enabled)
}

func isAgentEnabled(ctx context.Context, vmAPI *vms.Client) (bool, diag.Diagnostics) {
	vmConfig, err := vmAPI.GetVM(ctx)
	if err != nil {
		return false, diag.FromErr(err)
	}

	return isAgentConfigEnabled(vmConfig), nil
}

func shouldShutdownVM(vmConfig *vms.GetResponseData) bool {
	if isAgentConfigEnabled(vmConfig) {
		return true
	}

	// Proxmox VE enables ACPI by default when the acpi field is unset.
	return vmConfig != nil && (vmConfig.ACPI == nil || bool(*vmConfig.ACPI))
}

func canGracefullyShutdown(ctx context.Context, vmAPI *vms.Client) (bool, diag.Diagnostics) {
	vmConfig, err := vmAPI.GetVM(ctx)
	if err != nil {
		return false, diag.FromErr(err)
	}

	return shouldShutdownVM(vmConfig), nil
}

func vmRead(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	config := m.(proxmoxtf.ProviderConfiguration)

	client, err := config.GetClient()
	if err != nil {
		return diag.FromErr(err)
	}

	vmID, err := strconv.Atoi(d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	// A miss in the cluster resource list is not proof the VM is gone: on a multi-node cluster the list can lag
	// behind a VM created moments ago. Fall through to the node config endpoint, which is authoritative.
	vmNodeName, err := client.Cluster().GetVMNodeName(ctx, vmID)
	if err != nil && !errors.Is(err, cluster.ErrVMDoesNotExist) {
		return diag.FromErr(err)
	}

	if vmNodeName != nil && *vmNodeName != d.Get(mkNodeName).(string) {
		err = d.Set(mkNodeName, *vmNodeName)
		if err != nil {
			return diag.FromErr(err)
		}
	}

	nodeName := d.Get(mkNodeName).(string)

	vmAPI := client.Node(nodeName).VM(vmID)

	// Retrieve the entire configuration in order to compare it to the state.
	vmConfig, err := vmAPI.GetVM(ctx)
	if err != nil {
		if errors.Is(err, api.ErrResourceDoesNotExist) {
			d.SetId("")
			return nil
		}

		return diag.FromErr(err)
	}

	vmStatus, err := vmAPI.GetVMStatus(ctx)
	if err != nil {
		return diag.FromErr(err)
	}

	return vmReadCustom(ctx, d, m, vmID, vmConfig, vmStatus)
}

func setDefaultIfNotExists(d *schema.ResourceData, diags diag.Diagnostics, key string, value any) diag.Diagnostics {
	//nolint:staticcheck
	if _, ok := d.GetOkExists(key); !ok {
		if err := d.Set(key, value); err != nil {
			return append(diags, diag.FromErr(err)...)
		}
	}

	return diags
}

func vmReadCustom(
	ctx context.Context,
	d *schema.ResourceData,
	m any,
	vmID int,
	vmConfig *vms.GetResponseData,
	vmStatus *vms.GetStatusResponseData,
) diag.Diagnostics {
	config := m.(proxmoxtf.ProviderConfiguration)

	client, e := config.GetClient()
	if e != nil {
		return diag.FromErr(e)
	}

	var diags diag.Diagnostics

	if !d.Get(mkTemplate).(bool) {
		// we shouldn't be updating this attribute at read. Instead, the current status should be captured
		// in a separate computed attribute. To be addressed in v1.0
		err := d.Set(mkStarted, vmStatus.Status == "running")
		diags = append(diags, diag.FromErr(err)...)
	}

	diags = append(diags, vmReadPrimitiveValues(d, vmConfig)...)
	if diags.HasError() {
		return diags
	}

	// Fix terraform.tfstate, by replacing '-1' (the old default value) with actual vm_id value
	if storedVMID := d.Get(mkVMID).(int); storedVMID == -1 {
		diags = append(diags, diag.Diagnostic{
			Severity: diag.Warning,
			Summary: fmt.Sprintf("VM %s has stored legacy vm_id %d, setting vm_id to its correct value %d.",
				d.Id(), storedVMID, vmID),
		})

		err := d.Set(mkVMID, vmID)
		diags = append(diags, diag.FromErr(err)...)
	}

	nodeName := d.Get(mkNodeName).(string)
	clone := d.Get(mkClone).([]any)

	// The importer sets only the ID and node name; vm_id is written at the end of the first read.
	//nolint:staticcheck
	_, hasVMID := d.GetOkExists(mkVMID)
	importing := !hasVMID

	// Compare the agent configuration to the one stored in the state.
	currentAgent := d.Get(mkAgent).([]any)

	//nolint:gocritic
	if len(clone) == 0 || len(currentAgent) > 0 {
		if vmConfig.Agent != nil {
			agent := map[string]any{}

			if vmConfig.Agent.Enabled != nil {
				agent[mkAgentEnabled] = bool(*vmConfig.Agent.Enabled)
			} else {
				agent[mkAgentEnabled] = false
			}

			if vmConfig.Agent.TrimClonedDisks != nil {
				agent[mkAgentTrim] = bool(
					*vmConfig.Agent.TrimClonedDisks,
				)
			} else {
				agent[mkAgentTrim] = false
			}

			if len(currentAgent) > 0 && currentAgent[0] != nil {
				currentAgentBlock := currentAgent[0].(map[string]any)
				currentAgentTimeout := currentAgentBlock[mkAgentTimeout].(string)

				if currentAgentTimeout != "" {
					agent[mkAgentTimeout] = currentAgentTimeout
				} else {
					agent[mkAgentTimeout] = dvAgentTimeout
				}
			} else {
				agent[mkAgentTimeout] = dvAgentTimeout
			}

			if vmConfig.Agent.Type != nil {
				agent[mkAgentType] = *vmConfig.Agent.Type
			} else {
				// PVE omits an unset agent type; report the schema default so imported VMs don't diff and stop-start.
				agent[mkAgentType] = dvAgentType
			}

			// preserve wait_for_ip from current state if present
			if len(currentAgent) > 0 && currentAgent[0] != nil {
				currentAgentBlock := currentAgent[0].(map[string]any)
				if waitForIP, ok := currentAgentBlock[mkAgentWaitForIP].([]any); ok && len(waitForIP) > 0 {
					agent[mkAgentWaitForIP] = waitForIP
				}
			}

			if len(clone) > 0 {
				if len(currentAgent) > 0 {
					err := d.Set(mkAgent, []any{agent})
					diags = append(diags, diag.FromErr(err)...)
				}
			} else if len(currentAgent) > 0 ||
				agent[mkAgentEnabled] != dvAgentEnabled ||
				agent[mkAgentTimeout] != dvAgentTimeout ||
				agent[mkAgentTrim] != dvAgentTrim ||
				agent[mkAgentType] != dvAgentType {
				err := d.Set(mkAgent, []any{agent})
				diags = append(diags, diag.FromErr(err)...)
			}
		} else if len(clone) > 0 {
			if len(currentAgent) > 0 {
				err := d.Set(mkAgent, []any{})
				diags = append(diags, diag.FromErr(err)...)
			}
		} else {
			err := d.Set(mkAgent, []any{})
			diags = append(diags, diag.FromErr(err)...)
		}
	}

	// Compare the amdsev configuration to the one stored in the state.
	currentAMDSEV := d.Get(mkAMDSEV).([]any)

	//nolint:gocritic
	if len(clone) == 0 || len(currentAMDSEV) > 0 {
		if vmConfig.AMDSEV != nil {
			amdsev := map[string]any{}

			amdsev[mkAMDSEVType] = vmConfig.AMDSEV.Type

			if vmConfig.AMDSEV.AllowSMT != nil {
				amdsev[mkAMDSEVAllowSMT] = bool(*vmConfig.AMDSEV.AllowSMT)
			} else {
				amdsev[mkAMDSEVAllowSMT] = false
			}

			if vmConfig.AMDSEV.KernelHashes != nil {
				amdsev[mkAMDSEVKernelHashes] = bool(*vmConfig.AMDSEV.KernelHashes)
			} else {
				amdsev[mkAMDSEVKernelHashes] = false
			}

			if vmConfig.AMDSEV.NoDebug != nil {
				amdsev[mkAMDSEVNoDebug] = bool(*vmConfig.AMDSEV.NoDebug)
			} else {
				amdsev[mkAMDSEVNoDebug] = false
			}

			if vmConfig.AMDSEV.NoKeySharing != nil {
				amdsev[mkAMDSEVNoKeySharing] = bool(*vmConfig.AMDSEV.NoKeySharing)
			} else {
				amdsev[mkAMDSEVNoKeySharing] = false
			}

			if len(clone) > 0 {
				if len(currentAMDSEV) > 0 {
					err := d.Set(mkAMDSEV, []any{amdsev})
					diags = append(diags, diag.FromErr(err)...)
				}
			} else if importing || len(currentAMDSEV) > 0 ||
				amdsev[mkAMDSEVType] != dvAMDSEVType ||
				amdsev[mkAMDSEVAllowSMT] != dvAMDSEVAllowSMT ||
				amdsev[mkAMDSEVKernelHashes] != dvAMDSEVKernelHashes ||
				amdsev[mkAMDSEVNoDebug] != dvAMDSEVNoDebug ||
				amdsev[mkAMDSEVNoKeySharing] != dvAMDSEVNoKeySharing {
				err := d.Set(mkAMDSEV, []any{amdsev})
				diags = append(diags, diag.FromErr(err)...)
			}
		} else if len(clone) > 0 {
			if len(currentAMDSEV) > 0 {
				err := d.Set(mkAMDSEV, []any{})
				diags = append(diags, diag.FromErr(err)...)
			}
		} else {
			err := d.Set(mkAMDSEV, []any{})
			diags = append(diags, diag.FromErr(err)...)
		}
	}

	// Compare the audio devices to those stored in the state.
	currentAudioDevice := d.Get(mkAudioDevice).([]any)

	audioDevicesArray := []*vms.CustomAudioDevice{
		vmConfig.AudioDevice,
	}
	audioDevices := make([]any, len(audioDevicesArray))
	audioDevicesCount := 0

	for adi, ad := range audioDevicesArray {
		m := map[string]any{}

		if ad != nil {
			m[mkAudioDeviceDevice] = ad.Device

			if ad.Driver != nil {
				m[mkAudioDeviceDriver] = *ad.Driver
			} else {
				m[mkAudioDeviceDriver] = ""
			}

			m[mkAudioDeviceEnabled] = true

			audioDevicesCount = adi + 1
		} else {
			m[mkAudioDeviceDevice] = ""
			m[mkAudioDeviceDriver] = ""
			m[mkAudioDeviceEnabled] = false
		}

		audioDevices[adi] = m
	}

	if len(clone) == 0 || len(currentAudioDevice) > 0 {
		err := d.Set(mkAudioDevice, audioDevices[:audioDevicesCount])
		diags = append(diags, diag.FromErr(err)...)
	}

	// Compare the IDE devices to the CD-ROM configurations stored in the state.
	currentInterface := dvCDROMInterface

	currentCDROM := d.Get(mkCDROM).([]any)
	if len(currentCDROM) > 0 && currentCDROM[0] != nil {
		currentBlock := currentCDROM[0].(map[string]any)
		currentInterface = currentBlock[mkCDROMInterface].(string)
	} else if importing {
		if iface := findExistingCDROM(vmConfig, vmID); iface != "" {
			currentInterface = iface
		}
	}

	cdromIDEDevice := getStorageDevice(vmConfig, currentInterface)

	if cdromIDEDevice != nil {
		cdrom := make([]any, 1)
		cdromBlock := map[string]any{}

		if len(clone) == 0 || len(currentCDROM) > 0 {
			cdromBlock[mkCDROMFileID] = cdromIDEDevice.FileVolume
			cdromBlock[mkCDROMInterface] = currentInterface

			if len(currentCDROM) > 0 && currentCDROM[0] != nil {
				currentBlock := currentCDROM[0].(map[string]any)

				if currentBlock[mkCDROMFileID] == "" {
					cdromBlock[mkCDROMFileID] = ""
				}
			}

			cdrom[0] = cdromBlock

			err := d.Set(mkCDROM, cdrom)
			diags = append(diags, diag.FromErr(err)...)
		}
	} else {
		err := d.Set(mkCDROM, []any{})
		diags = append(diags, diag.FromErr(err)...)
	}

	// Compare the CPU configuration to the one stored in the state.
	cpu := map[string]any{}

	if vmConfig.CPUArchitecture != nil {
		cpu[mkCPUArchitecture] = *vmConfig.CPUArchitecture
	} else {
		// Default value of "arch" is "" according to the API documentation.
		cpu[mkCPUArchitecture] = ""
	}

	if vmConfig.CPUCores != nil {
		cpu[mkCPUCores] = int(*vmConfig.CPUCores)
	} else {
		// Default value of "cores" is "1" according to the API documentation.
		cpu[mkCPUCores] = 1
	}

	if vmConfig.VirtualCPUCount != nil {
		cpu[mkCPUHotplugged] = int(*vmConfig.VirtualCPUCount)
	} else {
		// Default value of "vcpus" is "1" according to the API documentation.
		cpu[mkCPUHotplugged] = 0
	}

	if vmConfig.CPULimit != nil {
		cpu[mkCPULimit] = float64(*vmConfig.CPULimit)
	} else {
		// Default value of "cpulimit" is "0" according to the API documentation.
		cpu[mkCPULimit] = float64(0)
	}

	if vmConfig.NUMAEnabled != nil {
		cpu[mkCPUNUMA] = *vmConfig.NUMAEnabled
	} else {
		// Default value of "numa" is "false" according to the API documentation.
		cpu[mkCPUNUMA] = false
	}

	currentNUMAList := d.Get(mkNUMA).([]any)
	numaMap := map[string]any{}

	numaDevices := getNUMAInfo(vmConfig, d)
	for ni, np := range numaDevices {
		if np == nil || np.CPUIDs == nil || np.HostNodeNames == nil {
			continue
		}

		numaNode := map[string]any{}
		numaNode[mkNUMADevice] = ni

		if len(np.CPUIDs) > 0 {
			numaNode[mkNUMACPUIDs] = strings.Join(np.CPUIDs, ";")
		}

		numaNode[mkNUMAHostNodeNames] = strings.Join(*np.HostNodeNames, ";")
		numaNode[mkNUMAMemory] = np.Memory
		numaNode[mkNUMAPolicy] = np.Policy

		numaMap[ni] = numaNode
	}

	if len(clone) == 0 || len(currentNUMAList) > 0 {
		var numaList []any

		if len(currentNUMAList) > 0 {
			devices := utils.ListResourcesAttributeValue(currentNUMAList, mkNUMADevice)
			numaList = utils.OrderedListFromMapByKeyValues(numaMap, devices)
		} else {
			numaList = utils.OrderedListFromMap(numaMap)
		}

		err := d.Set(mkNUMA, numaList)
		diags = append(diags, diag.FromErr(err)...)
	}

	if vmConfig.CPUSockets != nil {
		cpu[mkCPUSockets] = int(*vmConfig.CPUSockets)
	} else {
		// Default value of "sockets" is "1" according to the API documentation.
		cpu[mkCPUSockets] = 1
	}

	if vmConfig.CPUEmulation != nil {
		if vmConfig.CPUEmulation.Flags != nil {
			convertedFlags := make([]any, len(*vmConfig.CPUEmulation.Flags))

			for fi, fv := range *vmConfig.CPUEmulation.Flags {
				convertedFlags[fi] = fv
			}

			cpu[mkCPUFlags] = convertedFlags
		} else {
			cpu[mkCPUFlags] = []any{}
		}

		cpu[mkCPUType] = vmConfig.CPUEmulation.Type
	} else {
		cpu[mkCPUFlags] = []any{}
		// Default value of "cputype" is "qemu64" according to the QEMU documentation.
		cpu[mkCPUType] = "qemu64"
	}

	if vmConfig.CPUUnits != nil {
		cpu[mkCPUUnits] = int(*vmConfig.CPUUnits)
	} else {
		cpu[mkCPUUnits] = 0
	}

	if vmConfig.CPUAffinity != nil {
		cpu[mkCPUAffinity] = *vmConfig.CPUAffinity
	} else {
		cpu[mkCPUAffinity] = ""
	}

	currentCPU := d.Get(mkCPU).([]any)

	if len(clone) > 0 {
		if len(currentCPU) > 0 {
			err := d.Set(mkCPU, []any{cpu})
			diags = append(diags, diag.FromErr(err)...)
		}
	} else if len(currentCPU) > 0 ||
		cpu[mkCPUArchitecture] != dvCPUArchitecture ||
		cpu[mkCPUCores] != dvCPUCores ||
		len(cpu[mkCPUFlags].([]any)) > 0 ||
		cpu[mkCPUHotplugged] != dvCPUHotplugged ||
		cpu[mkCPULimit] != dvCPULimit ||
		cpu[mkCPUSockets] != dvCPUSockets ||
		cpu[mkCPUType] != dvCPUType ||
		cpu[mkCPUUnits] != 0 {
		err := d.Set(mkCPU, []any{cpu})
		diags = append(diags, diag.FromErr(err)...)
	}

	allDiskInfo := disk.GetDiskInfoWithFileID(vmConfig, d)

	diags = append(diags, disk.Read(ctx, d, allDiskInfo, vmID, client, nodeName, len(clone) > 0)...)

	if vmConfig.EFIDisk != nil {
		efiDisk := map[string]any{}

		fileIDParts := strings.Split(vmConfig.EFIDisk.FileVolume, ":")

		efiDisk[mkEFIDiskDatastoreID] = fileIDParts[0]

		if vmConfig.EFIDisk.Format != nil {
			efiDisk[mkEFIDiskFileFormat] = *vmConfig.EFIDisk.Format
		} else if f, ok := disk.InferFormatFromVolume(strings.Join(fileIDParts[1:], ":")); ok {
			// Same inference as for regular disks: a bare volume name is block storage, raw.
			efiDisk[mkEFIDiskFileFormat] = f
		} else {
			// disk format may not be returned by config API if it is default for the storage, and that may be different
			// from the default qcow2, so we need to read it from the storage API to make sure we have the correct value
			volume, err := client.Node(nodeName).Storage(fileIDParts[0]).GetDatastoreFile(ctx, vmConfig.EFIDisk.FileVolume)

			switch {
			case errors.Is(err, api.ErrResourceDoesNotExist):
				// Underlying volume is gone (e.g. interrupted destroy left an orphan disk reference).
				// Skip the format lookup so plan/destroy can proceed instead of fataling.
				tflog.Warn(ctx, "EFI disk volume not found in storage, skipping format lookup", map[string]any{
					"datastore": fileIDParts[0],
					"volume":    vmConfig.EFIDisk.FileVolume,
				})
			case err != nil:
				diags = append(diags, diag.FromErr(err)...)
			default:
				efiDisk[mkEFIDiskFileFormat] = volume.FileFormat
			}
		}

		if vmConfig.EFIDisk.Type != nil {
			efiDisk[mkEFIDiskType] = *vmConfig.EFIDisk.Type
		} else {
			efiDisk[mkEFIDiskType] = dvEFIDiskType
		}

		if vmConfig.EFIDisk.PreEnrolledKeys != nil {
			efiDisk[mkEFIDiskPreEnrolledKeys] = *vmConfig.EFIDisk.PreEnrolledKeys
		} else {
			efiDisk[mkEFIDiskPreEnrolledKeys] = false
		}

		currentEfiDisk := d.Get(mkEFIDisk).([]any)

		if len(clone) > 0 {
			if len(currentEfiDisk) > 0 {
				err := d.Set(mkEFIDisk, []any{efiDisk})
				diags = append(diags, diag.FromErr(err)...)
			}
		} else if importing || len(currentEfiDisk) > 0 ||
			efiDisk[mkEFIDiskDatastoreID] != dvEFIDiskDatastoreID ||
			efiDisk[mkEFIDiskType] != dvEFIDiskType ||
			efiDisk[mkEFIDiskPreEnrolledKeys] != dvEFIDiskPreEnrolledKeys ||
			efiDisk[mkEFIDiskFileFormat] != dvEFIDiskFileFormat {
			err := d.Set(mkEFIDisk, []any{efiDisk})
			diags = append(diags, diag.FromErr(err)...)
		}
	}

	if vmConfig.TPMState != nil {
		tpmState := map[string]any{}

		fileIDParts := strings.Split(vmConfig.TPMState.FileVolume, ":")

		tpmState[mkTPMStateDatastoreID] = fileIDParts[0]
		if vmConfig.TPMState.Version != nil && *vmConfig.TPMState.Version != "" {
			tpmState[mkTPMStateVersion] = *vmConfig.TPMState.Version
		} else {
			tpmState[mkTPMStateVersion] = dvTPMStateVersion
		}

		currentTPMState := d.Get(mkTPMState).([]any)

		if len(clone) > 0 {
			if len(currentTPMState) > 0 {
				err := d.Set(mkTPMState, []any{tpmState})
				diags = append(diags, diag.FromErr(err)...)
			}
		} else if importing || len(currentTPMState) > 0 ||
			tpmState[mkTPMStateDatastoreID] != dvTPMStateDatastoreID ||
			tpmState[mkTPMStateVersion] != dvTPMStateVersion {
			err := d.Set(mkTPMState, []any{tpmState})
			diags = append(diags, diag.FromErr(err)...)
		}
	}

	if vmConfig.RNGDevice != nil {
		rng := map[string]any{}

		rng[mkRNGSource] = vmConfig.RNGDevice.Source

		if vmConfig.RNGDevice.MaxBytes != nil {
			rng[mkRNGMaxBytes] = *vmConfig.RNGDevice.MaxBytes
		}

		if vmConfig.RNGDevice.Period != nil {
			rng[mkRNGPeriod] = *vmConfig.RNGDevice.Period
		}

		currentRNG := d.Get(mkRNG).([]any)

		if len(clone) > 0 {
			if len(currentRNG) > 0 {
				err := d.Set(mkRNG, []any{rng})
				diags = append(diags, diag.FromErr(err)...)
			}
		} else if len(currentRNG) > 0 ||
			rng[mkRNGSource] != "" ||
			rng[mkRNGMaxBytes] != dvRNGMaxBytes || // or != 0?
			rng[mkRNGPeriod] != dvRNGPeriod {
			err := d.Set(mkRNG, []any{rng})
			diags = append(diags, diag.FromErr(err)...)
		}
	}

	currentPCIList := d.Get(mkHostPCI).([]any)
	pciMap := map[string]any{}

	for pi, pp := range vmConfig.PCIDevices {
		if (pp == nil) || (pp.DeviceIDs == nil && pp.Mapping == nil) {
			continue
		}

		pci := map[string]any{}

		pci[mkHostPCIDevice] = pi
		if pp.DeviceIDs != nil {
			pci[mkHostPCIDeviceID] = strings.Join(*pp.DeviceIDs, ";")
		} else {
			pci[mkHostPCIDeviceID] = ""
		}

		if pp.MDev != nil {
			pci[mkHostPCIDeviceMDev] = *pp.MDev
		} else {
			pci[mkHostPCIDeviceMDev] = ""
		}

		if pp.PCIExpress != nil {
			pci[mkHostPCIDevicePCIE] = *pp.PCIExpress
		} else {
			pci[mkHostPCIDevicePCIE] = false
		}

		if pp.ROMBAR != nil {
			pci[mkHostPCIDeviceROMBAR] = *pp.ROMBAR
		} else {
			pci[mkHostPCIDeviceROMBAR] = true
		}

		if pp.ROMFile != nil {
			pci[mkHostPCIDeviceROMFile] = *pp.ROMFile
		} else {
			pci[mkHostPCIDeviceROMFile] = ""
		}

		if pp.XVGA != nil {
			pci[mkHostPCIDeviceXVGA] = *pp.XVGA
		} else {
			pci[mkHostPCIDeviceXVGA] = false
		}

		if pp.Mapping != nil {
			pci[mkHostPCIDeviceMapping] = *pp.Mapping
		} else {
			pci[mkHostPCIDeviceMapping] = ""
		}

		pciMap[pi] = pci
	}

	if len(clone) == 0 || len(currentPCIList) > 0 {
		orderedPCIList := utils.OrderedListFromMap(pciMap)
		err := d.Set(mkHostPCI, orderedPCIList)
		diags = append(diags, diag.FromErr(err)...)
	}

	currentUSBList := d.Get(mkHostUSB).([]any)
	usbMap := map[string]any{}

	for pi, pp := range vmConfig.USBDevices {
		if (pp == nil) || (pp.HostDevice == nil && pp.Mapping == nil) {
			continue
		}

		usb := map[string]any{}

		if pp.HostDevice != nil {
			usb[mkHostUSBDevice] = *pp.HostDevice
		} else {
			usb[mkHostUSBDevice] = ""
		}

		if pp.USB3 != nil {
			usb[mkHostUSBDeviceUSB3] = *pp.USB3
		} else {
			usb[mkHostUSBDeviceUSB3] = false
		}

		if pp.Mapping != nil {
			usb[mkHostUSBDeviceMapping] = *pp.Mapping
		} else {
			usb[mkHostUSBDeviceMapping] = ""
		}

		usbMap[pi] = usb
	}

	if len(clone) == 0 || len(currentUSBList) > 0 {
		// NOTE: reordering of devices by PVE may cause an issue here
		orderedUSBList := utils.OrderedListFromMap(usbMap)
		err := d.Set(mkHostUSB, orderedUSBList)
		diags = append(diags, diag.FromErr(err)...)
	}

	currentVirtiofsList := d.Get(mkVirtiofs).([]any)
	virtiofsMap := map[string]any{}

	for pi, pp := range vmConfig.VirtiofsShares {
		if pp == nil {
			continue
		}

		share := map[string]any{}

		share[mkVirtiofsMapping] = pp.DirId

		if pp.Cache != nil {
			share[mkVirtiofsCache] = *pp.Cache
		} else {
			share[mkVirtiofsCache] = dvVirtiofsCache
		}

		if pp.DirectIo != nil {
			share[mkVirtiofsDirectIO] = *pp.DirectIo
		} else {
			share[mkVirtiofsDirectIO] = dvVirtiofsDirectIo
		}

		if pp.ExposeAcl != nil {
			share[mkVirtiofsExposeACL] = *pp.ExposeAcl
		} else {
			share[mkVirtiofsExposeACL] = dvVirtiofsExposeAcl
		}

		switch {
		case pp.ExposeXattr != nil:
			share[mkVirtiofsExposeXAttr] = *pp.ExposeXattr
		case pp.ExposeAcl != nil && bool(*pp.ExposeAcl):
			// expose-xattr implies expose-acl
			share[mkVirtiofsExposeXAttr] = true
		default:
			share[mkVirtiofsExposeXAttr] = dvVirtiofsExposeXattr
		}

		virtiofsMap[pi] = share
	}

	if len(clone) == 0 || len(currentVirtiofsList) > 0 {
		orderedVirtiofsList := utils.OrderedListFromMap(virtiofsMap)
		err := d.Set(mkVirtiofs, orderedVirtiofsList)
		diags = append(diags, diag.FromErr(err)...)
	}

	// Compare the initialization configuration to the one stored in the state.
	initialization := map[string]any{}

	initializationInterface, initializationDevice := findExistingCloudInitDrive(vmConfig, vmID, "")
	if initializationInterface != "" {
		parts := strings.Split(initializationDevice.FileVolume, ",")

		fileVolume := parts[0]
		fileVolumeParts := strings.Split(fileVolume, ":")

		datastoreId := fileVolumeParts[0]
		pathInDatastore := fileVolumeParts[1]

		initialization[mkInitializationInterface] = initializationInterface
		initialization[mkInitializationDatastoreID] = datastoreId

		if initializationDevice.Format != nil && *initializationDevice.Format != "" {
			initialization[mkInitializationFileFormat] = *initializationDevice.Format
		} else {
			fileFormat := filepath.Ext(pathInDatastore)

			if fileFormat != "" {
				initialization[mkInitializationFileFormat] = fileFormat[1:]
			}
		}
	}

	if vmConfig.CloudInitDNSDomain != nil || vmConfig.CloudInitDNSServer != nil {
		initializationDNS := map[string]any{}

		if vmConfig.CloudInitDNSDomain != nil {
			initializationDNS[mkInitializationDNSDomain] = *vmConfig.CloudInitDNSDomain
		} else {
			initializationDNS[mkInitializationDNSDomain] = ""
		}

		if vmConfig.CloudInitDNSServer != nil {
			dnsServer := strings.Split(*vmConfig.CloudInitDNSServer, " ")
			initializationDNS[mkInitializationDNSServers] = dnsServer
		} else {
			initializationDNS[mkInitializationDNSServers] = []string{}
		}

		initialization[mkInitializationDNS] = []any{
			initializationDNS,
		}
	}

	ipConfigLast := -1
	ipConfigObjects := make([]*vms.CustomCloudInitIPConfig, network.MaxNetworkDevices)

	for key, ipConfig := range vmConfig.IPConfigs {
		var idx int
		if _, err := fmt.Sscanf(key, "ipconfig%d", &idx); err == nil && idx >= 0 && idx < network.MaxNetworkDevices {
			ipConfigObjects[idx] = ipConfig
		}
	}

	ipConfigList := make([]any, len(ipConfigObjects))

	for ipConfigIndex, ipConfig := range ipConfigObjects {
		ipConfigItem := map[string]any{}

		if ipConfig != nil {
			ipConfigLast = ipConfigIndex

			if ipConfig.GatewayIPv4 != nil || ipConfig.IPv4 != nil {
				ipv4 := map[string]any{}

				if ipConfig.IPv4 != nil {
					ipv4[mkInitializationIPConfigIPv4Address] = *ipConfig.IPv4
				} else {
					ipv4[mkInitializationIPConfigIPv4Address] = ""
				}

				if ipConfig.GatewayIPv4 != nil {
					ipv4[mkInitializationIPConfigIPv4Gateway] = *ipConfig.GatewayIPv4
				} else {
					ipv4[mkInitializationIPConfigIPv4Gateway] = ""
				}

				ipConfigItem[mkInitializationIPConfigIPv4] = []any{
					ipv4,
				}
			} else {
				ipConfigItem[mkInitializationIPConfigIPv4] = []any{}
			}

			if ipConfig.GatewayIPv6 != nil || ipConfig.IPv6 != nil {
				ipv6 := map[string]any{}

				if ipConfig.IPv6 != nil {
					ipv6[mkInitializationIPConfigIPv6Address] = *ipConfig.IPv6
				} else {
					ipv6[mkInitializationIPConfigIPv6Address] = ""
				}

				if ipConfig.GatewayIPv6 != nil {
					ipv6[mkInitializationIPConfigIPv6Gateway] = *ipConfig.GatewayIPv6
				} else {
					ipv6[mkInitializationIPConfigIPv6Gateway] = ""
				}

				ipConfigItem[mkInitializationIPConfigIPv6] = []any{
					ipv6,
				}
			} else {
				ipConfigItem[mkInitializationIPConfigIPv6] = []any{}
			}
		} else {
			ipConfigItem[mkInitializationIPConfigIPv4] = []any{}
			ipConfigItem[mkInitializationIPConfigIPv6] = []any{}
		}

		ipConfigList[ipConfigIndex] = ipConfigItem
	}

	if ipConfigLast >= 0 {
		initialization[mkInitializationIPConfig] = ipConfigList[:ipConfigLast+1]
	}

	if vmConfig.CloudInitPassword != nil || vmConfig.CloudInitSSHKeys != nil ||
		vmConfig.CloudInitUsername != nil {
		initializationUserAccount := map[string]any{}

		if vmConfig.CloudInitSSHKeys != nil {
			initializationUserAccount[mkInitializationUserAccountKeys] = []string(
				*vmConfig.CloudInitSSHKeys,
			)
		} else {
			initializationUserAccount[mkInitializationUserAccountKeys] = []string{}
		}

		if vmConfig.CloudInitPassword != nil {
			password := *vmConfig.CloudInitPassword

			// PVE only returns a mask; keep the locally known value so a config change still produces a diff.
			current, _ := d.Get(
				fmt.Sprintf("%s.0.%s.0.%s", mkInitialization, mkInitializationUserAccount, mkInitializationUserAccountPassword),
			).(string)
			if password == MaskedPassword && current != "" && current != MaskedPassword {
				password = current
			}

			initializationUserAccount[mkInitializationUserAccountPassword] = password
		} else {
			initializationUserAccount[mkInitializationUserAccountPassword] = ""
		}

		if vmConfig.CloudInitUsername != nil {
			initializationUserAccount[mkInitializationUserAccountUsername] = *vmConfig.CloudInitUsername
		} else {
			initializationUserAccount[mkInitializationUserAccountUsername] = ""
		}

		initialization[mkInitializationUserAccount] = []any{
			initializationUserAccount,
		}
	}

	if vmConfig.CloudInitFiles != nil {
		if vmConfig.CloudInitFiles.UserVolume != nil {
			initialization[mkInitializationUserDataFileID] = *vmConfig.CloudInitFiles.UserVolume
		} else {
			initialization[mkInitializationUserDataFileID] = ""
		}

		if vmConfig.CloudInitFiles.VendorVolume != nil {
			initialization[mkInitializationVendorDataFileID] = *vmConfig.CloudInitFiles.VendorVolume
		} else {
			initialization[mkInitializationVendorDataFileID] = ""
		}

		if vmConfig.CloudInitFiles.NetworkVolume != nil {
			initialization[mkInitializationNetworkDataFileID] = *vmConfig.CloudInitFiles.NetworkVolume
		} else {
			initialization[mkInitializationNetworkDataFileID] = ""
		}

		if vmConfig.CloudInitFiles.MetaVolume != nil {
			initialization[mkInitializationMetaDataFileID] = *vmConfig.CloudInitFiles.MetaVolume
		} else {
			initialization[mkInitializationMetaDataFileID] = ""
		}
	} else if len(initialization) > 0 {
		initialization[mkInitializationUserDataFileID] = ""
		initialization[mkInitializationVendorDataFileID] = ""
		initialization[mkInitializationNetworkDataFileID] = ""
		initialization[mkInitializationMetaDataFileID] = ""
	}

	if vmConfig.CloudInitType != nil {
		initialization[mkInitializationType] = *vmConfig.CloudInitType
	} else if len(initialization) > 0 {
		initialization[mkInitializationType] = ""
	}

	if vmConfig.CloudInitUpgrade != nil {
		initialization[mkInitializationUpgrade] = bool(*vmConfig.CloudInitUpgrade)
	} else if len(initialization) > 0 {
		// Default to true, matching Proxmox default behavior
		initialization[mkInitializationUpgrade] = true
	}

	currentInitialization := d.Get(mkInitialization).([]any)

	//nolint:gocritic
	if len(clone) > 0 {
		if len(currentInitialization) > 0 && currentInitialization[0] != nil {
			currentInitializationBlock := currentInitialization[0].(map[string]any)

			// for cloned VMs, only include initialization sub-blocks if the user specified them in config
			// this prevents drift when the template has settings the user didn't define

			currentInitializationUserAccount := currentInitializationBlock[mkInitializationUserAccount].([]any)
			if len(currentInitializationUserAccount) == 0 {
				delete(initialization, mkInitializationUserAccount)
			}

			currentInitializationDNS := currentInitializationBlock[mkInitializationDNS].([]any)
			if len(currentInitializationDNS) == 0 {
				delete(initialization, mkInitializationDNS)
			}

			currentInitializationIPConfig := currentInitializationBlock[mkInitializationIPConfig].([]any)
			if len(currentInitializationIPConfig) == 0 {
				delete(initialization, mkInitializationIPConfig)
			}

			if len(initialization) > 0 {
				err := d.Set(mkInitialization, []any{initialization})
				diags = append(diags, diag.FromErr(err)...)
			} else {
				err := d.Set(mkInitialization, []any{})
				diags = append(diags, diag.FromErr(err)...)
			}
		}
	} else if len(initialization) > 0 {
		err := d.Set(mkInitialization, []any{initialization})
		diags = append(diags, diag.FromErr(err)...)
	} else {
		err := d.Set(mkInitialization, []any{})
		diags = append(diags, diag.FromErr(err)...)
	}

	// Compare the operating system configuration to the one stored in the state.
	kvmArguments := map[string]any{}

	if vmConfig.KVMArguments != nil {
		kvmArguments[mkKVMArguments] = *vmConfig.KVMArguments
	} else {
		kvmArguments[mkKVMArguments] = ""
	}

	// Compare the memory configuration to the one stored in the state.
	memory := map[string]any{}

	if vmConfig.DedicatedMemory != nil {
		memory[mkMemoryDedicated] = int(*vmConfig.DedicatedMemory)
	} else {
		memory[mkMemoryDedicated] = 0
	}

	if vmConfig.FloatingMemory != nil {
		memory[mkMemoryFloating] = int(*vmConfig.FloatingMemory)
	} else {
		memory[mkMemoryFloating] = 0
	}

	if vmConfig.SharedMemory != nil {
		memory[mkMemoryShared] = vmConfig.SharedMemory.Size
	} else {
		memory[mkMemoryShared] = 0
	}

	if vmConfig.Hugepages != nil {
		memory[mkMemoryHugepages] = *vmConfig.Hugepages
	} else {
		memory[mkMemoryHugepages] = ""
	}

	if vmConfig.KeepHugepages != nil {
		memory[mkMemoryKeepHugepages] = *vmConfig.KeepHugepages
	} else {
		memory[mkMemoryKeepHugepages] = false
	}

	currentMemory := d.Get(mkMemory).([]any)

	if len(clone) > 0 {
		if len(currentMemory) > 0 {
			err := d.Set(mkMemory, []any{memory})
			diags = append(diags, diag.FromErr(err)...)
		}
	} else if len(currentMemory) > 0 ||
		memory[mkMemoryDedicated] != dvMemoryDedicated ||
		memory[mkMemoryFloating] != dvMemoryFloating ||
		memory[mkMemoryShared] != dvMemoryShared ||
		memory[mkMemoryHugepages] != dvMemoryHugepages ||
		memory[mkMemoryKeepHugepages] != dvMemoryKeepHugepages {
		err := d.Set(mkMemory, []any{memory})
		diags = append(diags, diag.FromErr(err)...)
	}

	diags = append(diags, network.ReadNetworkDeviceObjects(d, vmConfig)...)

	// Compare the operating system configuration to the one stored in the state.
	operatingSystem := map[string]any{}

	if vmConfig.OSType != nil {
		operatingSystem[mkOperatingSystemType] = *vmConfig.OSType
	} else {
		operatingSystem[mkOperatingSystemType] = ""
	}

	currentOperatingSystem := d.Get(mkOperatingSystem).([]any)

	switch {
	case len(clone) > 0:
		if len(currentOperatingSystem) > 0 {
			err := d.Set(
				mkOperatingSystem,
				[]any{operatingSystem},
			)
			diags = append(diags, diag.FromErr(err)...)
		}
	case len(currentOperatingSystem) > 0 || operatingSystem[mkOperatingSystemType] != dvOperatingSystemType:
		err := d.Set(mkOperatingSystem, []any{operatingSystem})
		diags = append(diags, diag.FromErr(err)...)
	default:
		err := d.Set(mkOperatingSystem, []any{})
		diags = append(diags, diag.FromErr(err)...)
	}

	observedPool := ""
	if vmConfig.PoolID != nil && *vmConfig.PoolID != "" {
		observedPool = *vmConfig.PoolID
	} else {
		p, err := findPoolForVM(ctx, client.Pool(), vmID)
		if err != nil {
			diags = append(diags, diag.FromErr(fmt.Errorf("failed to determine pool for VM %d: %w", vmID, err))...)
		} else {
			observedPool = p
		}
	}

	if err := d.Set(mkPoolID, observedPool); err != nil {
		diags = append(diags, diag.FromErr(err)...)
	}

	// Compare the serial devices to those stored in the state.
	serialDevices := make([]any, 4)
	serialDevicesArray := []*string{
		vmConfig.SerialDevice0,
		vmConfig.SerialDevice1,
		vmConfig.SerialDevice2,
		vmConfig.SerialDevice3,
	}
	serialDevicesCount := 0

	for sdi, sd := range serialDevicesArray {
		m := map[string]any{}

		if sd != nil {
			m[mkSerialDeviceDevice] = *sd
			serialDevicesCount = sdi + 1
		} else {
			m[mkSerialDeviceDevice] = ""
		}

		serialDevices[sdi] = m
	}

	currentSerialDevice := d.Get(mkSerialDevice).([]any)

	if len(clone) == 0 || len(currentSerialDevice) > 0 {
		err := d.Set(mkSerialDevice, serialDevices[:serialDevicesCount])
		diags = append(diags, diag.FromErr(err)...)
	}

	// Compare the SMBIOS to the one stored in the state.
	var smbios map[string]any

	if vmConfig.SMBIOS != nil {
		smbios = map[string]any{}

		if vmConfig.SMBIOS.Family != nil {
			b, err := base64.StdEncoding.DecodeString(*vmConfig.SMBIOS.Family)
			diags = append(diags, diag.FromErr(err)...)
			smbios[mkSMBIOSFamily] = string(b)
		} else {
			smbios[mkSMBIOSFamily] = dvSMBIOSFamily
		}

		if vmConfig.SMBIOS.Manufacturer != nil {
			b, err := base64.StdEncoding.DecodeString(*vmConfig.SMBIOS.Manufacturer)
			diags = append(diags, diag.FromErr(err)...)
			smbios[mkSMBIOSManufacturer] = string(b)
		} else {
			smbios[mkSMBIOSManufacturer] = dvSMBIOSManufacturer
		}

		if vmConfig.SMBIOS.Product != nil {
			b, err := base64.StdEncoding.DecodeString(*vmConfig.SMBIOS.Product)
			diags = append(diags, diag.FromErr(err)...)
			smbios[mkSMBIOSProduct] = string(b)
		} else {
			smbios[mkSMBIOSProduct] = dvSMBIOSProduct
		}

		if vmConfig.SMBIOS.Serial != nil {
			b, err := base64.StdEncoding.DecodeString(*vmConfig.SMBIOS.Serial)
			diags = append(diags, diag.FromErr(err)...)
			smbios[mkSMBIOSSerial] = string(b)
		} else {
			smbios[mkSMBIOSSerial] = dvSMBIOSSerial
		}

		if vmConfig.SMBIOS.SKU != nil {
			b, err := base64.StdEncoding.DecodeString(*vmConfig.SMBIOS.SKU)
			diags = append(diags, diag.FromErr(err)...)
			smbios[mkSMBIOSSKU] = string(b)
		} else {
			smbios[mkSMBIOSSKU] = dvSMBIOSSKU
		}

		if vmConfig.SMBIOS.Version != nil {
			b, err := base64.StdEncoding.DecodeString(*vmConfig.SMBIOS.Version)
			diags = append(diags, diag.FromErr(err)...)
			smbios[mkSMBIOSVersion] = string(b)
		} else {
			smbios[mkSMBIOSVersion] = dvSMBIOSVersion
		}

		if vmConfig.SMBIOS.UUID != nil {
			smbios[mkSMBIOSUUID] = *vmConfig.SMBIOS.UUID
		} else {
			smbios[mkSMBIOSUUID] = nil
		}
	}

	diags = append(diags, vmReadSMBIOSState(d, smbios, clone)...)

	// Compare the startup order to the one stored in the state.
	var startup map[string]any

	if vmConfig.StartupOrder != nil {
		startup = map[string]any{}

		if vmConfig.StartupOrder.Order != nil {
			startup[mkStartupOrder] = *vmConfig.StartupOrder.Order
		} else {
			startup[mkStartupOrder] = dvStartupOrder
		}

		if vmConfig.StartupOrder.Up != nil {
			startup[mkStartupUpDelay] = *vmConfig.StartupOrder.Up
		} else {
			startup[mkStartupUpDelay] = dvStartupUpDelay
		}

		if vmConfig.StartupOrder.Down != nil {
			startup[mkStartupDownDelay] = *vmConfig.StartupOrder.Down
		} else {
			startup[mkStartupDownDelay] = dvStartupDownDelay
		}
	}

	currentStartup := d.Get(mkStartup).([]any)

	switch {
	case len(clone) > 0:
		if len(currentStartup) > 0 {
			err := d.Set(mkStartup, []any{startup})
			diags = append(diags, diag.FromErr(err)...)
		}
	case len(startup) == 0:
		err := d.Set(mkStartup, []any{})
		diags = append(diags, diag.FromErr(err)...)
	default:
		if len(currentStartup) > 0 ||
			startup[mkStartupOrder] != mkStartupOrder ||
			startup[mkStartupUpDelay] != dvStartupUpDelay ||
			startup[mkStartupDownDelay] != dvStartupDownDelay {
			err := d.Set(mkStartup, []any{startup})
			diags = append(diags, diag.FromErr(err)...)
		}
	}

	// Compare the VGA configuration to the one stored in the state.
	vga := map[string]any{}

	if vmConfig.VGADevice != nil {
		if vmConfig.VGADevice.Clipboard != nil {
			vga[mkVGAClipboard] = *vmConfig.VGADevice.Clipboard
		} else {
			vga[mkVGAClipboard] = dvVGAClipboard
		}

		if vmConfig.VGADevice.Memory != nil {
			vga[mkVGAMemory] = int(*vmConfig.VGADevice.Memory)
		} else {
			vga[mkVGAMemory] = dvVGAMemory
		}

		if vmConfig.VGADevice.Type != nil {
			vga[mkVGAType] = *vmConfig.VGADevice.Type
		}
	} else {
		vga[mkVGAClipboard] = dvVGAClipboard
		vga[mkVGAMemory] = dvVGAMemory
		vga[mkVGAType] = dvVGAType
	}

	currentVGA := d.Get(mkVGA).([]any)

	switch {
	case len(clone) > 0 && len(currentVGA) > 0:
		err := d.Set(mkVGA, []any{vga})
		diags = append(diags, diag.FromErr(err)...)
	case len(currentVGA) > 0 ||
		vga[mkVGAClipboard] != dvVGAClipboard ||
		vga[mkVGAMemory] != dvVGAMemory ||
		vga[mkVGAType] != dvVGAType:
		err := d.Set(mkVGA, []any{vga})
		diags = append(diags, diag.FromErr(err)...)
	default:
		err := d.Set(mkVGA, []any{})
		diags = append(diags, diag.FromErr(err)...)
	}

	// Compare SCSI hardware type
	scsiHardware := d.Get(mkSCSIHardware).(string)

	if len(clone) == 0 || scsiHardware != dvSCSIHardware {
		if vmConfig.SCSIHardware != nil {
			err := d.Set(mkSCSIHardware, *vmConfig.SCSIHardware)
			diags = append(diags, diag.FromErr(err)...)
		}
	}

	watchdog := map[string]any{}

	if vmConfig.WatchdogDevice != nil {
		watchdog[mkWatchdogEnabled] = true

		if vmConfig.WatchdogDevice.Action != nil {
			watchdog[mkWatchdogAction] = *vmConfig.WatchdogDevice.Action
		} else {
			watchdog[mkWatchdogAction] = dvWatchdogAction
		}

		if vmConfig.WatchdogDevice.Model != nil {
			watchdog[mkWatchdogModel] = *vmConfig.WatchdogDevice.Model
		} else {
			watchdog[mkWatchdogModel] = dvWatchdogModel
		}
	} else {
		watchdog[mkWatchdogEnabled] = false
		watchdog[mkWatchdogAction] = dvWatchdogAction
		watchdog[mkWatchdogModel] = dvWatchdogModel
	}

	currentWatchdog := d.Get(mkWatchdog).([]any)
	currentWatchdogEnabled := len(currentWatchdog) > 0 &&
		currentWatchdog[0] != nil && currentWatchdog[0].(map[string]any)[mkWatchdogEnabled].(bool)
	currentWatchdogDisabled := len(currentWatchdog) > 0 &&
		currentWatchdog[0] != nil && !currentWatchdog[0].(map[string]any)[mkWatchdogEnabled].(bool)

	switch {
	case len(clone) > 0 && len(currentWatchdog) > 0:
		err := d.Set(mkWatchdog, []any{watchdog})
		diags = append(diags, diag.FromErr(err)...)
	case currentWatchdogEnabled ||
		watchdog[mkWatchdogEnabled] != false ||
		watchdog[mkWatchdogAction] != dvWatchdogAction ||
		watchdog[mkWatchdogModel] != dvWatchdogModel:
		err := d.Set(mkWatchdog, []any{watchdog})
		diags = append(diags, diag.FromErr(err)...)
	case currentWatchdogDisabled && vmConfig.WatchdogDevice == nil:
		// do nothing
	default:
		err := d.Set(mkWatchdog, []any{})
		diags = append(diags, diag.FromErr(err)...)
	}

	vmAPI := client.Node(nodeName).VM(vmID)
	started := d.Get(mkStarted).(bool)

	agentTimeout, e := getAgentTimeout(d)
	if e != nil {
		return diag.FromErr(e)
	}

	waitForIPConfig := getAgentWaitForIPConfig(d)

	diags = append(
		diags,
		network.ReadNetworkValues(ctx, d, vmAPI, started, vmConfig, agentTimeout, waitForIPConfig)...)

	// during import these core attributes might not be set, so set them explicitly here
	d.SetId(strconv.Itoa(vmID))
	e = d.Set(mkVMID, vmID)
	diags = append(diags, diag.FromErr(e)...)
	e = d.Set(mkNodeName, nodeName)
	diags = append(diags, diag.FromErr(e)...)

	diags = setDefaultIfNotExists(d, diags, mkMigrate, dvMigrate)
	diags = setDefaultIfNotExists(d, diags, mkTimeoutClone, dvTimeoutClone)
	diags = setDefaultIfNotExists(d, diags, mkTimeoutCreate, dvTimeoutCreate)
	diags = setDefaultIfNotExists(d, diags, mkTimeoutMigrate, dvTimeoutMigrate)
	diags = setDefaultIfNotExists(d, diags, mkTimeoutReboot, dvTimeoutReboot)
	diags = setDefaultIfNotExists(d, diags, mkTimeoutShutdownVM, dvTimeoutShutdownVM)
	diags = setDefaultIfNotExists(d, diags, mkTimeoutStartVM, dvTimeoutStartVM)
	diags = setDefaultIfNotExists(d, diags, mkTimeoutStopVM, dvTimeoutStopVM)
	diags = setDefaultIfNotExists(d, diags, mkTimeoutMoveDisk, dvTimeoutMoveDisk)
	diags = setDefaultIfNotExists(d, diags, mkStopOnDestroy, dvStopOnDestroy)
	diags = setDefaultIfNotExists(d, diags, mkPurgeOnDestroy, dvPurgeOnDestroy)
	diags = setDefaultIfNotExists(d, diags, mkDeleteUnreferencedDisksOnDestroy, dvDeleteUnreferencedDisksOnDestroy)
	diags = setDefaultIfNotExists(d, diags, mkRebootAfterUpdate, dvRebootAfterUpdate)
	diags = setDefaultIfNotExists(d, diags, mkRebootAfterCreation, dvRebootAfterCreation)

	return diags
}

// vmReadSMBIOSState stores the SMBIOS settings reported by Proxmox in the state.
// For a cloned VM the block is only refreshed when it is configured, so values inherited
// from the template do not show up as a diff when the block is absent.
func vmReadSMBIOSState(d *schema.ResourceData, smbios map[string]any, clone []any) diag.Diagnostics {
	var diags diag.Diagnostics

	currentSMBIOS := d.Get(mkSMBIOS).([]any)

	switch {
	case len(clone) > 0 && len(currentSMBIOS) > 0:
		if len(smbios) == 0 {
			err := d.Set(mkSMBIOS, []any{})
			diags = append(diags, diag.FromErr(err)...)

			break
		}

		err := d.Set(mkSMBIOS, []any{smbios})
		diags = append(diags, diag.FromErr(err)...)
	case len(clone) > 0:
		// the block is not configured on a clone, keep it absent
	case len(smbios) == 0:
		err := d.Set(mkSMBIOS, []any{})
		diags = append(diags, diag.FromErr(err)...)
	default:
		if len(currentSMBIOS) > 0 ||
			smbios[mkSMBIOSFamily] != dvSMBIOSFamily ||
			smbios[mkSMBIOSManufacturer] != dvSMBIOSManufacturer ||
			smbios[mkSMBIOSProduct] != dvSMBIOSProduct ||
			smbios[mkSMBIOSSerial] != dvSMBIOSSerial ||
			smbios[mkSMBIOSSKU] != dvSMBIOSSKU ||
			smbios[mkSMBIOSVersion] != dvSMBIOSVersion {
			err := d.Set(mkSMBIOS, []any{smbios})
			diags = append(diags, diag.FromErr(err)...)
		}
	}

	return diags
}

func vmReadPrimitiveValues(
	d *schema.ResourceData,
	vmConfig *vms.GetResponseData,
) diag.Diagnostics {
	var diags diag.Diagnostics

	var err error

	clone := d.Get(mkClone).([]any)
	currentACPI := d.Get(mkACPI).(bool)

	if len(clone) == 0 || !currentACPI {
		if vmConfig.ACPI != nil {
			err = d.Set(mkACPI, bool(*vmConfig.ACPI))
		} else {
			// Default value of "acpi" is "1" according to the API documentation.
			err = d.Set(mkACPI, true)
		}

		diags = append(diags, diag.FromErr(err)...)
	}

	currentKVMArguments := d.Get(mkKVMArguments).(string)

	if len(clone) == 0 || currentKVMArguments != dvKVMArguments {
		// PVE API returns "args" as " " if it is set to empty.
		if vmConfig.KVMArguments != nil && len(strings.TrimSpace(*vmConfig.KVMArguments)) > 0 {
			err = d.Set(mkKVMArguments, *vmConfig.KVMArguments)
		} else {
			// Default value of "args" is "" according to the API documentation.
			err = d.Set(mkKVMArguments, "")
		}

		diags = append(diags, diag.FromErr(err)...)
	}

	currentBIOS := d.Get(mkBIOS).(string)

	if len(clone) == 0 || currentBIOS != dvBIOS {
		if vmConfig.BIOS != nil {
			err = d.Set(mkBIOS, *vmConfig.BIOS)
		} else {
			// Default value of "bios" is "seabios" according to the API documentation.
			err = d.Set(mkBIOS, "seabios")
		}

		diags = append(diags, diag.FromErr(err)...)
	}

	currentDescription := d.Get(mkDescription).(string)

	if len(clone) == 0 || currentDescription != dvDescription {
		if vmConfig.Description != nil {
			err = d.Set(mkDescription, *vmConfig.Description)
		} else {
			// Default value of "description" is "" according to the API documentation.
			err = d.Set(mkDescription, "")
		}

		diags = append(diags, diag.FromErr(err)...)
	}

	currentHookScript := d.Get(mkHookScriptFileID).(string)

	if len(clone) == 0 || currentHookScript != dvHookScript {
		if vmConfig.HookScript != nil {
			err = d.Set(mkHookScriptFileID, *vmConfig.HookScript)
		} else {
			err = d.Set(mkHookScriptFileID, "")
		}

		diags = append(diags, diag.FromErr(err)...)
	}

	currentTags := d.Get(mkTags).([]any)

	err = d.Set(mkOnBoot, vmConfig.StartOnBoot)
	if err != nil {
		diags = append(diags, diag.FromErr(err)...)
	}

	if vmConfig.BootOrder == nil {
		err = d.Set(mkBootOrder, nil)
		if err != nil {
			diags = append(diags, diag.FromErr(err)...)
		}
	} else {
		err = d.Set(mkBootOrder, vmConfig.BootOrder.Order)
		if err != nil {
			diags = append(diags, diag.FromErr(err)...)
		}
	}

	if len(clone) == 0 || len(currentTags) > 0 {
		var tags []string

		if vmConfig.Tags != nil {
			for tag := range strings.SplitSeq(*vmConfig.Tags, ";") {
				t := strings.TrimSpace(tag)
				if len(t) > 0 {
					tags = append(tags, t)
				}
			}

			sort.Strings(tags)
		}

		err = d.Set(mkTags, tags)
		diags = append(diags, diag.FromErr(err)...)
	}

	// Read hotplug from API - with Computed: true, we store whatever PVE returns
	if vmConfig.Hotplug != nil {
		err = d.Set(mkHotplug, strings.Join(*vmConfig.Hotplug, ","))
		diags = append(diags, diag.FromErr(err)...)
	}

	currentKeyboardLayout := d.Get(mkKeyboardLayout).(string)

	if len(clone) == 0 || currentKeyboardLayout != dvKeyboardLayout {
		if vmConfig.KeyboardLayout != nil {
			err = d.Set(mkKeyboardLayout, *vmConfig.KeyboardLayout)
		} else {
			// PVE omits an unset keyboard; report the schema default so imported VMs don't diff and reboot.
			err = d.Set(mkKeyboardLayout, dvKeyboardLayout)
		}

		diags = append(diags, diag.FromErr(err)...)
	}

	currentMachine := d.Get(mkMachine).(string)

	if len(clone) == 0 || currentMachine != dvMachineType {
		if vmConfig.Machine != nil {
			err = d.Set(mkMachine, *vmConfig.Machine)
		} else {
			err = d.Set(mkMachine, "")
		}

		diags = append(diags, diag.FromErr(err)...)
	}

	currentName := d.Get(mkName).(string)

	if len(clone) == 0 || currentName != dvName {
		if vmConfig.Name != nil {
			err = d.Set(mkName, *vmConfig.Name)
		} else {
			// Default value of "name" is "" according to the API documentation.
			err = d.Set(mkName, "")
		}

		diags = append(diags, diag.FromErr(err)...)
	}

	currentProtection := d.Get(mkProtection).(bool)

	if len(clone) == 0 || currentProtection {
		if vmConfig.DeletionProtection != nil {
			err = d.Set(
				mkProtection,
				bool(*vmConfig.DeletionProtection),
			)
		} else {
			// Default value of "protection" is "0" according to the API documentation.
			err = d.Set(mkProtection, false)
		}

		diags = append(diags, diag.FromErr(err)...)
	}

	currentTabletDevice := d.Get(mkTabletDevice).(bool)

	if len(clone) == 0 || !currentTabletDevice {
		if vmConfig.TabletDeviceEnabled != nil {
			err = d.Set(
				mkTabletDevice,
				bool(*vmConfig.TabletDeviceEnabled),
			)
		} else {
			// Default value of "tablet" is "1" according to the API documentation.
			err = d.Set(mkTabletDevice, true)
		}

		diags = append(diags, diag.FromErr(err)...)
	}

	currentTemplate := d.Get(mkTemplate).(bool)

	if len(clone) == 0 || currentTemplate {
		if vmConfig.Template != nil {
			err = d.Set(mkTemplate, bool(*vmConfig.Template))
		} else {
			// Default value of "template" is "0" according to the API documentation.
			err = d.Set(mkTemplate, false)
		}

		diags = append(diags, diag.FromErr(err)...)
	}

	return diags
}

// vmUpdatePool moves the VM to the pool it is supposed to be in if the pool ID changed.
// Only updates pool_id if it is explicitly set to a non-empty value to avoid conflicts with pool_membership resource.
func vmUpdatePool(
	ctx context.Context,
	d *schema.ResourceData,
	api *pools.Client,
	vmID int,
) error {
	if !d.HasChange(mkPoolID) {
		return nil
	}

	oldPoolValue, newPoolValue := d.GetChange(mkPoolID)
	oldPool := oldPoolValue.(string)
	newPool := newPoolValue.(string)

	if cmp.Equal(newPool, oldPool) {
		return nil
	}

	if newPool == "" && oldPool != "" {
		return nil
	}

	vmList := types.CustomCommaSeparatedList([]string{strconv.Itoa(vmID)})

	tflog.Debug(ctx, fmt.Sprintf("Moving VM %d from pool '%s' to pool '%s'", vmID, oldPool, newPool))

	if oldPool != "" {
		trueValue := types.CustomBool(true)
		poolUpdate := &pools.PoolUpdateRequestBody{
			VMs:    &vmList,
			Delete: &trueValue,
		}

		err := api.UpdatePool(ctx, oldPool, poolUpdate)
		if err != nil {
			return fmt.Errorf("while removing VM %d from pool %s: %w", vmID, oldPool, err)
		}
	}

	poolUpdate := &pools.PoolUpdateRequestBody{VMs: &vmList}

	err := api.UpdatePool(ctx, newPool, poolUpdate)
	if err != nil {
		return fmt.Errorf("while adding VM %d to pool %s: %w", vmID, newPool, err)
	}

	return nil
}

type vmPreMigrationDeletePlan struct {
	list []string
	set  map[string]struct{}
}

func vmUpdateNodeLocalDevicesBeforeMigration(
	ctx context.Context,
	client proxmox.Client,
	vmAPI *vms.Client,
	d *schema.ResourceData,
	vmID int,
	power *vmPowerTracker,
) (vmPreMigrationDeletePlan, diag.Diagnostics) {
	deletePlan := vmPreMigrationNodeLocalDeviceDeletes(d)
	if len(deletePlan.list) == 0 {
		return deletePlan, nil
	}

	migrationState, err := vmGetMigrationState(ctx, client, vmAPI, vmID)
	if err != nil {
		return deletePlan, diag.FromErr(err)
	}

	if migrationState.isRunning && migrationState.isHAManaged {
		return deletePlan, diag.Errorf(
			"cannot remove or replace node-local devices before migrating running HA-managed VM %d. "+
				"Split this into separate applies, or stop/disable HA management for the VM before applying this change",
			vmID,
		)
	}

	// Node-local devices must be removed from the effective VM configuration before migration. For a
	// running VM, that means taking it offline first; otherwise Proxmox keeps the old device attached
	// as a pending change and migration can still fail on the source-only hardware dependency.
	template := d.Get(mkTemplate).(bool)

	powerOffForMigration := vmPowerOffForPendingChanges(ctx, vmAPI, d, template, true, power)
	if powerOffForMigration.blockedByPolicy {
		return deletePlan, rebootAfterUpdateDisabledError("remove or replace node-local devices before migration")
	}

	if powerOffForMigration.diags.HasError() {
		return deletePlan, powerOffForMigration.diags
	}

	updateBody := &vms.UpdateRequestBody{
		Delete: deletePlan.list,
	}

	if err := vmAPI.UpdateVM(ctx, updateBody); err != nil {
		return deletePlan, diag.FromErr(err)
	}

	return deletePlan, nil
}

type vmMigrationState struct {
	isRunning    bool
	isHAManaged  bool
	haResourceID types.HAResourceID
}

func vmGetMigrationState(ctx context.Context, client proxmox.Client, vmAPI *vms.Client, vmID int) (vmMigrationState, error) {
	vmStatus, err := vmAPI.GetVMStatus(ctx)
	if err != nil {
		return vmMigrationState{}, fmt.Errorf("failed to get VM %d status: %w", vmID, err)
	}

	haResourceID := types.HAResourceID{
		Type: types.HAResourceTypeVM,
		Name: strconv.Itoa(vmID),
	}

	isHAManaged, err := client.Cluster().HA().Resources().Exists(ctx, haResourceID)
	if err != nil {
		return vmMigrationState{}, fmt.Errorf("failed to check HA status for VM %d: %w", vmID, err)
	}

	return vmMigrationState{
		isRunning:    vmStatus.Status == "running",
		isHAManaged:  isHAManaged,
		haResourceID: haResourceID,
	}, nil
}

func vmPreMigrationNodeLocalDeviceDeletes(d *schema.ResourceData) vmPreMigrationDeletePlan {
	deletePlan := vmPreMigrationDeletePlan{
		set: map[string]struct{}{},
	}

	if d.HasChange(mkHostPCI) {
		appendPreMigrationDeletes(&deletePlan, vmChangedOrRemovedSlots(d, mkHostPCI, mkHostPCIDevice, "hostpci"))
	}

	if d.HasChange(mkHostUSB) {
		appendPreMigrationDeletes(&deletePlan, vmChangedOrRemovedSlots(d, mkHostUSB, "", "usb"))
	}

	if d.HasChange(mkNUMA) {
		appendPreMigrationDeletes(&deletePlan, vmChangedOrRemovedSlots(d, mkNUMA, mkNUMADevice, "numa"))
	}

	return deletePlan
}

func appendPreMigrationDeletes(deletePlan *vmPreMigrationDeletePlan, devices []string) {
	for _, device := range devices {
		if _, exists := deletePlan.set[device]; exists {
			continue
		}

		deletePlan.list = append(deletePlan.list, device)
		deletePlan.set[device] = struct{}{}
	}
}

func vmChangedOrRemovedSlots(d *schema.ResourceData, attr, slotKey, fallbackPrefix string) []string {
	oldValue, newValue := d.GetChange(attr)

	return vmChangedOrRemovedSlotsFromValues(oldValue, newValue, slotKey, fallbackPrefix)
}

func vmChangedOrRemovedSlotsFromValues(oldValue, newValue any, slotKey, fallbackPrefix string) []string {
	oldDevices, oldSlots := vmDeviceBlocksBySlot(oldValue, slotKey, fallbackPrefix)
	newDevices, _ := vmDeviceBlocksBySlot(newValue, slotKey, fallbackPrefix)

	devices := make([]string, 0, len(oldDevices))
	for _, device := range oldSlots {
		oldBlock := oldDevices[device]

		newBlock, ok := newDevices[device]
		if !ok || !cmp.Equal(oldBlock, newBlock) {
			devices = append(devices, device)
		}
	}

	return devices
}

func vmDeviceBlocksBySlot(value any, slotKey, fallbackPrefix string) (map[string]map[string]any, []string) {
	list, ok := value.([]any)
	if !ok {
		return nil, nil
	}

	devices := make(map[string]map[string]any, len(list))
	slots := make([]string, 0, len(list))

	for i, entry := range list {
		block, ok := entry.(map[string]any)
		if !ok || block == nil {
			continue
		}

		device := fmt.Sprintf("%s%d", fallbackPrefix, i)

		if slotKey != "" {
			if configuredDevice, ok := block[slotKey].(string); ok && configuredDevice != "" {
				device = configuredDevice
			}
		}

		devices[device] = block
		slots = append(slots, device)
	}

	return devices, slots
}

func vmDeviceSlotSet(slots []string) map[string]struct{} {
	slotSet := make(map[string]struct{}, len(slots))
	for _, slot := range slots {
		slotSet[slot] = struct{}{}
	}

	return slotSet
}

func vmPCIDeviceSlotSet(devices vms.CustomPCIDevices) map[string]struct{} {
	slotSet := make(map[string]struct{}, len(devices))
	for slot := range devices {
		slotSet[slot] = struct{}{}
	}

	return slotSet
}

func vmSequentialDeviceSlotSet(prefix string, count int) map[string]struct{} {
	slotSet := make(map[string]struct{}, count)
	for i := range count {
		slotSet[fmt.Sprintf("%s%d", prefix, i)] = struct{}{}
	}

	return slotSet
}

func vmAppendMissingDeviceDeletes(
	del []string,
	prefix string,
	maxDevices int,
	configuredDevices map[string]struct{},
	preMigrationDeletePlan vmPreMigrationDeletePlan,
) []string {
	for i := range maxDevices {
		device := fmt.Sprintf("%s%d", prefix, i)
		if _, exists := configuredDevices[device]; exists {
			continue
		}

		if _, alreadyDeleted := preMigrationDeletePlan.set[device]; alreadyDeleted {
			continue
		}

		del = append(del, device)
	}

	return del
}

// vmCloudInitIPConfigCount returns the number of ip_config blocks in the given initialization value.
func vmCloudInitIPConfigCount(initialization any) int {
	blocks, ok := initialization.([]any)
	if !ok || len(blocks) == 0 || blocks[0] == nil {
		return 0
	}

	block, ok := blocks[0].(map[string]any)
	if !ok {
		return 0
	}

	ipConfigs, _ := block[mkInitializationIPConfig].([]any)

	return len(ipConfigs)
}

// vmAppendRemovedIPConfigDeletes appends "ipconfigN" deletes for every cloud-init IP config index of the old
// initialization value that the new configuration no longer emits. The cloud-init encoder only emits entries that
// have content, so without this an entry that was removed or emptied stays on the VM.
func vmAppendRemovedIPConfigDeletes(
	del []string,
	oldInitialization any,
	newIPConfigs []vms.CustomCloudInitIPConfig,
	preMigrationDeletePlan vmPreMigrationDeletePlan,
) []string {
	oldCount := vmCloudInitIPConfigCount(oldInitialization)

	keep := map[string]struct{}{}

	for i, c := range newIPConfigs {
		if c.IPv4 != nil || c.IPv6 != nil || c.GatewayIPv4 != nil || c.GatewayIPv6 != nil {
			keep[fmt.Sprintf("ipconfig%d", i)] = struct{}{}
		}
	}

	return vmAppendMissingDeviceDeletes(del, "ipconfig", oldCount, keep, preMigrationDeletePlan)
}

func vmUpdate(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	// reset the default timeout for the update operation
	ctx = context.WithoutCancel(ctx)

	config := m.(proxmoxtf.ProviderConfiguration)

	client, e := config.GetClient()
	if e != nil {
		return diag.FromErr(e)
	}

	nodeName := d.Get(mkNodeName).(string)
	rebootRequired := false
	nodeNameChanged := d.HasChange(mkNodeName)
	oldNodeName := nodeName

	vmID, e := strconv.Atoi(d.Id())
	if e != nil {
		return diag.FromErr(e)
	}

	power := &vmPowerTracker{}

	e = vmUpdatePool(ctx, d, client.Pool(), vmID)
	if e != nil {
		return diag.FromErr(e)
	}

	if nodeNameChanged {
		oldNodeNameValue, _ := d.GetChange(mkNodeName)
		oldNodeName = oldNodeNameValue.(string)
	}

	vmAPI := client.Node(oldNodeName).VM(vmID)

	preMigrationDeletePlan := vmPreMigrationDeletePlan{set: map[string]struct{}{}}

	if nodeNameChanged {
		var preMigrationDiags diag.Diagnostics

		preMigrationDeletePlan, preMigrationDiags = vmUpdateNodeLocalDevicesBeforeMigration(ctx, client, vmAPI, d, vmID, power)
		if preMigrationDiags.HasError() {
			return preMigrationDiags
		}

		migrateTimeoutSec := d.Get(mkTimeoutMigrate).(int)

		migrateCtx, cancel := context.WithTimeout(ctx, time.Duration(migrateTimeoutSec)*time.Second)
		defer cancel()

		if migrateDiags := migrateVM(migrateCtx, client, vmID, oldNodeName, nodeName); migrateDiags.HasError() {
			return migrateDiags
		}

		vmAPI = client.Node(nodeName).VM(vmID)
	}

	updateBody := &vms.UpdateRequestBody{}

	var del []string

	resource := VM()

	// Retrieve the entire configuration as we need to process certain values.
	vmConfig, e := vmAPI.GetVM(ctx)
	if e != nil {
		return diag.FromErr(e)
	}

	// Prepare the new primitive configuration values.
	if d.HasChange(mkACPI) {
		acpi := types.CustomBool(d.Get(mkACPI).(bool))
		updateBody.ACPI = &acpi
		rebootRequired = true
	}

	if d.HasChange(mkKVMArguments) {
		kvmArguments := d.Get(mkKVMArguments).(string)
		updateBody.KVMArguments = &kvmArguments
		rebootRequired = true
	}

	if d.HasChange(mkBIOS) {
		bios := d.Get(mkBIOS).(string)
		updateBody.BIOS = &bios
		rebootRequired = true
	}

	if d.HasChange(mkDescription) {
		description := d.Get(mkDescription).(string)
		updateBody.Description = &description
	}

	if d.HasChange(mkOnBoot) {
		startOnBoot := types.CustomBool(d.Get(mkOnBoot).(bool))
		updateBody.StartOnBoot = &startOnBoot
	}

	if d.HasChange(mkTags) {
		tagString := vmGetTagsString(d)
		updateBody.Tags = &tagString
	}

	if d.HasChange(mkHotplug) {
		hotplug := d.Get(mkHotplug).(string)
		if hotplug != "" {
			updateBody.Hotplug = strings.Split(hotplug, ",")
		} else {
			del = append(del, mkHotplug)
		}
	}

	if d.HasChange(mkKeyboardLayout) {
		keyboardLayout := d.Get(mkKeyboardLayout).(string)
		updateBody.KeyboardLayout = &keyboardLayout
		rebootRequired = true
	}

	if d.HasChange(mkMachine) {
		machine := d.Get(mkMachine).(string)
		updateBody.Machine = &machine
		rebootRequired = true
	}

	name := d.Get(mkName).(string)

	if name == "" {
		del = append(del, "name")
	} else {
		updateBody.Name = &name
	}

	if d.HasChange(mkProtection) {
		protection := types.CustomBool(d.Get(mkProtection).(bool))
		updateBody.DeletionProtection = &protection
	}

	if d.HasChange(mkTabletDevice) {
		tabletDevice := types.CustomBool(d.Get(mkTabletDevice).(bool))
		updateBody.TabletDeviceEnabled = &tabletDevice
		rebootRequired = true
	}

	// Only these keys are stored by PVE; timeout and wait_for_ip are provider-side and must not trigger a reboot.
	if d.HasChanges(
		mkAgent+".0."+mkAgentEnabled,
		mkAgent+".0."+mkAgentTrim,
		mkAgent+".0."+mkAgentType,
	) {
		agentBlock, err := structure.GetSchemaBlock(
			resource,
			d,
			[]string{mkAgent},
			0,
			true,
		)
		if err != nil {
			return diag.FromErr(err)
		}

		agentEnabled := types.CustomBool(
			agentBlock[mkAgentEnabled].(bool),
		)
		agentTrim := types.CustomBool(agentBlock[mkAgentTrim].(bool))
		agentType := agentBlock[mkAgentType].(string)

		updateBody.Agent = &vms.CustomAgent{
			Enabled:         &agentEnabled,
			TrimClonedDisks: &agentTrim,
			Type:            &agentType,
		}

		rebootRequired = true
	}

	// Prepare the new amdsev configuration.
	if d.HasChange(mkAMDSEV) {
		amdsev := vmGetAMDSEVObject(d)

		updateBody.AMDSEV = amdsev

		rebootRequired = true
	}

	// Prepare the new audio devices.
	if d.HasChange(mkAudioDevice) {
		updateBody.AudioDevices = vmGetAudioDeviceList(d)

		for i, ad := range updateBody.AudioDevices {
			if !ad.Enabled {
				del = append(del, fmt.Sprintf("audio%d", i))
			}
		}

		for i := len(updateBody.AudioDevices); i < maxResourceVirtualEnvironmentVMAudioDevices; i++ {
			del = append(del, fmt.Sprintf("audio%d", i))
		}

		rebootRequired = true
	}

	// Prepare the new boot configuration.
	if d.HasChange(mkBootOrder) {
		bootOrder := d.Get(mkBootOrder).([]any)
		bootOrderConverted := make([]string, len(bootOrder))

		for i, device := range bootOrder {
			bootOrderConverted[i] = device.(string)
		}

		updateBody.Boot = &vms.CustomBoot{
			Order: &bootOrderConverted,
		}
		rebootRequired = true
	}

	// Prepare the new CD-ROM configuration.

	if d.HasChange(mkCDROM) {
		cdromBlock, err := structure.GetSchemaBlock(
			resource,
			d,
			[]string{mkCDROM},
			0,
			true,
		)
		if err != nil {
			return diag.FromErr(err)
		}

		cdromFileID := cdromBlock[mkCDROMFileID].(string)
		cdromInterface := cdromBlock[mkCDROMInterface].(string)

		old, _ := d.GetChange(mkCDROM)

		// The block was removed from the configuration: detach the drive instead of rewriting it
		// with the default file ID, which would pass the host's physical CD-ROM through.
		cdromRemoved := len(d.Get(mkCDROM).([]any)) == 0

		if len(old.([]any)) > 0 && old.([]any)[0] != nil {
			oldList := old.([]any)[0]
			oldBlock := oldList.(map[string]any)

			// If the interface is not set, use the default, for backward compatibility.
			oldInterface, ok := oldBlock[mkCDROMInterface].(string)
			if !ok || oldInterface == "" {
				oldInterface = dvCDROMInterface
			}

			if cdromRemoved || oldInterface != cdromInterface {
				del = append(del, oldInterface)
			}
		}

		if !cdromRemoved {
			if cdromFileID == "" {
				cdromFileID = "cdrom"
			}

			cdromMedia := "cdrom"

			updateBody.AddCustomStorageDevice(cdromInterface, vms.CustomStorageDevice{
				FileVolume: cdromFileID,
				Media:      &cdromMedia,
			})
		}
	}

	// Prepare the new CPU configuration.

	if d.HasChange(mkCPU) {
		cpuBlock, err := structure.GetSchemaBlock(
			resource,
			d,
			[]string{mkCPU},
			0,
			true,
		)
		if err != nil {
			return diag.FromErr(err)
		}

		cpuArchitecture := cpuBlock[mkCPUArchitecture].(string)
		cpuCores := cpuBlock[mkCPUCores].(int)
		cpuFlags := cpuBlock[mkCPUFlags].([]any)
		cpuHotplugged := cpuBlock[mkCPUHotplugged].(int)
		cpuLimit := cpuBlock[mkCPULimit].(float64)
		cpuNUMA := types.CustomBool(cpuBlock[mkCPUNUMA].(bool))
		cpuSockets := cpuBlock[mkCPUSockets].(int)
		cpuType := cpuBlock[mkCPUType].(string)
		cpuUnits := cpuBlock[mkCPUUnits].(int)
		cpuAffinity := cpuBlock[mkCPUAffinity].(string)

		oldCPU, _ := d.GetChange(mkCPU)

		oldCPUBlock := make(map[string]any)
		if len(oldCPU.([]any)) > 0 && oldCPU.([]any)[0] != nil {
			oldCPUBlock = oldCPU.([]any)[0].(map[string]any)
		}

		oldCPUType := getStringFromBlock(oldCPUBlock, mkCPUType, "")
		oldCPUArchitecture := getStringFromBlock(oldCPUBlock, mkCPUArchitecture, "")
		oldCPUNUMA := getBoolFromBlock(oldCPUBlock, mkCPUNUMA)

		// Only vcpus (hotplugged) changes are hotpluggable for CPU, and only when
		// "cpu" is in the VM's hotplug setting. Changing cores or sockets always requires a reboot.
		hotpluggedChanged := d.HasChange(mkCPU + ".0." + mkCPUHotplugged)
		noOtherChanges := !d.HasChange(mkCPU+".0."+mkCPUCores) &&
			!d.HasChange(mkCPU+".0."+mkCPUSockets) &&
			cpuType == oldCPUType && cpuArchitecture == oldCPUArchitecture &&
			bool(cpuNUMA) == oldCPUNUMA &&
			!d.HasChange(mkCPU+".0."+mkCPUFlags) &&
			!d.HasChange(mkCPU+".0."+mkCPUAffinity) &&
			!d.HasChange(mkCPU+".0."+mkCPULimit) &&
			!d.HasChange(mkCPU+".0."+mkCPUUnits)

		onlyHotpluggableChange := hotpluggedChanged && noOtherChanges && isHotpluggable(d, "cpu")

		if err = setCPUArchitecture(ctx, cpuArchitecture, client, updateBody); err != nil {
			return diag.FromErr(err)
		}

		updateBody.CPUCores = new(int64(cpuCores))
		updateBody.CPUSockets = new(int64(cpuSockets))
		updateBody.NUMAEnabled = &cpuNUMA

		if cpuUnits > 0 {
			updateBody.CPUUnits = new(int64(cpuUnits))
		}

		// CPU affinity is a special case, only root can change it.
		// we can't even have it in the delete list, as PVE will return an error for non-root.
		// Hence, checking explicitly if it has changed.
		if d.HasChange(mkCPU + ".0." + mkCPUAffinity) {
			if cpuAffinity != "" {
				updateBody.CPUAffinity = &cpuAffinity
			} else {
				del = append(del, "affinity")
			}
		}

		if cpuHotplugged > 0 {
			updateBody.VirtualCPUCount = new(int64(cpuHotplugged))
		} else {
			del = append(del, "vcpus")
		}

		if cpuLimit > 0 {
			updateBody.CPULimit = &cpuLimit
		} else {
			del = append(del, "cpulimit")
		}

		cpuFlagsConverted := make([]string, len(cpuFlags))

		for fi, flag := range cpuFlags {
			cpuFlagsConverted[fi] = flag.(string)
		}

		updateBody.CPUEmulation = &vms.CustomCPUEmulation{
			Flags: &cpuFlagsConverted,
			Type:  cpuType,
		}

		if !onlyHotpluggableChange {
			rebootRequired = true
		}
	}

	// Prepare the new disk device configuration.
	planDisks, err := disk.GetDiskDeviceObjects(d, resource, nil)
	if err != nil {
		return diag.FromErr(err)
	}

	allDiskInfo := vmConfig.StorageDevices

	// Handle disk deletion before applying other changes.
	// Compare the current API state (allDiskInfo) against the plan (planDisks) to detect
	// removed disks. Devices present on the VM but absent from the plan are sent to the
	// Proxmox API via the "delete" parameter. The same pattern is used for network devices.
	if d.HasChange(disk.MkDisk) {
		bootOrder := d.Get(mkBootOrder).([]any)

		bootDeviceSet := make(map[string]struct{}, len(bootOrder))
		for _, device := range bootOrder {
			bootDeviceSet[device.(string)] = struct{}{}
		}

		for currentInterface, deviceInfo := range allDiskInfo {
			if _, present := planDisks[currentInterface]; !present {
				// skip devices that are not managed by the disk block:
				// CDROMs (managed by cdrom block), cloud-init drives (managed by initialization block)
				if deviceInfo != nil {
					if deviceInfo.Media != nil && *deviceInfo.Media == "cdrom" {
						continue
					}

					if deviceInfo.IsCloudInitDrive(vmID) {
						continue
					}
				}

				if _, isBootDevice := bootDeviceSet[currentInterface]; isBootDevice {
					return diag.Errorf(
						"cannot delete boot disk %q. Please remove it from boot order first or change boot order before deleting",
						currentInterface,
					)
				}

				updateBody.Delete = append(updateBody.Delete, currentInterface)
			}
		}
	}

	rr, diskUpdateWarnings := disk.Update(ctx, client, nodeName, vmID, d, planDisks, allDiskInfo, updateBody)
	if diskUpdateWarnings.HasError() {
		return diskUpdateWarnings
	}

	rebootRequired = rebootRequired || rr

	// Prepare the new efi disk configuration.
	// Skip including the EFI disk in the config update when only the datastore
	// changes — the move_disk API will handle storage migration properly,
	// preserving UEFI variable data instead of creating a new empty disk.
	if d.HasChange(mkEFIDisk) {
		if vmEfiDiskDatastoreChanged(d) {
			// No reboot needed: move_disk mirrors the EFI disk of a running VM.
			tflog.Warn(ctx, "EFI disk datastore is changing; the disk will be moved via move_disk API. "+
				"Any other EFI disk attribute changes in this apply will take effect on the next apply.")
		} else {
			efiDisk := vmGetEfiDisk(d, nil)
			updateBody.EFIDisk = efiDisk
			rebootRequired = true
		}
	}

	// Prepare the new tpm state configuration.
	if d.HasChange(mkTPMState) {
		powerOffForTPM := vmPowerOffForPendingChanges(ctx, vmAPI, d, false, true, power)
		if powerOffForTPM.blockedByPolicy {
			diags := rebootAfterUpdateDisabledError("add, remove, or update the TPM device")
			diags = append(diags, vmRead(ctx, d, m)...)

			return diags
		}

		if powerOffForTPM.diags.HasError() {
			return powerOffForTPM.diags
		}

		tpmState := vmGetTPMState(d, nil)

		if tpmState != nil {
			if vmTPMStateDatastoreChanged(d) {
				tflog.Warn(ctx, "TPM state datastore is changing; the disk will be moved via move_disk API. "+
					"Any other TPM state attribute changes in this apply will take effect on the next apply.")
			} else {
				updateBody.TPMState = tpmState
			}
		} else {
			del = append(del, "tpmstate0")
		}

		rebootRequired = true
	}

	// Prepare the new RNG configuration.
	if d.HasChange(mkRNG) {
		rngDevice := vmGetRNGDevice(d)

		updateBody.RNGDevice = rngDevice

		rebootRequired = true
	}

	// Prepare the new cloud-init configuration.
	cloudInitRebuildRequired := false

	if d.HasChange(mkInitialization) {
		cloudInitConfig := vmGetCloudInitConfig(d)

		updateBody.CloudInitConfig = cloudInitConfig

		oldInitialization, _ := d.GetChange(mkInitialization)

		var newIPConfigs []vms.CustomCloudInitIPConfig
		if cloudInitConfig != nil {
			newIPConfigs = cloudInitConfig.IPConfig
		}

		del = vmAppendRemovedIPConfigDeletes(del, oldInitialization, newIPConfigs, preMigrationDeletePlan)

		initialization := d.Get(mkInitialization).([]any)

		if updateBody.CloudInitConfig != nil && len(initialization) > 0 && initialization[0] != nil {
			var fileVolume string

			initializationBlock := initialization[0].(map[string]any)
			initializationDatastoreID := initializationBlock[mkInitializationDatastoreID].(string)
			initializationInterface := initializationBlock[mkInitializationInterface].(string)
			initializationFileFormat := initializationBlock[mkInitializationFileFormat].(string)

			existingInterface, existingDevice := findExistingCloudInitDrive(vmConfig, vmID, "")
			if initializationInterface == "" && existingInterface == "" {
				initializationInterface = "ide2"
			} else if initializationInterface == "" {
				initializationInterface = existingInterface
			}

			mustChangeInterface := existingInterface != "" && initializationInterface != existingInterface
			if mustChangeInterface {
				tflog.Debug(ctx, fmt.Sprintf("CloudInit must be moved from %s to %s", existingInterface, initializationInterface))
			}

			mustChangeDatastore := false
			mustChangeFileFormat := false

			oldInit, _ := d.GetChange(mkInitialization)
			if len(oldInit.([]any)) > 0 {
				oldInitBlock := oldInit.([]any)[0].(map[string]any)
				prevDatastoreID := oldInitBlock[mkInitializationDatastoreID].(string)
				prevFileFormat := oldInitBlock[mkInitializationFileFormat].(string)

				mustChangeDatastore = prevDatastoreID != initializationDatastoreID
				if mustChangeDatastore {
					tflog.Debug(ctx, fmt.Sprintf("CloudInit must be moved from datastore %s to datastore %s",
						prevDatastoreID, initializationDatastoreID))
				}

				mustChangeFileFormat = prevFileFormat != initializationFileFormat
				if mustChangeFileFormat {
					tflog.Debug(ctx, fmt.Sprintf("CloudInit must be moved from file format %s to file format %s",
						prevFileFormat, initializationFileFormat))
				}
			}

			if mustChangeInterface || mustChangeDatastore || mustChangeFileFormat || existingInterface == "" {
				// CloudInit must be moved, either from a device to another or from a datastore
				// to another (or both). This requires the VM to be stopped.
				powerOffForCloudInit := vmPowerOffForPendingChanges(ctx, vmAPI, d, false, true, power)
				if powerOffForCloudInit.blockedByPolicy {
					diags := rebootAfterUpdateDisabledError("move the Cloud-Init drive")
					diags = append(diags, vmRead(ctx, d, m)...)

					return diags
				}

				if powerOffForCloudInit.diags.HasError() {
					return powerOffForCloudInit.diags
				}

				if er := deleteIdeDrives(ctx, vmAPI, initializationInterface, existingInterface); er != nil {
					return er
				}

				fileVolume = fmt.Sprintf("%s:cloudinit", initializationDatastoreID)
			} else {
				fileVolume = existingDevice.FileVolume
			}

			if mustChangeInterface || mustChangeDatastore || mustChangeFileFormat || existingInterface == "" {
				device := vms.CustomStorageDevice{
					FileVolume: fileVolume,
				}

				if initializationFileFormat != "" {
					device.Format = &initializationFileFormat
				}

				updateBody.AddCustomStorageDevice(initializationInterface, device)
			}
			// When only cloud-init config changed (DNS, IP, user settings) but the device
			// structure is unchanged, we skip AddCustomStorageDevice. The cloud-init parameters
			// are already set on updateBody.CloudInitConfig (line above), and
			// RebuildCloudInitDisk is called after the update to regenerate the ISO.
		}

		cloudInitRebuildRequired = true
		rebootRequired = true
	}

	// Prepare the new hostpci devices configuration.
	if d.HasChange(mkHostPCI) {
		pciDevices := vmGetHostPCIDeviceObjects(d)
		if len(pciDevices) > 0 {
			updateBody.PCIDevices = pciDevices
		}

		del = vmAppendMissingDeviceDeletes(
			del,
			"hostpci",
			maxResourceVirtualEnvironmentVMHostPCIDevices,
			vmPCIDeviceSlotSet(pciDevices),
			preMigrationDeletePlan,
		)

		rebootRequired = true
	}

	// Prepare the new numa devices configuration.
	if d.HasChange(mkNUMA) {
		numaDevices := vmGetNumaDeviceObjects(d)
		if len(numaDevices) > 0 {
			updateBody.NUMADevices = numaDevices
		}

		_, configuredNUMADevices := vmDeviceBlocksBySlot(d.Get(mkNUMA), mkNUMADevice, "numa")
		del = vmAppendMissingDeviceDeletes(
			del,
			"numa",
			maxResourceVirtualEnvironmentVMNUMADevices,
			vmDeviceSlotSet(configuredNUMADevices),
			preMigrationDeletePlan,
		)

		rebootRequired = true
	}

	// Prepare the new usb devices configuration.
	if d.HasChange(mkHostUSB) {
		usbDevices := vmGetHostUSBDeviceObjects(d)
		if len(usbDevices) > 0 {
			updateBody.USBDevices = usbDevices
		}

		del = vmAppendMissingDeviceDeletes(
			del,
			"usb",
			maxResourceVirtualEnvironmentVMHostUSBDevices,
			vmSequentialDeviceSlotSet("usb", len(usbDevices)),
			preMigrationDeletePlan,
		)

		rebootRequired = true
	}

	// Prepare the new memory configuration.
	if d.HasChange(mkMemory) {
		memoryBlock, er := structure.GetSchemaBlock(
			resource,
			d,
			[]string{mkMemory},
			0,
			true,
		)
		if er != nil {
			return diag.FromErr(er)
		}

		memoryDedicated := memoryBlock[mkMemoryDedicated].(int)
		memoryFloating := memoryBlock[mkMemoryFloating].(int)
		memoryShared := memoryBlock[mkMemoryShared].(int)
		memoryHugepages := memoryBlock[mkMemoryHugepages].(string)
		memoryKeepHugepages := types.CustomBool(memoryBlock[mkMemoryKeepHugepages].(bool))

		oldMemory, _ := d.GetChange(mkMemory)

		oldMemoryBlock := make(map[string]any)
		if len(oldMemory.([]any)) > 0 && oldMemory.([]any)[0] != nil {
			oldMemoryBlock = oldMemory.([]any)[0].(map[string]any)
		}

		oldMemoryDedicated := getIntFromBlock(oldMemoryBlock, mkMemoryDedicated, 0)
		oldMemoryFloating := getIntFromBlock(oldMemoryBlock, mkMemoryFloating, 0)
		oldMemoryShared := getIntFromBlock(oldMemoryBlock, mkMemoryShared, 0)

		memoryIncreased := (memoryDedicated > oldMemoryDedicated) ||
			(memoryFloating > oldMemoryFloating) ||
			(memoryShared > oldMemoryShared)
		noNonHotpluggableChanges := memoryDedicated >= oldMemoryDedicated &&
			memoryFloating >= oldMemoryFloating &&
			memoryShared >= oldMemoryShared &&
			!d.HasChange(mkMemory+".0."+mkMemoryHugepages) &&
			!d.HasChange(mkMemory+".0."+mkMemoryKeepHugepages)

		onlyHotpluggableChange := memoryIncreased && noNonHotpluggableChanges && isHotpluggable(d, "memory")

		updateBody.DedicatedMemory = &memoryDedicated
		updateBody.FloatingMemory = &memoryFloating

		if memoryShared > 0 {
			memorySharedName := fmt.Sprintf("vm-%d-ivshmem", vmID)

			updateBody.SharedMemory = &vms.CustomSharedMemory{
				Name: &memorySharedName,
				Size: memoryShared,
			}
		}

		if d.HasChange(mkMemory + ".0." + mkMemoryHugepages) {
			if memoryHugepages != "" {
				updateBody.Hugepages = &memoryHugepages
			} else {
				del = append(del, "hugepages")
			}
		}

		if d.HasChange(mkMemory + ".0." + mkMemoryKeepHugepages) {
			if memoryHugepages != "" {
				updateBody.KeepHugepages = &memoryKeepHugepages
			} else {
				del = append(del, "keephugepages")
			}
		}

		if !onlyHotpluggableChange {
			rebootRequired = true
		}
	}

	// Prepare the new network device configuration.
	// Compare the current API state against the plan to detect removed devices,
	// following the same pattern as disk deletion (see above). This ensures that
	// devices present on the VM but absent from the plan are sent to the Proxmox
	// API via the "delete" parameter (e.g. delete=net1,net2).

	if d.HasChange(network.MkNetworkDevice) {
		updateBody.NetworkDevices, err = network.GetNetworkDeviceObjects(d)
		if err != nil {
			return diag.FromErr(err)
		}

		for i, nd := range updateBody.NetworkDevices {
			if !nd.Enabled {
				del = append(del, fmt.Sprintf("net%d", i))
			}
		}

		// Build a set of planned device indices.
		plannedDevices := make(map[string]struct{}, len(updateBody.NetworkDevices))
		for i := range updateBody.NetworkDevices {
			plannedDevices[fmt.Sprintf("net%d", i)] = struct{}{}
		}

		// Delete any device that exists on the VM but is not in the plan.
		for existingKey := range network.ExistingNetworkDeviceIndices(vmConfig) {
			if _, present := plannedDevices[existingKey]; !present {
				del = append(del, existingKey)
			}
		}

		// Network devices can be hotplugged, no reboot required
	}

	// Prepare the new operating system configuration.
	if d.HasChange(mkOperatingSystem) {
		operatingSystem, err := structure.GetSchemaBlock(
			resource,
			d,
			[]string{mkOperatingSystem},
			0,
			true,
		)
		if err != nil {
			return diag.FromErr(err)
		}

		operatingSystemType := operatingSystem[mkOperatingSystemType].(string)

		updateBody.OSType = &operatingSystemType

		rebootRequired = true
	}

	// Prepare the new serial devices.
	if d.HasChange(mkSerialDevice) {
		updateBody.SerialDevices = vmGetSerialDeviceList(d)

		for i := len(updateBody.SerialDevices); i < maxResourceVirtualEnvironmentVMSerialDevices; i++ {
			del = append(del, fmt.Sprintf("serial%d", i))
		}

		rebootRequired = true
	}

	if d.HasChange(mkSMBIOS) {
		updateBody.SMBIOS = vmGetSMBIOS(d)
		if updateBody.SMBIOS == nil {
			del = append(del, "smbios1")
		}
	}

	if d.HasChange(mkStartup) {
		updateBody.StartupOrder = vmGetStartupOrder(d)
		if updateBody.StartupOrder == nil {
			del = append(del, "startup")
		}
	}

	// Prepare the new VGA configuration.
	if d.HasChange(mkVGA) {
		updateBody.VGADevice = vmGetVGADeviceObject(d)
		rebootRequired = true
	}

	// Prepare the new Virtiofs shares configuration.
	if d.HasChange(mkVirtiofs) {
		updateBody.VirtiofsShares = vmGetVirtiofsShares(d)

		for i := len(updateBody.VirtiofsShares); i < maxResourceVirtualEnvironmentVirtiofsShares; i++ {
			del = append(del, fmt.Sprintf("virtiofs%d", i))
		}

		rebootRequired = true
	}

	// Prepare the new SCSI hardware type
	if d.HasChange(mkSCSIHardware) {
		scsiHardware := d.Get(mkSCSIHardware).(string)
		updateBody.SCSIHardware = &scsiHardware

		rebootRequired = true
	}

	if d.HasChanges(mkHookScriptFileID) {
		hookScript := d.Get(mkHookScriptFileID).(string)
		if len(hookScript) > 0 {
			updateBody.HookScript = &hookScript
		} else {
			del = append(del, "hookscript")
		}
	}

	// Prepare the new watchdog configuration.
	if d.HasChange(mkWatchdog) {
		watchdogBlock, err := structure.GetSchemaBlock(
			resource,
			d,
			[]string{mkWatchdog},
			0,
			true,
		)
		if err != nil {
			return diag.FromErr(err)
		}

		watchdogEnabled := types.CustomBool(
			watchdogBlock[mkWatchdogEnabled].(bool),
		)
		if watchdogEnabled {
			watchdogAction := watchdogBlock[mkWatchdogAction].(string)
			watchdogModel := watchdogBlock[mkWatchdogModel].(string)

			updateBody.WatchdogDevice = &vms.CustomWatchdogDevice{
				Action: &watchdogAction,
				Model:  &watchdogModel,
			}
		} else {
			del = append(del, "watchdog")
		}

		rebootRequired = true
	}

	// Merge non-disk deletions with any disk deletions already queued.
	updateBody.Delete = append(updateBody.Delete, del...)

	// Pre-migration cleanup can handle the only changed fields.
	if !updateBody.IsEmpty() {
		e = vmAPI.UpdateVM(ctx, updateBody)
		if e != nil {
			return diag.FromErr(e)
		}
	}

	// Handle template conversion if the template flag changed to true
	if d.HasChange(mkTemplate) {
		oldValue, newValue := d.GetChange(mkTemplate)
		oldTemplate := oldValue.(bool)
		newTemplate := newValue.(bool)

		if !oldTemplate && newTemplate {
			tflog.Info(ctx, fmt.Sprintf("Converting VM %d to template", vmID))

			tflog.Info(ctx, fmt.Sprintf("Stopping VM %d before converting to template", vmID))

			powerOffForTemplate := vmPowerOffForPendingChanges(ctx, vmAPI, d, false, true, power)
			if powerOffForTemplate.blockedByPolicy {
				diags := rebootAfterUpdateDisabledError("convert the VM to a template")
				diags = append(diags, vmRead(ctx, d, m)...)

				return diags
			}

			if powerOffForTemplate.diags.HasError() {
				return powerOffForTemplate.diags
			}

			convertDiags := sdkresource.TaskResultDiags(vmAPI.ConvertToTemplate(ctx), "VM convert to template")
			if convertDiags.HasError() {
				return convertDiags
			}

			rebootRequired = false
		} else if oldTemplate && !newTemplate {
			return diag.Errorf("Cannot convert a template back to a regular VM")
		}
	}

	// Determine if the state of the virtual machine state needs to be changed.
	template := d.Get(mkTemplate).(bool)
	started := d.Get(mkStarted).(bool)

	if cloudInitRebuildRequired && !template {
		if er := vmAPI.RebuildCloudInitDisk(ctx); er != nil {
			return diag.FromErr(er)
		}
	}

	var updateDiags diag.Diagnostics

	updateDiags = append(updateDiags, diskUpdateWarnings...)

	diskChanges, diskDiags := vmPlanDiskLocationAndSizeChanges(ctx, vmAPI, d)

	updateDiags = append(updateDiags, diskDiags...)
	if updateDiags.HasError() {
		return updateDiags
	}

	powerOffForDiskMove := func() diag.Diagnostics {
		if template {
			return nil
		}

		powerOff := vmPowerOffForPendingChanges(ctx, vmAPI, d, false, true, power)
		if powerOff.blockedByPolicy {
			diags := rebootAfterUpdateDisabledError("move disks between datastores")

			return append(diags, vmRead(ctx, d, m)...)
		}

		if powerOff.diags.HasError() {
			return powerOff.diags
		}

		return nil
	}

	if diskChanges != nil && diskChanges.shutdownForDisksRequired {
		if diags := powerOffForDiskMove(); diags.HasError() {
			return diags
		}
	}

	updateDiags = append(updateDiags, vmUpdateDiskLocation(ctx, vmAPI, diskChanges, powerOffForDiskMove)...)
	if updateDiags.HasError() {
		return updateDiags
	}

	pendingChangesBeforeResize := vmPowerOffForPendingChanges(
		ctx,
		vmAPI,
		d,
		template,
		!template && rebootRequired,
		power,
	)

	updateDiags = append(updateDiags, pendingChangesBeforeResize.diags...)
	if updateDiags.HasError() {
		return updateDiags
	}

	if pendingChangesBeforeResize.handledOffline {
		rebootRequired = false
	}

	//nolint:gocritic
	if !pendingChangesBeforeResize.blockedByPolicy {
		updateDiags = append(updateDiags, vmUpdateDiskSize(ctx, vmAPI, diskChanges)...)
		if updateDiags.HasError() {
			return updateDiags
		}

		// After resizing, re-send the disk config for resized disks to update any pending changes with the
		// correct (post-resize) size. When disk properties (e.g. AIO, cache) change on a running VM, Proxmox
		// stores the full disk specification — including the current size — as a pending change. If the disk is
		// also resized, the pending change still has the old size. Re-sending the disk config after resize causes
		// Proxmox to refresh the pending entry with the new volume size, preventing the reboot from reverting
		// the resize.
		if diskChanges != nil && len(diskChanges.resizeBodies) > 0 {
			updateDiags = append(updateDiags, vmRefreshPendingDiskConfig(ctx, vmAPI, diskChanges, updateBody)...)
			if updateDiags.HasError() {
				return updateDiags
			}
		}

		rebootRequired = rebootRequired || (!template &&
			started &&
			diskChanges != nil &&
			len(diskChanges.resizeBodies) > 0 &&
			!isHotpluggable(d, "disk"))
	} else if diskChanges != nil && len(diskChanges.resizeBodies) > 0 {
		// Only disk resizes are blocked here. Other pending reboot-required changes
		// still follow the "applied, but manual reboot required later" path.
		updateDiags = append(updateDiags, rebootAfterUpdateDisabledError("resize disks")...)
		updateDiags = append(updateDiags, vmRead(ctx, d, m)...)

		return updateDiags
	} else {
		rebootRequired = false
	}

	// Finalize power state
	updateDiags = append(updateDiags, vmFinalizePowerState(
		ctx,
		vmAPI,
		d,
		template,
		started,
		!template && rebootRequired,
		power,
		d.HasChange(mkStarted),
	)...)
	if updateDiags.HasError() {
		return updateDiags
	}

	updateDiags = append(updateDiags, vmRead(ctx, d, m)...)

	return updateDiags
}

type vmDiskLocationAndSizeChanges struct {
	moveBodies               []*vms.MoveDiskRequestBody
	resizeBodies             []*vms.ResizeDiskRequestBody
	shutdownForDisksRequired bool
}

func vmPlanDiskLocationAndSizeChanges(
	ctx context.Context,
	vmAPI *vms.Client,
	d *schema.ResourceData,
) (*vmDiskLocationAndSizeChanges, diag.Diagnostics) {
	vmID, err := strconv.Atoi(d.Id())
	if err != nil {
		return nil, diag.FromErr(err)
	}

	changes := &vmDiskLocationAndSizeChanges{}

	diskOldEntries := map[string]*vms.CustomStorageDevice{}
	diskNewEntries := map[string]*vms.CustomStorageDevice{}

	// Determine if any of the disks are changing location and/or size.
	//nolint: nestif
	if d.HasChange(disk.MkDisk) {
		diskOld, diskNew := d.GetChange(disk.MkDisk)

		resource := VM()

		var err error

		diskOldEntries, err = disk.GetDiskDeviceObjects(
			d,
			resource,
			diskOld.([]any),
		)
		if err != nil {
			return nil, diag.FromErr(err)
		}

		diskNewEntries, err = disk.GetDiskDeviceObjects(
			d,
			resource,
			diskNew.([]any),
		)
		if err != nil {
			return nil, diag.FromErr(err)
		}
	}

	// Add efidisk if it has changes (checked independently of regular disks).
	if d.HasChange(mkEFIDisk) {
		diskOld, diskNew := d.GetChange(mkEFIDisk)

		oldEfiDisk, e := vmGetEfiDiskAsStorageDevice(d, diskOld.([]any))
		if e != nil {
			return nil, diag.FromErr(e)
		}

		newEfiDisk, e := vmGetEfiDiskAsStorageDevice(d, diskNew.([]any))
		if e != nil {
			return nil, diag.FromErr(e)
		}

		// The old EFI disk entry uses the allocation syntax (e.g. "local-lvm:1")
		// from Terraform state, but the move logic needs the actual file volume
		// (e.g. "local-lvm:vm-100-disk-0") to verify ownership. Fetch the real
		// value from the current VM config.
		if oldEfiDisk != nil {
			vmConfig, e := vmAPI.GetVM(ctx)
			if e != nil {
				return nil, diag.FromErr(e)
			}

			if vmConfig.EFIDisk != nil {
				oldEfiDisk.FileVolume = vmConfig.EFIDisk.FileVolume
			}

			diskOldEntries["efidisk0"] = oldEfiDisk
		}

		if newEfiDisk != nil {
			diskNewEntries["efidisk0"] = newEfiDisk
		}

		if oldEfiDisk != nil && newEfiDisk != nil &&
			oldEfiDisk.Size != nil && newEfiDisk.Size != nil &&
			*oldEfiDisk.Size != *newEfiDisk.Size {
			return nil, diag.Errorf(
				"resizing of efidisk is not supported.",
			)
		}
	}

	// Add tpm state if it has changes (checked independently of regular disks).
	if d.HasChange(mkTPMState) {
		diskOld, diskNew := d.GetChange(mkTPMState)

		oldTPMState := vmGetTPMStateAsStorageDevice(d, diskOld.([]any))
		newTPMState := vmGetTPMStateAsStorageDevice(d, diskNew.([]any))

		// Same as EFI disk above: use the real file volume from the current VM
		// config so that the ownership check works correctly.
		if oldTPMState != nil {
			vmConfig, e := vmAPI.GetVM(ctx)
			if e != nil {
				return nil, diag.FromErr(e)
			}

			if vmConfig.TPMState != nil {
				oldTPMState.FileVolume = vmConfig.TPMState.FileVolume
			}

			diskOldEntries["tpmstate0"] = oldTPMState
		}

		if newTPMState != nil {
			diskNewEntries["tpmstate0"] = newTPMState
		}

		if oldTPMState != nil && newTPMState != nil &&
			oldTPMState.Size != nil && newTPMState.Size != nil &&
			*oldTPMState.Size != *newTPMState.Size {
			return nil, diag.Errorf(
				"resizing of tpm state is not supported.",
			)
		}
	}

	// The config update already attached the volume of a repointed disk: it is neither moved nor resized as the old one.
	repointed := map[string]bool{}

	for oldIface, oldDisk := range diskOldEntries {
		// Skip deleted disks - they are handled earlier in vmUpdate
		if _, present := diskNewEntries[oldIface]; !present {
			continue
		}

		if disk.PathInDatastoreChanged(d, oldIface, oldDisk) {
			repointed[oldIface] = true
			continue
		}

		if *oldDisk.DatastoreID != *diskNewEntries[oldIface].DatastoreID {
			owned, err := vmAPI.OwnsDisk(ctx, oldDisk)
			if err != nil {
				return nil, diag.FromErr(err)
			}

			if owned {
				deleteOriginalDisk := types.CustomBool(true)

				changes.moveBodies = append(
					changes.moveBodies,
					&vms.MoveDiskRequestBody{
						DeleteOriginalDisk: &deleteOriginalDisk,
						Disk:               oldIface,
						TargetStorage:      *diskNewEntries[oldIface].DatastoreID,
					},
				)

				if vmDiskMoveRequiresShutdown(oldIface, oldDisk, diskNewEntries[oldIface]) {
					changes.shutdownForDisksRequired = true
				}
			} else {
				return nil, diag.Errorf(
					"Cannot move %s:%s to datastore %s in VM %d configuration, it is not owned by this VM!",
					*oldDisk.DatastoreID,
					*oldDisk.PathInDatastore(),
					*diskNewEntries[oldIface].DatastoreID,
					vmID,
				)
			}
		}

		if oldDisk.Size != nil && diskNewEntries[oldIface].Size != nil &&
			*oldDisk.Size != *diskNewEntries[oldIface].Size {
			if *oldDisk.Size < *diskNewEntries[oldIface].Size {
				owned, err := vmAPI.OwnsDisk(ctx, oldDisk)
				if err != nil {
					return nil, diag.FromErr(err)
				}

				if owned {
					changes.resizeBodies = append(
						changes.resizeBodies,
						&vms.ResizeDiskRequestBody{
							Disk: oldIface,
							Size: *diskNewEntries[oldIface].Size,
						},
					)
				} else {
					return nil, diag.Errorf(
						"Cannot resize %s:%s in VM %d, it is not owned by this VM!",
						*oldDisk.DatastoreID,
						*oldDisk.PathInDatastore(),
						vmID,
					)
				}
			} else {
				return nil, diag.Errorf(
					"Cannot shrink %s:%s in VM %d, it is not supported!",
					*oldDisk.DatastoreID,
					*oldDisk.PathInDatastore(),
					vmID,
				)
			}
		}
	}

	if len(changes.moveBodies) > 0 && !changes.shutdownForDisksRequired {
		pending, err := vmAPI.GetVMPendingConfig(ctx)
		if err != nil {
			return nil, diag.FromErr(err)
		}

		// move_disk leaves a pending change of the moved disk in place, still pointing at the source volume it deletes.
		// Stopping the VM applies the pending change first.
		for _, moveBody := range changes.moveBodies {
			if vmHasPendingChange(pending, moveBody.Disk) {
				changes.shutdownForDisksRequired = true
				break
			}
		}
	}

	if len(diskOldEntries) > 0 || len(diskNewEntries) > 0 {
		vmConfig, err := vmAPI.GetVM(ctx)
		if err != nil {
			return nil, diag.FromErr(err)
		}

		for newIface, newDisk := range diskNewEntries {
			if _, present := diskOldEntries[newIface]; !present || repointed[newIface] {
				currentDisk := vmConfig.StorageDevices[newIface]
				if currentDisk != nil && currentDisk.Size != nil && newDisk.Size != nil {
					if currentDisk.Size.InMegabytes() < newDisk.Size.InMegabytes() {
						owned, err := vmAPI.OwnsDisk(ctx, currentDisk)
						if err != nil {
							return nil, diag.FromErr(err)
						}

						if owned {
							changes.resizeBodies = append(
								changes.resizeBodies,
								&vms.ResizeDiskRequestBody{
									Disk: newIface,
									Size: *newDisk.Size,
								},
							)
						}
					}
				}
			}
		}
	}

	return changes, nil
}

// vmDiskMoveRequiresShutdown reports whether moving the disk on iface to another datastore needs a stopped VM.
// PVE moves the disks of a running VM with drive-mirror, but refuses to move the TPM state while the VM runs.
// A disk whose other options change in the same apply keeps the offline path: on a running VM PVE can store those
// options as a pending change that still references the source volume, which the move then deletes.
func vmDiskMoveRequiresShutdown(iface string, oldDisk, newDisk *vms.CustomStorageDevice) bool {
	switch iface {
	case "tpmstate0":
		return true
	case "efidisk0":
		// Other EFI disk changes are not sent while its datastore changes, see vmUpdate.
		return false
	default:
		return !disk.OnlyLocationOrSizeChanged(oldDisk, newDisk)
	}
}

// vmHasPendingChange reports whether PVE holds a pending change or a pending delete for the given config key.
func vmHasPendingChange(pending []vms.PendingConfigItem, key string) bool {
	for _, item := range pending {
		if item.Key == key && (item.Pending != nil || (item.Delete != nil && *item.Delete != 0)) {
			return true
		}
	}

	return false
}

// vmLiveDiskMoveRefused reports whether PVE refused to mirror the disk of a running VM to the target storage.
// PVE opens the mirror target with the aio setting of the source drive, and rejects io_uring on storages where it is
// known to hang (LVM, CIFS, krbd). The same move is allowed once the VM is stopped.
func vmLiveDiskMoveRefused(err error) bool {
	return err != nil && strings.Contains(err.Error(), "known to cause issues with aio=io_uring")
}

// vmUpdateDiskLocation moves disks between datastores.
// The caller must ensure the VM is stopped when shutdownForDisksRequired is set. Otherwise the disks of a running VM
// are moved live, and powerOff is called to retry offline a move that PVE only allows on a stopped VM.
func vmUpdateDiskLocation(
	ctx context.Context,
	vmAPI *vms.Client,
	changes *vmDiskLocationAndSizeChanges,
	powerOff func() diag.Diagnostics,
) diag.Diagnostics {
	if changes == nil || len(changes.moveBodies) == 0 {
		return nil
	}

	var diags diag.Diagnostics

	for _, reqBody := range changes.moveBodies {
		result := vmAPI.MoveVMDisk(ctx, reqBody)

		if !changes.shutdownForDisksRequired && vmLiveDiskMoveRefused(result.Err()) {
			tflog.Info(ctx, fmt.Sprintf("Live move of %s was refused, moving it with the VM stopped", reqBody.Disk))

			diags = append(diags, powerOff()...)
			if diags.HasError() {
				return diags
			}

			changes.shutdownForDisksRequired = true
			result = vmAPI.MoveVMDisk(ctx, reqBody)
		}

		diags = append(diags, sdkresource.TaskResultDiags(result, "VM disk move")...)
		if diags.HasError() {
			return diags
		}
	}

	return diags
}

// vmUpdateDiskSize resizes disks that have grown.
func vmUpdateDiskSize(
	ctx context.Context,
	vmAPI *vms.Client,
	changes *vmDiskLocationAndSizeChanges,
) diag.Diagnostics {
	if changes == nil {
		return nil
	}

	var diags diag.Diagnostics

	for _, reqBody := range changes.resizeBodies {
		diags = append(diags, sdkresource.TaskResultDiags(vmAPI.ResizeVMDisk(ctx, reqBody), "VM disk resize")...)
		if diags.HasError() {
			return diags
		}
	}

	return diags
}

// vmRefreshPendingDiskConfig re-sends the disk specification for resized disks via PUT /config.
// This updates any pending changes with the correct post-resize volume size, preventing a
// subsequent reboot from reverting the resize.
func vmRefreshPendingDiskConfig(
	ctx context.Context,
	vmAPI *vms.Client,
	changes *vmDiskLocationAndSizeChanges,
	originalBody *vms.UpdateRequestBody,
) diag.Diagnostics {
	if changes == nil || originalBody == nil {
		return nil
	}

	resizedDisks := make(map[string]struct{}, len(changes.resizeBodies))
	for _, r := range changes.resizeBodies {
		resizedDisks[r.Disk] = struct{}{}
	}

	refreshBody := &vms.UpdateRequestBody{}

	for iface, device := range originalBody.CustomStorageDevices {
		if _, resized := resizedDisks[iface]; resized && device != nil {
			refreshBody.AddCustomStorageDevice(iface, *device)
		}
	}

	if len(refreshBody.CustomStorageDevices) == 0 {
		return nil
	}

	if err := vmAPI.UpdateVM(ctx, refreshBody); err != nil {
		return diag.FromErr(err)
	}

	return nil
}

func vmDelete(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	timeout := d.Get(mkTimeoutStopVM).(int)
	shutdownTimeout := d.Get(mkTimeoutShutdownVM).(int)

	if shutdownTimeout > timeout {
		timeout = shutdownTimeout
	}

	// reset the default timeout for the delete operation
	ctx = context.WithoutCancel(ctx)

	ctx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second+shutdownForceStopGrace)
	defer cancel()

	config := m.(proxmoxtf.ProviderConfiguration)

	client, err := config.GetClient()
	if err != nil {
		return diag.FromErr(err)
	}

	nodeName := d.Get(mkNodeName).(string)

	vmID, err := strconv.Atoi(d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	// Delete can run without a refresh — after a failed apply, or with -refresh=false — so the node in
	// state may be stale. Resolve it as the read does, or the delete hits a node the VM has left.
	vmNodeName, nodeErr := client.Cluster().GetVMNodeName(ctx, vmID)
	if nodeErr != nil && !errors.Is(nodeErr, cluster.ErrVMDoesNotExist) {
		return diag.FromErr(nodeErr)
	}

	if vmNodeName != nil {
		nodeName = *vmNodeName
	}

	vmAPI := client.Node(nodeName).VM(vmID)

	// Stop or shut down the virtual machine before deleting it.
	status, err := vmAPI.GetVMStatus(ctx)
	if err != nil {
		return diag.FromErr(err)
	}

	stop := d.Get(mkStopOnDestroy).(bool)

	//nolint: nestif
	if status.Status != "stopped" {
		if stop {
			if e := vmStop(ctx, vmAPI, d); e != nil {
				return e
			}
		} else {
			gracefulShutdown, diags := canGracefullyShutdown(ctx, vmAPI)
			if diags.HasError() {
				return diags
			}

			// a guest without the agent can still answer ACPI; stop_on_destroy is the way out when it does not
			if gracefulShutdown {
				diags = vmShutdown(ctx, vmAPI, d)
			} else {
				diags = vmStop(ctx, vmAPI, d)
			}

			if diags.HasError() {
				return diags
			}
		}
	}

	purge := d.Get(mkPurgeOnDestroy).(bool)
	deleteUnreferencedDisks := d.Get(mkDeleteUnreferencedDisksOnDestroy).(bool)

	deleteResult := vmAPI.DeleteVM(ctx, purge, deleteUnreferencedDisks)
	if errors.Is(deleteResult.Err(), api.ErrResourceDoesNotExist) {
		d.SetId("")
		return nil
	}

	diags := sdkresource.TaskResultDiags(deleteResult, "VM delete")
	if diags.HasError() {
		return diags
	}

	// Wait for the state to become unavailable as that clearly indicates the destruction of the VM.
	err = vmAPI.WaitForVMStatus(ctx, "")
	if err == nil {
		return diag.Errorf("failed to delete VM \"%d\"", vmID)
	}

	d.SetId("")

	return diags
}

// getDiskDatastores returns a list of the used datastores in a VM.
func getDiskDatastores(vm *vms.GetResponseData) []string {
	datastoresSet := map[string]int{}

	for _, diskInfo := range vm.StorageDevices {
		// Ignore empty storage devices and storage devices (like ide) which may not have any media mounted
		if diskInfo == nil || diskInfo.FileVolume == "none" {
			continue
		}

		fileIDParts := strings.Split(diskInfo.FileVolume, ":")
		datastoresSet[fileIDParts[0]] = 1
	}

	if vm.EFIDisk != nil {
		fileIDParts := strings.Split(vm.EFIDisk.FileVolume, ":")
		datastoresSet[fileIDParts[0]] = 1
	}

	if vm.TPMState != nil {
		fileIDParts := strings.Split(vm.TPMState.FileVolume, ":")
		datastoresSet[fileIDParts[0]] = 1
	}

	datastores := make([]string, 0, len(datastoresSet))
	for datastore := range datastoresSet {
		datastores = append(datastores, datastore)
	}

	return datastores
}

func getNUMAInfo(resp *vms.GetResponseData, _ *schema.ResourceData) map[string]*vms.CustomNUMADevice {
	numaDevices := map[string]*vms.CustomNUMADevice{}

	numaDevices["numa0"] = resp.NUMADevices0
	numaDevices["numa1"] = resp.NUMADevices1
	numaDevices["numa2"] = resp.NUMADevices2
	numaDevices["numa3"] = resp.NUMADevices3
	numaDevices["numa4"] = resp.NUMADevices4
	numaDevices["numa5"] = resp.NUMADevices5
	numaDevices["numa6"] = resp.NUMADevices6
	numaDevices["numa7"] = resp.NUMADevices7

	return numaDevices
}

func parseImportIDWithNodeName(id string) (string, string, error) {
	nodeName, id, found := strings.Cut(id, "/")

	if !found {
		return "", "", fmt.Errorf("unexpected format of ID (%s), expected node/id", id)
	}

	return nodeName, id, nil
}

func getAgentTimeout(d *schema.ResourceData) (time.Duration, error) {
	resource := VM()

	agentBlock, err := structure.GetSchemaBlock(
		resource,
		d,
		[]string{mkAgent},
		0,
		true,
	)
	if err != nil {
		return 0, fmt.Errorf("failed to get agent block: %w", err)
	}

	agentTimeout, err := time.ParseDuration(
		agentBlock[mkAgentTimeout].(string),
	)
	if err != nil {
		return 0, fmt.Errorf("failed to parse agent timeout: %w", err)
	}

	return agentTimeout, nil
}

func getAgentWaitForIPConfig(d *schema.ResourceData) *vms.WaitForIPConfig {
	resource := VM()

	agentBlock, err := structure.GetSchemaBlock(
		resource,
		d,
		[]string{mkAgent},
		0,
		true,
	)
	if err != nil {
		return nil
	}

	waitForIPList, ok := agentBlock[mkAgentWaitForIP].([]any)
	if !ok || len(waitForIPList) == 0 || waitForIPList[0] == nil {
		return nil
	}

	waitForIPBlock := waitForIPList[0].(map[string]any)

	return agentWaitForIPConfigFromBlock(waitForIPBlock)
}

// agentWaitForIPConfigFromBlock translates a wait_for_ip block into a WaitForIPConfig.
// disabled=true disables the agent IP wait entirely (Skip); an empty config waits for any address.
// The switch defaults to false (do not skip) so that state written before the switch existed —
// where the key reads back as its zero value — keeps querying the agent (see #2928).
func agentWaitForIPConfigFromBlock(block map[string]any) *vms.WaitForIPConfig {
	if getBoolFromBlock(block, mkAgentWaitForIPDisabled) {
		return &vms.WaitForIPConfig{Skip: true}
	}

	return &vms.WaitForIPConfig{
		IPv4:   getBoolFromBlock(block, mkAgentWaitForIPIPv4),
		IPv6:   getBoolFromBlock(block, mkAgentWaitForIPIPv6),
		Filter: WaitForIPFilterFromBlock(block),
	}
}

func findPoolForVM(ctx context.Context, poolsAPI *pools.Client, vmID int) (string, error) {
	poolsList, err := poolsAPI.ListPools(ctx)
	if err != nil {
		return "", err
	}

	needle := fmt.Sprintf("qemu/%d", vmID)

	for _, p := range poolsList {
		full, err := poolsAPI.GetPool(ctx, p.ID)
		if err != nil {
			// If a pool is not found, it might have been deleted between API calls.
			// It's safe to skip it. For other errors, we should fail.
			if errors.Is(err, api.ErrResourceDoesNotExist) {
				tflog.Debug(ctx, fmt.Sprintf("Pool %s not found, skipping.", p.ID))
				continue
			}

			return "", fmt.Errorf("failed to get details for pool %q: %w", p.ID, err)
		}

		if full == nil {
			continue
		}

		for _, m := range full.Members {
			if m.ID == needle {
				return p.ID, nil
			}
		}
	}

	return "", nil
}

// migrateVM migrates a VM to a new node, handling HA-managed VMs appropriately.
// For running HA-managed VMs, it uses the HA migrate endpoint which properly sequences the migration.
// For stopped HA-managed VMs, it temporarily removes from HA, migrates, then re-adds to HA
// because Proxmox HA migration for stopped VMs only sets a preference without actually moving.
func migrateVM(ctx context.Context, client proxmox.Client, vmID int, sourceNode, targetNode string) diag.Diagnostics {
	vmAPI := client.Node(sourceNode).VM(vmID)

	migrationState, err := vmGetMigrationState(ctx, client, vmAPI, vmID)
	if err != nil {
		return diag.FromErr(err)
	}

	// for running HA-managed VMs, use HA migration
	if migrationState.isRunning && migrationState.isHAManaged {
		return diag.FromErr(migrateHAVM(ctx, client, vmID, migrationState.haResourceID, targetNode))
	}

	// for stopped HA-managed VMs, temporarily remove from HA to allow standard migration
	// (Proxmox intercepts standard migrate for HA VMs and only sets a preference)
	if !migrationState.isRunning && migrationState.isHAManaged {
		return migrateStoppedHAVM(ctx, client, vmID, migrationState.haResourceID, sourceNode, targetNode)
	}

	// for non-HA VMs (running or stopped), use standard migration
	return migrateNonHAVM(ctx, client, vmID, sourceNode, targetNode)
}

// migrateHAVM migrates an HA-managed VM using the HA resource migrate endpoint.
// In PVE 9.x, this initiates an asynchronous migration managed by the HA manager.
// The function polls until the VM is accessible on the target node.
func migrateHAVM(
	ctx context.Context,
	client proxmox.Client,
	vmID int,
	haResourceID types.HAResourceID,
	targetNode string,
) error {
	tflog.Info(ctx, "VM is HA-managed, using HA migration endpoint", map[string]any{
		"vm_id":       vmID,
		"target_node": targetNode,
	})

	resp, err := client.Cluster().HA().Resources().Migrate(ctx, haResourceID, targetNode)
	if err != nil {
		return fmt.Errorf("failed to initiate HA migration for VM %d: %w", vmID, err)
	}

	if resp != nil {
		tflog.Debug(ctx, "HA migration request accepted", map[string]any{
			"vm_id":          vmID,
			"requested_node": resp.RequestedNode,
		})
	}

	// poll until the VM is accessible on the target node
	// the HA manager handles the actual migration asynchronously
	err = waitForVMOnNode(ctx, client, vmID, targetNode)
	if err != nil {
		return fmt.Errorf("VM %d not accessible on target node %s after HA migration: %w", vmID, targetNode, err)
	}

	return nil
}

// migrateStoppedHAVM migrates a stopped HA-managed VM by temporarily removing it from HA.
// This is necessary because Proxmox HA migration for stopped VMs only sets a node preference
// without actually moving the VM configuration.
func migrateStoppedHAVM(
	ctx context.Context,
	client proxmox.Client,
	vmID int,
	haResourceID types.HAResourceID,
	sourceNode, targetNode string,
) diag.Diagnostics {
	tflog.Info(ctx, "migrating stopped HA-managed VM (temporarily removing from HA)", map[string]any{
		"vm_id":       vmID,
		"source_node": sourceNode,
		"target_node": targetNode,
	})

	haClient := client.Cluster().HA().Resources()

	// get current HA resource configuration to restore after migration
	haConfig, err := haClient.Get(ctx, haResourceID)
	if err != nil {
		return diag.FromErr(fmt.Errorf("failed to get HA resource config for VM %d: %w", vmID, err))
	}

	// remove from HA
	tflog.Debug(ctx, "removing VM from HA for migration", map[string]any{"vm_id": vmID})

	err = haClient.Delete(ctx, haResourceID)
	if err != nil {
		return diag.FromErr(fmt.Errorf("failed to remove VM %d from HA: %w", vmID, err))
	}

	// perform standard migration
	tflog.Debug(ctx, "performing standard migration", map[string]any{
		"vm_id":       vmID,
		"source_node": sourceNode,
		"target_node": targetNode,
	})

	migrateDiags := migrateNonHAVM(ctx, client, vmID, sourceNode, targetNode)
	if migrateDiags.HasError() {
		// try to re-add to HA even if migration failed
		if haErr := readdToHA(ctx, haClient, haResourceID, haConfig); haErr != nil {
			tflog.Warn(ctx, "failed to re-add VM to HA after migration failure", map[string]any{
				"vm_id": vmID,
				"error": haErr.Error(),
			})
		}

		return migrateDiags
	}

	// re-add to HA with the same configuration
	tflog.Debug(ctx, "re-adding VM to HA after migration", map[string]any{"vm_id": vmID})

	err = readdToHA(ctx, haClient, haResourceID, haConfig)
	if err != nil {
		migrateDiags = append(migrateDiags, diag.FromErr(fmt.Errorf("failed to re-add VM %d to HA after migration: %w", vmID, err))...)
		return migrateDiags
	}

	return migrateDiags
}

// readdToHA re-adds a VM to HA with the given configuration.
func readdToHA(
	ctx context.Context,
	haClient *haresources.Client,
	haResourceID types.HAResourceID,
	haConfig *haresources.HAResourceGetResponseData,
) error {
	createBody := &haresources.HAResourceCreateRequestBody{
		ID:                 haResourceID,
		HAResourceDataBase: haConfig.HAResourceDataBase,
	}

	return haClient.Create(ctx, createBody)
}

// migrateNonHAVM migrates a non-HA VM using the standard VM migrate endpoint.
func migrateNonHAVM(
	ctx context.Context,
	client proxmox.Client,
	vmID int,
	sourceNode, targetNode string,
) diag.Diagnostics {
	vmAPI := client.Node(sourceNode).VM(vmID)

	trueValue := types.CustomBool(true)
	migrateBody := &vms.MigrateRequestBody{
		TargetNode:      targetNode,
		WithLocalDisks:  &trueValue,
		OnlineMigration: &trueValue,
	}

	return sdkresource.TaskResultDiags(vmAPI.MigrateVM(ctx, migrateBody), "VM migrate")
}

// waitForVMOnNode polls until the VM is located on the specified node and unlocked.
// This uses the cluster resources API to find the VM's current location,
// and then checks that the VM is not locked (e.g., from migration).
// Maximum wait time is 5 minutes (150 attempts at 2-second intervals).
func waitForVMOnNode(ctx context.Context, client proxmox.Client, vmID int, targetNode string) error {
	const maxAttempts = 150 // 5 minutes max

	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	var lastNode *string

	onTargetNode := false

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for VM on node: %w", ctx.Err())
		case <-ticker.C:
			// use cluster resources API to find where the VM currently is
			currentNode, err := client.Cluster().GetVMNodeName(ctx, vmID)
			if err != nil {
				tflog.Debug(ctx, "failed to get VM location, retrying...", map[string]any{
					"vm_id":   vmID,
					"attempt": attempt,
					"error":   err.Error(),
				})

				continue
			}

			lastNode = currentNode

			if currentNode != nil && *currentNode == targetNode {
				onTargetNode = true

				// also check that VM is unlocked before returning
				vmAPI := client.Node(targetNode).VM(vmID)

				status, err := vmAPI.GetVMStatus(ctx)
				if err != nil {
					tflog.Debug(ctx, "failed to get VM status, retrying...", map[string]any{
						"vm_id":   vmID,
						"attempt": attempt,
						"error":   err.Error(),
					})

					continue
				}

				if status.Lock != nil && *status.Lock != "" {
					tflog.Debug(ctx, "VM on target node but still locked, waiting...", map[string]any{
						"vm_id":       vmID,
						"target_node": targetNode,
						"lock":        *status.Lock,
						"attempt":     attempt,
					})

					continue
				}

				tflog.Debug(ctx, "VM is now on target node and unlocked", map[string]any{
					"vm_id":       vmID,
					"target_node": targetNode,
					"attempts":    attempt,
				})

				return nil
			}

			tflog.Debug(ctx, "VM not yet on target node, waiting...", map[string]any{
				"vm_id":        vmID,
				"current_node": currentNode,
				"target_node":  targetNode,
				"attempt":      attempt,
			})
		}
	}

	lastNodeStr := "<unknown>"
	if lastNode != nil {
		lastNodeStr = *lastNode
	}

	if onTargetNode {
		return fmt.Errorf("VM %d on node %s but still locked after timeout", vmID, targetNode)
	}

	return fmt.Errorf("VM %d did not migrate to node %s within timeout (last seen on %s)", vmID, targetNode, lastNodeStr)
}
