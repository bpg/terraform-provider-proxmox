/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package disk

import (
	"context"
	"reflect"
	"slices"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/stretchr/testify/require"

	"github.com/bpg/terraform-provider-proxmox/proxmox"
	"github.com/bpg/terraform-provider-proxmox/proxmox/nodes/vms"
	"github.com/bpg/terraform-provider-proxmox/proxmox/types"
)

// TestDiskOrderingDeterministic tests that disk ordering is deterministic
// and preserves the order from currentDiskList. This test addresses the issue where
// disk interfaces would randomly reorder on each terraform apply due to
// Go's non-deterministic map iteration.
func TestDiskOrderingDeterministic(t *testing.T) {
	t.Parallel()

	// Create test schema
	diskSchema := Schema()

	// Create resource data with multiple disks in a specific order that could be affected by map iteration
	currentDiskList := []any{
		map[string]any{
			mkDiskInterface:   "scsi1", // Intentionally put scsi1 first
			mkDiskDatastoreID: "local",
			mkDiskSize:        150,
			mkDiskSpeed:       []any{},
		},
		map[string]any{
			mkDiskInterface:   "scsi0", // Then scsi0 second
			mkDiskDatastoreID: "local",
			mkDiskSize:        50,
			mkDiskSpeed:       []any{},
		},
	}

	// Mock VM disk data from API that matches the currentDiskList
	// Set Format to avoid API calls in the Read function
	qcow2Format := "qcow2"
	diskDeviceObjects := vms.CustomStorageDevices{
		"scsi0": &vms.CustomStorageDevice{
			FileVolume: "local:50",
			Size:       types.DiskSizeFromGigabytes(50),
			Format:     &qcow2Format,
		},
		"scsi1": &vms.CustomStorageDevice{
			FileVolume: "local:150",
			Size:       types.DiskSizeFromGigabytes(150),
			Format:     &qcow2Format,
		},
	}

	// Run the ordering logic multiple times to ensure deterministic results
	const iterations = 10

	results := make([][]any, 0, iterations)

	for range iterations {
		// Create a new resource data for each iteration
		resourceData := schema.TestResourceDataRaw(t, diskSchema, map[string]any{
			MkDisk: currentDiskList,
		})

		// Call the Read function which contains our fixed ordering logic
		ctx := context.Background()
		vmID := 100 // Test VM ID

		var client proxmox.Client

		diags := Read(ctx, resourceData, diskDeviceObjects, vmID, client, "test-node", false)
		require.Empty(t, diags, "Read should not return any diagnostics")

		// Get the resulting disk list
		diskList := resourceData.Get(MkDisk).([]any)
		results = append(results, diskList)
	}

	// Verify all results are identical (deterministic ordering)
	expectedResult := results[0]
	for i, result := range results {
		require.True(t, reflect.DeepEqual(expectedResult, result),
			"Disk ordering should be deterministic across multiple calls. Iteration %d differs from first result", i)
	}

	// Verify the specific ordering - should preserve currentDiskList order: scsi1, then scsi0
	require.Len(t, expectedResult, 2, "Should have 2 disks")

	disk0 := expectedResult[0].(map[string]any)
	disk1 := expectedResult[1].(map[string]any)

	require.Equal(t, "scsi1", disk0[mkDiskInterface], "First disk should be scsi1 (as in currentDiskList)")
	require.Equal(t, 150, disk0[mkDiskSize], "First disk should have size 150")

	require.Equal(t, "scsi0", disk1[mkDiskInterface], "Second disk should be scsi0 (as in currentDiskList)")
	require.Equal(t, 50, disk1[mkDiskSize], "Second disk should have size 50")
}

// TestDiskOrderingVariousInterfaces tests deterministic ordering with various disk interfaces,
// ensuring the order from currentDiskList is preserved.
func TestDiskOrderingVariousInterfaces(t *testing.T) {
	t.Parallel()

	diskSchema := Schema()

	// Test with various interface types in random order
	currentDiskList := []any{
		map[string]any{
			mkDiskInterface:   "virtio2",
			mkDiskDatastoreID: "local",
			mkDiskSize:        30,
			mkDiskSpeed:       []any{},
		},
		map[string]any{
			mkDiskInterface:   "scsi0",
			mkDiskDatastoreID: "local",
			mkDiskSize:        10,
			mkDiskSpeed:       []any{},
		},
		map[string]any{
			mkDiskInterface:   "sata1",
			mkDiskDatastoreID: "local",
			mkDiskSize:        20,
			mkDiskSpeed:       []any{},
		},
		map[string]any{
			mkDiskInterface:   "virtio0",
			mkDiskDatastoreID: "local",
			mkDiskSize:        40,
			mkDiskSpeed:       []any{},
		},
	}

	qcow2Format := "qcow2"
	diskDeviceObjects := vms.CustomStorageDevices{
		"scsi0":   &vms.CustomStorageDevice{FileVolume: "local:10", Size: types.DiskSizeFromGigabytes(10), Format: &qcow2Format},
		"sata1":   &vms.CustomStorageDevice{FileVolume: "local:20", Size: types.DiskSizeFromGigabytes(20), Format: &qcow2Format},
		"virtio2": &vms.CustomStorageDevice{FileVolume: "local:30", Size: types.DiskSizeFromGigabytes(30), Format: &qcow2Format},
		"virtio0": &vms.CustomStorageDevice{FileVolume: "local:40", Size: types.DiskSizeFromGigabytes(40), Format: &qcow2Format},
	}

	// Test multiple iterations
	const iterations = 5

	results := make([][]any, 0, iterations)

	for range iterations {
		resourceData := schema.TestResourceDataRaw(t, diskSchema, map[string]any{
			MkDisk: currentDiskList,
		})

		ctx := context.Background()
		vmID := 100

		var client proxmox.Client

		diags := Read(ctx, resourceData, diskDeviceObjects, vmID, client, "test-node", false)
		require.Empty(t, diags)

		diskList := resourceData.Get(MkDisk).([]any)
		results = append(results, diskList)
	}

	// Verify deterministic ordering
	expectedResult := results[0]
	for i, result := range results {
		require.True(t, reflect.DeepEqual(expectedResult, result),
			"Disk ordering should be deterministic for various interfaces. Iteration %d differs", i)
	}

	// Verify ordering preserves currentDiskList order: virtio2, scsi0, sata1, virtio0
	require.Len(t, expectedResult, 4)

	expectedOrder := []string{"virtio2", "scsi0", "sata1", "virtio0"}
	for i, expectedInterface := range expectedOrder {
		disk := expectedResult[i].(map[string]any)
		require.Equal(t, expectedInterface, disk[mkDiskInterface],
			"Disk at position %d should be %s (as in currentDiskList)", i, expectedInterface)
	}
}

// TestDiskDevicesEqual tests the disk Equals method to ensure proper comparison.
func TestDiskDevicesEqual(t *testing.T) {
	t.Parallel()

	// Test nil cases — verifying nil receiver handling.
	var nilDisk *vms.CustomStorageDevice
	//noinspection GoDfaNilDereference
	require.False(t, nilDisk.Equals(nil))
	//noinspection GoDfaNilDereference
	require.False(t, nilDisk.Equals(&vms.CustomStorageDevice{}))
	require.False(t, (&vms.CustomStorageDevice{}).Equals(nil))

	// Create identical disks
	aio1 := "io_uring"
	aio2 := "io_uring"
	cache1 := "writeback"
	cache2 := "writeback"
	size1 := types.DiskSizeFromGigabytes(10)
	size2 := types.DiskSizeFromGigabytes(10)
	datastore1 := "local"
	datastore2 := "local"
	importFrom1 := "local:import/test.qcow2"
	importFrom2 := "local:import/test.qcow2"

	disk1 := &vms.CustomStorageDevice{
		AIO:         &aio1,
		Cache:       &cache1,
		Size:        size1,
		DatastoreID: &datastore1,
		ImportFrom:  &importFrom1,
	}

	disk2 := &vms.CustomStorageDevice{
		AIO:         &aio2,
		Cache:       &cache2,
		Size:        size2,
		DatastoreID: &datastore2,
		ImportFrom:  &importFrom2,
	}

	// Test identical disks
	require.True(t, disk1.Equals(disk2))

	// Test different AIO
	aio2Changed := "native"
	disk2Changed := &vms.CustomStorageDevice{
		AIO:         &aio2Changed,
		Cache:       &cache2,
		Size:        size2,
		DatastoreID: &datastore2,
	}
	require.False(t, disk1.Equals(disk2Changed))

	// Test different size
	size2Changed := types.DiskSizeFromGigabytes(20)
	disk2SizeChanged := &vms.CustomStorageDevice{
		AIO:         &aio2,
		Cache:       &cache2,
		Size:        size2Changed,
		DatastoreID: &datastore2,
	}
	require.False(t, disk1.Equals(disk2SizeChanged))

	// ImportFrom is excluded from Equals because PVE does not echo it back in
	// its config response. Two disks that differ only in ImportFrom (including
	// the common case where one side reflects the API and has nil) must be
	// treated as equal, otherwise unchanged imported disks get re-emitted on
	// every subsequent apply. See issue #2813.
	importFrom2Changed := "local:import/test2.qcow2"
	disk2ImportFromChanged := &vms.CustomStorageDevice{
		AIO:         &aio2,
		Cache:       &cache2,
		Size:        size2,
		ImportFrom:  &importFrom2Changed,
		DatastoreID: &datastore2,
	}
	require.True(t, disk1.Equals(disk2ImportFromChanged))

	disk2ImportFromNil := &vms.CustomStorageDevice{
		AIO:         &aio2,
		Cache:       &cache2,
		Size:        size2,
		DatastoreID: &datastore2,
	}
	require.True(t, disk1.Equals(disk2ImportFromNil))

	// Test different queues
	queues2Changed := 8
	disk2QueuesChanged := &vms.CustomStorageDevice{
		AIO:         &aio2,
		Cache:       &cache2,
		Size:        size2,
		DatastoreID: &datastore2,
		Queues:      &queues2Changed,
	}
	require.False(t, disk1.Equals(disk2QueuesChanged))
}

// TestDiskUpdateSkipsUnchangedDisks tests that the Update function only updates changed disks.
func TestDiskUpdateSkipsUnchangedDisks(t *testing.T) {
	t.Parallel()

	disk := func(iface string, size int, importFrom string) map[string]any {
		m := map[string]any{mkDiskInterface: iface, mkDiskDatastoreID: "local", mkDiskSize: size}
		if importFrom != "" {
			m[mkDiskImportFrom] = importFrom
		}

		return m
	}

	// GetChange reads prior state against the planned diff, so build both the way Terraform does on an update.
	prior := schema.TestResourceDataRaw(t, Schema(), map[string]any{
		MkDisk: []any{disk("scsi0", 10, "local:iso/disk.qcow2"), disk("scsi1", 5, "")},
	})
	prior.SetId("100")
	state := prior.State()

	sm := schema.InternalMap(Schema())

	diff, err := sm.Diff(context.Background(), state, terraform.NewResourceConfigRaw(map[string]any{
		MkDisk: []any{disk("scsi0", 10, "local:iso/disk.qcow2"), disk("scsi1", 20, "")},
	}), nil, nil, true)
	require.NoError(t, err)

	d, err := sm.Data(state, diff)
	require.NoError(t, err)

	planDisks, err := GetDiskDeviceObjects(d, nil, nil)
	require.NoError(t, err)

	currentDisks := vms.CustomStorageDevices{
		"scsi0": &vms.CustomStorageDevice{FileVolume: "local:100/vm-100-disk-0.qcow2", Size: types.DiskSizeFromGigabytes(10)},
		"scsi1": &vms.CustomStorageDevice{FileVolume: "local:100/vm-100-disk-1.qcow2", Size: types.DiskSizeFromGigabytes(5)},
	}

	updateBody := &vms.UpdateRequestBody{}

	_, diags := Update(context.Background(), nil, "test-node", 100, d, planDisks, currentDisks, updateBody)
	require.False(t, diags.HasError())

	// The update body should only contain scsi1, not scsi0
	// This prevents the "can't unplug bootdisk 'scsi0'" error
	require.Contains(t, updateBody.CustomStorageDevices, "scsi1", "Update body should contain the changed disk scsi1")
	require.NotContains(t, updateBody.CustomStorageDevices, "scsi0", "Update body should not contain the unchanged disk scsi0")
}

// TestDiskUpdateSkipsDatastoreOnlyChange verifies that a disk whose only change is its datastore is left to
// move_disk instead of being re-sent in the config update, while a move combined with an option change is still sent.
func TestDiskUpdateSkipsDatastoreOnlyChange(t *testing.T) {
	t.Parallel()

	disk := func(iface, datastoreID string, size int, cache string) map[string]any {
		return map[string]any{
			mkDiskInterface:   iface,
			mkDiskDatastoreID: datastoreID,
			mkDiskSize:        size,
			mkDiskCache:       cache,
		}
	}

	prior := schema.TestResourceDataRaw(t, Schema(), map[string]any{
		MkDisk: []any{
			disk("scsi0", "local-lvm", 10, "none"),
			disk("scsi1", "local-lvm", 10, "none"),
			disk("scsi2", "local-lvm", 10, "none"),
		},
	})
	prior.SetId("100")
	state := prior.State()

	sm := schema.InternalMap(Schema())

	diff, err := sm.Diff(context.Background(), state, terraform.NewResourceConfigRaw(map[string]any{
		MkDisk: []any{
			disk("scsi0", "tank", 10, "none"),
			disk("scsi1", "tank", 20, "none"),
			disk("scsi2", "tank", 10, "writeback"),
		},
	}), nil, nil, true)
	require.NoError(t, err)

	d, err := sm.Data(state, diff)
	require.NoError(t, err)

	planDisks, err := GetDiskDeviceObjects(d, nil, nil)
	require.NoError(t, err)

	currentDisks := vms.CustomStorageDevices{
		"scsi0": &vms.CustomStorageDevice{FileVolume: "local-lvm:vm-100-disk-0", Size: types.DiskSizeFromGigabytes(10)},
		"scsi1": &vms.CustomStorageDevice{FileVolume: "local-lvm:vm-100-disk-1", Size: types.DiskSizeFromGigabytes(10)},
		"scsi2": &vms.CustomStorageDevice{FileVolume: "local-lvm:vm-100-disk-2", Size: types.DiskSizeFromGigabytes(10)},
	}

	updateBody := &vms.UpdateRequestBody{}

	_, diags := Update(context.Background(), nil, "test-node", 100, d, planDisks, currentDisks, updateBody)
	require.False(t, diags.HasError())

	require.NotContains(t, updateBody.CustomStorageDevices, "scsi0", "datastore-only change is applied by move_disk")
	require.NotContains(t, updateBody.CustomStorageDevices, "scsi1", "datastore and size change is applied by move_disk and resize")
	require.Contains(t, updateBody.CustomStorageDevices, "scsi2", "option change must still be sent")
}

func TestOnlyLocationOrSizeChanged(t *testing.T) {
	t.Parallel()

	device := func(datastoreID string, sizeGB int64, cache string) *vms.CustomStorageDevice {
		return &vms.CustomStorageDevice{
			DatastoreID: &datastoreID,
			Size:        types.DiskSizeFromGigabytes(sizeGB),
			Cache:       &cache,
		}
	}

	require.True(t, OnlyLocationOrSizeChanged(device("a", 8, "none"), device("b", 8, "none")))
	require.True(t, OnlyLocationOrSizeChanged(device("a", 8, "none"), device("b", 16, "none")))
	require.True(t, OnlyLocationOrSizeChanged(device("a", 8, "none"), device("a", 8, "none")))
	require.False(t, OnlyLocationOrSizeChanged(device("a", 8, "none"), device("b", 8, "writeback")))
	require.False(t, OnlyLocationOrSizeChanged(nil, device("b", 8, "none")))
	require.False(t, OnlyLocationOrSizeChanged(device("a", 8, "none"), nil))
}

// TestImportFromDiskNotReimportedOnSizeChange tests issue #2385:
// when a disk with import_from is resized in Proxmox GUI, terraform should NOT
// attempt to re-import the disk (which would fail with "cannot shrink" error).
func TestImportFromDiskNotReimportedOnSizeChange(t *testing.T) {
	t.Parallel()

	diskSchema := Schema()

	// Terraform config has a disk with import_from and size=20GB
	resourceData := schema.TestResourceDataRaw(t, diskSchema, map[string]any{
		MkDisk: []any{
			map[string]any{
				mkDiskInterface:   "scsi0",
				mkDiskDatastoreID: "nfs-v3-tmp-01",
				mkDiskSize:        20,
				mkDiskImportFrom:  "nfs-v3-tmp-01:iso/ubuntu-22.04-cloud.qcow2",
				mkDiskSpeed:       []any{},
			},
		},
	})

	resourceData.MarkNewResource()

	// Proxmox currently has the disk at 30GB (resized via GUI)
	// Note: PVE does NOT return import_from for existing disks
	datastoreID := "nfs-v3-tmp-01"
	currentDisks := vms.CustomStorageDevices{
		"scsi0": &vms.CustomStorageDevice{
			Size:        types.DiskSizeFromGigabytes(30), // larger than plan (resized in GUI)
			DatastoreID: &datastoreID,
			// ImportFrom is nil - PVE doesn't return this for existing disks
		},
	}

	// Plan has the original size from terraform config
	importFrom := "nfs-v3-tmp-01:iso/ubuntu-22.04-cloud.qcow2"
	planDisks := vms.CustomStorageDevices{
		"scsi0": &vms.CustomStorageDevice{
			Size:        types.DiskSizeFromGigabytes(20), // smaller than current
			DatastoreID: &datastoreID,
			ImportFrom:  &importFrom, // preserved from terraform config
		},
	}

	updateBody := &vms.UpdateRequestBody{}
	var client proxmox.Client

	ctx := context.Background()
	vmID := 1002
	nodeName := "test-node"

	// Force HasChange to return true
	err := resourceData.Set(MkDisk, []any{
		map[string]any{
			mkDiskInterface:   "scsi0",
			mkDiskDatastoreID: "nfs-v3-tmp-01",
			mkDiskSize:        30, // current size
			mkDiskSpeed:       []any{},
		},
	})
	require.NoError(t, err)

	err = resourceData.Set(MkDisk, []any{
		map[string]any{
			mkDiskInterface:   "scsi0",
			mkDiskDatastoreID: "nfs-v3-tmp-01",
			mkDiskSize:        20, // plan size
			mkDiskSpeed:       []any{},
		},
	})
	require.NoError(t, err)

	_, diags := Update(ctx, client, nodeName, vmID, resourceData, planDisks, currentDisks, updateBody)
	require.False(t, diags.HasError())

	// the update body should NOT contain ImportFrom - we're updating existing disk, not re-importing
	if updateBody.CustomStorageDevices != nil && updateBody.CustomStorageDevices["scsi0"] != nil {
		require.Nil(t, updateBody.CustomStorageDevices["scsi0"].ImportFrom,
			"should not set ImportFrom when updating existing disk")
	}
}

func TestDiskDeletionDetectionInGetDiskDeviceObjects(t *testing.T) {
	t.Parallel()

	diskSchema := Schema()

	// Create a simple resource schema for testing
	resource := &schema.Resource{
		Schema: diskSchema,
	}

	// Create test configuration with multiple disks in specific order
	oldDiskList := []any{
		map[string]any{
			mkDiskInterface:   "scsi0",
			mkDiskDatastoreID: "local",
			mkDiskSize:        32,
			mkDiskAIO:         "io_uring",
			mkDiskCache:       "none",
			mkDiskDiscard:     "ignore",
			mkDiskBackup:      true,
			mkDiskIOThread:    false,
			mkDiskReplicate:   true,
			mkDiskSSD:         false,
			mkDiskSerial:      "",
			mkDiskSpeed:       []any{},
		},
		map[string]any{
			mkDiskInterface:   "scsi1",
			mkDiskDatastoreID: "local",
			mkDiskSize:        20,
			mkDiskAIO:         "io_uring",
			mkDiskCache:       "none",
			mkDiskDiscard:     "ignore",
			mkDiskBackup:      true,
			mkDiskIOThread:    false,
			mkDiskReplicate:   true,
			mkDiskSSD:         false,
			mkDiskSerial:      "",
			mkDiskSpeed:       []any{},
		},
		map[string]any{
			mkDiskInterface:   "scsi2",
			mkDiskDatastoreID: "local",
			mkDiskSize:        1,
			mkDiskAIO:         "io_uring",
			mkDiskCache:       "none",
			mkDiskDiscard:     "ignore",
			mkDiskBackup:      true,
			mkDiskIOThread:    false,
			mkDiskReplicate:   true,
			mkDiskSSD:         false,
			mkDiskSerial:      "",
			mkDiskSpeed:       []any{},
		},
		map[string]any{
			mkDiskInterface:   "scsi3",
			mkDiskDatastoreID: "local",
			mkDiskSize:        50,
			mkDiskAIO:         "io_uring",
			mkDiskCache:       "none",
			mkDiskDiscard:     "ignore",
			mkDiskBackup:      true,
			mkDiskIOThread:    false,
			mkDiskReplicate:   true,
			mkDiskSSD:         false,
			mkDiskSerial:      "",
			mkDiskSpeed:       []any{},
		},
		map[string]any{
			mkDiskInterface:   "scsi7",
			mkDiskDatastoreID: "local",
			mkDiskSize:        4,
			mkDiskAIO:         "io_uring",
			mkDiskCache:       "none",
			mkDiskDiscard:     "ignore",
			mkDiskBackup:      true,
			mkDiskIOThread:    false,
			mkDiskReplicate:   true,
			mkDiskSSD:         false,
			mkDiskSerial:      "",
			mkDiskSpeed:       []any{},
		},
	}

	// New configuration with scsi7 removed
	newDiskList := []any{
		map[string]any{
			mkDiskInterface:   "scsi0",
			mkDiskDatastoreID: "local",
			mkDiskSize:        32,
			mkDiskAIO:         "io_uring",
			mkDiskCache:       "none",
			mkDiskDiscard:     "ignore",
			mkDiskBackup:      true,
			mkDiskIOThread:    false,
			mkDiskReplicate:   true,
			mkDiskSSD:         false,
			mkDiskSerial:      "",
			mkDiskSpeed:       []any{},
		},
		map[string]any{
			mkDiskInterface:   "scsi1",
			mkDiskDatastoreID: "local",
			mkDiskSize:        20,
			mkDiskAIO:         "io_uring",
			mkDiskCache:       "none",
			mkDiskDiscard:     "ignore",
			mkDiskBackup:      true,
			mkDiskIOThread:    false,
			mkDiskReplicate:   true,
			mkDiskSSD:         false,
			mkDiskSerial:      "",
			mkDiskSpeed:       []any{},
		},
		map[string]any{
			mkDiskInterface:   "scsi2",
			mkDiskDatastoreID: "local",
			mkDiskSize:        1,
			mkDiskAIO:         "io_uring",
			mkDiskCache:       "none",
			mkDiskDiscard:     "ignore",
			mkDiskBackup:      true,
			mkDiskIOThread:    false,
			mkDiskReplicate:   true,
			mkDiskSSD:         false,
			mkDiskSerial:      "",
			mkDiskSpeed:       []any{},
		},
		map[string]any{
			mkDiskInterface:   "scsi3",
			mkDiskDatastoreID: "local",
			mkDiskSize:        50,
			mkDiskAIO:         "io_uring",
			mkDiskCache:       "none",
			mkDiskDiscard:     "ignore",
			mkDiskBackup:      true,
			mkDiskIOThread:    false,
			mkDiskReplicate:   true,
			mkDiskSSD:         false,
			mkDiskSerial:      "",
			mkDiskSpeed:       []any{},
		},
	}

	// Create resource data
	resourceData := schema.TestResourceDataRaw(t, diskSchema, map[string]any{
		MkDisk: oldDiskList,
	})

	// Get old disk device objects
	oldDiskDevices, err := GetDiskDeviceObjects(resourceData, resource, oldDiskList)
	require.NoError(t, err)
	require.Len(t, oldDiskDevices, 5)

	// Get new disk device objects
	newDiskDevices, err := GetDiskDeviceObjects(resourceData, resource, newDiskList)
	require.NoError(t, err)
	require.Len(t, newDiskDevices, 4)

	// Verify that the removed interface (scsi7) is detected
	require.Contains(t, oldDiskDevices, "scsi7")
	require.NotContains(t, newDiskDevices, "scsi7")

	// Verify that all other interfaces remain in correct positions
	for _, iface := range []string{"scsi0", "scsi1", "scsi2", "scsi3"} {
		require.Contains(t, oldDiskDevices, iface)
		require.Contains(t, newDiskDevices, iface)

		// Verify disk properties remain unchanged for existing disks
		oldDisk := oldDiskDevices[iface]
		newDisk := newDiskDevices[iface]
		require.Equal(t, oldDisk.Size, newDisk.Size, "Disk size should remain unchanged for interface %s", iface)
		require.Equal(t, oldDisk.DatastoreID, newDisk.DatastoreID, "Datastore ID should remain unchanged for interface %s", iface)
	}

	// Simulate the deletion detection logic that should happen in vmUpdate
	// This is what should identify the disk for deletion
	var deletedInterfaces []string

	for oldIface := range oldDiskDevices {
		if _, present := newDiskDevices[oldIface]; !present {
			deletedInterfaces = append(deletedInterfaces, oldIface)
		}
	}

	// Verify exactly one disk is detected as deleted
	require.Len(t, deletedInterfaces, 1, "Exactly one disk should be detected as deleted")
	require.Equal(t, "scsi7", deletedInterfaces[0], "scsi7 should be the deleted disk")
}

func TestDiskDeletionWithBootDiskProtection(t *testing.T) {
	t.Parallel()

	// Mock current disk configuration (what Proxmox currently has)
	currentDisks := vms.CustomStorageDevices{
		"scsi0": &vms.CustomStorageDevice{
			Size:        types.DiskSizeFromGigabytes(32),
			DatastoreID: new("local"),
		},
		"scsi1": &vms.CustomStorageDevice{
			Size:        types.DiskSizeFromGigabytes(20),
			DatastoreID: new("local"),
		},
		"scsi7": &vms.CustomStorageDevice{
			Size:        types.DiskSizeFromGigabytes(4),
			DatastoreID: new("local"),
		},
	}

	// Test case 1: Try to delete boot disk (should be protected)
	planDisksWithBootDiskRemoved := vms.CustomStorageDevices{
		"scsi1": &vms.CustomStorageDevice{
			Size:        types.DiskSizeFromGigabytes(20),
			DatastoreID: new("local"),
		},
		"scsi7": &vms.CustomStorageDevice{
			Size:        types.DiskSizeFromGigabytes(4),
			DatastoreID: new("local"),
		},
	}

	bootDevices := []string{"scsi0", "net0"} // scsi0 is in boot order

	// Check for deleted disks and boot protection
	bootDiskDeletionAttempted := false

	for currentInterface := range currentDisks {
		if _, present := planDisksWithBootDiskRemoved[currentInterface]; !present {
			// Check if this is a boot disk
			if slices.Contains(bootDevices, currentInterface) {
				bootDiskDeletionAttempted = true
			}
		}
	}

	require.True(t, bootDiskDeletionAttempted, "Boot disk deletion should be detected and would be blocked")

	// Test case 2: Delete non-boot disk (should be allowed)
	planDisksWithNonBootDiskRemoved := vms.CustomStorageDevices{
		"scsi0": &vms.CustomStorageDevice{
			Size:        types.DiskSizeFromGigabytes(32),
			DatastoreID: new("local"),
		},
		"scsi1": &vms.CustomStorageDevice{
			Size:        types.DiskSizeFromGigabytes(20),
			DatastoreID: new("local"),
		},
	}

	var deletedInterfaces []string
	bootDiskInDeletion := false

	for currentInterface := range currentDisks {
		if _, present := planDisksWithNonBootDiskRemoved[currentInterface]; !present {
			deletedInterfaces = append(deletedInterfaces, currentInterface)

			// Check if this is a boot disk
			if slices.Contains(bootDevices, currentInterface) {
				bootDiskInDeletion = true
			}
		}
	}

	require.Len(t, deletedInterfaces, 1, "One disk should be marked for deletion")
	require.Equal(t, "scsi7", deletedInterfaces[0], "scsi7 should be the deleted disk")
	require.False(t, bootDiskInDeletion, "No boot disk should be in deletion list")
}

func TestOriginalBugScenario(t *testing.T) {
	t.Parallel()

	// This represents the original VM configuration from the bug report
	originalDisks := vms.CustomStorageDevices{
		"scsi0": &vms.CustomStorageDevice{
			Size:        types.DiskSizeFromGigabytes(32),
			DatastoreID: new("local-lvm"),
		},
		"scsi1": &vms.CustomStorageDevice{
			Size:        types.DiskSizeFromGigabytes(20),
			DatastoreID: new("local-lvm"),
		},
		"scsi2": &vms.CustomStorageDevice{
			Size:        types.DiskSizeFromGigabytes(1),
			DatastoreID: new("local-lvm"),
		},
		"scsi3": &vms.CustomStorageDevice{
			Size:        types.DiskSizeFromGigabytes(50),
			DatastoreID: new("local-lvm"),
		},
		"scsi4": &vms.CustomStorageDevice{
			Size:        types.DiskSizeFromGigabytes(1),
			DatastoreID: new("local-lvm"),
		},
		"scsi5": &vms.CustomStorageDevice{
			Size:        types.DiskSizeFromGigabytes(50),
			DatastoreID: new("local-lvm"),
		},
		"scsi6": &vms.CustomStorageDevice{
			Size:        types.DiskSizeFromGigabytes(1),
			DatastoreID: new("local-lvm"),
		},
		"scsi7": &vms.CustomStorageDevice{
			Size:        types.DiskSizeFromGigabytes(4),
			DatastoreID: new("local-lvm"),
		},
	}

	// This represents the new configuration with scsi7 removed
	newDisks := vms.CustomStorageDevices{
		"scsi0": &vms.CustomStorageDevice{
			Size:        types.DiskSizeFromGigabytes(32),
			DatastoreID: new("local-lvm"),
		},
		"scsi1": &vms.CustomStorageDevice{
			Size:        types.DiskSizeFromGigabytes(20),
			DatastoreID: new("local-lvm"),
		},
		"scsi2": &vms.CustomStorageDevice{
			Size:        types.DiskSizeFromGigabytes(1),
			DatastoreID: new("local-lvm"),
		},
		"scsi3": &vms.CustomStorageDevice{
			Size:        types.DiskSizeFromGigabytes(50),
			DatastoreID: new("local-lvm"),
		},
		"scsi4": &vms.CustomStorageDevice{
			Size:        types.DiskSizeFromGigabytes(1),
			DatastoreID: new("local-lvm"),
		},
		"scsi5": &vms.CustomStorageDevice{
			Size:        types.DiskSizeFromGigabytes(50),
			DatastoreID: new("local-lvm"),
		},
		"scsi6": &vms.CustomStorageDevice{
			Size:        types.DiskSizeFromGigabytes(1),
			DatastoreID: new("local-lvm"),
		},
	}

	// Simulate the disk deletion detection logic
	var deletesToAdd []string

	for oldIface := range originalDisks {
		if _, present := newDisks[oldIface]; !present {
			deletesToAdd = append(deletesToAdd, oldIface)
		}
	}

	// Verify behavior
	require.Len(t, deletesToAdd, 1, "Exactly one disk should be marked for deletion")
	require.Equal(t, "scsi7", deletesToAdd[0], "scsi7 should be the only disk marked for deletion")

	// Verify all other disks remain unchanged and in correct positions
	expectedInterfaces := []string{"scsi0", "scsi1", "scsi2", "scsi3", "scsi4", "scsi5", "scsi6"}
	for _, iface := range expectedInterfaces {
		require.Contains(t, originalDisks, iface, "Original disks should contain %s", iface)
		require.Contains(t, newDisks, iface, "New disks should contain %s", iface)

		originalDisk := originalDisks[iface]
		newDisk := newDisks[iface]

		// Verify no disk properties changed (no re-ordering/reassignment)
		require.Equal(t, originalDisk.Size, newDisk.Size, "Disk %s size should remain unchanged", iface)
		require.Equal(t, originalDisk.DatastoreID, newDisk.DatastoreID, "Disk %s datastore should remain unchanged", iface)
	}
}

// TestDiskSpeedSettingsPerDisk verifies that each disk gets its own speed settings
// and not the speed settings from the first disk (fixes issue #2467).
func TestDiskSpeedSettingsPerDisk(t *testing.T) {
	t.Parallel()

	diskSchema := Schema()
	resource := &schema.Resource{Schema: diskSchema}

	// create two disks with different speed settings
	diskList := []any{
		map[string]any{
			mkDiskInterface:   "scsi0",
			mkDiskDatastoreID: "local",
			mkDiskSize:        50,
			mkDiskAIO:         "io_uring",
			mkDiskBackup:      true,
			mkDiskCache:       "none",
			mkDiskDiscard:     "ignore",
			mkDiskIOThread:    false,
			mkDiskReplicate:   true,
			mkDiskSerial:      "",
			mkDiskSSD:         false,
			mkDiskSpeed: []any{
				map[string]any{
					mkDiskIopsRead:            100,
					mkDiskIopsWrite:           200,
					mkDiskIopsReadBurstable:   1000,
					mkDiskIopsWriteBurstable:  2000,
					mkDiskSpeedRead:           10,
					mkDiskSpeedWrite:          20,
					mkDiskSpeedReadBurstable:  100,
					mkDiskSpeedWriteBurstable: 200,
				},
			},
		},
		map[string]any{
			mkDiskInterface:   "scsi1",
			mkDiskDatastoreID: "local",
			mkDiskSize:        100,
			mkDiskAIO:         "io_uring",
			mkDiskBackup:      true,
			mkDiskCache:       "none",
			mkDiskDiscard:     "ignore",
			mkDiskIOThread:    false,
			mkDiskReplicate:   true,
			mkDiskSerial:      "",
			mkDiskSSD:         false,
			mkDiskSpeed: []any{
				map[string]any{
					mkDiskIopsRead:            300,
					mkDiskIopsWrite:           400,
					mkDiskIopsReadBurstable:   3000,
					mkDiskIopsWriteBurstable:  4000,
					mkDiskSpeedRead:           30,
					mkDiskSpeedWrite:          40,
					mkDiskSpeedReadBurstable:  300,
					mkDiskSpeedWriteBurstable: 400,
				},
			},
		},
		map[string]any{
			mkDiskInterface:   "scsi2",
			mkDiskDatastoreID: "local",
			mkDiskSize:        200,
			mkDiskAIO:         "io_uring",
			mkDiskBackup:      true,
			mkDiskCache:       "none",
			mkDiskDiscard:     "ignore",
			mkDiskIOThread:    false,
			mkDiskReplicate:   true,
			mkDiskSerial:      "",
			mkDiskSSD:         false,
			mkDiskSpeed:       []any{}, // no speed limits
		},
	}

	resourceData := schema.TestResourceDataRaw(t, diskSchema, map[string]any{
		MkDisk: diskList,
	})

	diskDevices, err := GetDiskDeviceObjects(resourceData, resource, diskList)
	require.NoError(t, err)
	require.Len(t, diskDevices, 3)

	// verify scsi0 has its own speed settings
	scsi0 := diskDevices["scsi0"]
	require.NotNil(t, scsi0)
	require.NotNil(t, scsi0.IopsRead, "scsi0 should have IopsRead")
	require.Equal(t, 100, *scsi0.IopsRead)
	require.NotNil(t, scsi0.IopsWrite, "scsi0 should have IopsWrite")
	require.Equal(t, 200, *scsi0.IopsWrite)
	require.NotNil(t, scsi0.MaxIopsRead, "scsi0 should have MaxIopsRead")
	require.Equal(t, 1000, *scsi0.MaxIopsRead)
	require.NotNil(t, scsi0.MaxIopsWrite, "scsi0 should have MaxIopsWrite")
	require.Equal(t, 2000, *scsi0.MaxIopsWrite)
	require.NotNil(t, scsi0.MaxReadSpeedMbps, "scsi0 should have MaxReadSpeedMbps")
	require.Equal(t, 10, *scsi0.MaxReadSpeedMbps)
	require.NotNil(t, scsi0.MaxWriteSpeedMbps, "scsi0 should have MaxWriteSpeedMbps")
	require.Equal(t, 20, *scsi0.MaxWriteSpeedMbps)
	require.NotNil(t, scsi0.BurstableReadSpeedMbps, "scsi0 should have BurstableReadSpeedMbps")
	require.Equal(t, 100, *scsi0.BurstableReadSpeedMbps)
	require.NotNil(t, scsi0.BurstableWriteSpeedMbps, "scsi0 should have BurstableWriteSpeedMbps")
	require.Equal(t, 200, *scsi0.BurstableWriteSpeedMbps)

	// verify scsi1 has DIFFERENT speed settings (not scsi0's)
	scsi1 := diskDevices["scsi1"]
	require.NotNil(t, scsi1)
	require.NotNil(t, scsi1.IopsRead, "scsi1 should have IopsRead")
	require.Equal(t, 300, *scsi1.IopsRead, "scsi1 IopsRead should be 300, not 100 from scsi0")
	require.NotNil(t, scsi1.IopsWrite, "scsi1 should have IopsWrite")
	require.Equal(t, 400, *scsi1.IopsWrite, "scsi1 IopsWrite should be 400, not 200 from scsi0")
	require.NotNil(t, scsi1.MaxIopsRead, "scsi1 should have MaxIopsRead")
	require.Equal(t, 3000, *scsi1.MaxIopsRead, "scsi1 MaxIopsRead should be 3000, not 1000 from scsi0")
	require.NotNil(t, scsi1.MaxIopsWrite, "scsi1 should have MaxIopsWrite")
	require.Equal(t, 4000, *scsi1.MaxIopsWrite, "scsi1 MaxIopsWrite should be 4000, not 2000 from scsi0")
	require.NotNil(t, scsi1.MaxReadSpeedMbps, "scsi1 should have MaxReadSpeedMbps")
	require.Equal(t, 30, *scsi1.MaxReadSpeedMbps, "scsi1 MaxReadSpeedMbps should be 30, not 10 from scsi0")
	require.NotNil(t, scsi1.MaxWriteSpeedMbps, "scsi1 should have MaxWriteSpeedMbps")
	require.Equal(t, 40, *scsi1.MaxWriteSpeedMbps, "scsi1 MaxWriteSpeedMbps should be 40, not 20 from scsi0")
	require.NotNil(t, scsi1.BurstableReadSpeedMbps, "scsi1 should have BurstableReadSpeedMbps")
	require.Equal(t, 300, *scsi1.BurstableReadSpeedMbps, "scsi1 BurstableReadSpeedMbps should be 300, not 100 from scsi0")
	require.NotNil(t, scsi1.BurstableWriteSpeedMbps, "scsi1 should have BurstableWriteSpeedMbps")
	require.Equal(t, 400, *scsi1.BurstableWriteSpeedMbps, "scsi1 BurstableWriteSpeedMbps should be 400, not 200 from scsi0")

	// verify scsi2 has NO speed settings (empty speed block)
	scsi2 := diskDevices["scsi2"]
	require.NotNil(t, scsi2)
	require.Nil(t, scsi2.IopsRead, "scsi2 should NOT have IopsRead (empty speed block)")
	require.Nil(t, scsi2.IopsWrite, "scsi2 should NOT have IopsWrite (empty speed block)")
	require.Nil(t, scsi2.MaxIopsRead, "scsi2 should NOT have MaxIopsRead (empty speed block)")
	require.Nil(t, scsi2.MaxIopsWrite, "scsi2 should NOT have MaxIopsWrite (empty speed block)")
	require.Nil(t, scsi2.MaxReadSpeedMbps, "scsi2 should NOT have MaxReadSpeedMbps (empty speed block)")
	require.Nil(t, scsi2.MaxWriteSpeedMbps, "scsi2 should NOT have MaxWriteSpeedMbps (empty speed block)")
	require.Nil(t, scsi2.BurstableReadSpeedMbps, "scsi2 should NOT have BurstableReadSpeedMbps (empty speed block)")
	require.Nil(t, scsi2.BurstableWriteSpeedMbps, "scsi2 should NOT have BurstableWriteSpeedMbps (empty speed block)")
}

// TestDiskQueuesSettings tests that the queues option is mapped for SCSI disks only.
func TestDiskQueuesSettings(t *testing.T) {
	t.Parallel()

	diskSchema := Schema()
	resource := &schema.Resource{Schema: diskSchema}

	diskList := []any{
		map[string]any{
			mkDiskInterface:   "scsi0",
			mkDiskDatastoreID: "local",
			mkDiskSize:        50,
			mkDiskAIO:         "io_uring",
			mkDiskBackup:      true,
			mkDiskCache:       "none",
			mkDiskDiscard:     "ignore",
			mkDiskIOThread:    true,
			mkDiskQueues:      8,
			mkDiskReplicate:   true,
			mkDiskSerial:      "",
			mkDiskSSD:         false,
			mkDiskSpeed:       []any{},
		},
		map[string]any{
			mkDiskInterface:   "scsi1",
			mkDiskDatastoreID: "local",
			mkDiskSize:        50,
			mkDiskAIO:         "io_uring",
			mkDiskBackup:      true,
			mkDiskCache:       "none",
			mkDiskDiscard:     "ignore",
			mkDiskIOThread:    false,
			mkDiskQueues:      0,
			mkDiskReplicate:   true,
			mkDiskSerial:      "",
			mkDiskSSD:         false,
			mkDiskSpeed:       []any{},
		},
	}

	resourceData := schema.TestResourceDataRaw(t, diskSchema, map[string]any{
		MkDisk: diskList,
	})

	diskDevices, err := GetDiskDeviceObjects(resourceData, resource, diskList)
	require.NoError(t, err)
	require.Len(t, diskDevices, 2)

	scsi0 := diskDevices["scsi0"]
	require.NotNil(t, scsi0)
	require.NotNil(t, scsi0.Queues, "scsi0 should have Queues")
	require.Equal(t, 8, *scsi0.Queues)

	// queues=0 means "not set" and must not be sent to the API
	scsi1 := diskDevices["scsi1"]
	require.NotNil(t, scsi1)
	require.Nil(t, scsi1.Queues, "scsi1 should NOT have Queues (queues=0)")

	// queues on a non-SCSI disk must be rejected
	virtioDiskList := []any{
		map[string]any{
			mkDiskInterface:   "virtio0",
			mkDiskDatastoreID: "local",
			mkDiskSize:        50,
			mkDiskAIO:         "io_uring",
			mkDiskBackup:      true,
			mkDiskCache:       "none",
			mkDiskDiscard:     "ignore",
			mkDiskIOThread:    false,
			mkDiskQueues:      4,
			mkDiskReplicate:   true,
			mkDiskSerial:      "",
			mkDiskSSD:         false,
			mkDiskSpeed:       []any{},
		},
	}

	_, err = GetDiskDeviceObjects(resourceData, resource, virtioDiskList)
	require.ErrorContains(t, err, "queues are only supported for SCSI disks")
}

func TestGetDiskDeviceObjectsSkipsNilEntries(t *testing.T) {
	t.Parallel()

	diskSchema := Schema()
	resource := &schema.Resource{Schema: diskSchema}
	resourceData := schema.TestResourceDataRaw(t, diskSchema, map[string]any{})

	disk := func(iface string) map[string]any {
		return map[string]any{
			mkDiskInterface:   iface,
			mkDiskDatastoreID: "local",
			mkDiskSize:        32,
			mkDiskAIO:         "io_uring",
			mkDiskCache:       "none",
			mkDiskDiscard:     "ignore",
			mkDiskBackup:      true,
			mkDiskIOThread:    false,
			mkDiskReplicate:   true,
			mkDiskSSD:         false,
			mkDiskSerial:      "",
			mkDiskSpeed:       []any{},
		}
	}

	devices, err := GetDiskDeviceObjects(resourceData, resource, []any{nil, disk("scsi0")})
	require.NoError(t, err)
	require.Len(t, devices, 1)
	require.Contains(t, devices, "scsi0")

	_, err = GetDiskDeviceObjects(resourceData, resource, []any{disk(""), disk("scsi0")})
	require.Error(t, err)
}

func TestPathInDatastoreConfigured(t *testing.T) {
	t.Parallel()

	diskType := cty.Object(map[string]cty.Type{
		mkDiskInterface:       cty.String,
		mkDiskPathInDatastore: cty.String,
	})
	config := func(disks ...cty.Value) cty.Value {
		return cty.ObjectVal(map[string]cty.Value{MkDisk: cty.ListVal(disks)})
	}
	disk := func(iface string, path cty.Value) cty.Value {
		return cty.ObjectVal(map[string]cty.Value{mkDiskInterface: cty.StringVal(iface), mkDiskPathInDatastore: path})
	}

	cfg := config(
		disk("scsi0", cty.NullVal(cty.String)),
		disk("scsi1", cty.StringVal("vm-100-disk-1")),
		disk("scsi2", cty.UnknownVal(cty.String)),
	)

	require.False(t, pathInDatastoreConfigured(cfg, "scsi0"), "path left out")
	require.True(t, pathInDatastoreConfigured(cfg, "scsi1"), "path set")
	require.True(t, pathInDatastoreConfigured(cfg, "scsi2"), "unknown path counts as set")
	require.False(t, pathInDatastoreConfigured(cfg, "scsi3"), "interface not in config")
	require.False(t, pathInDatastoreConfigured(cty.NullVal(cty.Object(map[string]cty.Type{MkDisk: cty.List(diskType)})), "scsi0"))
}

func TestDiskReadDropsDisksPVENoLongerReports(t *testing.T) {
	t.Parallel()

	qcow2Format := "qcow2"
	diskDeviceObjects := vms.CustomStorageDevices{
		"scsi0": &vms.CustomStorageDevice{
			FileVolume: "local:50",
			Size:       types.DiskSizeFromGigabytes(50),
			Format:     &qcow2Format,
		},
	}

	tests := []struct {
		name       string
		stateIface string
	}{
		{name: "disk removed outside of Terraform", stateIface: "scsi1"},
		{name: "empty interface left by an older read", stateIface: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			resourceData := schema.TestResourceDataRaw(t, Schema(), map[string]any{
				MkDisk: []any{
					map[string]any{
						mkDiskInterface:   "scsi0",
						mkDiskDatastoreID: "local",
						mkDiskSize:        50,
						mkDiskSpeed:       []any{},
					},
					map[string]any{
						mkDiskInterface:   tt.stateIface,
						mkDiskDatastoreID: dvDiskDatastoreID,
						mkDiskSize:        dvDiskSize,
						mkDiskSpeed:       []any{},
					},
				},
			})

			var client proxmox.Client

			diags := Read(context.Background(), resourceData, diskDeviceObjects, 100, client, "test-node", false)
			require.Empty(t, diags)

			diskList := resourceData.Get(MkDisk).([]any)
			require.Len(t, diskList, 1)
			require.Equal(t, "scsi0", diskList[0].(map[string]any)[mkDiskInterface])
		})
	}
}

func TestVolumeMovesWithDisk(t *testing.T) {
	t.Parallel()

	device := func(volume string) *vms.CustomStorageDevice {
		return &vms.CustomStorageDevice{FileVolume: volume}
	}

	tests := []struct {
		name    string
		iface   string
		disk    *vms.CustomStorageDevice
		plan    vms.CustomStorageDevices
		current vms.CustomStorageDevices
		want    bool
	}{
		{
			name:    "middle disk removed outside of Terraform",
			iface:   "scsi1",
			disk:    device("local:vm-100-disk-2"),
			plan:    vms.CustomStorageDevices{"scsi0": device(""), "scsi1": device(""), "scsi2": device("")},
			current: vms.CustomStorageDevices{"scsi0": device("local:vm-100-disk-0"), "scsi2": device("local:vm-100-disk-2")},
			want:    false,
		},
		{
			name:    "interface changed",
			iface:   "sata1",
			disk:    device("local:vm-100-disk-1"),
			plan:    vms.CustomStorageDevices{"scsi0": device(""), "sata1": device("")},
			current: vms.CustomStorageDevices{"scsi0": device("local:vm-100-disk-0"), "scsi1": device("local:vm-100-disk-1")},
			want:    true,
		},
		{
			name:    "interface changed, same volume name on another datastore",
			iface:   "sata1",
			disk:    device("tank:vm-100-disk-0"),
			plan:    vms.CustomStorageDevices{"scsi0": device(""), "sata1": device("")},
			current: vms.CustomStorageDevices{"scsi0": device("local-lvm:vm-100-disk-0"), "scsi1": device("tank:vm-100-disk-0")},
			want:    true,
		},
		{
			name:    "the disk holding the volume leaves the configuration in the same update",
			iface:   "scsi1",
			disk:    device("local:vm-100-disk-2"),
			plan:    vms.CustomStorageDevices{"scsi0": device(""), "scsi1": device("")},
			current: vms.CustomStorageDevices{"scsi0": device("local:vm-100-disk-0"), "scsi2": device("local:vm-100-disk-2")},
			want:    true,
		},
		{
			name:    "disk inserted into the configuration",
			iface:   "scsi3",
			disk:    device("local:vm-100-disk-1"),
			plan:    vms.CustomStorageDevices{"scsi0": device(""), "scsi3": device(""), "scsi1": device("")},
			current: vms.CustomStorageDevices{"scsi0": device("local:vm-100-disk-0"), "scsi1": device("local:vm-100-disk-1")},
			want:    false,
		},
		{
			name:    "inherited path on another datastore than the disk holding it",
			iface:   "scsi1",
			disk:    device("lvm-b:vm-100-disk-2"),
			plan:    vms.CustomStorageDevices{"scsi0": device(""), "scsi1": device(""), "scsi2": device("")},
			current: vms.CustomStorageDevices{"scsi0": device("lvm-a:vm-100-disk-0"), "scsi2": device("lvm-a:vm-100-disk-2")},
			want:    false,
		},
		{
			name:    "two interfaces changed at once",
			iface:   "sata2",
			disk:    device("local:vm-100-disk-2"),
			plan:    vms.CustomStorageDevices{"scsi0": device(""), "sata1": device(""), "sata2": device("")},
			current: vms.CustomStorageDevices{"scsi0": device("local:vm-100-disk-0"), "scsi1": device("local:vm-100-disk-1"), "scsi2": device("local:vm-100-disk-2")},
			want:    true,
		},
		{
			name:    "new disk with nothing inherited",
			iface:   "scsi1",
			disk:    device("local:4"),
			plan:    vms.CustomStorageDevices{"scsi0": device(""), "scsi1": device("")},
			current: vms.CustomStorageDevices{"scsi0": device("local:vm-100-disk-0")},
			want:    false,
		},
		{
			name:    "no planned volume",
			iface:   "scsi1",
			disk:    device(""),
			plan:    vms.CustomStorageDevices{"scsi1": device("")},
			current: vms.CustomStorageDevices{"scsi0": device("")},
			want:    false,
		},
		{
			name:    "nil disk",
			iface:   "scsi1",
			plan:    vms.CustomStorageDevices{},
			current: vms.CustomStorageDevices{},
			want:    false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			require.Equal(t, tt.want, volumeMovesWithDisk(tt.iface, tt.disk, tt.plan, tt.current))
		})
	}
}

func TestWithNewVolume(t *testing.T) {
	t.Parallel()

	datastoreID := "local-lvm"
	disk := &vms.CustomStorageDevice{
		FileVolume:  "local-lvm:vm-100-disk-2",
		DatastoreID: &datastoreID,
		Size:        types.DiskSizeFromGigabytes(2),
	}

	newDisk := withNewVolume(disk)
	require.Equal(t, "local-lvm:2", newDisk.FileVolume)
	require.Equal(t, "local-lvm:vm-100-disk-2", disk.FileVolume, "the planned disk is not modified")

	noDatastore := &vms.CustomStorageDevice{FileVolume: "/dev/sdb", Size: types.DiskSizeFromGigabytes(2)}
	require.Same(t, noDatastore, withNewVolume(noDatastore))

	noSize := &vms.CustomStorageDevice{FileVolume: "local-lvm:vm-100-disk-2", DatastoreID: &datastoreID}
	require.Same(t, noSize, withNewVolume(noSize))
}

// TestDiskPathInDatastoreChange verifies that a configured path_in_datastore that differs from the state is planned
// and attaches that volume, while reordered disks without a path change are still suppressed.
func TestDiskPathInDatastoreChange(t *testing.T) {
	t.Parallel()

	diskOn := func(datastoreID, iface, path string) map[string]any {
		return map[string]any{
			mkDiskInterface:       iface,
			mkDiskDatastoreID:     datastoreID,
			mkDiskSize:            1,
			mkDiskPathInDatastore: path,
		}
	}

	disk := func(iface, path string) map[string]any {
		return diskOn("local-lvm", iface, path)
	}

	prior := schema.TestResourceDataRaw(t, Schema(), map[string]any{
		MkDisk: []any{disk("scsi0", "vm-100-disk-0"), disk("scsi1", "vm-100-disk-1")},
	})
	prior.SetId("100")
	priorState := prior.State()

	currentDisks := func() vms.CustomStorageDevices {
		return vms.CustomStorageDevices{
			"scsi0": &vms.CustomStorageDevice{FileVolume: "local-lvm:vm-100-disk-0", Size: types.DiskSizeFromGigabytes(1)},
			"scsi1": &vms.CustomStorageDevice{FileVolume: "local-lvm:vm-100-disk-1", Size: types.DiskSizeFromGigabytes(1)},
		}
	}

	// rawDisk builds a disk block of the raw configuration, a nil path leaves path_in_datastore out.
	rawDisk := func(iface string, path *string) cty.Value {
		p := cty.NullVal(cty.String)
		if path != nil {
			p = cty.StringVal(*path)
		}

		return cty.ObjectVal(map[string]cty.Value{mkDiskInterface: cty.StringVal(iface), mkDiskPathInDatastore: p})
	}

	str := func(s string) *string { return &s }

	tests := []struct {
		name       string
		disks      []map[string]any
		raw        []cty.Value
		wantChange bool
		wantVolume map[string]string
	}{
		{
			name:       "path changed to another volume",
			disks:      []map[string]any{disk("scsi0", "vm-100-disk-7"), disk("scsi1", "")},
			raw:        []cty.Value{rawDisk("scsi0", str("vm-100-disk-7")), rawDisk("scsi1", nil)},
			wantChange: true,
			wantVolume: map[string]string{"scsi0": "local-lvm:vm-100-disk-7"},
		},
		{
			name:  "disks reordered, path not set",
			disks: []map[string]any{disk("scsi1", ""), disk("scsi0", "")},
			raw:   []cty.Value{rawDisk("scsi1", nil), rawDisk("scsi0", nil)},
		},
		{
			name:  "disks reordered, path set to the current volume",
			disks: []map[string]any{disk("scsi1", "vm-100-disk-1"), disk("scsi0", "vm-100-disk-0")},
			raw:   []cty.Value{rawDisk("scsi1", str("vm-100-disk-1")), rawDisk("scsi0", str("vm-100-disk-0"))},
		},
		{
			name:  "disks reordered, path set to an empty string",
			disks: []map[string]any{disk("scsi1", ""), disk("scsi0", "")},
			raw:   []cty.Value{rawDisk("scsi1", str("")), rawDisk("scsi0", str(""))},
		},
		{
			// move_disk applies a datastore change, the config update must not send the volume on the new datastore
			name:       "datastore changed, path set to the current volume",
			disks:      []map[string]any{diskOn("tank", "scsi0", "vm-100-disk-0"), disk("scsi1", "")},
			raw:        []cty.Value{rawDisk("scsi0", str("vm-100-disk-0")), rawDisk("scsi1", nil)},
			wantChange: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			state := priorState.DeepCopy()
			state.RawConfig = cty.ObjectVal(map[string]cty.Value{MkDisk: cty.ListVal(tt.raw)})

			disks := make([]any, 0, len(tt.disks))

			for _, d := range tt.disks {
				if d[mkDiskPathInDatastore] == "" {
					delete(d, mkDiskPathInDatastore)
				}

				disks = append(disks, d)
			}

			sm := schema.InternalMap(Schema())

			diff, err := sm.Diff(context.Background(), state, terraform.NewResourceConfigRaw(map[string]any{
				MkDisk: disks,
			}), nil, nil, true)
			require.NoError(t, err)

			if !tt.wantChange {
				require.True(t, diff == nil || diff.Empty(), "unexpected diff: %v", diff)

				return
			}

			require.False(t, diff == nil || diff.Empty(), "path_in_datastore change was suppressed")

			d, err := sm.Data(state, diff)
			require.NoError(t, err)

			planDisks, err := GetDiskDeviceObjects(d, nil, nil)
			require.NoError(t, err)

			updateBody := &vms.UpdateRequestBody{}

			_, diags := Update(context.Background(), nil, "test-node", 100, d, planDisks, currentDisks(), updateBody)
			require.False(t, diags.HasError())

			for _, iface := range []string{"scsi0", "scsi1"} {
				volume, ok := tt.wantVolume[iface]
				if !ok {
					require.NotContains(t, updateBody.CustomStorageDevices, iface, "disk must not be sent")

					continue
				}

				require.Contains(t, updateBody.CustomStorageDevices, iface)
				require.Equal(t, volume, updateBody.CustomStorageDevices[iface].FileVolume)
			}
		})
	}
}
