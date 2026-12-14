resource "proxmox_network_ovs_bridge" "vmbr20" {
  node_name = "pve"
  name      = "vmbr20"
}

resource "proxmox_network_ovs_bond" "bond1" {
  node_name = "pve"
  name      = "bond1"

  # Referencing the bridge makes Terraform create it first.
  ovs_bridge = proxmox_network_ovs_bridge.vmbr20.name

  # Physical interfaces that make up the bond.
  slaves = ["ens1f0", "ens2f0"]

  bond_mode = "active-backup"

  comment = "bond1 uplink"
}
