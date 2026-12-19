// SPDX-License-Identifier: BSD-3-Clause

package common

// HostPortCall runs fn with the port from acquire.
// mach_host_self copies a send right on every call. release receives that
// copy so the task's host-port user references do not climb until later
// calls return MACH_PORT_NULL.
func HostPortCall(acquire func() uint32, release, fn func(uint32)) {
	host := acquire()
	defer release(host)
	fn(host)
}
