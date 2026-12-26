// SPDX-License-Identifier: BSD-3-Clause
//go:build openbsd

package disk

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"golang.org/x/sys/unix"
)

// partitionReadOnlyOpts treats bit 0 as read-only. OpenBSD MNT_RDONLY is that bit.
var _ = map[bool]struct{}{false: {}, unix.MNT_RDONLY == 1: {}}

func TestPartitionMountOpts(t *testing.T) {
	assert.Equal(t, []string{"rw"}, partitionMountOpts(0))
	assert.Equal(t, []string{"ro"}, partitionMountOpts(uint64(unix.MNT_RDONLY)))
	assert.Equal(t, []string{"ro", "sync", "noatime"}, partitionMountOpts(
		uint64(unix.MNT_RDONLY|unix.MNT_SYNCHRONOUS|unix.MNT_NOATIME),
	))
}
