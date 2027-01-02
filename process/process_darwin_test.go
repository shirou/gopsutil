// SPDX-License-Identifier: BSD-3-Clause
//go:build darwin

package process

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/shirou/gopsutil/v4/internal/common"
)

func TestNumFDs(t *testing.T) {
	pid := os.Getpid()
	p, err := NewProcess(int32(pid))
	require.NoError(t, err)

	ctx := context.Background()

	before, err := p.NumFDsWithContext(ctx)
	require.NoError(t, err)

	// Open files to increase FD count
	f1, err := os.Open("/dev/null")
	require.NoError(t, err)
	defer f1.Close()

	f2, err := os.Open("/dev/null")
	require.NoError(t, err)
	defer f2.Close()

	after, err := p.NumFDsWithContext(ctx)
	require.NoError(t, err)

	assert.GreaterOrEqual(t, after, before+2)
}

// 999999 is above Darwin's PID_MAX (99999, bsd/sys/proc_internal.h), so it can
// never name a live process and the lookup deterministically fails with ESRCH.
func TestNumFDs_NonExistent(t *testing.T) {
	p := &Process{Pid: 999999}
	_, err := p.NumFDsWithContext(context.Background())
	assert.Error(t, err)
}

func TestUids(t *testing.T) {
	p, err := NewProcess(int32(os.Getpid()))
	require.NoError(t, err)

	uids, err := p.Uids()
	require.NoError(t, err)

	// real, effective, saved; the saved id of a plain test process is its effective id
	euid := uint32(os.Geteuid())
	assert.Equal(t, []uint32{uint32(os.Getuid()), euid, euid}, uids)
}

func TestGroupsMatchGetgroups(t *testing.T) {
	want, err := unix.Getgroups()
	require.NoError(t, err)

	p, err := NewProcess(int32(os.Getpid()))
	require.NoError(t, err)

	groups, err := p.Groups()
	require.NoError(t, err)

	got := make([]int, len(groups))
	for i, group := range groups {
		got[i] = int(group)
	}
	assert.Equal(t, want, got)
}

func TestTerminalOfChild(t *testing.T) {
	libc, err := purego.Dlopen(common.SystemLibPath, purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	require.NoError(t, err)
	var grantpt, unlockpt func(fd int32) int32
	var ptsname func(fd int32) string
	purego.RegisterLibFunc(&grantpt, libc, "grantpt")
	purego.RegisterLibFunc(&unlockpt, libc, "unlockpt")
	purego.RegisterLibFunc(&ptsname, libc, "ptsname")

	ptmx, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	require.NoError(t, err)
	defer ptmx.Close()
	require.Zero(t, grantpt(int32(ptmx.Fd())))
	require.Zero(t, unlockpt(int32(ptmx.Fd())))
	tty, err := os.OpenFile(ptsname(int32(ptmx.Fd())), os.O_RDWR|unix.O_NOCTTY, 0)
	require.NoError(t, err)
	defer tty.Close()

	cmd := exec.CommandContext(t.Context(), "sleep", "60")
	cmd.Stdin = tty
	cmd.SysProcAttr = &unix.SysProcAttr{Setsid: true, Setctty: true}
	require.NoError(t, cmd.Start())
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	terminal, err := (&Process{Pid: int32(cmd.Process.Pid)}).Terminal()
	require.NoError(t, err)
	assert.Equal(t, filepath.Base(tty.Name()), terminal)

	// launchd has no terminal
	terminal, err = (&Process{Pid: 1}).Terminal()
	require.NoError(t, err)
	assert.Empty(t, terminal)
}

func TestParseCmdline(t *testing.T) {
	tests := []struct {
		name  string
		input []byte
		nargs int
		want  []string
	}{
		{
			name:  "normal argv stops before envp",
			input: []byte("/bin/sh\x00\x00sh\x00-c\x00echo hi\x00HOME=/root\x00PATH=/bin\x00"),
			nargs: 3,
			want:  []string{"sh", "-c", "echo hi"},
		},
		{
			name:  "empty argv element does not leak envp",
			input: []byte("/bin/sh\x00\x00sh\x00\x00after\x00SECRET=hunter2\x00"),
			nargs: 3,
			want:  []string{"sh", "", "after"},
		},
		{
			name:  "multiple padding NULs between exec_path and argv",
			input: []byte("/usr/bin/prog\x00\x00\x00\x00\x00prog\x00arg1\x00ENV=value\x00"),
			nargs: 2,
			want:  []string{"prog", "arg1"},
		},
		{
			name:  "trailing empty argv element preserved",
			input: []byte("/bin/cmd\x00\x00cmd\x00arg\x00\x00ENV=x\x00"),
			nargs: 3,
			want:  []string{"cmd", "arg", ""},
		},
		{
			name:  "no env present",
			input: []byte("/bin/cmd\x00\x00cmd\x00only\x00"),
			nargs: 2,
			want:  []string{"cmd", "only"},
		},
		{
			name:  "nargs larger than available chunks does not panic",
			input: []byte("/bin/cmd\x00\x00cmd\x00arg\x00"),
			nargs: 99,
			want:  []string{"cmd", "arg", ""},
		},
		{
			name:  "zero nargs returns empty slice",
			input: []byte("/bin/cmd\x00\x00cmd\x00arg\x00"),
			nargs: 0,
			want:  []string{},
		},
		{
			name:  "empty buffer returns nil",
			input: []byte{},
			nargs: 0,
			want:  nil,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := parseCmdline(tc.input, tc.nargs)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestParseEnviron(t *testing.T) {
	tests := []struct {
		name  string
		input []byte
		nargs int
		want  []string
	}{
		{
			name:  "envp collected after argv",
			input: []byte("/bin/sh\x00\x00sh\x00-c\x00echo hi\x00HOME=/root\x00PATH=/bin\x00"),
			nargs: 3,
			want:  []string{"HOME=/root", "PATH=/bin"},
		},
		{
			name:  "stops at the padding before the apple strings",
			input: []byte("/bin/cmd\x00\x00cmd\x00arg\x00KEY=VAL\x00\x00pfz=0x7fff\x00stack_guard=0x1,0x2\x00"),
			nargs: 2,
			want:  []string{"KEY=VAL"},
		},
		{
			name:  "empty envp element hides everything behind it",
			input: []byte("/bin/cmd\x00\x00cmd\x00arg\x00\x00VAR=val\x00"),
			nargs: 2,
			want:  nil,
		},
		{
			name:  "entries without a key are skipped",
			input: []byte("/bin/cmd\x00\x00cmd\x00arg\x00notanenv\x00=noKey\x00A=1\x00"),
			nargs: 2,
			want:  []string{"A=1"},
		},
		{
			name:  "no env present",
			input: []byte("/bin/cmd\x00\x00cmd\x00only\x00"),
			nargs: 2,
			want:  nil,
		},
		{
			name:  "nargs larger than available chunks does not panic",
			input: []byte("/bin/cmd\x00\x00cmd\x00arg\x00VAR=val\x00"),
			nargs: 99,
			want:  nil,
		},
		{
			name:  "empty buffer returns nil",
			input: []byte{},
			nargs: 0,
			want:  nil,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := parseEnviron(tc.input, tc.nargs)
			assert.Equal(t, tc.want, got)
		})
	}
}

func BenchmarkNumFDs(b *testing.B) {
	pid := int32(os.Getpid())
	p, err := NewProcess(pid)
	if err != nil {
		b.Skip(err)
	}

	ctx := context.Background()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		_, err := p.NumFDsWithContext(ctx)
		if err != nil {
			b.Fatal(err)
		}
	}
}

// rusageInfoV4 must match struct rusage_info_v4 from sys/resource.h: a 16-byte
// uuid followed by 35 uint64 fields (18 from v2, 9 added in v3, 8 in v4).
//
// The size alone is not enough: a reordering earlier in the struct would keep
// the size at 296 while silently shifting the fields actually read. Pin their
// offsets too.
func TestRusageInfoV4Layout(t *testing.T) {
	var usage rusageInfoV4

	assert.Equal(t, uintptr(16+35*8), unsafe.Sizeof(usage))
	assert.Equal(t, uintptr(16+7*8), unsafe.Offsetof(usage.PhysFootprint))
	assert.Equal(t, uintptr(16+16*8), unsafe.Offsetof(usage.DiskIOBytesRead))
	assert.Equal(t, uintptr(16+17*8), unsafe.Offsetof(usage.DiskIOBytesWritten))
	assert.Equal(t, uintptr(16+28*8), unsafe.Offsetof(usage.LifetimeMaxPhysFootprint))
}

func TestIOCounters_DiskBytes(t *testing.T) {
	p, err := NewProcess(int32(os.Getpid()))
	require.NoError(t, err)

	before, err := p.IOCounters()
	require.NoError(t, err)

	// Darwin exposes disk bytes only; the other fields stay zero.
	assert.Zero(t, before.ReadCount)
	assert.Zero(t, before.WriteCount)
	assert.Zero(t, before.ReadBytes)
	assert.Zero(t, before.WriteBytes)

	path := filepath.Join(t.TempDir(), "disk-io-test")
	file, err := os.Create(path)
	require.NoError(t, err)
	data := make([]byte, 4*1024*1024)
	_, err = file.Write(data)
	require.NoError(t, err)
	require.NoError(t, file.Sync())
	require.NoError(t, file.Close())

	after, err := p.IOCounters()
	require.NoError(t, err)

	// Always hold the counters to being cumulative. Checking this before the
	// skip below matters: if proc_pid_rusage ever stopped reporting and returned
	// zeroes, both samples would be equal and a bare skip would go green.
	require.GreaterOrEqual(t, after.DiskWriteBytes, before.DiskWriteBytes)

	// Whether the write is attributed by the time it is observed depends on the
	// filesystem and, on virtualized CI disks, on the host. Treat a flat counter
	// as inconclusive rather than as a failure.
	if after.DiskWriteBytes == before.DiskWriteBytes {
		t.Skip("disk write bytes did not move; kernel did not attribute the write")
	}
}

func TestIOCounters_NonExistent(t *testing.T) {
	p := &Process{Pid: 999999} // above PID_MAX; see TestNumFDs_NonExistent

	_, err := p.IOCounters()
	require.ErrorIs(t, err, ErrorProcessNotRunning)
}

func TestMemoryInfoEx(t *testing.T) {
	p, err := NewProcess(int32(os.Getpid()))
	require.NoError(t, err)

	m, err := p.MemoryInfoEx()
	require.NoError(t, err)

	// A running Go test binary has dirty memory of its own, and the lifetime
	// peak can never be below the current footprint.
	assert.Positive(t, m.PhysFootprint)
	assert.GreaterOrEqual(t, m.PeakFootprint, m.PhysFootprint)
}

func TestMemoryInfoEx_NonExistent(t *testing.T) {
	p := &Process{Pid: 999999} // above PID_MAX; see TestNumFDs_NonExistent

	_, err := p.MemoryInfoEx()
	require.ErrorIs(t, err, ErrorProcessNotRunning)
}
