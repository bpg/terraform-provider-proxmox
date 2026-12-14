/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package disk

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"

	"github.com/bpg/terraform-provider-proxmox/proxmox"
	"github.com/bpg/terraform-provider-proxmox/proxmox/api"
	"github.com/bpg/terraform-provider-proxmox/proxmox/helpers/ptr"
	"github.com/bpg/terraform-provider-proxmox/proxmox/nodes/vms"
	"github.com/bpg/terraform-provider-proxmox/proxmox/ssh"
	"github.com/bpg/terraform-provider-proxmox/proxmox/types"
	sdkresource "github.com/bpg/terraform-provider-proxmox/proxmoxtf/resource"
	"github.com/bpg/terraform-provider-proxmox/utils"
)

// GetDiskInfoWithFileID returns the disk information for a VM.
//
// Use only when you need to get the disk information with the file ID. Otherwise, use vmConfig.StorageDevices instead.
func GetDiskInfoWithFileID(resp *vms.GetResponseData, d *schema.ResourceData) vms.CustomStorageDevices {
	storageDevices := resp.StorageDevices

	currentDisk := d.Get(MkDisk)

	diskMap := utils.MapResourcesByAttribute(currentDisk.([]any), mkDiskInterface)

	for k, v := range storageDevices {
		if v != nil && diskMap[k] != nil {
			if disk, ok := diskMap[k].(map[string]any); ok {
				if fileID, ok := disk[mkDiskFileID].(string); ok && fileID != "" {
					v.FileID = &fileID
				}
			}

			if v.Size == nil {
				v.Size = new(types.DiskSize)
			}
		}
	}

	return storageDevices
}

// UpdateClone updates disks in a cloned VM.
func UpdateClone(
	ctx context.Context,
	planDisks vms.CustomStorageDevices,
	allDiskInfo vms.CustomStorageDevices,
	vmAPI *vms.Client,
) diag.Diagnostics {
	var diags diag.Diagnostics

	for diskInterface, planDisk := range planDisks {
		currentDisk := allDiskInfo[diskInterface]

		if currentDisk == nil {
			diskUpdateBody := &vms.UpdateRequestBody{}
			diskUpdateBody.AddCustomStorageDevice(diskInterface, *planDisk)

			if err := vmAPI.UpdateVM(ctx, diskUpdateBody); err != nil {
				diags = append(diags, diag.FromErr(fmt.Errorf("disk update fails: %w", err))...)
				return diags
			}

			continue
		}

		if planDisk.Size.InMegabytes() < currentDisk.Size.InMegabytes() {
			diags = append(diags, diag.FromErr(fmt.Errorf("disk resize failure: requested size (%s) is lower than current size (%s)",
				planDisk.Size.String(),
				currentDisk.Size.String(),
			))...)

			return diags
		}

		// update other disk parameters
		// we have to do it before moving the disk, because the disk volume and location may change
		if currentDisk.MergeWith(*planDisk) {
			diskUpdateBody := &vms.UpdateRequestBody{}
			diskUpdateBody.AddCustomStorageDevice(diskInterface, *currentDisk)

			if err := vmAPI.UpdateVM(ctx, diskUpdateBody); err != nil {
				diags = append(diags, diag.FromErr(fmt.Errorf("disk update fails: %w", err))...)
				return diags
			}
		}

		moveDisk := false

		if *planDisk.DatastoreID != "" {
			fileIDParts := strings.Split(currentDisk.FileVolume, ":")
			moveDisk = *planDisk.DatastoreID != fileIDParts[0]
		}

		if moveDisk {
			deleteOriginalDisk := types.CustomBool(true)

			diskMoveBody := &vms.MoveDiskRequestBody{
				DeleteOriginalDisk: &deleteOriginalDisk,
				Disk:               diskInterface,
				TargetStorage:      *planDisk.DatastoreID,
			}

			// Note: after disk move, the actual disk volume ID will be different: both datastore id *and*
			// path in datastore will change.
			diags = append(diags, sdkresource.TaskResultDiags(vmAPI.MoveVMDisk(ctx, diskMoveBody), "Disk move")...)
			if diags.HasError() {
				return diags
			}
		}

		if planDisk.Size.InMegabytes() > currentDisk.Size.InMegabytes() {
			diskResizeBody := &vms.ResizeDiskRequestBody{
				Disk: diskInterface,
				Size: *planDisk.Size,
			}

			diags = append(diags, sdkresource.TaskResultDiags(vmAPI.ResizeVMDisk(ctx, diskResizeBody), "Disk resize")...)
			if diags.HasError() {
				return diags
			}
		}
	}

	return diags
}

// DigitPrefix returns the prefix of a string that is not a digit.
func DigitPrefix(s string) string {
	for i, r := range s {
		if unicode.IsDigit(r) {
			return s[:i]
		}
	}

	return s
}

// GetDiskDeviceObjects returns a map of disk devices for a VM.
func GetDiskDeviceObjects(
	d *schema.ResourceData,
	_ *schema.Resource,
	disks []any,
) (vms.CustomStorageDevices, error) {
	var diskDevices []any

	if disks != nil {
		diskDevices = disks
	} else {
		diskDevices = d.Get(MkDisk).([]any)
	}

	diskDeviceObjects := vms.CustomStorageDevices{}

	for _, diskEntry := range diskDevices {
		// State from older versions may hold a nil entry for a disk PVE no longer reports.
		block, ok := diskEntry.(map[string]any)
		if !ok || block == nil {
			continue
		}

		diskDevice := &vms.CustomStorageDevice{}

		datastoreID, _ := block[mkDiskDatastoreID].(string)
		pathInDatastore := ""

		if untyped, hasPathInDatastore := block[mkDiskPathInDatastore]; hasPathInDatastore {
			pathInDatastore = untyped.(string)
		}

		aio := block[mkDiskAIO].(string)
		backup := types.CustomBool(block[mkDiskBackup].(bool))
		cache := block[mkDiskCache].(string)
		discard := block[mkDiskDiscard].(string)
		diskInterface, _ := block[mkDiskInterface].(string)
		fileFormat, _ := block[mkDiskFileFormat].(string)
		fileID, _ := block[mkDiskFileID].(string)
		importFrom, _ := block[mkDiskImportFrom].(string)
		ioThread := types.CustomBool(block[mkDiskIOThread].(bool))
		queues, _ := block[mkDiskQueues].(int)
		replicate := types.CustomBool(block[mkDiskReplicate].(bool))
		serial := block[mkDiskSerial].(string)
		size, _ := block[mkDiskSize].(int)
		ssd := types.CustomBool(block[mkDiskSSD].(bool))

		// get speed block directly from the current disk entry
		var speedBlock map[string]any

		if speedList, ok := block[mkDiskSpeed].([]any); ok && len(speedList) > 0 {
			if sb, ok := speedList[0].(map[string]any); ok {
				speedBlock = sb
			}
		}

		if pathInDatastore != "" {
			if datastoreID != "" {
				diskDevice.FileVolume = fmt.Sprintf("%s:%s", datastoreID, pathInDatastore)
			} else {
				// FileVolume is the absolute path in the host filesystem
				diskDevice.FileVolume = pathInDatastore
			}
		} else {
			diskDevice.FileVolume = newVolume(datastoreID, int64(size))
		}

		diskDevice.AIO = &aio
		diskDevice.Backup = &backup
		diskDevice.Cache = &cache
		diskDevice.DatastoreID = &datastoreID
		diskDevice.Discard = &discard
		diskDevice.FileID = &fileID
		diskDevice.ImportFrom = &importFrom
		diskDevice.Replicate = &replicate
		diskDevice.Serial = &serial
		diskDevice.Size = types.DiskSizeFromGigabytes(int64(size))

		if fileFormat != "" {
			diskDevice.Format = &fileFormat
		}

		if !strings.HasPrefix(diskInterface, "virtio") {
			diskDevice.SSD = &ssd
		}

		if !strings.HasPrefix(diskInterface, "sata") && !strings.HasPrefix(diskInterface, "ide") {
			diskDevice.IOThread = &ioThread
		}

		if queues > 0 {
			// PVE accepts the queues option for SCSI drives only, and applies it
			// only when scsi_hardware is virtio-scsi-single.
			if !strings.HasPrefix(diskInterface, "scsi") {
				return diskDeviceObjects, fmt.Errorf(
					"disk queues are only supported for SCSI disks, but disk interface was %s", diskInterface,
				)
			}

			diskDevice.Queues = &queues
		}

		if len(speedBlock) > 0 {
			iopsRead := speedBlock[mkDiskIopsRead].(int)
			iopsReadBurstable := speedBlock[mkDiskIopsReadBurstable].(int)
			iopsWrite := speedBlock[mkDiskIopsWrite].(int)
			iopsWriteBurstable := speedBlock[mkDiskIopsWriteBurstable].(int)
			speedLimitRead := speedBlock[mkDiskSpeedRead].(int)
			speedLimitReadBurstable := speedBlock[mkDiskSpeedReadBurstable].(int)
			speedLimitWrite := speedBlock[mkDiskSpeedWrite].(int)
			speedLimitWriteBurstable := speedBlock[mkDiskSpeedWriteBurstable].(int)

			if iopsRead > 0 {
				diskDevice.IopsRead = &iopsRead
			}

			if iopsReadBurstable > 0 {
				diskDevice.MaxIopsRead = &iopsReadBurstable
			}

			if iopsWrite > 0 {
				diskDevice.IopsWrite = &iopsWrite
			}

			if iopsWriteBurstable > 0 {
				diskDevice.MaxIopsWrite = &iopsWriteBurstable
			}

			if speedLimitRead > 0 {
				diskDevice.MaxReadSpeedMbps = &speedLimitRead
			}

			if speedLimitReadBurstable > 0 {
				diskDevice.BurstableReadSpeedMbps = &speedLimitReadBurstable
			}

			if speedLimitWrite > 0 {
				diskDevice.MaxWriteSpeedMbps = &speedLimitWrite
			}

			if speedLimitWriteBurstable > 0 {
				diskDevice.BurstableWriteSpeedMbps = &speedLimitWriteBurstable
			}
		}

		if !slices.Contains(vms.StorageInterfaces, DigitPrefix(diskInterface)) {
			errorMsg := fmt.Sprintf(
				"Defined disk interface not supported. Interface was %s, but only %v are supported",
				diskInterface, vms.StorageInterfaces,
			)

			return diskDeviceObjects, errors.New(errorMsg)
		}

		diskDeviceObjects[diskInterface] = diskDevice
	}

	return diskDeviceObjects, nil
}

// CreateCustomDisks creates custom disks for a VM.
func CreateCustomDisks(
	ctx context.Context,
	client proxmox.Client,
	nodeName string,
	vmID int,
	storageDevices vms.CustomStorageDevices,
) diag.Diagnostics {
	var diags diag.Diagnostics

	for iface, disk := range storageDevices {
		if disk != nil && disk.FileID != nil && *disk.FileID != "" {
			// only custom disks with defined file ID
			diags = append(diags, createCustomDisk(ctx, client, nodeName, vmID, iface, *disk)...)
			if diags.HasError() {
				return diags
			}
		}
	}

	return diags
}

func createCustomDisk(
	ctx context.Context,
	client proxmox.Client,
	nodeName string,
	vmID int,
	iface string,
	disk vms.CustomStorageDevice,
) diag.Diagnostics {
	// use "old default" specifically here.
	fileFormat := "qcow2"
	if disk.Format != nil && *disk.Format != "" {
		fileFormat = *disk.Format
	}

	//nolint:lll
	commands := []string{
		`set -e`,
		ssh.TrySudo,
		`file_id=` + ssh.ShellQuote(*disk.FileID),
		`file_format=` + ssh.ShellQuote(fileFormat),
		`datastore_id_target=` + ssh.ShellQuote(*disk.DatastoreID),
		fmt.Sprintf(`vm_id=%d`, vmID),
		`disk_options=` + ssh.ShellQuote(disk.EncodeOptions()),
		`disk_interface=` + ssh.ShellQuote(iface),
		`source_image=$(try_sudo /usr/sbin/pvesm path "$file_id")`,
		`imported_disk=$(try_sudo /usr/sbin/qm disk import "$vm_id" "$source_image" "$datastore_id_target" -format "$file_format" | grep unused0 | cut -d : -f 3 | cut -d \' -f 1)`,
		`disk_id="${datastore_id_target}:${imported_disk},${disk_options}"`,
		`try_sudo /usr/sbin/qm set "$vm_id" "-${disk_interface}" "$disk_id"`,
	}

	out, err := client.SSH().ExecuteNodeCommands(ctx, nodeName, commands)
	if err != nil {
		if matches, e := regexp.Match(`pvesm: .* not found`, out); e == nil && matches {
			err = ssh.NewErrUserHasNoPermission(client.SSH().Username())
		}

		return diag.FromErr(fmt.Errorf("creating custom disk: %w", err))
	}

	tflog.Debug(ctx, "vmCreateCustomDisks: commands", map[string]any{
		"output": string(out),
	})

	result := client.Node(nodeName).VM(vmID).ResizeVMDisk(ctx, &vms.ResizeDiskRequestBody{
		Disk: iface,
		Size: *disk.Size,
	})

	return sdkresource.TaskResultDiags(result, "Disk resize")
}

// Read reads the disk configuration of a VM.
func Read(
	ctx context.Context,
	d *schema.ResourceData,
	diskObjects vms.CustomStorageDevices,
	vmID int,
	client proxmox.Client,
	nodeName string,
	isClone bool,
) diag.Diagnostics {
	currentDiskList := d.Get(MkDisk).([]any)
	diskMap := map[string]any{}

	var diags diag.Diagnostics

	for di, dd := range diskObjects {
		if dd == nil || dd.FileVolume == "none" {
			continue
		}

		if dd.IsCloudInitDrive(vmID) {
			continue
		}

		// skip CDROM devices — they are managed by the cdrom block, not the disk block
		if dd.Media != nil && *dd.Media == "cdrom" {
			continue
		}

		disk := map[string]any{}

		datastoreID, pathInDatastore, hasDatastoreID := strings.Cut(dd.FileVolume, ":")
		if !hasDatastoreID {
			// when no ':' separator is found, 'Cut' places the whole string to 'datastoreID',
			// we want it in 'pathInDatastore' (it is absolute filesystem path)
			pathInDatastore = datastoreID
			datastoreID = ""
		}

		disk[mkDiskDatastoreID] = datastoreID
		disk[mkDiskPathInDatastore] = pathInDatastore

		if dd.Format == nil {
			if f, ok := InferFormatFromVolume(pathInDatastore); ok && datastoreID != "" {
				// the storage API needs VM.Config.Disk on the owner VM, which a read-only token doesn't have
				disk[mkDiskFileFormat] = f
			} else if datastoreID != "" {
				// disk format may not be returned by config API if it is default for the storage, and that may be different
				// from the default qcow2, so we need to read it from the storage API to make sure we have the correct value
				volume, e := client.Node(nodeName).Storage(datastoreID).GetDatastoreFile(ctx, dd.FileVolume)

				switch {
				case errors.Is(e, api.ErrResourceDoesNotExist):
					// Underlying volume is gone (e.g. interrupted destroy left an orphan disk reference).
					// Skip the format lookup so plan/destroy can proceed instead of fataling.
					tflog.Warn(ctx, "disk volume not found in storage, skipping format lookup", map[string]any{
						"datastore": datastoreID,
						"volume":    dd.FileVolume,
					})
				case e != nil:
					diags = append(diags, diag.FromErr(e)...)
					continue
				default:
					disk[mkDiskFileFormat] = volume.FileFormat
				}
			}
		} else {
			disk[mkDiskFileFormat] = dd.Format
		}

		if dd.FileID != nil {
			disk[mkDiskFileID] = dd.FileID
		}

		// note that PVE does not return back the 'import-from' attribute for the disks that are imported,
		// but we'll keep it here for consistency. the actual value is set later down
		if dd.ImportFrom != nil {
			disk[mkDiskImportFrom] = dd.ImportFrom
		}

		disk[mkDiskInterface] = di
		disk[mkDiskSize] = dd.Size.InGigabytes()

		if dd.AIO != nil {
			disk[mkDiskAIO] = *dd.AIO
		} else {
			disk[mkDiskAIO] = dvDiskAIO
		}

		if dd.Backup != nil {
			disk[mkDiskBackup] = *dd.Backup
		} else {
			disk[mkDiskBackup] = true
		}

		if dd.IOThread != nil {
			disk[mkDiskIOThread] = *dd.IOThread
		} else {
			disk[mkDiskIOThread] = false
		}

		if dd.Queues != nil {
			disk[mkDiskQueues] = *dd.Queues
		} else {
			disk[mkDiskQueues] = 0
		}

		if dd.Replicate != nil {
			disk[mkDiskReplicate] = *dd.Replicate
		} else {
			disk[mkDiskReplicate] = true
		}

		if dd.Serial != nil {
			disk[mkDiskSerial] = *dd.Serial
		} else {
			disk[mkDiskSerial] = ""
		}

		if dd.SSD != nil {
			disk[mkDiskSSD] = *dd.SSD
		} else {
			disk[mkDiskSSD] = false
		}

		if dd.Discard != nil {
			disk[mkDiskDiscard] = *dd.Discard
		} else {
			disk[mkDiskDiscard] = dvDiskDiscard
		}

		if dd.Cache != nil {
			disk[mkDiskCache] = *dd.Cache
		} else {
			disk[mkDiskCache] = dvDiskCache
		}

		if dd.IopsRead != nil ||
			dd.MaxIopsRead != nil ||
			dd.IopsWrite != nil ||
			dd.MaxIopsWrite != nil ||
			dd.BurstableReadSpeedMbps != nil ||
			dd.BurstableWriteSpeedMbps != nil ||
			dd.MaxReadSpeedMbps != nil ||
			dd.MaxWriteSpeedMbps != nil {
			speed := map[string]any{}

			if dd.IopsRead != nil {
				speed[mkDiskIopsRead] = *dd.IopsRead
			} else {
				speed[mkDiskIopsRead] = 0
			}

			if dd.MaxIopsRead != nil {
				speed[mkDiskIopsReadBurstable] = *dd.MaxIopsRead
			} else {
				speed[mkDiskIopsReadBurstable] = 0
			}

			if dd.IopsWrite != nil {
				speed[mkDiskIopsWrite] = *dd.IopsWrite
			} else {
				speed[mkDiskIopsWrite] = 0
			}

			if dd.MaxIopsWrite != nil {
				speed[mkDiskIopsWriteBurstable] = *dd.MaxIopsWrite
			} else {
				speed[mkDiskIopsWriteBurstable] = 0
			}

			if dd.MaxReadSpeedMbps != nil {
				speed[mkDiskSpeedRead] = *dd.MaxReadSpeedMbps
			} else {
				speed[mkDiskSpeedRead] = 0
			}

			if dd.BurstableReadSpeedMbps != nil {
				speed[mkDiskSpeedReadBurstable] = *dd.BurstableReadSpeedMbps
			} else {
				speed[mkDiskSpeedReadBurstable] = 0
			}

			if dd.MaxWriteSpeedMbps != nil {
				speed[mkDiskSpeedWrite] = *dd.MaxWriteSpeedMbps
			} else {
				speed[mkDiskSpeedWrite] = 0
			}

			if dd.BurstableWriteSpeedMbps != nil {
				speed[mkDiskSpeedWriteBurstable] = *dd.BurstableWriteSpeedMbps
			} else {
				speed[mkDiskSpeedWriteBurstable] = 0
			}

			disk[mkDiskSpeed] = []any{speed}
		} else {
			disk[mkDiskSpeed] = []any{}
		}

		diskMap[di] = disk
	}

	if !isClone || len(currentDiskList) > 0 {
		var diskList []any

		if len(currentDiskList) > 0 {
			currentDiskMap := utils.MapResourcesByAttribute(currentDiskList, mkDiskInterface)
			// copy import_from and size from the current disk if it exists
			for k, v := range currentDiskMap {
				if disk, ok := v.(map[string]any); ok {
					if _, exists := diskMap[k]; exists {
						if importFrom, ok := disk[mkDiskImportFrom].(string); ok && importFrom != "" {
							diskMap[k].(map[string]any)[mkDiskImportFrom] = importFrom
						}
						// preserve size from state when API returns zero size (for disks with import_from or file_id)
						if currentSize, ok := disk[mkDiskSize].(int); ok && currentSize > 0 {
							if apiSize, ok := diskMap[k].(map[string]any)[mkDiskSize].(int64); ok && apiSize == 0 {
								diskMap[k].(map[string]any)[mkDiskSize] = currentSize
							}
						}
					}
				}
			}

			// Order by state, but only for disks PVE still reports: a missing one becomes an empty slot every update rejects.
			disks := slices.DeleteFunc(
				utils.ListResourcesAttributeValue(currentDiskList, mkDiskInterface),
				func(iface string) bool {
					_, exists := diskMap[iface]

					return !exists
				},
			)
			diskList = utils.OrderedListFromMapByKeyValues(diskMap, disks)
		} else {
			diskList = utils.OrderedListFromMap(diskMap)
		}

		err := d.Set(MkDisk, diskList)
		diags = append(diags, diag.FromErr(err)...)
	}

	return diags
}

// volumeMovesWithDisk reports whether the volume planned for the new disk iface is held by a disk leaving the VM in this
// update (an interface change). path_in_datastore is inherited by list position, so any other volume isn't iface's.
func volumeMovesWithDisk(
	iface string,
	disk *vms.CustomStorageDevice,
	planDisks vms.CustomStorageDevices,
	currentDisks vms.CustomStorageDevices,
) bool {
	if disk == nil || disk.FileVolume == "" {
		return false
	}

	for other, current := range currentDisks {
		if other != iface && current != nil && planDisks[other] == nil && current.FileVolume == disk.FileVolume {
			return true
		}
	}

	return false
}

// withNewVolume returns a copy of disk that asks PVE for a new volume instead of attaching the planned one.
func withNewVolume(disk *vms.CustomStorageDevice) *vms.CustomStorageDevice {
	if disk.DatastoreID == nil || *disk.DatastoreID == "" || disk.Size == nil {
		return disk
	}

	newDisk := *disk
	newDisk.FileVolume = newVolume(*disk.DatastoreID, disk.Size.InGigabytes())

	return &newDisk
}

// newVolume is the volume a disk asks PVE to allocate: `<datastore>:<size in GB>`.
func newVolume(datastoreID string, sizeGB int64) string {
	return fmt.Sprintf("%s:%d", datastoreID, sizeGB)
}

// pathInDatastoreConfigured reports whether the configuration sets path_in_datastore for the disk on
// iface. An unknown path counts as set.
func pathInDatastoreConfigured(config cty.Value, iface string) bool {
	_, configured := configuredPathInDatastore(config, iface)

	return configured
}

// PathInDatastoreChanged reports whether the configuration sets path_in_datastore for the disk on iface to another
// volume than oldDisk's, so the update attaches that volume in place of oldDisk's.
func PathInDatastoreChanged(d *schema.ResourceData, iface string, oldDisk *vms.CustomStorageDevice) bool {
	return pathInDatastoreChanged(d.GetRawConfig(), iface, oldDisk)
}

func pathInDatastoreChanged(config cty.Value, iface string, oldDisk *vms.CustomStorageDevice) bool {
	if oldDisk == nil {
		return false
	}

	path, configured := configuredPathInDatastore(config, iface)
	if !configured {
		return false
	}

	oldPath := oldDisk.PathInDatastore()

	return oldPath == nil || path != *oldPath
}

// configuredPathInDatastore returns the path_in_datastore the configuration sets for the disk on iface, and whether
// it sets one. An empty path counts as not set. An unknown path counts as set and is returned as an empty string.
func configuredPathInDatastore(config cty.Value, iface string) (string, bool) {
	if config.IsNull() || !config.IsKnown() || !config.Type().IsObjectType() || !config.Type().HasAttribute(MkDisk) {
		return "", false
	}

	disks := config.GetAttr(MkDisk)
	if disks.IsNull() || !disks.IsKnown() {
		return "", false
	}

	for _, block := range disks.AsValueSlice() {
		if block.IsNull() || !block.IsKnown() || !block.Type().HasAttribute(mkDiskInterface) {
			continue
		}

		diskInterface, _ := block.GetAttr(mkDiskInterface).Unmark()
		if !diskInterface.IsKnown() || diskInterface.IsNull() || diskInterface.AsString() != iface {
			continue
		}

		if !block.Type().HasAttribute(mkDiskPathInDatastore) {
			return "", false
		}

		path, _ := block.GetAttr(mkDiskPathInDatastore).Unmark()
		if path.IsNull() {
			return "", false
		}

		if !path.IsKnown() {
			return "", true
		}

		return path.AsString(), path.AsString() != ""
	}

	return "", false
}

// Update updates the disk configuration of a VM.
func Update(
	ctx context.Context,
	client proxmox.Client,
	nodeName string,
	vmID int,
	d *schema.ResourceData,
	planDisks vms.CustomStorageDevices,
	currentDisks vms.CustomStorageDevices,
	updateBody *vms.UpdateRequestBody,
) (bool, diag.Diagnostics) {
	var diags diag.Diagnostics

	rebootRequired := false

	if d.HasChange(MkDisk) {
		// Compare against the prior state, not the PVE config: both sides are built the same way, so an unchanged
		// disk is skipped and options the provider doesn't model are kept.
		oldList, _ := d.GetChange(MkDisk)

		oldDisks, err := GetDiskDeviceObjects(d, nil, oldList.([]any))
		if err != nil {
			oldDisks = vms.CustomStorageDevices{}
		}

		config := d.GetRawConfig()

		for iface, disk := range planDisks {
			var tmp *vms.CustomStorageDevice

			switch {
			case currentDisks[iface] == nil && disk != nil:
				if disk.FileID != nil && *disk.FileID != "" {
					// only disks with defined file ID are custom image disks that need to be created via import.
					diags = append(diags, createCustomDisk(ctx, client, nodeName, vmID, iface, *disk)...)
					if diags.HasError() {
						return false, diags
					}
				} else {
					// otherwise this is a blank disk that can be added directly via update API
					tmp = disk

					if !pathInDatastoreConfigured(config, iface) && !volumeMovesWithDisk(iface, disk, planDisks, currentDisks) {
						tmp = withNewVolume(disk)
					}
				}
			case currentDisks[iface] != nil:
				// A configured path_in_datastore that differs from the state attaches that volume in place of the
				// current one. PVE detaches the current volume without deleting it.
				volumeChanged := disk != nil && pathInDatastoreChanged(config, iface, oldDisks[iface])

				if !volumeChanged && oldDisks[iface].Equals(disk) {
					// Disk hasn't changed, skip update
					continue
				}

				// move_disk and resize apply this change. Re-sending the options of a running VM's disk can store them
				// as a pending change that still references the source volume, which the move deletes.
				if !volumeChanged && OnlyLocationOrSizeChanged(oldDisks[iface], disk) &&
					!ptr.Eq(oldDisks[iface].DatastoreID, disk.DatastoreID) {
					continue
				}
				// update existing disk
				tmp = currentDisks[iface]

				if volumeChanged {
					tmp.FileVolume = disk.FileVolume
				}

				// Never re-emit format= for an existing volume. UnmarshalJSON
				// derives Format from the file extension when PVE omits the
				// qualifier (which it does for normalised volumes), so leaving
				// it set would persist `format=qcow2` onto the stored config
				// and produce out-of-plan changes whenever this disk is routed
				// through the update path for any reason — see issue #2813.
				tmp.Format = nil
			default:
				// something went wrong
				diags = append(diags, diag.FromErr(fmt.Errorf("missing device %s", iface))...)
				return false, diags
			}

			if tmp == nil || disk == nil {
				continue
			}

			if !ptr.Eq(tmp.AIO, disk.AIO) {
				rebootRequired = true
				tmp.AIO = disk.AIO
			}

			// PVE applies a queues change as a pending change, it takes effect at the next power cycle.
			if !ptr.Eq(tmp.Queues, disk.Queues) {
				rebootRequired = true
			}

			// Never re-import existing disks - import_from is only for initial disk creation.
			// See https://github.com/bpg/terraform-provider-proxmox/issues/2385

			tmp.Backup = disk.Backup
			tmp.BurstableReadSpeedMbps = disk.BurstableReadSpeedMbps
			tmp.BurstableWriteSpeedMbps = disk.BurstableWriteSpeedMbps
			tmp.Cache = disk.Cache
			tmp.Discard = disk.Discard
			tmp.IOThread = disk.IOThread
			tmp.IopsRead = disk.IopsRead
			tmp.IopsWrite = disk.IopsWrite
			tmp.MaxIopsRead = disk.MaxIopsRead
			tmp.MaxIopsWrite = disk.MaxIopsWrite
			tmp.MaxReadSpeedMbps = disk.MaxReadSpeedMbps
			tmp.MaxWriteSpeedMbps = disk.MaxWriteSpeedMbps
			tmp.Queues = disk.Queues
			tmp.Replicate = disk.Replicate
			tmp.Serial = disk.Serial
			tmp.SSD = disk.SSD

			// Don't include size in config updates. Disk resizing is handled separately via the
			// resize API endpoint (vmUpdateDiskSize).
			tmp.Size = nil

			updateBody.AddCustomStorageDevice(iface, *tmp)
		}
	}

	return rebootRequired, diags
}

// OnlyLocationOrSizeChanged reports whether newDisk differs from oldDisk in nothing but its datastore and size,
// which are applied by the move_disk and resize APIs rather than a config update.
func OnlyLocationOrSizeChanged(oldDisk, newDisk *vms.CustomStorageDevice) bool {
	if oldDisk == nil || newDisk == nil {
		return false
	}

	o, n := *oldDisk, *newDisk
	o.DatastoreID, n.DatastoreID = nil, nil
	o.Size, n.Size = nil, nil

	return o.Equals(&n)
}

// InferFormatFromVolume derives a disk image's format from its path in the datastore
// without a storage API call. A file extension names the format; a name with no
// extension is a block-storage volume, which Proxmox always exposes as raw. The
// second value is false only when the extension is not a format this provider knows,
// so the caller can fall back to the storage API.
func InferFormatFromVolume(pathInDatastore string) (string, bool) {
	base := pathInDatastore
	if i := strings.LastIndex(base, "/"); i >= 0 {
		base = base[i+1:]
	}

	dot := strings.LastIndex(base, ".")
	if dot < 0 {
		return "raw", true
	}

	switch ext := strings.ToLower(base[dot+1:]); ext {
	case "raw", "qcow2", "vmdk":
		return ext, true
	default:
		return "", false
	}
}
