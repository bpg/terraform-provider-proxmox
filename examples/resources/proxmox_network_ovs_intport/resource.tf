resource "proxmox_network_ovs_bridge" "vmbr20" {
  node_name = "pve"
  name      = "vmbr20"
}

# Host interface on VLAN 50 of the bridge, e.g. for management traffic.
resource "proxmox_network_ovs_intport" "mgmt" {
  node_name = "pve"
  name      = "mgmt"

  ovs_bridge = proxmox_network_ovs_bridge.vmbr20.name
  ovs_tag    = 50

  address = "10.50.0.11/24"
  gateway = "10.50.0.1"

  comment = "management"
}
