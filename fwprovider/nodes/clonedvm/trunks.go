/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package clonedvm

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

const (
	minVLANID = 1
	maxVLANID = 4094
)

// parseTrunk parses a trunk entry, either a VLAN ID ("10") or a range of VLAN IDs ("20-30"), and returns its first ID.
func parseTrunk(value string) (uint64, error) {
	start, end, isRange := strings.Cut(value, "-")

	first, err := strconv.ParseUint(start, 10, 16)
	if err != nil {
		return 0, fmt.Errorf("invalid VLAN ID %q: %w", start, err)
	}

	last := first

	if isRange {
		if last, err = strconv.ParseUint(end, 10, 16); err != nil {
			return 0, fmt.Errorf("invalid VLAN ID %q: %w", end, err)
		}
	}

	if first < minVLANID || last > maxVLANID || first > last {
		return 0, fmt.Errorf("invalid VLAN ID or range %q", value)
	}

	return first, nil
}

// sortTrunks orders trunks by VLAN ID. Terraform orders a set of strings alphabetically, and PVE re-plugs the interface
// of a running VM when the order in the config changes.
func sortTrunks(trunks []string) {
	firstID := func(trunk string) uint64 {
		first, err := parseTrunk(trunk)
		if err != nil {
			// the schema validator has already rejected entries that don't parse
			return 0
		}

		return first
	}

	slices.SortStableFunc(trunks, func(a, b string) int {
		return cmp.Compare(firstID(a), firstID(b))
	})
}
