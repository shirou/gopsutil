// SPDX-License-Identifier: BSD-3-Clause

package disk

import (
	"bufio"
	"fmt"
	"os"
	"strings"
)

// fsTypeBlacklist is the read-only virtual filesystems. Writable
// filesystems are of operational concern and must not be included.
var fsTypeBlacklist = map[string]struct{}{
	"ctfs":   {},
	"dev":    {},
	"fd":     {},
	"lofs":   {},
	"lxproc": {},
	"mntfs":  {},
	"objfs":  {},
	"proc":   {},
}

func readMnttab(path string) ([]PartitionStat, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	ret := make([]PartitionStat, 0)
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		fields := strings.Split(scanner.Text(), "\t")
		if len(fields) < 4 {
			continue
		}
		if _, found := fsTypeBlacklist[fields[2]]; found {
			continue
		}
		ret = append(ret, PartitionStat{
			Device:     fields[0],
			Mountpoint: fields[1],
			Fstype:     fields[2],
			Opts:       strings.Split(fields[3], ","),
		})
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("unable to scan %q: %w", path, err)
	}
	return ret, nil
}
