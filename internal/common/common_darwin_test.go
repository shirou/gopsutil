// SPDX-License-Identifier: BSD-3-Clause
//go:build darwin

package common

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMachPortDeallocate(t *testing.T) {
	sys, err := NewSystemLib()
	require.NoError(t, err)
	defer sys.Close()

	// mach_port_get_refs(task, name, right, &refs); MACH_PORT_RIGHT_SEND = 0.
	getRefs := getFunc[func(uint32, uint32, uint32, *uint32) int32](sys.library, "mach_port_get_refs")

	task := sys.MachTaskSelf()
	host := sys.MachHostSelf()
	defer sys.MachPortDeallocate(task, host)

	var before uint32
	require.Equal(t, int32(KERN_SUCCESS), getRefs(task, host, 0, &before))

	extra := sys.MachHostSelf()
	require.Equal(t, host, extra)

	var during uint32
	require.Equal(t, int32(KERN_SUCCESS), getRefs(task, host, 0, &during))
	require.Equal(t, before+1, during)

	require.Equal(t, int32(KERN_SUCCESS), sys.MachPortDeallocate(task, extra))

	var after uint32
	require.Equal(t, int32(KERN_SUCCESS), getRefs(task, host, 0, &after))
	require.Equal(t, before, after)
}
