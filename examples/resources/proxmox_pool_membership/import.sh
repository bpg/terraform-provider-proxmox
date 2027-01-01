#!/usr/bin/env sh
# Resource pool membership can be imported using its unique identifier, e.g.: {pool_id}/{type}/{member_id}
terraform import proxmox_pool_membership.example_membership test-pool/vm/102
terraform import proxmox_pool_membership.network_membership test-pool/network/vnet/rns001/rns001a/42
