// SPDX-License-Identifier: BSD-3-Clause
//go:build windows && race

package process

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPpidNumThreads_Race covers the ppid cache being written from
// NumThreads() while Ppid() reads it. Both go through the same field, so
// only the mutex in getPpid/setPpid keeps them apart.
func TestPpidNumThreads_Race(t *testing.T) {
	p := testGetProcess()

	const rounds = 20
	errs := make([]error, 2)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < rounds && errs[0] == nil; i++ {
			_, errs[0] = p.NumThreads()
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < rounds && errs[1] == nil; i++ {
			_, errs[1] = p.Ppid()
		}
	}()
	wg.Wait()

	require.NoError(t, errs[0])
	require.NoError(t, errs[1])
}
