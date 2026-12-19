// SPDX-License-Identifier: BSD-3-Clause
package disk

// mountReadOnlyBit is MNT_RDONLY on OpenBSD and NetBSD.
const mountReadOnlyBit uint64 = 0x1

// partitionReadOnlyOpts reports rw or ro. Both platforms use the same bit.
func partitionReadOnlyOpts(flags uint64) []string {
	if flags&mountReadOnlyBit != 0 {
		return []string{"ro"}
	}
	return []string{"rw"}
}
