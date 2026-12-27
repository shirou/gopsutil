package disk

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/windows"
)

func TestOpenIOCounterDevice(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	require.NoError(t, os.WriteFile(file, nil, 0o600))

	// Without FILE_FLAG_BACKUP_SEMANTICS, CreateFile returns ACCESS_DENIED for
	// a directory. No virtual drive or special permissions are needed.
	missingFile := filepath.Join(dir, "missing")
	missingPath := filepath.Join(missingFile, "child")
	for _, tc := range []struct {
		name string
		path string
		all  bool
		open bool
		err  error
	}{
		{"all/denied", dir, true, false, nil},
		{"named/denied", dir, false, false, windows.ERROR_ACCESS_DENIED},
		{"all/missing_file", missingFile, true, false, nil},
		{"all/missing_path", missingPath, true, false, windows.ERROR_PATH_NOT_FOUND},
		{"named/readable", file, false, true, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, err := openIOCounterDevice(tc.path, tc.all)
			if h != windows.InvalidHandle {
				t.Cleanup(func() { assert.NoError(t, windows.CloseHandle(h)) })
			}
			require.ErrorIs(t, err, tc.err)
			assert.Equal(t, tc.open, h != windows.InvalidHandle)
		})
	}
}

func TestGetLogicalDrives(t *testing.T) {
	// Create a virtual drive using subst to ensure multiple drives exist
	tempDir := t.TempDir()

	// Find an unused drive letter (Y: to G:, reverse order)
	var driveLetter string
	for c := 'Y'; c >= 'G'; c-- {
		testDrive := string(c) + ":"
		_, err := os.Stat(testDrive + "\\")
		if os.IsNotExist(err) {
			driveLetter = testDrive
			break
		}
	}
	if driveLetter == "" {
		t.Skip("No available drive letter for subst")
	}
	ctx := context.Background()
	// Create virtual drive by using subst command
	cmd := exec.CommandContext(ctx, "subst", driveLetter, tempDir)
	if err := cmd.Run(); err != nil {
		t.Skipf("subst command failed: %v", err)
	}
	t.Cleanup(func() {
		exec.CommandContext(ctx, "subst", driveLetter, "/d").Run()
	})

	drives, err := getLogicalDrives(context.Background())
	require.NoError(t, err)
	assert.NotEmpty(t, drives)
	for _, d := range drives {
		assert.NotEmpty(t, d)
	}
	t.Log("Logical Drives:", drives)
	assert.Contains(t, drives, `C:\`)
	assert.Contains(t, drives, driveLetter+`\`)
}

func TestBuildPartitionStat(t *testing.T) {
	volumeC := `C:\`
	part, err := buildPartitionStat(volumeC)
	require.NoError(t, err)
	assert.Equal(t, volumeC, part.Mountpoint)
	assert.Equal(t, volumeC, part.Device)
	assert.Equal(t, "NTFS", part.Fstype) // NTFS should be the only allowed fs on C: drive since windows Vista, maybe in future could be also reFS
	assert.Contains(t, part.Opts, rw)    // C: must have atleast rw option
}

func TestBuildPartitionStatNoRootDir(t *testing.T) {
	// Find an unused drive letter (Y: to G:, reverse order)
	var driveLetter string
	for c := 'Y'; c >= 'G'; c-- {
		testDrive := string(c) + ":"
		_, err := os.Stat(testDrive + "\\")
		if os.IsNotExist(err) {
			driveLetter = testDrive
			break
		}
	}
	if driveLetter == "" {
		t.Skip("No unused drive letter available")
	}

	part, err := buildPartitionStat(driveLetter)
	require.Error(t, err)
	assert.Nil(t, part)
	assert.Contains(t, err.Error(), "not a valid root directory")
}

func TestProcessLogicalDrives(t *testing.T) {
	drives := []string{`C:\`}
	partitionStats := []PartitionStat{}
	processedPaths := map[string]struct{}{}
	warnings := Warnings{}

	parts := processLogicalDrives(context.Background(), drives, processedPaths, partitionStats, warnings)
	assert.Len(t, parts, 1)
	assert.Equal(t, "C:", parts[0].Mountpoint)
	assert.Equal(t, "C:", parts[0].Device)
	assert.Equal(t, "NTFS", parts[0].Fstype)
	assert.Contains(t, parts[0].Opts, rw)
}

func TestDiskPerfTimeToMs(t *testing.T) {
	// 100 ns units → ms: 10_000 ticks = 1 ms
	assert.Equal(t, uint64(0), diskPerfTimeToMs(0))
	assert.Equal(t, uint64(1), diskPerfTimeToMs(10_000))
	assert.Equal(t, uint64(19_879_355), diskPerfTimeToMs(198_793_556_400))
	assert.Equal(t, uint64(0), diskPerfTimeToMs(-1))
}

func TestDiskPerfTimeToSec(t *testing.T) {
	// 100 ns units → seconds: 10_000_000 ticks = 1 s (historical Windows default)
	assert.Equal(t, uint64(0), diskPerfTimeToSec(0))
	assert.Equal(t, uint64(1), diskPerfTimeToSec(10_000_000))
	assert.Equal(t, uint64(19_879), diskPerfTimeToSec(198_793_556_400))
	assert.Equal(t, uint64(0), diskPerfTimeToSec(-1))
}

func TestDiskPerfTimeConverter(t *testing.T) {
	const raw = 198_793_556_400 // 100 ns units

	withOptIn := func(v any) context.Context {
		return context.WithValue(context.Background(), WillBeDeletedOptInWindowsIOTimeMs, v) //nolint:revive,staticcheck // the key is an untyped string by design
	}

	// Default: seconds (historical behaviour).
	assert.Equal(t, uint64(19_879), diskPerfTimeConverter(context.Background())(raw))
	// Only a bool true opts in to milliseconds.
	assert.Equal(t, uint64(19_879_355), diskPerfTimeConverter(withOptIn(true))(raw))
	assert.Equal(t, uint64(19_879), diskPerfTimeConverter(withOptIn(false))(raw))
	assert.Equal(t, uint64(19_879), diskPerfTimeConverter(withOptIn("true"))(raw))
}
