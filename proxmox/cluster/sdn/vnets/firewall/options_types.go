/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package firewall

import "github.com/bpg/terraform-provider-proxmox/proxmox/types"

type OptionsGetResponseBody struct {
	Data *OptionsGetResponseData `json:"data,omitempty"`
}

type OptionsGetResponseData struct {
	Enable          *types.CustomBool `json:"enable,omitempty"            url:"enable,omitempty,int"`
	PolicyForward   *string           `json:"policy_forward,omitempty"    url:"policy_forward,omitempty"`
	LogLevelForward *string           `json:"log_level_forward,omitempty" url:"log_level_forward,omitempty"`
}

type OptionsPutRequestBody struct {
	OptionsGetResponseData

	Delete []string `url:"delete,omitempty,comma"`
}
