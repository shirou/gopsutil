// SPDX-License-Identifier: BSD-3-Clause
//go:build windows

package mem

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSwapLimitBytesNoPageFile(t *testing.T) {
	// 12 pages of RAM and a commit limit of 10 pages. Unsigned
	// subtraction used to wrap instead of reporting no swap.
	assert.Equal(t, uint64(0), swapLimitBytes(10, 12, 4096))
	assert.Equal(t, uint64(0), swapLimitBytes(10, 10, 4096))
}

func TestSwapLimitBytes(t *testing.T) {
	assert.Equal(t, uint64(20*4096), swapLimitBytes(30, 10, 4096))
}
