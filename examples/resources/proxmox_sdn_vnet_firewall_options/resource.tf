resource "proxmox_sdn_applier" "finalizer" {}

resource "proxmox_sdn_zone_simple" "example" {
  id         = "fwzone"
  depends_on = [proxmox_sdn_applier.finalizer]
}

resource "proxmox_sdn_vnet" "example" {
  id   = "fwnet"
  zone = proxmox_sdn_zone_simple.example.id
}

resource "proxmox_sdn_applier" "example" {
  lifecycle {
    replace_triggered_by = [proxmox_sdn_zone_simple.example, proxmox_sdn_vnet.example]
  }
}

resource "proxmox_sdn_vnet_firewall_options" "example" {
  vnet              = proxmox_sdn_vnet.example.id
  enable            = true
  policy_forward    = "DROP"
  log_level_forward = "info"

  depends_on = [proxmox_sdn_applier.example]
}
