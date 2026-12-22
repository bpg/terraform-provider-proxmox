# Node Affinity Rule: assign VMs to preferred nodes with priorities.
# Non-strict rules allow failover to other nodes; strict rules do not.
resource "proxmox_virtual_environment_harule" "prefer_node1" {
  rule      = "prefer-node1"
  type      = "node-affinity"
  comment   = "Prefer node1 for these VMs"
  resources = ["vm:100", "vm:101"]

  nodes = {
    node1 = 2 # Higher priority
    node2 = 1
    node3 = 1
  }

  strict = false
}

# Node Affinity Rule (Negative): keep VMs away from the given nodes (PVE 9.3+).
# Node priorities are not supported with negative affinity.
resource "proxmox_virtual_environment_harule" "avoid_node3" {
  rule      = "avoid-node3"
  type      = "node-affinity"
  comment   = "Never run these VMs on node3"
  resources = ["vm:102", "vm:103"]
  affinity  = "negative"

  nodes = {
    node3 = null
  }

  strict = true
}

# Resource Affinity Rule (Positive): keep resources together on the same node.
resource "proxmox_virtual_environment_harule" "keep_together" {
  rule      = "db-cluster-together"
  type      = "resource-affinity"
  comment   = "Keep database replicas on the same node"
  resources = ["vm:200", "vm:201"]
  affinity  = "positive"
}

# Resource Affinity Rule (Negative / Anti-Affinity): keep resources on
# separate nodes for high availability.
resource "proxmox_virtual_environment_harule" "keep_apart" {
  rule      = "db-cluster-apart"
  type      = "resource-affinity"
  comment   = "Spread database replicas across nodes"
  resources = ["vm:200", "vm:201", "vm:202"]
  affinity  = "negative"
}
