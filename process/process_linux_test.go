// SPDX-License-Identifier: BSD-3-Clause
//go:build linux

package process

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shirou/gopsutil/v4/common"
)

func TestCmdlineSliceEmptyArguments(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(root, "42"), 0o700))
	t.Setenv("HOST_PROC", root)
	p := &Process{Pid: 42}

	cases := []struct {
		name    string
		cmdline string
		want    []string
	}{
		{"empty file", "", nil},
		{"normal", "program\x00arg\x00", []string{"program", "arg"}},
		{"trailing empty", "program\x00\x00", []string{"program", ""}},
		{"multiple trailing empty", "program\x00arg\x00\x00\x00", []string{"program", "arg", "", ""}},
		{"interior empty", "program\x00\x00arg\x00", []string{"program", "", "arg"}},
		{"empty argv0", "\x00arg\x00", []string{"", "arg"}},
		{"one empty argument", "\x00", []string{""}},
		{"all empty", "\x00\x00", []string{"", ""}},
		{"no final NUL", "program\x00arg", []string{"program", "arg"}},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			require.NoError(t, os.WriteFile(filepath.Join(root, "42", "cmdline"), []byte(tt.cmdline), 0o600))
			args, err := p.CmdlineSliceWithContext(t.Context())
			require.NoError(t, err)
			assert.Equal(t, tt.want, args)
		})
	}
}

func TestEnvironDropsFinalTerminator(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(root, "42"), 0o700))
	t.Setenv("HOST_PROC", root)
	p := &Process{Pid: 42}

	cases := []struct {
		name    string
		environ string
		want    []string
	}{
		{"empty file", "", nil},
		{"normal", "LANG=C\x00PATH=/usr/bin\x00", []string{"LANG=C", "PATH=/usr/bin"}},
		{"no final NUL", "LANG=C\x00PATH=/usr/bin", []string{"LANG=C", "PATH=/usr/bin"}},
		{"empty last entry", "A=1\x00\x00", []string{"A=1", ""}},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			require.NoError(t, os.WriteFile(filepath.Join(root, "42", "environ"), []byte(tt.environ), 0o600))
			env, err := p.EnvironWithContext(t.Context())
			require.NoError(t, err)
			assert.Equal(t, tt.want, env)
		})
	}
}

func TestMemoryInfoExWithContext(t *testing.T) {
	cases := []struct {
		name      string
		statm     string
		dirty     uint64
		wantError bool
	}{
		{"normal", "100 20 3 4 0 6 0\n", 0, false},
		{"whitespace", " 100\t20  3 4 0 6 0 \n", 0, false},
		{"legacy dirty field", "100 20 3 4 0 6 7\n", 7, false},
		{"empty", "", 0, true},
		{"truncated", "100 20 3 4 0 6", 0, true},
		{"invalid data", "100 20 3 4 0 invalid 0\n", 0, true},
		{"invalid dirty", "100 20 3 4 0 6 invalid\n", 0, true},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			require.NoError(t, os.Mkdir(filepath.Join(root, "42"), 0o700))
			require.NoError(t, os.WriteFile(filepath.Join(root, "42", "statm"), []byte(tt.statm), 0o600))
			ctx := context.WithValue(t.Context(), common.EnvKey, common.EnvMap{
				common.HostProcEnvKey: root,
			})

			p := &Process{Pid: 42}
			info, err := p.MemoryInfoExWithContext(ctx)
			if tt.wantError {
				require.Error(t, err)
				assert.Nil(t, info)
				return
			}
			require.NoError(t, err)
			pageSize := uint64(os.Getpagesize())
			assert.Equal(t, &MemoryInfoExStat{
				RSS:    20 * pageSize,
				VMS:    100 * pageSize,
				Shared: 3 * pageSize,
				Text:   4 * pageSize,
				Data:   6 * pageSize,
				Dirty:  tt.dirty * pageSize,
			}, info)
		})
	}
}

func TestFillFromfdWithContext(t *testing.T) {
	type expect struct {
		numFDs    int32
		openFiles []OpenFilesStat
		err       error
	}
	type testCase struct {
		name     string
		pid      int32
		expected *expect
	}

	cases := []testCase{
		{
			name: "good path",
			pid:  1,
			expected: &expect{
				numFDs: 3,
				openFiles: []OpenFilesStat{
					{
						Path: "/foo",
						Fd:   0,
					},
					{
						Path: "/bar",
						Fd:   1,
					},
					{
						Path: "/baz",
						Fd:   2,
					},
				},
			},
		},
	}

	t.Setenv("HOST_PROC", "testdata/linux")
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			p, err := NewProcess(tt.pid)
			require.NoError(t, err)
			numFDs, openFiles, err := p.fillFromfdWithContext(context.TODO())
			if tt.expected.err != nil {
				assert.ErrorContains(t, err, tt.expected.err.Error())
				return
			}

			//nolint:testifylint // false positive
			assert.NoError(t, err)
			assert.Equal(t, tt.expected.numFDs, numFDs)
			assert.ElementsMatch(t, tt.expected.openFiles, openFiles)
		})
	}
}

func TestSplitProcStat(t *testing.T) {
	expectedFieldsNum := 53
	statLineContent := make([]string, expectedFieldsNum-1)
	for i := 0; i < expectedFieldsNum-1; i++ {
		statLineContent[i] = strconv.Itoa(i + 1)
	}

	cases := []string{
		"ok",
		"ok)",
		"(ok",
		"ok )",
		"ok )(",
		"ok )()",
		"() ok )()",
		"() ok (()",
		" ) ok )",
		"(ok) (ok)",
	}

	consideredFields := []int{4, 7, 10, 11, 12, 13, 14, 15, 18, 22, 42}

	commandNameIndex := 2
	for _, expectedName := range cases {
		statLineContent[commandNameIndex-1] = "(" + expectedName + ")"
		statLine := strings.Join(statLineContent, " ")
		t.Run("name: "+expectedName, func(t *testing.T) {
			parsedStatLine := splitProcStat([]byte(statLine))
			assert.Equal(t, expectedName, parsedStatLine[commandNameIndex])
			for _, idx := range consideredFields {
				expected := strconv.Itoa(idx)
				parsed := parsedStatLine[idx]
				assert.Equalf(
					t, expected, parsed,
					"field %d (index from 1 as in man proc) must be %q but %q is received",
					idx, expected, parsed,
				)
			}
		})
	}
}

func TestSplitProcStat_malformed(t *testing.T) {
	// Malformed/truncated stat contents must not panic; splitProcStat
	// returns nil so callers' field-count checks can reject them.
	cases := []string{
		"",             // empty
		"123",          // no parentheses
		"123 name S 4", // no parentheses, plain fields
		"123 (name",    // missing closing paren
		"name) S 4",    // missing opening paren
		"123 (name)",   // ')' as final byte, no trailing fields
	}
	for _, content := range cases {
		t.Run(content, func(t *testing.T) {
			assert.NotPanics(t, func() {
				_ = splitProcStat([]byte(content))
			})
		})
	}
}

func TestSplitProcStat_fromFile(t *testing.T) {
	pids, err := os.ReadDir("testdata/linux/")
	require.NoError(t, err)
	t.Setenv("HOST_PROC", "testdata/linux")
	for _, pid := range pids {
		pid, err := strconv.ParseInt(pid.Name(), 0, 32)
		if err != nil {
			continue
		}
		statFile := fmt.Sprintf("testdata/linux/%d/stat", pid)
		if _, err := os.Stat(statFile); err != nil {
			continue
		}
		contents, err := os.ReadFile(statFile)
		require.NoError(t, err)

		pidStr := strconv.Itoa(int(pid))

		ppid := "68044" // TODO: how to pass ppid to test?

		fields := splitProcStat(contents)
		assert.Equal(t, pidStr, fields[1])
		assert.Equal(t, "test(cmd).sh", fields[2])
		assert.Equal(t, "S", fields[3])
		assert.Equal(t, ppid, fields[4])
		assert.Equal(t, pidStr, fields[5]) // pgrp
		assert.Equal(t, ppid, fields[6])   // session
		assert.Equal(t, pidStr, fields[8]) // tpgrp
		assert.Equal(t, "20", fields[18])  // priority
		assert.Equal(t, "1", fields[20])   // num threads
		assert.Equal(t, "0", fields[52])   // exit code
	}
}

func TestForegroundWithContext_commWithSpaces(t *testing.T) {
	// comm is controlled by the process (prctl PR_SET_NAME) and may contain
	// spaces, which must not shift the pgrp/tpgid fields.
	procDir := t.TempDir()
	require.NoError(t, os.Mkdir(procDir+"/4242", 0o700))
	stat := "4242 (x 1 1 1 1) S 1 4242 4242 0 -1 4194304 0 0 0 0 0 0 0 0 20 0 1 0 100 0 0\n"
	require.NoError(t, os.WriteFile(procDir+"/4242/stat", []byte(stat), 0o600))
	t.Setenv("HOST_PROC", procDir)

	p := &Process{Pid: 4242}
	fg, err := p.ForegroundWithContext(context.Background())
	require.NoError(t, err)
	assert.False(t, fg)
}

func TestFillFromCommWithContext(t *testing.T) {
	pids, err := os.ReadDir("testdata/linux/")
	require.NoError(t, err)
	t.Setenv("HOST_PROC", "testdata/linux")
	for _, pid := range pids {
		pid, err := strconv.ParseInt(pid.Name(), 0, 32)
		if err != nil {
			continue
		}
		if _, err := os.Stat(fmt.Sprintf("testdata/linux/%d/status", pid)); err != nil {
			continue
		}
		p, _ := NewProcess(int32(pid))
		assert.NoError(t, p.fillFromCommWithContext(context.Background()))
	}
}

func TestFillFromStatusWithContext(t *testing.T) {
	pids, err := os.ReadDir("testdata/linux/")
	require.NoError(t, err)
	t.Setenv("HOST_PROC", "testdata/linux")
	for _, pid := range pids {
		pid, err := strconv.ParseInt(pid.Name(), 0, 32)
		if err != nil {
			continue
		}
		if _, err := os.Stat(fmt.Sprintf("testdata/linux/%d/status", pid)); err != nil {
			continue
		}
		p, _ := NewProcess(int32(pid))
		assert.NoError(t, p.fillFromStatus())
	}
}

func Benchmark_fillFromCommWithContext(b *testing.B) {
	b.Setenv("HOST_PROC", "testdata/linux")
	pid := 1060
	p, _ := NewProcess(int32(pid))
	for i := 0; i < b.N; i++ {
		p.fillFromCommWithContext(context.Background())
	}
}

func Benchmark_fillFromStatusWithContext(b *testing.B) {
	b.Setenv("HOST_PROC", "testdata/linux")
	pid := 1060
	p, _ := NewProcess(int32(pid))
	for i := 0; i < b.N; i++ {
		p.fillFromStatus()
	}
}

func TestFillFromTIDStatWithContext_lx_brandz(t *testing.T) {
	pids, err := os.ReadDir("testdata/lx_brandz/")
	require.NoError(t, err)
	t.Setenv("HOST_PROC", "testdata/lx_brandz")
	for _, pid := range pids {
		pid, err := strconv.ParseInt(pid.Name(), 0, 32)
		if err != nil {
			continue
		}
		if _, err := os.Stat(fmt.Sprintf("testdata/lx_brandz/%d/stat", pid)); err != nil {
			continue
		}
		p, _ := NewProcess(int32(pid))
		_, _, cpuTimes, _, _, _, _, err := p.fillFromTIDStat(-1)
		require.NoError(t, err)
		assert.Zero(t, cpuTimes.Iowait)
	}
}

func TestNiceFromStat(t *testing.T) {
	const (
		pid  = 4242
		nice = 7
	)

	// /proc/[pid]/stat: a normal, non real-time process reports 20+nice as its
	// scheduling priority and the niceness itself in the next field.
	fields := []string{
		"S", "1", strconv.Itoa(pid), strconv.Itoa(pid), "0", "-1", "4194560", // 3..9
		"100", "0", "0", "0", // 10..13
		"1", "2", "0", "0", // 14..17
		strconv.Itoa(20 + nice), strconv.Itoa(nice), "1", "0", "12345", // 18..22
	}
	for len(fields) < 50 { // pad up to and including field 52
		fields = append(fields, "0")
	}

	dir := t.TempDir()
	pidDir := filepath.Join(dir, strconv.Itoa(pid))
	require.NoError(t, os.MkdirAll(pidDir, 0o750))
	stat := strconv.Itoa(pid) + " (test) " + strings.Join(fields, " ") + "\n"
	require.NoError(t, os.WriteFile(filepath.Join(pidDir, "stat"), []byte(stat), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(pidDir, "status"), []byte("Name:\ttest\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(pidDir, "limits"), []byte(
		"Limit                     Soft Limit           Hard Limit           Units     \n"+
			"Max nice priority         0                    0                              \n"+
			"Max realtime priority     0                    0                              \n"), 0o600))
	t.Setenv("HOST_PROC", dir)

	p := &Process{Pid: pid}

	gotNice, err := p.NiceWithContext(context.Background())
	require.NoError(t, err)
	assert.Equal(t, int32(nice), gotNice)

	rlimits, err := p.RlimitUsageWithContext(context.Background(), true)
	require.NoError(t, err)

	found := map[int32]uint64{}
	for _, rl := range rlimits {
		found[rl.Resource] = rl.Used
	}
	// RLIMIT_NICE reports the niceness in the encoding used by the limits
	// themselves, where the nice ceiling is 20-rlim_cur.
	assert.Equal(t, uint64(20-nice), found[RLIMIT_NICE])
	assert.Equal(t, uint64(0), found[RLIMIT_RTPRIO])
}

func TestCPUPercentExcludesBlockIODelay(t *testing.T) {
	const pid = 4243
	const userTicks, systemTicks, blockDelayTicks = 1500, 500, 50000
	const uptimeSec = 1000        // the host booted this many seconds ago
	const startAfterBootSec = 900 // the process started this long after boot
	const lifeSec = uptimeSec - startAfterBootSec

	// The fake clock does not move during the test, so the process life is
	// exactly lifeSec.
	synctest.Test(t, func(t *testing.T) {
		// BootTime reads btime in stat, or uptime inside a docker or lxc guest.
		dir := t.TempDir()
		btime := strconv.FormatInt(time.Now().Unix()-uptimeSec, 10)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "stat"), []byte("btime "+btime+"\n"), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "uptime"), []byte(strconv.Itoa(uptimeSec)+".00 0.00\n"), 0o600))

		fields := make([]string, 50)
		for i := range fields {
			fields[i] = "0"
		}
		fields[0] = "S"                                                // field 3, state
		fields[11] = strconv.Itoa(userTicks)                           // field 14, utime
		fields[12] = strconv.Itoa(systemTicks)                         // field 15, stime
		fields[19] = strconv.Itoa(startAfterBootSec * int(clockTicks)) // field 22, starttime
		fields[39] = strconv.Itoa(blockDelayTicks)                     // field 42, delayacct_blkio_ticks

		pidDir := filepath.Join(dir, strconv.Itoa(pid))
		require.NoError(t, os.MkdirAll(pidDir, 0o750))
		stat := strconv.Itoa(pid) + " (blocked) " + strings.Join(fields, " ") + "\n"
		require.NoError(t, os.WriteFile(filepath.Join(pidDir, "stat"), []byte(stat), 0o600))
		t.Setenv("HOST_PROC", dir)

		p := &Process{Pid: pid}
		// The block I/O delay is read, so the next check means something.
		times, err := p.TimesWithContext(t.Context())
		require.NoError(t, err)
		assert.InDelta(t, float64(blockDelayTicks)/float64(clockTicks), times.Iowait, 1e-9)

		got, err := p.CPUPercentWithContext(t.Context())
		require.NoError(t, err)
		cpuSec := float64(userTicks+systemTicks) / float64(clockTicks)
		assert.InDelta(t, 100*cpuSec/lifeSec, got, 1e-9)
	})
}

func TestSigPendingUsageFromSigQ(t *testing.T) {
	const pid = 4244

	fields := []string{
		"S", "1", strconv.Itoa(pid), strconv.Itoa(pid), "0", "-1", "4194560",
		"100", "0", "0", "0",
		"1", "2", "0", "0",
		"20", "0", "1", "0", "12345",
	}
	for len(fields) < 50 {
		fields = append(fields, "0")
	}

	dir := t.TempDir()
	pidDir := filepath.Join(dir, strconv.Itoa(pid))
	require.NoError(t, os.MkdirAll(pidDir, 0o750))
	stat := strconv.Itoa(pid) + " (test) " + strings.Join(fields, " ") + "\n"
	require.NoError(t, os.WriteFile(filepath.Join(pidDir, "stat"), []byte(stat), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(pidDir, "status"), []byte(
		"Name:\ttest\n"+
			"SigQ:\t4/256\n"+
			"ShdPnd:\t0000000000000100\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(pidDir, "limits"), []byte(
		"Limit                     Soft Limit           Hard Limit           Units     \n"+
			"Max pending signals       256                  256                  signals   \n"), 0o600))
	t.Setenv("HOST_PROC", dir)

	p := &Process{Pid: pid}
	rlimits, err := p.RlimitUsageWithContext(context.Background(), true)
	require.NoError(t, err)

	var used uint64
	var found bool
	for _, rl := range rlimits {
		if rl.Resource == RLIMIT_SIGPENDING {
			used = rl.Used
			found = true
		}
	}
	require.True(t, found)
	// ShdPnd 0x100 is 256. SigQ's queued count is 4.
	assert.Equal(t, uint64(4), used)
}

func TestProcessMemoryMaps(t *testing.T) {
	t.Setenv("HOST_PROC", "testdata/linux")
	pid := 1
	p, err := NewProcess(int32(pid))
	require.NoError(t, err)
	maps, err := p.MemoryMaps(false)
	require.NoError(t, err)

	expected := &[]MemoryMapsStat{
		{
			"[vvar]",
			0,
			1,
			0,
			3,
			4,
			5,
			6,
			7,
			8,
			9,
		},
		{
			"",
			0,
			1,
			2,
			3,
			4,
			0,
			6,
			7,
			8,
			9,
		},
		{
			"[vdso]",
			0,
			1,
			2,
			3,
			4,
			5,
			0,
			7,
			8,
			9,
		},
		{
			"/usr/lib/aarch64-linux-gnu/ld-linux-aarch64.so.1",
			0,
			1,
			2,
			3,
			4,
			5,
			6,
			7,
			0,
			9,
		},
	}

	require.Equal(t, expected, maps)
}

func TestMemoryMapsPreservesPathWhitespace(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(root, "42"), 0o700))
	t.Setenv("HOST_PROC", root)

	const path = "/tmp/mapped  file\tname "
	const smaps = "1000-2000 r--p 00000000 08:01 123     " + path + "\nSize: 4 kB\n" +
		"2000-3000 rw-p 00000000 00:00 0\nSize: 4 kB\n"
	require.NoError(t, os.WriteFile(filepath.Join(root, "42", "smaps"), []byte(smaps), 0o600))

	p := &Process{Pid: 42}
	maps, err := p.MemoryMapsWithContext(t.Context(), false)
	require.NoError(t, err)
	require.Len(t, *maps, 2)
	assert.Equal(t, path, (*maps)[0].Path)
	assert.Empty(t, (*maps)[1].Path)
}

func TestNameUnescapesStatusName(t *testing.T) {
	const pid = 4343
	dir := t.TempDir()
	pidDir := filepath.Join(dir, strconv.Itoa(pid))
	require.NoError(t, os.MkdirAll(pidDir, 0o750))
	write := func(name, content string) {
		require.NoError(t, os.WriteFile(filepath.Join(pidDir, name), []byte(content), 0o600))
	}
	t.Setenv("HOST_PROC", dir)

	// comm holds the raw name; status escapes a backslash as "\\" and a
	// newline as "\n". A 15-byte comm is read from status and extended
	// from cmdline.
	write("comm", `my\worker-proce`+"\n")
	write("status", "Name:\t"+`my\\worker-proce`+"\nState:\tS (sleeping)\n")
	write("cmdline", `/usr/bin/my\worker-process-long`+"\x00--flag\x00")
	p := &Process{Pid: pid}
	name, err := p.NameWithContext(context.Background())
	require.NoError(t, err)
	assert.Equal(t, `my\worker-process-long`, name)

	// Parsing status for other fields must not replace the name with its
	// escaped form.
	write("status", "Name:\t"+`a\\b\nc`+"\nState:\tS (sleeping)\n")
	p = &Process{Pid: pid}
	require.NoError(t, p.fillFromStatus())
	assert.Equal(t, "a\\b\nc", p.name)
}

// BenchmarkStatusAllProcesses mirrors a process-state scan: Status() for every
// PID on the live system.
func BenchmarkStatusAllProcesses(b *testing.B) {
	pids, err := Pids()
	require.NoError(b, err)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, pid := range pids {
			p := Process{Pid: pid}
			_, _ = p.Status()
		}
	}
	b.ReportMetric(float64(len(pids)), "procs")
}

func TestParseStatState(t *testing.T) {
	cases := []struct {
		name    string
		stat    string
		want    string
		wantErr bool
	}{
		{name: "sleeping", stat: "1 (systemd) S 0 1 1 0 -1", want: Sleep},
		{name: "comm containing ') '", stat: "12 (evil) R (x) S 1 12 12 0 -1", want: Sleep},
		{name: "no parentheses", stat: "14 x S 1", wantErr: true},
		{name: "truncated after comm", stat: "15 (x)", wantErr: true},
		{name: "truncated after space", stat: "16 (x) ", wantErr: true},
		{name: "no space after comm", stat: "17 (x)S 1", wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseStatState([]byte(tc.stat), "stat")
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestStatusReadsStat(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOST_PROC", root)
	write := func(pid int, name, contents string) {
		dir := filepath.Join(root, strconv.Itoa(pid))
		require.NoError(t, os.MkdirAll(dir, 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(contents), 0o600))
	}

	// Status must come from stat: no status file exists for this PID.
	write(100, "stat", "100 (worker) ) D 1 100 100 0 -1 4194304 0 0 0 0 0 0 0 0 20 0 1 0 1 0 0\n")
	p := &Process{Pid: 100}
	got, err := p.Status()
	require.NoError(t, err)
	assert.Equal(t, []string{Blocked}, got)

	write(101, "stat", "")
	p = &Process{Pid: 101}
	got, err = p.Status()
	require.Error(t, err)
	assert.Equal(t, []string{""}, got)

	p = &Process{Pid: 102}
	_, err = p.Status()
	require.Error(t, err)
}

func TestReadPidsFromDir(t *testing.T) {
	dir := t.TempDir()
	// ParseInt accepts "+124" and "-1", but they are not PIDs.
	for _, name := range []string{"123", "+124", "-1", "12x", "self"} {
		require.NoError(t, os.Mkdir(filepath.Join(dir, name), 0o700))
	}
	pids, err := readPidsFromDir(dir)
	require.NoError(t, err)
	assert.Equal(t, []int32{123}, pids)
}

func BenchmarkPids(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_, _ = Pids()
	}
}

// The boot time can change while a process is running, and createTime changes
// with it. The process must still accept signals.
func TestSignalAfterBootTimeChange(t *testing.T) {
	cmd := startSleep(t)
	p, err := NewProcess(int32(cmd.Process.Pid))
	require.NoError(t, err)
	// Without this value the check is skipped.
	require.NotZero(t, p.startTicks.Load())
	p.createTime += 1000
	require.NoError(t, p.Kill())
	requireKilled(t, cmd)
}

// CPUPercent reads the start time again. It must not replace the saved value
// with the start time of the process that reused the PID.
func TestSignalReusedPidAfterCPUPercent(t *testing.T) {
	cmd := startSleep(t)
	stale, err := NewProcess(int32(cmd.Process.Pid))
	require.NoError(t, err)
	stale.startTicks.Add(1)
	_, err = stale.CPUPercent()
	require.NoError(t, err)
	require.ErrorIs(t, stale.Kill(), ErrorProcessNotRunning)
}
