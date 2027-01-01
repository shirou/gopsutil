// SPDX-License-Identifier: BSD-3-Clause
//go:build linux

package common

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/shirou/gopsutil/v4/common"
)

func hostRootContext(t *testing.T, procFiles, rootFiles map[string]string) context.Context {
	t.Helper()
	base := t.TempDir()
	proc := filepath.Join(base, "proc")
	etc := filepath.Join(base, "etc")
	root := filepath.Join(base, "root")
	for _, dir := range []string{proc, etc, root} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name, content := range procFiles {
		path := filepath.Join(proc, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, content := range rootFiles {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return context.WithValue(context.Background(), common.EnvKey, common.EnvMap{
		common.HostProcEnvKey: proc,
		common.HostEtcEnvKey:  etc,
		common.HostRootEnvKey: root,
	})
}

// A context pointing at a different host root must not receive the boot time
// or virtualization result cached for another root.
func TestBootTimeAndVirtualizationCachePerHostRoot(t *testing.T) {
	ctxC := hostRootContext(t, map[string]string{"stat": "cpu 1 2 3\nbtime 1111111111\n"}, nil)
	ctxD := hostRootContext(t, map[string]string{"stat": "cpu 1 2 3\nbtime 2222222222\n"}, nil)

	if bt, err := BootTimeWithContext(ctxC, true); err != nil || bt != 1111111111 {
		t.Fatalf("BootTime C = %d, %v; want 1111111111", bt, err)
	}
	if bt, err := BootTimeWithContext(ctxD, true); err != nil || bt != 2222222222 {
		t.Fatalf("BootTime D = %d, %v; want 2222222222", bt, err)
	}
	// The cached value for C is still returned for C.
	if bt, err := BootTimeWithContext(ctxC, true); err != nil || bt != 1111111111 {
		t.Fatalf("BootTime C again = %d, %v; want 1111111111", bt, err)
	}

	ctxLXC := hostRootContext(t, map[string]string{"1/environ": "container=lxc\x00"}, nil)
	ctxDocker := hostRootContext(t, nil, map[string]string{".dockerenv": ""})

	if system, role, err := VirtualizationWithContext(ctxLXC); err != nil || system != "lxc" || role != "guest" {
		t.Fatalf("Virtualization lxc = %q/%q, %v; want lxc/guest", system, role, err)
	}
	if system, role, err := VirtualizationWithContext(ctxDocker); err != nil || system != "docker" || role != "guest" {
		t.Fatalf("Virtualization docker = %q/%q, %v; want docker/guest", system, role, err)
	}
}
