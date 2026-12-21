resource "proxmox_realm_ldap" "example" {
  realm = "example-ldap"

  server1   = "ldap.example.com"
  port      = 389
  base_dn   = "ou=people,dc=example,dc=com"
  user_attr = "uid"
}

resource "proxmox_realm_sync_job" "nightly_sync" {
  id       = "nightly-realm-sync"
  realm    = proxmox_realm_ldap.example.realm
  schedule = "*-*-* 02:00"

  # Synchronize both users and groups
  scope = "both"

  # Remove ACLs and entries that no longer exist in the realm
  remove_vanished = "acl;entry"

  # Enable newly synchronized users immediately
  enable_new = true

  comment = "Nightly realm synchronization"
}