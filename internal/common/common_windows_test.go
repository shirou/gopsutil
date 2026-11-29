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
	orig := pdhCloseQuery
	pdhCloseQuery = func(query windows.Handle) {
		closed = append(closed, query)
		orig(query)
	}
	t.Cleanup(func() { pdhCloseQuery = orig })

	_, err := NewWin32PerformanceCounter("x", `\No Such Object(nope)\No Such Counter`)
	require.Error(t, err)
	require.Len(t, closed, 1)
	require.NotEqual(t, windows.Handle(0), closed[0])
}
