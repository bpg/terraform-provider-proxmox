resource "proxmox_network_ovs_bridge" "vmbr20" {
  node_name = "pve"
  name      = "vmbr20"

  # Leave `ports` unset when OVS bonds or internal ports attach themselves to this bridge
  # (see proxmox_network_ovs_bond and proxmox_network_ovs_intport). To attach a physical
  # interface directly, list it here instead, e.g. ports = ["ens20"].

  ovs_options = "rstp_enable=true"

  comment = "OVS bridge managed by Terraform"
}
