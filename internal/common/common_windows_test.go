// SPDX-License-Identifier: BSD-3-Clause
//go:build windows

package common

import (
	"context"
	"errors"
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

func TestWMIQueryDoesNotStartASecondCall(t *testing.T) {
	entered := make(chan struct{}, 2)
	block := make(chan struct{})
	done := make(chan struct{}, 2)
	t.Cleanup(func() {
		close(block)
		<-done
	})
	query := func() error {
		entered <- struct{}{}
		<-block
		done <- struct{}{}
		return errors.New("query finished")
	}

	ctx, cancel := context.WithCancel(context.Background())
	first := make(chan error, 1)
	go func() {
		first <- runWMIQuery(ctx, query)
	}()
	<-entered
	cancel()
	require.ErrorIs(t, <-first, context.Canceled)

	second := make(chan error, 1)
	go func() {
		second <- runWMIQuery(context.Background(), query)
	}()
	select {
	case <-entered:
		t.Fatal("second wmi query started")
	case err := <-second:
		require.ErrorIs(t, err, ErrWMIQueryInProgress)
	}
}

func TestWMIQueryAllowsTheNextCallAfterSuccess(t *testing.T) {
	var n int
	call := func() error {
		n++
		if n < 0 {
			return errors.New("negative")
		}
		return nil
	}
	require.NoError(t, runWMIQuery(context.Background(), call))
	require.NoError(t, runWMIQuery(context.Background(), call))
	require.Equal(t, 2, n)
}
