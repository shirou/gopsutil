// SPDX-License-Identifier: BSD-3-Clause
//go:build windows

package mem

import (
	"testing"
	"unsafe"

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

// Win32 SIZE_T is 4 bytes on 386 and 8 bytes on amd64. These structs
// used to store those fields as uint64, which matches only the 8-byte
// width. GetPerformanceInfo and EnumPageFilesW then decode the wrong
// offsets on 386.
func TestWindowsSwapStructLayout(t *testing.T) {
	var perf performanceInformation
	var page enumPageFileInformation
	switch unsafe.Sizeof(uintptr(0)) {
	case 8:
		assert.Equal(t, uintptr(104), unsafe.Sizeof(perf))
		assert.Equal(t, uintptr(16), unsafe.Offsetof(perf.commitLimit))
		assert.Equal(t, uintptr(80), unsafe.Offsetof(perf.pageSize))
		assert.Equal(t, uintptr(32), unsafe.Sizeof(page))
		assert.Equal(t, uintptr(16), unsafe.Offsetof(page.totalInUse))
	case 4:
		assert.Equal(t, uintptr(56), unsafe.Sizeof(perf))
		assert.Equal(t, uintptr(8), unsafe.Offsetof(perf.commitLimit))
		assert.Equal(t, uintptr(40), unsafe.Offsetof(perf.pageSize))
		assert.Equal(t, uintptr(20), unsafe.Sizeof(page))
		assert.Equal(t, uintptr(12), unsafe.Offsetof(page.totalInUse))
	default:
		t.Fatalf("unexpected uintptr width %d", unsafe.Sizeof(uintptr(0)))
	}
}
