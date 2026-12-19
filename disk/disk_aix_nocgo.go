// SPDX-License-Identifier: BSD-3-Clause
//go:build aix && !cgo

package disk

import (
	"context"
	"strconv"
	"strings"
	"unicode"

	"github.com/shirou/gopsutil/v4/internal/common"
)

var ignoreFSType = map[string]bool{"procfs": true}

func IOCountersWithContext(ctx context.Context, names ...string) (map[string]IOCountersStat, error) {
	out, err := invoke.CommandWithContext(ctx, "iostat", "-d")
	if err != nil {
		return nil, err
	}

	ret := make(map[string]IOCountersStat)
	lines := strings.Split(string(out), "\n")
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) < 6 {
			continue
		}
		// Skip the header line
		if fields[0] == "Disks:" {
			continue
		}

		name := fields[0]
		if len(names) > 0 && !common.StringsHas(names, name) {
			continue
		}

		kbRead, err := strconv.ParseUint(fields[4], 10, 64)
		if err != nil {
			continue
		}
		kbWritten, err := strconv.ParseUint(fields[5], 10, 64)
		if err != nil {
			continue
		}

		ret[name] = IOCountersStat{
			Name:       name,
			ReadBytes:  kbRead * 1024,
			WriteBytes: kbWritten * 1024,
		}
	}

	return ret, nil
}

func PartitionsWithContext(ctx context.Context, _ bool) ([]PartitionStat, error) {
	out, err := invoke.CommandWithContext(ctx, "mount")
	if err != nil {
		return nil, err
	}
	return parseAIXMount(string(out)), nil
}

func GetMountFSTypeWithContext(ctx context.Context, mp string) (string, error) {
	out, err := invoke.CommandWithContext(ctx, "mount")
	if err != nil {
		return "", err
	}
	return aixMountFSType(string(out), mp), nil
}

// aixMountFSType returns the vfs of mp in `mount` output. A mount point match
// is used before a device match. procfs is not skipped here.
func aixMountFSType(output, mp string) string {
	var byDevice string
	for _, line := range strings.Split(output, "\n") {
		if aixMountSkip(line) {
			continue
		}
		p, ok := parseAIXMountLine(line)
		if !ok {
			continue
		}
		if p.Mountpoint == mp {
			return p.Fstype
		}
		if byDevice == "" && p.Device == mp {
			byDevice = p.Fstype
		}
	}
	return byDevice
}

// parseAIXMount reads `mount` with no flags. The dash ruler is wider than the
// header, so columns come from fields rather than from slicing that ruler.
// A node name is present only when the line does not start with whitespace.
// The date is month, day, and time. Everything after that is the option list.
func parseAIXMount(output string) []PartitionStat {
	var ret []PartitionStat
	for _, line := range strings.Split(output, "\n") {
		if aixMountSkip(line) {
			continue
		}
		p, ok := parseAIXMountLine(line)
		if !ok || ignoreFSType[p.Fstype] {
			continue
		}
		ret = append(ret, p)
	}
	return ret
}

func aixMountSkip(line string) bool {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.Contains(trimmed, "mounted over") {
		return true
	}
	return strings.HasPrefix(trimmed, "-")
}

func parseAIXMountLine(line string) (PartitionStat, bool) {
	hasNode := line != "" && !unicode.IsSpace(rune(line[0]))
	fields := strings.Fields(line)
	base := 0
	if hasNode {
		base = 1
	}
	// device, mount, vfs, month, day, time
	if len(fields) < base+6 {
		return PartitionStat{}, false
	}
	var opts []string
	if len(fields) > base+6 {
		for _, opt := range strings.Split(strings.Join(fields[base+6:], " "), ",") {
			opt = strings.TrimSpace(opt)
			if opt != "" {
				opts = append(opts, opt)
			}
		}
	}
	return PartitionStat{
		Device:     fields[base],
		Mountpoint: fields[base+1],
		Fstype:     fields[base+2],
		Opts:       opts,
	}, true
}
