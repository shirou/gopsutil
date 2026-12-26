// SPDX-License-Identifier: BSD-3-Clause
//go:build netbsd

package disk

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// partitionReadOnlyOpts treats bit 0 as read-only. NetBSD MNT_RDONLY is that bit.
var _ = map[bool]struct{}{false: {}, MNT_RDONLY == 1: {}}

func TestPartitionMountOpts(t *testing.T) {
	assert.Equal(t, []string{"rw"}, partitionMountOpts(0))
	assert.Equal(t, []string{"ro"}, partitionMountOpts(uint64(MNT_RDONLY)))
	assert.Equal(t, []string{"ro", "sync", "noatime"}, partitionMountOpts(
		uint64(MNT_RDONLY|MNT_SYNCHRONOUS|MNT_NOATIME),
	))
}
