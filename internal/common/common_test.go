// SPDX-License-Identifier: BSD-3-Clause
package common

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shirou/gopsutil/v4/common"
)

func TestReadlines(t *testing.T) {
	ret, err := ReadLines("common_test.go")
	require.NoError(t, err)
	assert.Containsf(t, ret[1], "package common", "could not read correctly")
}

func TestReadLinesOffsetN(t *testing.T) {
	ret, err := ReadLinesOffsetN("common_test.go", 3, 1)
	require.NoError(t, err)
	assert.Containsf(t, ret[0], `import (`, "could not read correctly")
}

func TestReadLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stat")
	require.NoError(t, os.WriteFile(path, []byte("cpu  1 2 3\nbtime 1765400000"), 0o600))

	line, err := ReadLine(path, "cpu")
	require.NoError(t, err)
	assert.Equal(t, "cpu  1 2 3\n", line)

	// The last line has no trailing newline.
	line, err = ReadLine(path, "btime")
	require.NoError(t, err)
	assert.Equal(t, "btime 1765400000", line)
}

func TestReadInts(t *testing.T) {
	for _, tt := range []struct {
		name, contents string
		want           int64
	}{
		{"without newline", "262144", 262144},
		{"above int32", "2147483648\n", 2147483648},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "file")
			require.NoError(t, os.WriteFile(path, []byte(tt.contents), 0o600))
			got, err := ReadInts(path)
			require.NoError(t, err)
			assert.Equal(t, []int64{tt.want}, got)
		})
	}
}

func TestIntToString(t *testing.T) {
	assert.Equalf(t, "ABC", IntToString([]int8{65, 66, 67}), "could not convert")
}

func TestByteToString(t *testing.T) {
	assert.Equalf(t, "ABC", ByteToString([]byte{65, 66, 67}), "could not convert")

	assert.Equalf(t, "ABC", ByteToString([]byte{0, 65, 66, 67}), "could not convert")
	assert.Empty(t, ByteToString([]byte{0, 0, 0, 0}))
}

func TestHexToUint32(t *testing.T) {
	assert.Equalf(t, uint32(4294967295), HexToUint32("FFFFFFFF"), "Could not convert")
}

func TestMustParseInt32(t *testing.T) {
	assert.Equalf(t, int32(11111), mustParseInt32("11111"), "could not parse")
}

func TestMustParseUint64(t *testing.T) {
	assert.Equalf(t, uint64(11111), mustParseUint64("11111"), "could not parse")
}

func TestMustParseFloat64(t *testing.T) {
	require.InDeltaf(t, float64(11111.11), mustParseFloat64("11111.11"), 0.01, "could not parse")
	require.InDeltaf(t, float64(11111), mustParseFloat64("11111"), 0.01, "could not parse")
}

func TestFieldsSpaceTab(t *testing.T) {
	assert.Equal(t, []string{"a", "b", "c"}, FieldsSpaceTab(" a  b\tc \t"))
	// Other whitespace is part of a field, not a separator.
	assert.Equal(t, []string{"a\vb\fc\rd\u00a0e", "f"}, FieldsSpaceTab("a\vb\fc\rd\u00a0e f"))
}

func TestStringsContains(t *testing.T) {
	target, err := ReadLines("common_test.go")
	require.NoError(t, err)
	assert.Truef(t, StringsContains(target, "func TestStringsContains(t *testing.T) {"), "cloud not test correctly")
}

func TestPathExists(t *testing.T) {
	assert.Truef(t, PathExists("common_test.go"), "exists but return not exists")
	assert.Falsef(t, PathExists("should_not_exists.go"), "not exists but return exists")
}

func TestPathExistsWithContents(t *testing.T) {
	assert.Truef(t, PathExistsWithContents("common_test.go"), "exists but return not exists")
	assert.Falsef(t, PathExistsWithContents("should_not_exists.go"), "not exists but return exists")

	f, err := os.CreateTemp("", "empty_test.txt")
	require.NoErrorf(t, err, "CreateTemp failed, %s", err)
	defer os.Remove(f.Name()) // clean up

	assert.Falsef(t, PathExistsWithContents(f.Name()), "exists but no content file return true")
}

func TestHostEtc(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("windows doesn't have etc")
	}
	p := HostEtcWithContext(context.Background(), "mtab")
	assert.Equalf(t, "/etc/mtab", p, "invalid HostEtc, %s", p)
}

func TestGetSysctrlEnv(t *testing.T) {
	// Append case
	env := getSysctrlEnv([]string{"FOO=bar"})
	assert.Truef(t, reflect.DeepEqual(env, []string{"FOO=bar", "LC_ALL=C"}), "unexpected append result from getSysctrlEnv: %q", env)

	// Replace case
	env = getSysctrlEnv([]string{"FOO=bar", "LC_ALL=en_US.UTF-8"})
	assert.Truef(t, reflect.DeepEqual(env, []string{"FOO=bar", "LC_ALL=C"}), "unexpected replace result from getSysctrlEnv: %q", env)

	// Test against real env
	env = getSysctrlEnv(os.Environ())
	found := false
	for _, v := range env {
		if v == "LC_ALL=C" {
			found = true
			continue
		}
		require.Falsef(t, strings.HasPrefix(v, "LC_ALL"), "unexpected LC_ALL value: %q", v)
	}
	assert.Truef(t, found, "unexpected real result from getSysctrlEnv: %q", env)
}

func TestGetEnvDefault(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("windows doesn't have etc")
	}
	p := HostEtcWithContext(context.Background(), "mtab")
	assert.Equalf(t, "/etc/mtab", p, "invalid HostEtc, %s", p)
}

func TestGetEnvWithNoContext(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("windows doesn't have etc")
	}
	t.Setenv("HOST_ETC", "/bar")
	p := HostEtcWithContext(context.Background(), "mtab")
	assert.Equalf(t, "/bar/mtab", p, "invalid HostEtc, %s", p)
}

func TestGetEnvWithContextOverride(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("windows doesn't have etc")
	}
	t.Setenv("HOST_ETC", "/bar")
	ctx := context.WithValue(context.Background(), common.EnvKey, common.EnvMap{common.HostEtcEnvKey: "/foo"})
	p := HostEtcWithContext(ctx, "mtab")
	assert.Equalf(t, "/foo/mtab", p, "invalid HostEtc, %s", p)
}

func TestInvokeCommandWithContextIncludesCommand(t *testing.T) {
	// plan9's ExitCode returns only 0 or 1.
	if runtime.GOOS == "windows" || runtime.GOOS == "plan9" {
		t.Skip("requires a POSIX shell")
	}

	_, err := Invoke{}.CommandWithContext(context.Background(), "sh", "-c", "exit 7")
	require.Error(t, err)
	assert.Contains(t, err.Error(), `sh -c "exit 7": `)
	var exitErr *exec.ExitError
	require.ErrorAs(t, err, &exitErr)
	assert.Equal(t, 7, exitErr.ExitCode())
}

func TestFormatCommandLine(t *testing.T) {
	assert.Equal(t, `lsof -a -n -P -p 123`, formatCommandLine("lsof", []string{"-a", "-n", "-P", "-p", "123"}))
	assert.Equal(t, `sh -c "exit 7" ""`, formatCommandLine("sh", []string{"-c", "exit 7", ""}))
	assert.Equal(t, `geom disk list "ada0\nfake" "\x1b[31m" "a\"b"`,
		formatCommandLine("geom", []string{"disk", "list", "ada0\nfake", "\x1b[31m", `a"b`}))
	assert.Equal(t, `x "\xff"`, formatCommandLine("x", []string{"\xff"}))
}

func TestInvokeCommandWithContextMissingCommand(t *testing.T) {
	_, err := Invoke{}.CommandWithContext(context.Background(), "gopsutil-no-such-command", "-x")
	require.ErrorIs(t, err, exec.ErrNotFound)
	assert.Contains(t, err.Error(), "gopsutil-no-such-command -x:")
}

func TestReadLinesOffsetNPastEOFWithoutTrailingNewline(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lines")
	require.NoError(t, os.WriteFile(path, []byte("one\ntwo\nthree"), 0o600))

	// The offset is past the last line, so nothing may be returned even
	// though the last line has no trailing newline.
	ret, err := ReadLinesOffsetN(path, 3, 2)
	require.NoError(t, err)
	assert.Empty(t, ret)

	ret, err = ReadLinesOffsetN(path, 2, 2)
	require.NoError(t, err)
	assert.Equal(t, []string{"three"}, ret)
}
