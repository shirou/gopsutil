// SPDX-License-Identifier: BSD-3-Clause

package common

import "testing"

func TestHostPortCallReleases(t *testing.T) {
	var released []uint32
	HostPortCall(func() uint32 { return 42 }, func(port uint32) {
		released = append(released, port)
	}, func(port uint32) {
		if port != 42 {
			t.Fatalf("host port = %d", port)
		}
	})
	if len(released) != 1 || released[0] != 42 {
		t.Fatalf("released = %v", released)
	}
}

func TestHostPortCallReleasesOnPanic(t *testing.T) {
	var released uint32
	func() {
		defer func() { _ = recover() }()
		HostPortCall(func() uint32 { return 9 }, func(port uint32) {
			released = port
		}, func(uint32) { panic("host call failed") })
	}()
	if released != 9 {
		t.Fatalf("released = %d", released)
	}
}
