// SPDX-License-Identifier: BSD-3-Clause
package disk

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPartitionReadOnlyOpts(t *testing.T) {
	assert.Equal(t, []string{"rw"}, partitionReadOnlyOpts(0))
	assert.Equal(t, []string{"ro"}, partitionReadOnlyOpts(mountReadOnlyBit))
	assert.Equal(t, []string{"rw"}, partitionReadOnlyOpts(0x2))
}
