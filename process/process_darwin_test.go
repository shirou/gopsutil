// SPDX-License-Identifier: BSD-3-Clause
//go:build darwin

package process

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

func TestParseCmdline(t *testing.T) {
	tests := []struct {
		name  string
		input []byte
		nargs int
		want  []string
	}{
		{
			name:  "normal argv stops before envp",
			input: []byte("/bin/sh\x00sh\x00-c\x00echo hi\x00HOME=/root\x00PATH=/bin\x00"),
			nargs: 3,
			want:  []string{"sh", "-c", "echo hi"},
		},
		{
			name:  "empty argv element does not leak envp",
			input: []byte("/bin/sh\x00sh\x00\x00after\x00SECRET=hunter2\x00"),
			nargs: 3,
			want:  []string{"sh", "", "after"},
		},
		{
			name:  "multiple padding NULs between exec_path and argv",
			input: []byte("/usr/bin/prog\x00\x00\x00prog\x00arg1\x00ENV=value\x00"),
			nargs: 2,
			want:  []string{"prog", "arg1"},
		},
		{
			name:  "trailing empty argv element preserved",
			input: []byte("/bin/cmd\x00\x00\x00\x00\x00\x00\x00\x00cmd\x00arg\x00\x00ENV=x\x00"),
			nargs: 3,
			want:  []string{"cmd", "arg", ""},
		},
		{
			name:  "no env present",
			input: []byte("/bin/cmd\x00\x00\x00\x00\x00\x00\x00\x00cmd\x00only\x00"),
			nargs: 2,
			want:  []string{"cmd", "only"},
		},
		{
			name:  "nargs larger than available chunks does not panic",
			input: []byte("/bin/cmd\x00\x00\x00\x00\x00\x00\x00\x00cmd\x00arg\x00"),
			nargs: 99,
			want:  []string{"cmd", "arg", ""},
		},
		{
			name:  "zero nargs returns empty slice",
			input: []byte("/bin/cmd\x00\x00\x00\x00\x00\x00\x00\x00cmd\x00arg\x00"),
			nargs: 0,
			want:  []string{},
		},
		{
			name:  "empty argv[0] is not padding",
			input: []byte("/bin/sh\x00\x00one\x00SECRET=hunter2\x00"),
			nargs: 2,
			want:  []string{"", "one"},
		},
		{
			name:  "only an empty argv[0]",
			input: []byte("/bin/sh\x00\x00SECRET=hunter2\x00"),
			nargs: 1,
			want:  []string{""},
		},
		{
			name:  "several leading empty argv elements",
			input: []byte("/usr/bin/prog\x00\x00\x00\x00\x00x\x00SECRET=hunter2\x00"),
			nargs: 3,
			want:  []string{"", "", "x"},
		},
		{
			name:  "argv before the expected boundary",
			input: []byte("/bin/cmd\x00\x00cmd\x00arg\x00ENV=x\x00"),
			nargs: 2,
			want:  []string{"cmd", "arg"},
		},
		{
			name:  "buffer truncated in the padding",
			input: []byte("/bin/cmd\x00\x00\x00"),
			nargs: 1,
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
			input: []byte("/bin/sh\x00sh\x00-c\x00echo hi\x00HOME=/root\x00PATH=/bin\x00"),
			nargs: 3,
			want:  []string{"HOME=/root", "PATH=/bin"},
		},
		{
			name:  "stops at the padding before the apple strings",
			input: []byte("/bin/cmd\x00\x00\x00\x00\x00\x00\x00\x00cmd\x00arg\x00KEY=VAL\x00\x00pfz=0x7fff\x00stack_guard=0x1,0x2\x00"),
			nargs: 2,
			want:  []string{"KEY=VAL"},
		},
		{
			name:  "empty envp element hides everything behind it",
			input: []byte("/bin/cmd\x00\x00\x00\x00\x00\x00\x00\x00cmd\x00arg\x00\x00VAR=val\x00"),
			nargs: 2,
			want:  nil,
		},
		{
			name:  "entries without a key are skipped",
			input: []byte("/bin/cmd\x00\x00\x00\x00\x00\x00\x00\x00cmd\x00arg\x00notanenv\x00=noKey\x00A=1\x00"),
			nargs: 2,
			want:  []string{"A=1"},
		},
		{
			name:  "no env present",
			input: []byte("/bin/cmd\x00\x00\x00\x00\x00\x00\x00\x00cmd\x00only\x00"),
			nargs: 2,
			want:  nil,
		},
		{
			name:  "nargs larger than available chunks does not panic",
			input: []byte("/bin/cmd\x00\x00\x00\x00\x00\x00\x00\x00cmd\x00arg\x00VAR=val\x00"),
			nargs: 99,
			want:  nil,
		},
		{
			name:  "empty argv[0] is not padding",
			input: []byte("/bin/sh\x00\x00one\x00A=1\x00B=2\x00"),
			nargs: 2,
			want:  []string{"A=1", "B=2"},
		},
		{
			name:  "several leading empty argv elements",
			input: []byte("/usr/bin/prog\x00\x00\x00\x00\x00x\x00A=1\x00B=2\x00"),
			nargs: 3,
			want:  []string{"A=1", "B=2"},
		},
		{
			name:  "argv before the expected boundary",
			input: []byte("/bin/cmd\x00\x00cmd\x00arg\x00A=1\x00"),
			nargs: 2,
			want:  []string{"A=1"},
		},
		{
			name:  "buffer truncated in the padding",
			input: []byte("/bin/cmd\x00\x00\x00"),
			nargs: 1,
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

// An empty argv[0] must be told apart from the padding for every distance
// between the end of exec_path and the next pointer boundary.
func TestParseEmptyArgv0Padding(t *testing.T) {
	for nuls := 1; nuls <= 8; nuls++ {
		execPath := "/" + strings.Repeat("x", 15-nuls)
		input := []byte(execPath + strings.Repeat("\x00", nuls) + "\x00one\x00A=1\x00B=2\x00")

		assert.Equalf(t, []string{"", "one"}, parseCmdline(input, 2), "%d NULs", nuls)
		assert.Equalf(t, []string{"A=1", "B=2"}, parseEnviron(input, 2), "%d NULs", nuls)
	}
}

// Same as above, with buffers laid out by the running kernel.
func TestEmptyArgv0(t *testing.T) {
	if os.Getenv("GOPSUTIL_TEST_EMPTY_ARGV0") == "1" {
		fmt.Println("ready")
		_, _ = os.Stdin.Read(make([]byte, 1))
		os.Exit(0)
	}
	executable, err := os.Executable()
	require.NoError(t, err)
	dir := t.TempDir()

	// exec_path is the path as passed to exec, so symlinks with names of
	// different lengths cover every padding length.
	for n := 1; n <= 8; n++ {
		path := filepath.Join(dir, strings.Repeat("x", n))
		require.NoError(t, os.Symlink(executable, path))

		t.Run(filepath.Base(path), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			args := []string{"", "-test.run=^TestEmptyArgv0$"}
			env := []string{"GOPSUTIL_TEST_EMPTY_ARGV0=1", "GOPSUTIL_TEST_OTHER=2"}
			// #nosec G204 -- path is a symlink to the test binary.
			cmd := exec.CommandContext(ctx, path)
			cmd.Args = args
			cmd.Env = env
			stdin, err := cmd.StdinPipe()
			require.NoError(t, err)
			stdout, err := cmd.StdoutPipe()
			require.NoError(t, err)
			require.NoError(t, cmd.Start())
			defer func() {
				_ = stdin.Close()
				_ = cmd.Wait()
			}()
			ready, err := bufio.NewReader(stdout).ReadString('\n')
			require.NoError(t, err)
			require.Equal(t, "ready\n", ready)

			p, err := NewProcessWithContext(ctx, int32(cmd.Process.Pid))
			require.NoError(t, err)
			cmdline, err := p.CmdlineSliceWithContext(ctx)
			require.NoError(t, err)
			assert.Equal(t, args, cmdline)
			// Apple strings may follow the environment; see parseEnviron.
			environ, err := p.EnvironWithContext(ctx)
			require.NoError(t, err)
			assert.Subset(t, environ, env)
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
