// SPDX-License-Identifier: BSD-3-Clause
//go:build darwin

// Package machtest checks Mach port ownership in Darwin tests.
package machtest

import (
	"testing"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shirou/gopsutil/v4/internal/common"
)

// AssertStableRefs checks process-wide send rights, so callers must not run in parallel.
func AssertStableRefs(t *testing.T, query func()) {
	t.Helper()
	sys, err := common.NewSystemLib()
	require.NoError(t, err)
	defer sys.Close()

	addr, err := sys.Dlsym("mach_task_self_")
	require.NoError(t, err)
	task := **(**uint32)(unsafe.Pointer(&addr))
	host := sys.MachHostSelf()
	defer sys.MachPortDeallocate(task, host)

	addr, err = sys.Dlsym("mach_port_get_refs")
	require.NoError(t, err)
	var getRefs func(task, name, right uint32, refs *uint32) int32
	purego.RegisterFunc(&getRefs, addr)
	refs := func(name uint32) uint32 {
		const machPortRightSend = 0
		var n uint32
		require.Equal(t, int32(common.KERN_SUCCESS), getRefs(task, name, machPortRightSend, &n))
		return n
	}

	hostBefore, taskBefore := refs(host), refs(task)
	for range 10 {
		query()
	}
	assert.Equal(t, hostBefore, refs(host), "host port send rights")
	assert.Equal(t, taskBefore, refs(task), "task port send rights")
}
