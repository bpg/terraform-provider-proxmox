---
layout: page
title: proxmox_cloudinit_bootstrap
parent: Resources
subcategory: Virtual Environment
description: |-
  Bootstraps a stopped VM with cloud-init through a temporary NoCloud seed ISO, without SSH. The ISO is removed once cloud-init finishes, so the VM can be migrated freely.
---

# Resource: proxmox_cloudinit_bootstrap

Bootstraps a stopped VM with cloud-init through a temporary NoCloud seed ISO, without SSH. The ISO is removed once cloud-init finishes, so the VM can be migrated freely.

## Requirements

Creation checks these before uploading anything, and fails without changing the VM if one is missing:

- The VM is stopped: create it with `started = false`.
- The guest agent is enabled (`agent { enabled = true }`), unless `wait_for = "poweroff"`.
- With `wait_for = "poweroff"`: the VM allows reboots (Proxmox's `reboot` option isn't `0`) and isn't managed by HA, because either would stop or start the VM behind the resource's back.
- `interface` (default `ide0`) is a free slot or an empty CD-ROM (`cdrom { interface = "ide0" file_id = "none" }`). On a free slot an empty CD-ROM stays after the bootstrap. Avoid `ide3` when the VM has no `cdrom` block: the VM resource manages that slot by default and removes the leftover CD-ROM on the next apply.
- The VM has no Proxmox cloud-init drive (no `initialization` block). For a clone of a template that has one, replace the drive with an empty CD-ROM on the same slot and set `interface` to it.

It also needs, without checking:

- `lifecycle { ignore_changes = [started] }` on the VM; otherwise the next apply stops it again.
- `qemu-guest-agent` installed in the guest. Installing it from the same `user_data` works; without it, the bootstrap waits for `timeout` and fails.
- A Linux guest with cloud-init. cloudbase-init (Windows) doesn't write the result file the resource waits for, so the bootstrap times out; use [`wait_for = "poweroff"`](#guests-without-the-guest-agent) instead.
- A guest agent that can read `/run/cloud-init/result.json`. RHEL-family images (RHEL, Rocky, AlmaLinux) block that by default; see [RHEL-family guests](#rhel-family-guests).

With `wait_for = "poweroff"` the last three don't apply; `user_data` must power the guest off instead.

## How it works

On create, the resource looks up the VM's node, builds the [NoCloud](https://docs.cloud-init.io/en/latest/reference/datasources/nocloud.html) seed ISO and uploads it as `file_name` to `datastore_id` on that node. It attaches the ISO, starts the VM, and reads `/run/cloud-init/result.json` through the guest agent until cloud-init finishes. The wait carries on through reboots that cloud-init triggers itself, such as `package_reboot_if_required`. Then it ejects and deletes the ISO, so nothing is left on the node and the VM can be migrated freely.

Afterwards it waits up to 2 minutes for every network device to get an IPv4 address. If an address is still missing, or the agent doesn't report the network interfaces, creation only warns: `ipv4_addresses` is incomplete or empty, and later refreshes fill it in.

With `wait_for = "poweroff"` the wait and the steps after it are different; see [Guests without the guest agent](#guests-without-the-guest-agent).

The resource never overwrites or deletes a file it didn't upload. If `file_name` already exists on the datastore, creation fails. A custom `file_name` must be unique on the datastore across all configurations that bootstrap VMs there. The default name is unique per VM ID within one cluster; when several clusters share an ISO datastore, set `file_name` to a name unique across them, e.g. one that includes the cluster name.

`node_name` records the node the VM was last seen on and follows migrations. If the cluster's resource list misses the VM (it can lag behind a VM created moments ago on another node), the VM's config is read on that node, and the VM counts as gone only when that read misses too.

## RHEL-family guests

RHEL, Rocky Linux and AlmaLinux images block the guest agent from reading `/run/cloud-init/result.json` twice, so the bootstrap waits for `timeout` and fails:

- `/etc/sysconfig/qemu-ga` keeps `guest-file-open`, `guest-file-read` and `guest-file-close` from the agent: current version 9 and later leave them out of the allow-list in `FILTER_RPC_ARGS`, early version 9 lists them in `BLOCK_RPCS`, version 8 in `BLACKLIST_RPC`. The agent answers `Command guest-file-open has been disabled`.
- SELinux denies the agent the file: `failed to open file '/run/cloud-init/result.json' (mode: 'r'): Permission denied`.

Adding this to `user_data` lifts both; each `sed` changes nothing where its variable isn't set. `runcmd` runs before cloud-init writes its result, and the changes persist across reboots:

```yaml
#cloud-config
runcmd:
  - sed -i -E '/^FILTER_RPC_ARGS=/ s/--allow-rpcs=/--allow-rpcs=guest-file-open,guest-file-read,guest-file-close,/' /etc/sysconfig/qemu-ga
  - sed -i -E '/^(BLACKLIST_RPC|BLOCK_RPCS)=/ { s/guest-file-(open|read|close),?//g; s/,("?)$/\1/; }' /etc/sysconfig/qemu-ga
  - setsebool -P virt_qemu_ga_read_nonsecurity_files on
  - systemctl restart qemu-guest-agent
```

Until `runcmd` restarts the agent, `TF_LOG=DEBUG` shows the "has been disabled" error while the resource keeps polling; that's expected.

This weakens the guest's hardening for the VM's lifetime: Proxmox users allowed to use the guest agent's file commands on the VM, including the provider's API token, can read every file SELinux doesn't treat as security-sensitive, such as the copy of `user_data` under `/var/lib/cloud`. Keep SELinux enforcing, and don't allow `guest-file-write`.

## Guests without the guest agent

With `wait_for = "poweroff"` the resource doesn't use the guest agent: it waits until the guest powers itself off, then ejects and deletes the seed ISO and starts the VM again. Use it for Windows with cloudbase-init, or any guest whose agent can't read cloud-init's result.

`user_data` must end by powering the guest off. With cloud-init:

```yaml
#cloud-config
power_state:
  mode: poweroff
```

cloudbase-init reads the seed only with the NoCloud service enabled, which its installer doesn't do. Set it in `cloudbase-init.conf` (and `cloudbase-init-unattend.conf` if the template uses it) before generalizing the template:

```ini
[DEFAULT]
metadata_services=cloudbaseinit.metadata.services.nocloudservice.NoCloudConfigDriveService
```

Otherwise cloudbase-init ignores the seed, the guest never powers off, and the bootstrap waits for `timeout`. Then end a PowerShell script with a delayed shutdown, so cloudbase-init can finish its remaining plugins before Windows goes down:

```powershell
#ps1_sysnative
# ... your setup ...
shutdown /s /t 60
```

What changes compared to the default:

- Success means the guest powered off. Errors in `user_data` aren't detected, so make a failure visible some other way, e.g. by not powering off, which times out.
- The IPv4 wait is skipped: `ipv4_addresses` starts empty and refreshes fill it in once a guest agent reports addresses.
- If the VM can't be started again afterwards, creation only warns: the VM is bootstrapped, so start it by hand instead of replacing it.
- The wait only ends with a power-off, so don't bootstrap a stopped VM that was bootstrapped before: its guest won't run the seed or power off again, and the wait runs until `timeout`.
- A stop while Proxmox holds a lock on the VM (a stop-mode backup, a migration) doesn't count as the guest's power-off.

## Example Usage

```terraform
# The datastore must allow the "Import" content type, which is off by default
# (Datacenter > Storage).
resource "proxmox_download_file" "ubuntu_cloud_image" {
  content_type = "import"
  datastore_id = "local"
  node_name    = "pve"
  url          = "https://cloud-images.ubuntu.com/noble/current/noble-server-cloudimg-amd64.img"
  # Ubuntu .img files are qcow2.
  file_name = "noble-server-cloudimg-amd64.qcow2"
}

resource "proxmox_virtual_environment_vm" "example" {
  node_name = "pve"
  name      = "example"
  machine   = "q35"

  # proxmox_cloudinit_bootstrap starts the VM once the seed ISO is attached.
  started = false

  # The VM ends up running, so force-stop it on destroy; a graceful ACPI shutdown
  # may hang if the guest agent is not installed.
  stop_on_destroy = true

  disk {
    datastore_id = "local-lvm"
    import_from  = proxmox_download_file.ubuntu_cloud_image.id
    interface    = "virtio0"
    size         = 20
  }

  # Empty drive the seed ISO is attached to. Optional: on a free slot the
  # bootstrap leaves an empty CD-ROM behind.
  cdrom {
    interface = "ide0"
    file_id   = "none"
  }

  network_device {
    bridge = "vmbr0"
  }

  agent {
    enabled = true
  }

  lifecycle {
    ignore_changes = [started]
  }
}

resource "proxmox_cloudinit_bootstrap" "example" {
  vm_id        = proxmox_virtual_environment_vm.example.vm_id
  datastore_id = "local"

  user_data = <<-EOT
    #cloud-config
    packages: [qemu-guest-agent]
    runcmd:
      - [systemctl, enable, --now, qemu-guest-agent]
  EOT

  lifecycle {
    # Bootstrap a replaced VM again. Use the VM's id: the whole VM would also
    # trigger on in-place VM updates.
    # cloud-init applies the seed only on a VM's first boot, so changing user_data
    # later fails the apply: replace the VM to apply it, with
    # -replace=proxmox_virtual_environment_vm.example.
    replace_triggered_by = [proxmox_virtual_environment_vm.example.id]
  }
}

# The guest's IPv4 addresses by the interface names the guest reports.
output "example_ipv4_addresses" {
  value = proxmox_cloudinit_bootstrap.example.ipv4_addresses
}

# A VM with two NICs. Without `initialization`, Proxmox generates no network config,
# so `network_config` names the NICs by the MACs Proxmox assigned.
resource "proxmox_virtual_environment_vm" "multi_nic" {
  node_name = "pve"
  name      = "multi-nic"
  machine   = "q35"

  started         = false
  stop_on_destroy = true

  disk {
    datastore_id = "local-lvm"
    import_from  = proxmox_download_file.ubuntu_cloud_image.id
    interface    = "virtio0"
    size         = 20
  }

  cdrom {
    interface = "ide0"
    file_id   = "none"
  }

  network_device {
    bridge = "vmbr0"
  }

  network_device {
    bridge = "vmbr1"
  }

  agent {
    enabled = true
  }

  lifecycle {
    ignore_changes = [started]
  }
}

resource "proxmox_cloudinit_bootstrap" "multi_nic" {
  vm_id        = proxmox_virtual_environment_vm.multi_nic.vm_id
  datastore_id = "local"

  user_data = <<-EOT
    #cloud-config
    packages: [qemu-guest-agent]
    runcmd:
      - [systemctl, enable, --now, qemu-guest-agent]
  EOT

  network_config = yamlencode({
    version = 1
    config = [for i, nic in proxmox_virtual_environment_vm.multi_nic.network_device : {
      type        = "physical"
      name        = "eth${i}"
      mac_address = lower(nic.mac_address)
      subnets     = [{ type = "dhcp" }]
    }]
  })

  lifecycle {
    replace_triggered_by = [proxmox_virtual_environment_vm.multi_nic.id]
  }
}
```

## Changing seed content

cloud-init applies the seed only on a VM's first boot. Changing `user_data`, `meta_data`, `network_config` or `vendor_data` after the bootstrap shows as an in-place update in the plan, and the apply fails without saving the change.

To bootstrap with the new content, replace the VM. With `replace_triggered_by` on the VM's `id`, `-replace=<VM address>` replaces this resource too; otherwise also pass `-replace=<this resource's address>`.

### Replacing VMs automatically when the content changes

To replace the VM automatically whenever the seed content changes, track it in a [`terraform_data`](https://developer.hashicorp.com/terraform/language/resources/terraform-data) resource (Terraform 1.4+ or OpenTofu 1.6+) and reference it from the VM's `replace_triggered_by`:

```terraform
resource "terraform_data" "example_seed" {
  input = sha256(file("${path.module}/cloud-init.yaml"))
}

resource "proxmox_virtual_environment_vm" "example" {
  # ...

  lifecycle {
    replace_triggered_by = [terraform_data.example_seed]
    ignore_changes       = [started]
  }
}

resource "proxmox_cloudinit_bootstrap" "example" {
  # ...
  user_data = file("${path.module}/cloud-init.yaml")

  lifecycle {
    replace_triggered_by = [proxmox_virtual_environment_vm.example.id]
  }
}
```

When `cloud-init.yaml` changes, `terraform_data.example_seed` updates in place, which triggers replacement of the VM and then the bootstrap resource. Creating it doesn't replace anything, so when adding it to an existing VM, apply it once before changing the content. Hashing the content with `sha256` avoids storing raw seed data in `terraform_data` state or showing it in plan diffs.

~> Any edit to the tracked content, including comments or whitespace, destroys and recreates the VM on the next apply. Keep `input` limited to static or external values (`file(...)`, variables or locals), not attributes computed from the VM itself (such as `network_device[*].mac_address`), which would create a dependency cycle.

### Keeping existing VMs when the content changes

To keep existing VMs as they are and give only VMs created or replaced later the current content, ignore the content attributes:

```terraform
resource "proxmox_cloudinit_bootstrap" "example" {
  # ...

  lifecycle {
    replace_triggered_by = [proxmox_virtual_environment_vm.example.id]

    # Opt-out: content changes no longer fail the apply, so existing VMs keep their old seed.
    ignore_changes = [user_data, meta_data, network_config, vendor_data]
  }
}
```

## Failures and recovery

| What happened                                                  | What to do                                                                                                                                                                                                                       |
| -------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| A requirement above is missing                                 | Fix the VM's configuration and apply again. Nothing was uploaded or changed.                                                                                                                                                     |
| cloud-init reported errors, or the wait timed out              | The ISO stays attached for debugging (`seed_file_id` names it) and the resource is tainted. Replace the VM to bootstrap it again; the replacement removes the ISO. While a local ISO is attached, the VM can't be migrated.       |
| The guest never powered off (`wait_for = "poweroff"`)          | Same as a timeout: the ISO stays attached and the resource is tainted. Check that `user_data` ends by powering off, then replace the VM.                                                                                          |
| The VM is already running                                      | cloud-init won't apply a seed on a later boot, so replace the VM. Don't stop it and apply again: a second boot doesn't run cloud-init's setup again, so the bootstrap could report success.                                       |
| "Unable to Remove Seed ISO" after cloud-init finished          | The VM is bootstrapped. Don't replace it or apply again: eject and delete the ISO by hand as the error says (with `wait_for = "poweroff"`, also start the VM), then run `untaint` on this resource.                               |
| The VM was deleted outside Terraform                           | Refresh removes the bootstrap from state, so it is created again with the VM. A seed ISO that a failed bootstrap left is not deleted then; refresh warns about it.                                                               |

cloud-init only reports the errors of its last boot. An error before a reboot it triggers itself (e.g. `package_reboot_if_required` after a failed package install) is not reported; check `/var/log/cloud-init.log` in the guest if a bootstrapped VM looks incomplete.

Changing any attribute other than the seed content and `vm_id` only updates state. Destroying the resource deletes only an ISO it uploaded and left behind; after a successful bootstrap it deletes nothing.

## Security

Seed contents are stored in Terraform state and inside the guest under `/var/lib/cloud`. While the ISO is on the datastore (during the bootstrap, or after a failed one), anyone who can read ISOs there can read it, and anyone who can write there can replace it before the VM boots, so use a datastore only trusted users can access.

<!-- schema generated by tfplugindocs -->
## Schema

### Required

- `datastore_id` (String) The datastore on the VM's node to upload the temporary seed ISO to. It must allow `iso` content.
- `user_data` (String, Sensitive) The `user-data` file contents, e.g. a `#cloud-config` document.
- `vm_id` (Number) The VM to bootstrap.

### Optional

- `file_name` (String) The file name of the temporary seed ISO on `datastore_id`. Defaults to `cloudinit-bootstrap-<vm_id>.iso`. It must end in `.iso` and use only letters, digits, `.`, `_` and `-` (Proxmox would rename other characters). Creation fails if a file with this name already exists on the datastore. A custom name must be unique on the datastore across all configurations that bootstrap VMs there. The default is unique per VM ID only within one cluster: set a custom name when several clusters share the datastore.
- `interface` (String) The slot to attach the seed ISO to, one of `ide[0-3]`, `sata[0-5]` or `scsi[0-30]`. Defaults to `ide0`. The slot must be free or hold an empty CD-ROM (`file_id = "none"`); on a free slot an empty CD-ROM stays after the bootstrap. Creation fails if the slot holds a disk or an ISO. Avoid `ide3` when the VM has no `cdrom` block: the VM resource manages that slot by default and removes the leftover CD-ROM on the next apply.
- `meta_data` (String, Sensitive) The `meta-data` file contents. Defaults to `instance-id` and `local-hostname` set to the VM name.
- `network_config` (String, Sensitive) The `network-config` file contents (network config version 1 or 2).
- `timeout` (Number) How long to wait for cloud-init to finish (or, with `wait_for = "poweroff"`, for the guest to power off), in seconds. Defaults to `1800`. After a timeout the seed ISO stays attached; while it is on a local datastore, the VM can't be migrated. Replacing the VM removes it.
- `vendor_data` (String, Sensitive) The `vendor-data` file contents.
- `wait_for` (String) How to tell that the bootstrap finished. Unset or `guest_agent`: read cloud-init's result through the QEMU guest agent, and fail if cloud-init reported errors. `poweroff`: wait for the guest to power itself off, without the guest agent, then remove the seed ISO and start the VM again. `user_data` must end by powering the guest off, errors in it aren't detected, and the IPv4 wait is skipped. Use it for guests without a working agent, such as Windows with cloudbase-init. Changing it after creation has no effect.

### Read-Only

- `id` (String) The VM ID.
- `ipv4_addresses` (Map of List of String) IPv4 addresses of the VM's network devices reported by the guest agent, keyed by guest interface name. Refreshed while the VM is running and every device has an address; the last known addresses are kept otherwise.
- `node_name` (String) The node the VM was last seen on. It follows migrations, and is used to find the VM when the cluster's resource list misses it.
- `seed_file_id` (String) The volume ID of the seed ISO this resource uploaded, while it is still on the datastore (after a failed or interrupted bootstrap). Empty otherwise; refresh clears it once the file is gone. Destroying the resource deletes only this file.
