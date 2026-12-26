// SPDX-License-Identifier: BSD-3-Clause
//go:build windows

package common

import (
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/sys/windows"
)

func TestNewWin32PerformanceCounterClosesQueryWhenAddFails(t *testing.T) {
	var closed []windows.Handle
	orig := closeQuery
	closeQuery = func(query windows.Handle) {
		closed = append(closed, query)
		orig(query)
	}
	t.Cleanup(func() { closeQuery = orig })

	_, err := NewWin32PerformanceCounter("x", `\No Such Object(nope)\No Such Counter`)
	require.Error(t, err)
	require.Len(t, closed, 1)
	require.NotEqual(t, windows.Handle(0), closed[0])

	// A closed query gives PDH_INVALID_HANDLE. An open query with no
	// counters gives PDH_NO_DATA instead.
	r, _, _ := PdhCollectQueryData.Call(uintptr(closed[0]))
	require.Equal(t, uintptr(PDH_INVALID_HANDLE), r)
}

func TestNewWin32PerformanceCounterReturnsErrorWhenPdhCannotBeLoaded(t *testing.T) {
	orig := PdhOpenQuery
	PdhOpenQuery = windows.NewLazySystemDLL("gopsutil-missing-pdh.dll").NewProc("PdhOpenQuery")
	t.Cleanup(func() { PdhOpenQuery = orig })

	_, err := NewWin32PerformanceCounter("x", `\Paging File(_Total)\% Usage`)
	require.Error(t, err)
}
