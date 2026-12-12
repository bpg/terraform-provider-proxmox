---
layout: page
title: proxmox_virtual_environment_user
parent: Resources
subcategory: Virtual Environment
---

# Resource: proxmox_virtual_environment_user

Manages a user.

~> **Deprecation:** the inline `acl` block is deprecated. Manage user ACLs via the dedicated
[`proxmox_acl`](acl.md) resource instead. The `acl` block is no longer auto-populated from a
cluster-wide fetch on refresh or import; existing configurations using `acl` blocks continue
to work, but new code should use `proxmox_acl`.

## Example Usage

```hcl
resource "proxmox_virtual_environment_user" "operations_automation" {
  comment  = "Managed by Terraform"
  password = "a-strong-password"
  user_id  = "operations-automation@pve"
}

resource "proxmox_acl" "operations_automation_vms" {
  user_id   = proxmox_virtual_environment_user.operations_automation.user_id
  path      = "/vms/1234"
  role_id   = proxmox_virtual_environment_role.operations_monitoring.role_id
  propagate = true
}

resource "proxmox_virtual_environment_role" "operations_monitoring" {
  role_id = "operations-monitoring"

  privileges = [
    "VM.GuestAgent.Audit",
  ]
}
```

## Argument Reference

- `acl` - (Optional, **Deprecated**) The access control list (multiple blocks supported). Use
  [`proxmox_acl`](acl.md) instead.
    - `path` - The path.
    - `propagate` - Whether to propagate to child paths.
    - `role_id` - The role identifier.
- `comment` - (Optional) The user comment.
- `email` - (Optional) The user's email address.
- `enabled` - (Optional) Whether the user account is enabled.
- `expiration_date` - (Optional) The user account's expiration date (RFC 3339).
- `first_name` - (Optional) The user's first name.
- `groups` - (Optional) The user's groups.
- `keys` - (Optional) The user's keys.
- `last_name` - (Optional) The user's last name.
- `password` - (Optional) The user's password. Required for PVE or PAM realms.
- `user_id` - (Required) The user identifier.

-> This resource has no write-only (`password_wo`) counterpart: the password is a plain, `Sensitive` attribute, so it is stored in Terraform state. Keep state encrypted and access-controlled. The provider does not yet expose write-only arguments on this resource (`proxmox_acme_dns_plugin` and `proxmox_realm_openid` are the resources that support them).

## Attribute Reference

There are no additional attributes available for this resource.

## Import

Instances can be imported using the `user_id`, e.g.,

```bash
terraform import proxmox_virtual_environment_user.operations_automation operations-automation@pve
```
