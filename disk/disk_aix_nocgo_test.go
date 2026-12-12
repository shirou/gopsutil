// SPDX-License-Identifier: BSD-3-Clause
//go:build aix && !cgo

package disk

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Header is shorter than the dash ruler. The old column slice panicked on this.
const aixMountSample = "" +
	"node  mounted        mounted over    vfs       date        options\n" +
	"------------------  ---------------  ------ ------------ ---------------\n" +
	"     /dev/hd4         /                jfs2   Nov 05 14:10 rw,log=/dev/hd8\n" +
	"     /proc           /proc           procfs   Nov 05 14:13 rw\n" +
	"sue    /home/local/src  /usr/code    nfs   Dec 17 08:06   ro,log=/dev/hd8\n"

func TestParseAIXMount(t *testing.T) {
	parts := parseAIXMount(aixMountSample)
	require.Len(t, parts, 2)

	assert.Equal(t, PartitionStat{
		Device:     "/dev/hd4",
		Mountpoint: "/",
		Fstype:     "jfs2",
		Opts:       []string{"rw", "log=/dev/hd8"},
	}, parts[0])
	assert.Equal(t, PartitionStat{
		Device:     "/home/local/src",
		Mountpoint: "/usr/code",
		Fstype:     "nfs",
		Opts:       []string{"ro", "log=/dev/hd8"},
	}, parts[1])
}

func TestParseAIXMountFSType(t *testing.T) {
	var fstype string
	for _, p := range parseAIXMount(aixMountSample) {
		if p.Mountpoint == "/" {
			fstype = p.Fstype
		}
	}
	assert.Equal(t, "jfs2", fstype)
}

func TestParseAIXMountShortAndBlankLines(t *testing.T) {
	out := "node mounted mounted over vfs date options\n" +
		"---- ---- ---- ---- ---- ----\n" +
		"\n" +
		"   only-three fields here\n"
	assert.Empty(t, parseAIXMount(out))
	assert.NotPanics(t, func() {
		parseAIXMount(strings.Repeat("\n", 4))
	})
}
