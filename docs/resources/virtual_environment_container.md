---
layout: page
title: proxmox_virtual_environment_container
parent: Resources
subcategory: Virtual Environment
---

# Resource: proxmox_virtual_environment_container

Manages an LXC container on a Proxmox VE node.

A container's root filesystem (the `disk` block) and any additional volumes
(`mount_point` blocks) can be placed on any Proxmox VE storage backend —
directory, LVM, LVM-thin, ZFS, Ceph RBD, NFS, CIFS, or any other storage
configured on the cluster. Bind mounts of arbitrary host directories are
also supported. See the [Storage](#storage) section below for details.

## Example Usage

### Basic container

A minimal Ubuntu container with a 4&nbsp;GB rootfs on `local-lvm`,
DHCP networking, and an SSH key:

```hcl
resource "proxmox_virtual_environment_container" "ubuntu_container" {
  description = "Managed by Terraform"

  node_name = "first-node"
  vm_id     = 1234

  # newer linux distributions require unprivileged user namespaces
  unprivileged = true
  features {
    nesting = true
  }

  initialization {
    hostname = "terraform-provider-proxmox-ubuntu-container"

    ip_config {
      ipv4 {
        address = "dhcp"
      }
    }

    user_account {
      keys = [
        trimspace(tls_private_key.ubuntu_container_key.public_key_openssh)
      ]
      password = random_password.ubuntu_container_password.result
    }
  }

  network_interface {
    name = "veth0"
  }

  disk {
    datastore_id = "local-lvm"
    size         = 4
  }

  operating_system {
    template_file_id = proxmox_download_file.ubuntu_2404_lxc_img.id
    # Or you can use a volume ID, as obtained from a "pvesm list <storage>"
    # template_file_id = "local:vztmpl/jammy-server-cloudimg-amd64.tar.gz"
    type = "ubuntu"
  }

  startup {
    order      = "3"
    up_delay   = "60"
    down_delay = "60"
  }
}

resource "proxmox_download_file" "ubuntu_2404_lxc_img" {
  content_type = "vztmpl"
  datastore_id = "local"
  node_name    = "first-node"
  url          = "https://cloud-images.ubuntu.com/minimal/releases/noble/release/ubuntu-24.04-minimal-cloudimg-amd64-root.tar.xz"
}

resource "random_password" "ubuntu_container_password" {
  length           = 16
  override_special = "_%@"
  special          = true
}

resource "tls_private_key" "ubuntu_container_key" {
  algorithm = "RSA"
  rsa_bits  = 2048
}

output "ubuntu_container_password" {
  value     = random_password.ubuntu_container_password.result
  sensitive = true
}

output "ubuntu_container_private_key" {
  value     = tls_private_key.ubuntu_container_key.private_key_pem
  sensitive = true
}

output "ubuntu_container_public_key" {
  value = tls_private_key.ubuntu_container_key.public_key_openssh
}
```

### Custom storage configuration

This example places the rootfs on a custom storage pool, attaches an
additional volume, mounts an existing volume by ID, and bind-mounts a host
directory. Any Proxmox storage backend (directory, LVM-thin, ZFS, Ceph RBD,
NFS, CIFS) can be referenced by its storage ID:

```hcl
resource "proxmox_virtual_environment_container" "custom_storage" {
  node_name = "first-node"
  vm_id     = 1235

  # Rootfs on a non-default storage pool, sized 32 GB.
  disk {
    datastore_id = "tank-zfs" # works with any storage backend (LVM-thin, ZFS, directory, Ceph, etc.)
    size         = 32
  }

  # Allocate a new 10 GB volume on local-lvm and mount it inside the container.
  mount_point {
    volume = "local-lvm"
    size   = "10G"
    path   = "/mnt/volume"
  }

  # Mount an existing PVE volume by its storage ID.
  mount_point {
    volume = "local-lvm:subvol-108-disk-101"
    size   = "10G"
    path   = "/mnt/data"
  }

  # Bind-mount a host directory into the container (requires root@pam auth).
  mount_point {
    volume = "/mnt/bindmounts/shared"
    path   = "/mnt/shared"
  }

  # ... initialization, network_interface, operating_system, etc.
}
```

## Storage

Containers attach storage through two block types:

- **`disk`** — the root filesystem (rootfs). Exactly one rootfs per
  container; the `datastore_id` argument selects the Proxmox storage pool
  it lives on.
- **`mount_point`** — zero or more additional volumes or bind mounts,
  each mounted at a separate `path` inside the container.

Both block types are backend-agnostic: `datastore_id` (on `disk`) and
`volume` (on `mount_point`) accept any Proxmox storage ID, regardless of
backend type. Run `pvesm status` on the host or use the
[`proxmox_virtual_environment_datastores`](../data-sources/virtual_environment_datastores.md)
data source to list configured storages.

The `mount_point.volume` attribute accepts three forms:

| Form                       | Meaning                                                  | Example                            |
| -------------------------- | -------------------------------------------------------- | ---------------------------------- |
| Storage ID                 | Allocate a new volume on that storage (requires `size`)  | `local-lvm`, `tank-zfs`            |
| Storage ID + volume name   | Mount an existing volume by its full PVE volume ID       | `local-lvm:subvol-108-disk-101`    |
| Absolute host path         | Bind-mount a host directory (requires `root@pam` auth)   | `/mnt/bindmounts/shared`           |

## Argument Reference

- `clone` - (Optional) The cloning configuration.
    - `datastore_id` - (Optional) The identifier for the target datastore.
    - `full` - (Optional) When cloning, create a full copy of all disks. Set
        to `false` to create a linked clone. Linked clones require the source
        container to be a template on storage that supports copy-on-write
        (e.g. Ceph RBD) (defaults to `true`).
    - `node_name` - (Optional) The name of the source node (leave blank, if
        equal to the `node_name` argument).
    - `vm_id` - (Required) The identifier for the source container.
- `console` - (Optional) The console configuration.
    - `enabled` - (Optional) Whether to enable the console device (defaults
        to `true`).
    - `type` - (Optional) The console mode (defaults to `tty`).
        - `console` - Console.
        - `shell` - Shell.
        - `tty` - TTY.
    - `tty_count` - (Optional) The number of available TTY (defaults to `2`).
- `cpu` - (Optional) The CPU configuration.
    - `architecture` - (Optional) The CPU architecture (defaults to `amd64`).
        - `amd64` - x86 (64 bit).
        - `arm64` - ARM (64-bit).
        - `armhf` - ARM (32 bit).
        - `i386` - x86 (32 bit).
    - `cores` - (Optional) The number of CPU cores (between `1` and `8192`). When unset,
        a new container has no `cores` setting and can use all host cores, and a clone
        keeps the value of its source. Removing the attribute keeps the current value, set
        `0` to remove the setting from the container. Removing the whole `cpu` block also
        removes the setting, unless it is `1`.
    - `limit` - (Optional) Limit of CPU usage. Value `0` indicates no limit (defaults to `0`).
    - `units` - (Optional) The CPU units (between `1` and `500000`). When unset,
        Proxmox applies its own default to a new container, and a clone keeps the value of
        its source. Removing the attribute keeps the current value, removing the whole
        `cpu` block removes the setting from the container.
- `description` - (Optional) The description.
- `disk` - (Optional) The root filesystem (rootfs) storage configuration.
    Selects the Proxmox storage pool the container's root volume is created
    on. Backend-agnostic — works with directory, LVM, LVM-thin, ZFS, Ceph
    RBD, NFS, and any other configured Proxmox storage.
    - `datastore_id` - (Optional) The Proxmox storage ID where the rootfs
        volume is created (defaults to `local`).
    - `size` - (Optional) The size of the root filesystem in gigabytes (defaults
        to `4`). When set to 0 a directory or zfs/btrfs subvolume will be created.
        Requires `datastore_id` to be set.
    - `acl` (Optional) Explicitly enable or disable ACL support.
    - `mount_options` (Optional) List of extra mount options.
    - `quota` (Optional) Enable user quotas for the container rootfs.
    - `replicate` (Optional) Whether to include this volume in a storage replication job (defaults to `true`).
    - `path_in_datastore` (Computed) The in-datastore path to the disk image.
        Use this attribute for cross-resource references.
- `environment_variables` - (Optional) A map of runtime environment variables for the container init process.
- `initialization` - (Optional) The initialization configuration.
    - `dns` - (Optional) The DNS configuration.
        - `domain` - (Optional) The DNS search domain.
        - `server` - (Optional) The DNS server.
            The `server` attribute is deprecated and will be removed in a future release. Please use
            the `servers` attribute instead.
        - `servers` - (Optional) The list of DNS servers.
    - `entrypoint` - (Optional) Command to run as init, optionally with arguments. It may start with an absolute path, relative path, or a binary in `$PATH`.
    - `hostname` - (Optional) The hostname. Must be a valid DNS name.
    - `ip_config` - (Optional) The IP configuration (one block per network
        device).
        - `ipv4` - (Optional) The IPv4 configuration.
            - `address` - (Optional) The IPv4 address in CIDR notation
              (e.g. 192.168.2.2/24). Alternatively, set this to `dhcp` for
              autodiscovery.
            - `gateway` - (Optional) The IPv4 gateway (must be omitted
                when `dhcp` is used as the address).
        - `ipv6` - (Optional) The IPv6 configuration.
            - `address` - (Optional) The IPv6 address in CIDR notation
              (e.g. fd1c::7334/64). Alternatively, set this
              to `dhcp` for DHCPv6, or `auto` for SLAAC.
            - `gateway` - (Optional) The IPv6 gateway (must be omitted
                when `dhcp` or `auto` are used as the address).
    - `user_account` - (Optional) The user account configuration. It only applies when the
        container is created, not when it is cloned: a cloned container keeps the SSH keys and
        root password of its source container, and a warning is shown if this block is set.
        - `keys` - (Optional) The SSH keys for the root account.
        - `password` - (Optional) The password for the root account.
- `memory` - (Optional) The memory configuration.
    - `dedicated` - (Optional) The dedicated memory in megabytes (defaults
        to `512`).
    - `swap` - (Optional) The swap size in megabytes (defaults to `0`).
- `migrate` - (Optional) Migrate the container on node change instead of
    re-creating it (defaults to `false`).
- `mount_point` - (Optional) An additional volume mount or host bind mount
    (multiple blocks supported). Use this for data volumes, shared
    directories, or attaching pre-existing PVE volumes.

    -> Mount points are positional: the first block is `mp0` in Proxmox VE, the
    second `mp1`, and so on. Appending a block, removing the last block, or
    reconfiguring an existing one is applied in place, and a running container
    is restarted. Removing or inserting a block before existing ones recreates
    the container, as does decreasing the `size` of a mount point whose `volume`
    is a datastore ID, or pointing its `volume` at a different datastore ID or
    host path. Increasing the `size` of such a mount point resizes the volume
    in place. Changing `volume` to the ID of another existing volume is
    applied in place: the new volume is attached and the previous one stays on
    the datastore as an unused volume. Proxmox VE does not check that the new
    volume exists, and it keeps the real size of an existing volume: a `size`
    that differs from it is not applied and shows as a change on every plan,
    and each apply of that change restarts a running container. A removed
    volume mount stays on the datastore as an unused volume; bind and device
    mounts are just dropped.

    - `acl` (Optional) Explicitly enable or disable ACL support.
    - `backup` (Optional) Whether to include the mount point in backups (only
        used for volume mount points, defaults to `false`).
    - `mount_options` (Optional) List of extra mount options.
    - `path` (Required) Path to the mount point as seen from inside the
        container.
    - `quota` (Optional) Enable user quotas inside the container (not supported
        with ZFS subvolumes).
    - `read_only` (Optional) Read-only mount point.
    - `replicate` (Optional) Will include this volume to a storage replica job (defaults to `true`).
    - `shared` (Optional) Mark this non-volume mount point as available on all
        nodes.
    - `size` (Optional) Volume size (only for volume mount points).
        Can be specified with a unit suffix (e.g. `10G`).
    - `volume` (Required) Volume reference. Accepts a Proxmox storage ID
        (e.g. `local-lvm`) to allocate a new volume, a full PVE volume ID
        (e.g. `local-lvm:subvol-108-disk-101`) to mount an existing volume,
        or an absolute host path (e.g. `/mnt/bindmounts/shared`) to
        bind-mount a host directory.
    - `path_in_datastore` (Computed) The in-datastore path to the mount point volume.
        Use this attribute for cross-resource references instead of `volume`.
- `idmap` - (Optional) UID/GID mapping for unprivileged containers (multiple
    blocks supported). These are written as `lxc.idmap` entries in the container
    configuration file via SSH, since the Proxmox API does not support writing
    `lxc[n]` parameters.
    - `type` - (Required) Mapping type (`uid` or `gid`).
    - `container_id` - (Required) Starting ID in the container namespace.
    - `host_id` - (Required) Starting ID in the host namespace.
    - `size` - (Required) Number of IDs to map (must be at least `1`).
- `device_passthrough` - (Optional) Device to pass through to the container (multiple blocks supported).
    - `deny_write` - (Optional) Deny the container to write to the device (defaults to `false`).
    - `gid` - (Optional) Group ID to be assigned to the device node.
    - `mode` - (Optional) Access mode to be set on the device node. Must be a
        4-digit octal number.
    - `path` - (Required) Device to pass through to the container (e.g. `/dev/sda`).
    - `uid` - (Optional) User ID to be assigned to the device node.
- `network_interface` - (Optional) A network interface (multiple blocks
    supported).
    - `bridge` - (Optional) The name of the network bridge (defaults
        to `vmbr0`).
    - `enabled` - (Optional) Whether to enable the network device (defaults
        to `true`).
    - `firewall` - (Optional) Whether this interface's firewall rules should be
        used (defaults to `false`).
    - `host_managed` - (Optional) Whether the host runs DHCP on this interface's
        behalf (defaults to `false`). Requires Proxmox VE 9.1+. Required for
        application containers that do not include a DHCP client.
    - `mac_address` - (Optional) The MAC address.
    - `mtu` - (Optional) Maximum transfer unit of the interface. Cannot be
        larger than the bridge's MTU.
    - `name` - (Required) The network interface name.
    - `rate_limit` - (Optional) The rate limit in megabytes per second.
    - `vlan_id` - (Optional) The VLAN identifier.
- `node_name` - (Required) The name of the node to assign the container to.
- `operating_system` - (Required) The Operating System configuration.
    - `template_file_id` - (Required) The identifier for an OS template file.
       The ID format is `<datastore_id>:<content_type>/<file_name>`, for example `local:iso/jammy-server-cloudimg-amd64.tar.gz`.
       Can be also taken from `proxmox_virtual_environment_download_file` resource, or from the output of `pvesm list <storage>`.
    - `type` - (Optional) The type (defaults to `unmanaged`).
        - `alpine` - Alpine.
        - `archlinux` - Arch Linux.
        - `centos` - CentOS.
        - `debian` - Debian.
        - `devuan` - Devuan.
        - `fedora` - Fedora.
        - `gentoo` - Gentoo.
        - `nixos` - NixOS.
        - `opensuse` - openSUSE.
        - `ubuntu` - Ubuntu.
        - `unmanaged` - Unmanaged.
- `pool_id` - (Optional) The identifier for a pool to assign the container to.
- `protection` - (Optional) Whether to set the protection flag of the container (defaults to `false`). This will prevent the container itself and its disk for remove/update operations.
- `started` - (Optional) Whether to start the container (defaults to `true`).
- `startup` - (Optional) Defines startup and shutdown behavior of the container.
    - `order` - (Optional) A non-negative number defining the general startup
        order (defaults to `-1`, meaning no specific order).
    - `up_delay` - (Optional) A non-negative number defining the delay in
        seconds before the next container is started.
    - `down_delay` - (Optional) A non-negative number defining the shutdown
        timeout in seconds. When the node stops all guests (e.g. on host
        shutdown), Proxmox VE waits this long for the container to shut down before
        stopping it. When unset, the node's bulk stop timeout is used
        (180 seconds by default).
- `start_on_boot` - (Optional) Automatically start container when the host
  system boots (defaults to `true`).
- `purge_on_destroy` - (Optional) Whether to purge the container from backup,
  replication and HA configurations on destroy (defaults to `true`). Proxmox
  refuses to delete a container that is still referenced by an HA resource or
  a replication job unless this is set.
- `delete_unreferenced_disks_on_destroy` - (Optional) Whether to also delete
  disks on any enabled storage that carry the container ID but are not
  referenced in its configuration (defaults to `false`). Unlike the VM
  resource, this is opt-in for containers so that deliberately detached
  volumes are not removed on destroy.
- `tags` - (Optional) A list of tags the container tags. This is only meta
  information (defaults to `[]`). Note: Proxmox always sorts the container tags and set them to lowercase.
  If tag contains capital letters, then Proxmox will always report a
  difference on the resource. You may use the `ignore_changes` lifecycle
  meta-argument to ignore changes to this attribute.
- `template` - (Optional) Whether to create a template (defaults to `false`).
- `timeout_create` - (Optional) Timeout for creating a container in seconds (defaults to 1800).
- `timeout_clone` - (Optional) Timeout for cloning a container in seconds (defaults to 1800).
- `timeout_delete` - (Optional) Timeout for deleting a container in seconds (defaults to 60).
- `timeout_migrate` - (Optional) Timeout for migrating the container to another node, in seconds (defaults to
  1800).
- `timeout_update` - (Optional) Timeout for updating a container in seconds (defaults to 1800).
- `unprivileged` - (Optional) Whether the container runs as unprivileged on the host (defaults to `false`).
- `wait_for_ip` - (Optional) Configuration for waiting for specific IP address types when the container starts.
    - `ipv4` - (Optional) Wait for at least one IPv4 address (non-loopback, non-link-local unless allowed by `cidrs`) (defaults to `false`).
    - `ipv6` - (Optional) Wait for at least one IPv6 address (non-loopback, non-link-local unless allowed by `cidrs`) (defaults to `false`).
    - `cidrs` - (Optional) Only addresses inside one of these CIDRs (e.g. `["10.0.0.0/8", "2001:db8::/64"]`) count when waiting. Setting this disables the default loopback/link-local address exclusion; the `lo` interface is still skipped unless `interfaces` is also set. Avoid catch-all CIDRs such as `0.0.0.0/0` or `::/0`: they also match link-local addresses, which can end the wait before the real address is assigned; use `ipv4` or `ipv6` to require a family instead. When `ipv4` or `ipv6` is `true`, at least one CIDR of that family is required.
    - `interfaces` - (Optional) Only addresses on interfaces whose name fully matches one of these regular expressions (RE2, e.g. `["eth[0-9]+"]`) count when waiting. Setting this disables the default skip of the `lo` interface; loopback/link-local addresses stay excluded unless `cidrs` is also set.
    - `timeout` - (Optional) How long to wait for an address after the provider starts or reboots the container (defaults to `5m`). On timeout the apply continues with a warning listing the addresses that were rejected.

    When `wait_for_ip` is not specified or both `ipv4` and `ipv6` are `false`, the provider waits for any valid global unicast address (IPv4 or IPv6). In dual-stack networks where DHCPv6 responds faster, this may result in only IPv6 addresses being available. Set `ipv4 = true` to ensure IPv4 address availability.

    `cidrs` and `interfaces` are combined per address (an address must match both). They only decide when waiting stops; `ipv4` and `ipv6` are not filtered. When the block is set, create and any update that starts or reboots the container wait for up to `timeout`. Every refresh also waits, for up to 10 seconds, and if no address qualifies, `ipv4` and `ipv6` are left empty.
- `vm_id` - (Optional) The container identifier. Changing it forces the container to be replaced — the plan shows a destroy and create, not an in-place update. A change that only corrects a stored value to the container's real ID (for example the legacy `-1`) is applied in place.
- `features` - (Optional) The container feature flags. Changing flags (except nesting) is only allowed for `root@pam` authenticated user.
    - `nesting` - (Optional) Whether the container is nested (defaults to `false`)
    - `fuse` - (Optional) Whether the container supports FUSE mounts (defaults to `false`)
    - `keyctl` - (Optional) Whether the container supports `keyctl()` system call (defaults to `false`)
    - `mount` - (Optional) List of allowed mount types (`cifs` or `nfs`)
    - `mknod` - (Optional) Whether the container supports `mknod()` system call (defaults to `false`)
- `hook_script_file_id` - (Optional) The identifier for a file containing a hook script (needs to be executable, e.g. by using the `proxmox_virtual_environment_file.file_mode` attribute).

## Container migration

Setting `migrate = true` makes a change to `node_name` migrate the container instead of destroying and
recreating it.

~> **Important:** containers cannot be migrated live. Unlike virtual machines, a running container is
migrated by shutting it down, moving it, and starting it again on the target node, so every migration of
a running container incurs downtime. Set `timeout_migrate` high enough to cover the shutdown grace
period, the volume copy and the boot.

A stopped container is migrated offline and is not started as a side effect. If `started = true`, it is
started on the target node afterwards as usual.

If the same apply also makes any other configuration change — including ones that would not need a
restart on their own, such as `tags` or `description` — or changes `idmap`, or sets `started` to `false`,
the provider shuts the container down, migrates it offline, applies the change on the target node, and then
starts it (or leaves it stopped). This avoids starting the container with stale configuration and
restarting it twice.

The `timeout_update` clock restarts once the container has arrived on the target node, so a long volume
copy cannot eat into the time available for the configuration write, start or reboot that follows it.

Containers managed by Proxmox HA are set to the HA state `ignored` for the duration of the migration, so
that HA does not intercept the shutdown, migration and start or relocate the container afterwards. Once the
container is in its final run state on the target node, its original HA state is restored; if the apply
changes `started`, a `started`, `stopped` or `disabled` HA state is restored to match it instead.

Every migration needs `VM.Migrate` on the container and `Sys.Audit` on `/`, which the provider uses to check
whether the container is HA-managed. Migrating an HA-managed container also needs `Sys.Console` on `/` to
change its HA state.

### Bind mounts

A `mount_point` that references a host path rather than a storage volume blocks migration unless the
mount point has `shared = true`. This asserts that the same path exists on all nodes in the cluster.

~> **Note:** `shared` and `node_name` cannot be changed in the same apply. Proxmox validates the mount
point against the container's current configuration when the migration starts, and the provider writes
configuration changes to the target node after the move, so the migration is refused before the new
`shared = true` takes effect. Apply `shared = true` first, then change `node_name`.

~> **Warning:** if the asserted path does not exist on the target node, the configuration and volumes
still move, but starting the container there fails. The container is left stopped on the target node and
its configuration on the source node is gone — there is no automatic fail-back. Create the missing path
on the target node, then start the container to recover.

Migration behavior for `device_passthrough` devices has not been verified. A device passed through to a
container is node-local, so the same device should be expected to need to exist on the target node, but
this has not been tested — do not assume it behaves like a `shared` bind mount.

## Container updates and restarts

Unlike `proxmox_virtual_environment_vm`, this resource has no `reboot_after_update` attribute.
The provider restarts or reboots a running container itself when an update needs it; there is no
switch to keep the container online, and no warning-only outcome.

| Change | Behavior on a running container |
| ------ | ------------------------------- |
| `cpu` (`cores`, `architecture`, `units`, ...) | Applied in place — no restart |
| `network_interface` (including `firewall`) | Restarted |
| `initialization.hostname` | Restarted |
| `console`, `dns`, `entrypoint`, `environment_variables` | Restarted |
| `features`, `device_passthrough`, `idmap`, `operating_system.type` | Restarted |
| `mount_point` | Restarted; removing or inserting a block before existing ones recreates the container (see `mount_point` above) |
| `disk.size` (increase), `disk.acl`, `disk.quota`, `disk.replicate` | Resized or applied in place — no restart |
| `disk.mount_options` | Restarted |
| `disk.size` (decrease) | **Error** — volumes can only grow |
| `template`, `vm_id`, `pool_id` | Force replacement |

Changes that would not need a restart on their own, such as `tags` or `description`, are applied without
restarting the container.

-> **Tip:** Run `terraform plan` after changing container attributes. The plan output indicates whether a change is applied in place or forces replacement.

## Attribute Reference

- `ipv4` - The map of IPv4 addresses per network devices. Returns the first address for each network device, if multiple addresses are assigned.
- `ipv6` - The map of IPv6 addresses per network device. Returns the first address for each network device, if multiple addresses are assigned.

## Example: Shared data volumes

In this example container `data_holder` holds two data volumes, and is not used
as an actual container, but only as an owner of the volumes.
It is never started.

Container `data_user` mounts those volumes at `/mnt/data0` and `/mnt/data1`.
**Container `data_user` can be *re-created/replaced* without losing data stored
on volumes owned by `data_holder`.**

~> **Experimental** Please test your configuration first in an environment where you can tolerate the potential data loss.

~> Do *not* simultaneously run more than one container using the same volume.
For most filesystems, mounting one volume in multiple containers will cause
errors or even data corruption.

```hcl
resource "proxmox_virtual_environment_container" "data_holder" {
  node_name     = "first-node"
  started       = false
  start_on_boot = false

  mount_point {
    volume = "local-lvm"
    size   = "1G"
    path   = "/mnt/data0"
  }

  mount_point {
    volume = "local-lvm"
    size   = "4G"
    path   = "/mnt/data1"
  }

  # ... disk, initialization, network_interface, operating_system, etc.

  lifecycle {
    prevent_destroy = true
  }
}

resource "proxmox_virtual_environment_container" "data_user" {
  node_name = "first-node"

  # mounted volumes from data_holder
  mount_point {
    volume = proxmox_virtual_environment_container.data_holder.mount_point[0].path_in_datastore
    path   = "/mnt/data0"
  }

  mount_point {
    volume = proxmox_virtual_environment_container.data_holder.mount_point[1].path_in_datastore
    path   = "/mnt/data1"
  }

  # ... disk, initialization, network_interface, operating_system, etc.
}
```

-> Mount points are positional: `mount_point[0]` is `mp0`, `mount_point[1]` is
`mp1`, and so on. Always *append* new mount points at the end of the holder's
list. Inserting or removing a block before existing ones shifts the positions
and recreates the holder container and its volumes.

-> On the consumer, omit `size` on a borrowed mount point. The volume already
exists and Proxmox VE manages its real size. A `size` that stops matching it,
for example after the holder's volume has been grown, shows as a change on
every plan.

~> Stop the consumer before increasing the `size` of a holder mount point, and
apply that stop on its own first. While a running consumer has the volume
mounted, Proxmox VE grows the volume but cannot grow the filesystem on it: the
apply succeeds and the consumer keeps seeing the old size, even after a
restart.

~> Do *not* migrate the holder while a consumer uses its volumes: keep
`migrate = false` (the default) and do not change its `node_name`. Migrating
the holder copies its volumes to the target node but cannot remove the source
copies that a running consumer still mounts, which leaves the live data
stranded on the source node.

## Import

Instances can be imported using the `node_name` and the `vm_id`, e.g.,

```bash
terraform import proxmox_virtual_environment_container.ubuntu_container first-node/1234
```
