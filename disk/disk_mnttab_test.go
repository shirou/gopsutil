// SPDX-License-Identifier: BSD-3-Clause

package disk

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReadMnttabMissingFile(t *testing.T) {
	_, err := readMnttab(filepath.Join(t.TempDir(), "missing"))
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestReadMnttabShortLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mnttab")
	require.NoError(t, os.WriteFile(path, []byte("only-one\n"), 0o600))
	parts, err := readMnttab(path)
	require.NoError(t, err)
	assert.Empty(t, parts)
}

func TestReadMnttab(t *testing.T) {
	body := strings.Join([]string{
		"/dev/dsk/c0t0d0s0\t/\tufs\trw,intr\t0",
		"proc\t/proc\tproc\trw\t0",
		"swap\t/tmp\ttmpfs\trw\t0",
	}, "\n") + "\n"
	path := filepath.Join(t.TempDir(), "mnttab")
	require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
	parts, err := readMnttab(path)
	require.NoError(t, err)
	require.Len(t, parts, 2)
	assert.Equal(t, PartitionStat{
		Device:     "/dev/dsk/c0t0d0s0",
		Mountpoint: "/",
		Fstype:     "ufs",
		Opts:       []string{"rw", "intr"},
	}, parts[0])
	assert.Equal(t, PartitionStat{
		Device:     "swap",
		Mountpoint: "/tmp",
		Fstype:     "tmpfs",
		Opts:       []string{"rw"},
	}, parts[1])
}
