resource "proxmox_network_ovs_bridge" "vmbr20" {
  node_name = "pve"
  name      = "vmbr20"

  # Interfaces the bridge owns, e.g. a physical NIC. OVS bonds and internal ports attach
  # themselves through their `ovs_bridge` (see proxmox_network_ovs_bond and
  # proxmox_network_ovs_intport) and are not listed here.
  ports = ["ens20"]

  ovs_options = "rstp_enable=true"

  comment = "OVS bridge managed by Terraform"
}
