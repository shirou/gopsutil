// SPDX-License-Identifier: BSD-3-Clause

package process

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestOpenFileHoldDuringCall(t *testing.T) {
	assert.Equal(t, 1, openFilePeak([]openFileLookup{
		openFileReady,
		openFileReady,
		openFileNotDisk,
	}))
	assert.Equal(t, 1, openFilePeak([]openFileLookup{
		openFileReady,
		openFileBlocked,
		openFileReady,
	}))
}

func openFilePeak(kinds []openFileLookup) int {
	live := 0
	peak := 0
	for _, kind := range kinds {
		live++
		if live > peak {
			peak = live
		}
		closeNow, stop := openFileHold(kind)
		if closeNow {
			live--
		}
		if stop {
			break
		}
	}
	return peak
}
