// SPDX-License-Identifier: BSD-3-Clause
//go:build linux

package disk

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/shirou/gopsutil/v4/common"
)

func Test_parseFieldsOnMountinfo(t *testing.T) {
	lines := []string{
		"05   2 9:126 /           /              rw,noatime                      shared:1   - ext4  /dev/sda1 rw",
		"06   3 9:127 /           /foo           rw,noatime                      shared:1   - ext4  /dev/sda2 rw",
		"07   3 9:127 /bar        /foo/bar       rw,noatime                      shared:1   - ext4  /dev/sda2 rw", // "bind mount" on /foo
		"22  13 0:19  /           /dev/shm       rw,nosuid,nodev,noexec,relatime            - tmpfs -         rw",
		"37  29  0:4  net:[12345] /run/netns/foo rw                              shared:552 - nsfs  nsfs      rw",
		"111 80 0:22  /           /sys           rw,nosuid,nodev,noexec,noatime  shared:15  - sysfs sysfs     rw",
		"114 80 0:61  /           /run           rw,nosuid,nodev                 shared:18  - tmpfs none      rw,mode=755",
	}

	cases := map[string]struct {
		all    bool
		expect []PartitionStat
	}{
		"all": {
			all: true,
			expect: []PartitionStat{
				{Device: "/dev/sda1", Mountpoint: "/", Fstype: "ext4", Opts: []string{"rw", "noatime"}},
				{Device: "/dev/sda2", Mountpoint: "/foo", Fstype: "ext4", Opts: []string{"rw", "noatime"}},
				{Device: "/dev/sda2", Mountpoint: "/foo/bar", Fstype: "ext4", Opts: []string{"rw", "noatime", "bind"}},
				{Device: "-", Mountpoint: "/dev/shm", Fstype: "tmpfs", Opts: []string{"rw", "nosuid", "nodev", "noexec", "relatime"}},
				{Device: "net:[12345]", Mountpoint: "/run/netns/foo", Fstype: "nsfs", Opts: []string{"rw"}},
				{Device: "sysfs", Mountpoint: "/sys", Fstype: "sysfs", Opts: []string{"rw", "nosuid", "nodev", "noexec", "noatime"}},
				{Device: "none", Mountpoint: "/run", Fstype: "tmpfs", Opts: []string{"rw", "nosuid", "nodev"}},
			},
		},
		"not all": {
			all: false,
			expect: []PartitionStat{
				{Device: "/dev/sda1", Mountpoint: "/", Fstype: "ext4", Opts: []string{"rw", "noatime"}},
				{Device: "/dev/sda2", Mountpoint: "/foo", Fstype: "ext4", Opts: []string{"rw", "noatime"}},
			},
		},
	}

	// Real (non-"nodev") filesystems as returned by getFileSystems(); virtual
	// filesystems such as tmpfs/nsfs/sysfs are intentionally absent.
	fs := []string{"ext4", "btrfs", "zfs"}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			actual, err := parseFieldsOnMountinfo(context.Background(), lines, c.all, fs, "")
			require.NoError(t, err)
			assert.Equal(t, c.expect, actual)
		})
	}
}

func Test_parseFieldsOnMountinfo_multiMount(t *testing.T) {
	// Reproduces issue #2005: same block device (259:4) mounted multiple times
	// with different rootDirs. Bind mounts should be detected by rootDir != "/",
	// not by whether the device ID was seen before.
	lines := []string{
		"1204 1184 259:4 /var/lib/kubelet/pods/abc/volumes/tmp     /tmp               rw,relatime shared:1 - ext4 /dev/nvme0n1p3 rw",
		"1205 1184 259:4 /var/lib/kubelet/pods/abc/volumes/config  /etc/datadog-agent rw,relatime shared:1 - ext4 /dev/nvme0n1p3 rw",
		"1209 1184 259:4 /etc/passwd                               /etc/passwd        ro,relatime shared:1 - ext4 /dev/nvme0n1p3 rw",
		"1210 1184 259:4 /                                         /host/root         ro,relatime shared:1 - ext4 /dev/nvme0n1p3 rw",
	}

	actual, err := parseFieldsOnMountinfo(context.Background(), lines, true, nil, "")
	require.NoError(t, err)

	expected := []PartitionStat{
		{Device: "/dev/nvme0n1p3", Mountpoint: "/tmp", Fstype: "ext4", Opts: []string{"rw", "relatime", "bind"}},
		{Device: "/dev/nvme0n1p3", Mountpoint: "/etc/datadog-agent", Fstype: "ext4", Opts: []string{"rw", "relatime", "bind"}},
		{Device: "/dev/nvme0n1p3", Mountpoint: "/etc/passwd", Fstype: "ext4", Opts: []string{"ro", "relatime", "bind"}},
		{Device: "/dev/nvme0n1p3", Mountpoint: "/host/root", Fstype: "ext4", Opts: []string{"ro", "relatime"}},
	}
	assert.Equal(t, expected, actual)
}

func Test_parseFieldsOnMountinfo_effectiveReadWriteMode(t *testing.T) {
	lines := []string{
		"36 35 253:0 / / rw,relatime - ext4 /dev/mapper/vg1-lv_root ro,seclabel,relatime,commit=60,data=ordered",
		"37 35 253:1 / /mnt/readonly ro,relatime - ext4 /dev/mapper/vg1-lv_ro rw,seclabel,relatime,commit=60,data=ordered",
		"38 35 253:2 / /mnt/readwrite rw,relatime - ext4 /dev/mapper/vg1-lv_rw rw,seclabel,relatime,commit=60,data=ordered",
	}

	actual, err := parseFieldsOnMountinfo(context.Background(), lines, true, nil, "")
	require.NoError(t, err)

	expected := []PartitionStat{
		{Device: "/dev/mapper/vg1-lv_root", Mountpoint: "/", Fstype: "ext4", Opts: []string{"ro", "relatime"}},
		{Device: "/dev/mapper/vg1-lv_ro", Mountpoint: "/mnt/readonly", Fstype: "ext4", Opts: []string{"ro", "relatime"}},
		{Device: "/dev/mapper/vg1-lv_rw", Mountpoint: "/mnt/readwrite", Fstype: "ext4", Opts: []string{"rw", "relatime"}},
	}
	assert.Equal(t, expected, actual)
}

// Test_parseFieldsOnMountinfo_issue2100 ensures that, with all=false, zfs
// filesystems (whose source is a dataset name, not a "/"-prefixed path) and
// btrfs subvolumes (whose rootDir != "/" but which are not bind mounts) are
// still reported. See https://github.com/shirou/gopsutil/issues/2100.
func Test_parseFieldsOnMountinfo_issue2100(t *testing.T) {
	lines := []string{
		// btrfs top-level subvolume (rootDir "/", subvol=/)
		"129 80 0:67 / /mnt/foo rw,noatime - btrfs /dev/sdd rw,space_cache=v2,subvolid=5,subvol=/",
		// btrfs non-top subvolume (rootDir "/sub1", subvol=/sub1):
		// must NOT be treated as a bind mount and must survive all=false.
		"362 80 0:67 /sub1 /mnt/bar rw,relatime - btrfs /dev/sdd rw,space_cache=v2,subvolid=256,subvol=/sub1",
		// btrfs subvolume whose name has a space: the kernel escapes both
		// rootDir and subvol=, so it is not a bind mount either.
		`367 80 0:67 /my\040vol /mnt/vol rw,relatime - btrfs /dev/sdd rw,space_cache=v2,subvolid=257,subvol=/my\040vol`,
		// zfs dataset (source "pool/dataset" is not "/"-prefixed): must survive all=false.
		"363 80 0:70 / /data rw,noatime - zfs pool/dataset rw",
		// a real bind mount (rootDir != "/", no subvol option): must be dropped when all=false.
		"364 80 9:127 /bar /foo/bar rw,noatime - ext4 /dev/sda2 rw",
		// a btrfs bind mount of a subdirectory: rootDir (/sub1/sub) is deeper
		// than subvol= (/sub1), so it is a bind and must be dropped when all=false.
		"366 80 0:67 /sub1/sub /mnt/baz rw,relatime - btrfs /dev/sdd rw,space_cache=v2,subvolid=256,subvol=/sub1",
		// a virtual filesystem: must be dropped when all=false.
		"365 80 0:22 / /sys rw,nosuid,nodev,noexec,noatime - sysfs sysfs rw",
	}

	fs := []string{"ext4", "btrfs", "zfs"}

	actual, err := parseFieldsOnMountinfo(context.Background(), lines, false, fs, "")
	require.NoError(t, err)

	expected := []PartitionStat{
		{Device: "/dev/sdd", Mountpoint: "/mnt/foo", Fstype: "btrfs", Opts: []string{"rw", "noatime"}},
		{Device: "/dev/sdd", Mountpoint: "/mnt/bar", Fstype: "btrfs", Opts: []string{"rw", "relatime"}},
		{Device: "/dev/sdd", Mountpoint: "/mnt/vol", Fstype: "btrfs", Opts: []string{"rw", "relatime"}},
		{Device: "pool/dataset", Mountpoint: "/data", Fstype: "zfs", Opts: []string{"rw", "noatime"}},
	}
	assert.Equal(t, expected, actual)
}

// Test_parseFieldsOnMountinfo_escapedMountpoint checks that the octal escapes
// the kernel writes for space, tab, newline and backslash (see mangle() in
// fs/proc_namespace.c and getmntent(3)) are decoded, and that any other byte,
// including '"' and non-UTF-8 bytes, is kept as is.
func Test_parseFieldsOnMountinfo_escapedMountpoint(t *testing.T) {
	lines := []string{
		`36 35 8:1 / /mnt/my\040disk rw - ext4 /dev/sda1 rw`,
		`37 35 8:2 / /mnt/tab\011and\134backslash rw - ext4 /dev/sda2 rw`,
		`38 35 8:3 / /mnt/"quoted"\040dir rw - ext4 /dev/sda3 rw`,
		"39 35 8:4 / /mnt/caf\xe9 rw - ext4 /dev/sda4 rw",
	}

	actual, err := parseFieldsOnMountinfo(context.Background(), lines, true, nil, "")
	require.NoError(t, err)

	expected := []string{
		"/mnt/my disk",
		"/mnt/tab\tand\\backslash",
		`/mnt/"quoted" dir`,
		"/mnt/caf\xe9",
	}
	require.Len(t, actual, len(expected))
	for i, want := range expected {
		assert.Equalf(t, want, actual[i].Mountpoint, "line %q", lines[i])
	}
}

func Test_parseFieldsOnMounts_escapedMountpoint(t *testing.T) {
	lines := []string{
		`/dev/sda1 /mnt/"quoted"\040dir ext4 rw 0 0`,
	}

	actual := parseFieldsOnMounts(lines, true, nil)
	require.Len(t, actual, 1)
	assert.Equal(t, `/mnt/"quoted" dir`, actual[0].Mountpoint)
}

// Test_parseFields_unicodeSpaceMountpoint checks that a mount point holding a
// non-ASCII space, which the kernel does not escape, is not split into fields.
func Test_parseFields_unicodeSpaceMountpoint(t *testing.T) {
	mountinfo := []string{
		"40 35 7:0 / /media/user/a\u00a0noexec,nosuid rw,nosuid,nodev,relatime - ext4 /dev/loop0 rw",
	}
	actual, err := parseFieldsOnMountinfo(context.Background(), mountinfo, true, nil, "")
	require.NoError(t, err)
	require.Len(t, actual, 1)
	assert.Equal(t, "/media/user/a\u00a0noexec,nosuid", actual[0].Mountpoint)
	assert.Equal(t, []string{"rw", "nosuid", "nodev", "relatime"}, actual[0].Opts)

	mounts := []string{
		"/dev/loop0 /media/user/a\u00a0noexec,nosuid ext4 rw,nosuid,nodev,relatime 0 0",
	}
	actualMounts := parseFieldsOnMounts(mounts, true, nil)
	require.Len(t, actualMounts, 1)
	assert.Equal(t, "/media/user/a\u00a0noexec,nosuid", actualMounts[0].Mountpoint)
	assert.Equal(t, []string{"rw", "nosuid", "nodev", "relatime"}, actualMounts[0].Opts)
}

// Test_parseFields_escapedDevice checks that the device is decoded with the
// same \ooo unescaping as the mount point: the kernel mangles the device,
// mountinfo root and mountinfo source fields exactly like the mount point,
// so a device path containing a space (e.g. a /dev/disk/by-label name or an
// NFS export) must not be reported in its escaped form.
func Test_parseFields_escapedDevice(t *testing.T) {
	mounts := []string{
		`/dev/disk/by-label/MY\040USB /mnt/usb vfat rw 0 0`,
	}
	actualMounts := parseFieldsOnMounts(mounts, true, nil)
	require.Len(t, actualMounts, 1)
	assert.Equal(t, "/dev/disk/by-label/MY USB", actualMounts[0].Device)

	mountinfo := []string{
		// device taken from the source field
		`40 35 8:1 / /mnt/usb rw - vfat /dev/disk/by-label/MY\040USB rw`,
		// NFS source whose export path contains a space
		`41 35 0:99 / /mnt/share rw - nfs4 192.168.1.1:/srv/my\040share rw`,
		// device taken from the root field (bind mount on tmpfs)
		`42 35 0:100 /my\040dir/sub /mnt/bind rw - tmpfs tmpfs rw`,
	}
	expected := []string{
		"/dev/disk/by-label/MY USB",
		"192.168.1.1:/srv/my share",
		"/my dir/sub",
	}
	actual, err := parseFieldsOnMountinfo(context.Background(), mountinfo, true, nil, "")
	require.NoError(t, err)
	require.Len(t, actual, len(expected))
	for i, want := range expected {
		assert.Equalf(t, want, actual[i].Device, "line %q", mountinfo[i])
	}
}

func Test_parseFieldsOnMounts(t *testing.T) {
	fs := []string{"sysfs", "tmpfs"}

	lines := []string{
		"sysfs /sys sysfs rw,nosuid,nodev,noexec,noatime 0 0",
		"none /run tmpfs rw,nosuid,nodev,mode=755 0 0",
	}

	cases := map[string]struct {
		all    bool
		expect []PartitionStat
	}{
		"all": {
			all: true,
			expect: []PartitionStat{
				{Device: "sysfs", Mountpoint: "/sys", Fstype: "sysfs", Opts: []string{"rw", "nosuid", "nodev", "noexec", "noatime"}},
				{Device: "none", Mountpoint: "/run", Fstype: "tmpfs", Opts: []string{"rw", "nosuid", "nodev", "mode=755"}},
			},
		},
		"not all": {
			all: false,
			expect: []PartitionStat{
				{Device: "sysfs", Mountpoint: "/sys", Fstype: "sysfs", Opts: []string{"rw", "nosuid", "nodev", "noexec", "noatime"}},
			},
		},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			actual := parseFieldsOnMounts(lines, c.all, fs)
			assert.Equal(t, c.expect, actual)
		})
	}
}

func TestGetDeviceName(t *testing.T) {
	testCases := []struct {
		input    string
		expected string
	}{
		// Controller notation conversion
		{"nvme0c0n1", "nvme0n1"},
		{"nvme10c23n1", "nvme10n1"},
		{"nvme5c5n2", "nvme5n2"},

		// Controller and partition together
		{"nvme0c0n1p1", "nvme0n1p1"},
		{"nvme2c2n1p2", "nvme2n1p2"},
		{"nvme10c23n1p3", "nvme10n1p3"},

		// Should NOT be changed
		{"nvme0n1", "nvme0n1"},     // standard notation
		{"nvme0n1p1", "nvme0n1p1"}, // partition
		{"sda", "sda"},             // non-nvme
		{"nvme5", "nvme5"},         // incomplete
		{"nvme0c0", "nvme0c0"},     // no namespace
	}

	for _, tc := range testCases {
		t.Run(tc.input, func(t *testing.T) {
			actual := getDeviceName(tc.input)
			assert.Equal(t, tc.expected, actual)
		})
	}
}

// TestIOCountersSerialLabelWithoutDevNode checks that serial and label are read from
// udev using the major/minor already present in /proc/diskstats, without
// statting the device node. SELinux-confined containers deny that stat.
func TestIOCountersSerialLabelWithoutDevNode(t *testing.T) {
	root := t.TempDir()
	procDir := filepath.Join(root, "proc")
	sysDir := filepath.Join(root, "sys")
	devDir := filepath.Join(root, "dev")
	runDir := filepath.Join(root, "run")
	require.NoError(t, os.MkdirAll(procDir, 0o755))
	require.NoError(t, os.MkdirAll(sysDir, 0o755))
	require.NoError(t, os.MkdirAll(devDir, 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(runDir, "udev", "data"), 0o755))

	// major 8, minor 0, nonzero counters, 14+ fields. dev/sda is not created.
	diskstats := "   8       0 sda 1 0 2 0 3 0 4 0 0 5 6 0 0 0 0\n"
	require.NoError(t, os.WriteFile(filepath.Join(procDir, "diskstats"), []byte(diskstats), 0o600))
	udev := "E:ID_SERIAL=TEST_SERIAL\nE:ID_FS_LABEL=TEST_LABEL\n"
	require.NoError(t, os.WriteFile(filepath.Join(runDir, "udev", "data", "b8:0"), []byte(udev), 0o600))

	ctx := context.WithValue(context.Background(), common.EnvKey, common.EnvMap{
		common.HostProcEnvKey: procDir,
		common.HostSysEnvKey:  sysDir,
		common.HostDevEnvKey:  devDir,
		common.HostRunEnvKey:  runDir,
	})

	counters, err := IOCountersWithContext(ctx)
	require.NoError(t, err)
	require.Contains(t, counters, "sda")
	assert.Equal(t, "TEST_SERIAL", counters["sda"].SerialNumber)
	assert.Equal(t, "TEST_LABEL", counters["sda"].Label)
}

// TestUdevDataValueContainingEquals checks that a udev value that itself
// contains "=" is returned whole.
func TestUdevDataValueContainingEquals(t *testing.T) {
	runDir := filepath.Join(t.TempDir(), "run")
	require.NoError(t, os.MkdirAll(filepath.Join(runDir, "udev", "data"), 0o755))
	udev := "E:ID_SERIAL=SER=1\nE:ID_FS_LABEL=a=b\n"
	require.NoError(t, os.WriteFile(filepath.Join(runDir, "udev", "data", "b8:0"), []byte(udev), 0o600))

	ctx := context.WithValue(context.Background(), common.EnvKey, common.EnvMap{
		common.HostRunEnvKey: runDir,
	})

	label, err := udevData(ctx, 8, 0, "E:ID_FS_LABEL")
	require.NoError(t, err)
	assert.Equal(t, "a=b", label)

	serial, err := udevData(ctx, 8, 0, "E:ID_SERIAL")
	require.NoError(t, err)
	assert.Equal(t, "SER=1", serial)
}

// TestLabelDeviceName checks that a device name cannot escape the sysfs and
// /dev roots that Label joins it onto.
func TestLabelDeviceName(t *testing.T) {
	root := t.TempDir()
	sysDir := filepath.Join(root, "sys")
	devDir := filepath.Join(root, "dev")
	require.NoError(t, os.MkdirAll(filepath.Join(sysDir, "block", "dm-0", "dm"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(sysDir, "block", "dm-0", "dm", "name"), []byte("vg-lv\n"), 0o600))
	require.NoError(t, os.MkdirAll(devDir, 0o755))
	// A dm/name outside the sysfs root, reachable through "../../outside".
	outside := filepath.Join(root, "outside", "dm")
	require.NoError(t, os.MkdirAll(outside, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(outside, "name"), []byte("outside-the-root\n"), 0o600))
	// A name under a /dev subdirectory, eg. mapper/<name> or disk/by-uuid/<uuid>,
	// stays inside the roots and must still be looked up. Such names have no
	// sysfs entry, so Label stats the /dev node and reads its udev data. Link
	// it to /dev/null to get a real device number without privileges.
	require.NoError(t, os.MkdirAll(filepath.Join(devDir, "mapper"), 0o755))
	require.NoError(t, os.Symlink("/dev/null", filepath.Join(devDir, "mapper", "vg-lv")))
	var null unix.Stat_t
	require.NoError(t, unix.Stat("/dev/null", &null))
	udevDir := filepath.Join(root, "run", "udev", "data")
	require.NoError(t, os.MkdirAll(udevDir, 0o755))
	udevFile := fmt.Sprintf("b%d:%d", unix.Major(uint64(null.Rdev)), unix.Minor(uint64(null.Rdev)))
	require.NoError(t, os.WriteFile(filepath.Join(udevDir, udevFile), []byte("E:ID_FS_LABEL=udev-label\n"), 0o600))

	ctx := context.WithValue(context.Background(), common.EnvKey, common.EnvMap{
		common.HostSysEnvKey: sysDir,
		common.HostDevEnvKey: devDir,
		common.HostRunEnvKey: filepath.Join(root, "run"),
	})

	for name, want := range map[string]string{"dm-0": "vg-lv", "mapper/vg-lv": "udev-label"} {
		label, err := LabelWithContext(ctx, name)
		require.NoError(t, err, "name %q", name)
		assert.Equal(t, want, label, "name %q", name)
	}

	for _, name := range []string{"../../outside", "..", "a/../../outside", "/dev/sda", ""} {
		got, err := LabelWithContext(ctx, name)
		require.ErrorContains(t, err, "invalid device name", "name %q", name)
		assert.Empty(t, got, "name %q", name)
	}
}

// TestSerialNumberFromSysfs checks the disk-specific fallback without udev data.
func TestSerialNumberFromSysfs(t *testing.T) {
	sysDir := filepath.Join(t.TempDir(), "sys")
	for _, disk := range []struct{ name, minor, partition, partMinor string }{
		{"sda", "0", "sda1", "1"},
		{"sdb", "16", "sdb1", "17"},
	} {
		diskDir := filepath.Join(sysDir, "devices", "host0", "block", disk.name)
		require.NoError(t, os.MkdirAll(filepath.Join(diskDir, "device"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(diskDir, "device", "model"), []byte("M "+disk.name+"    \n"), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(diskDir, "device", "serial"), []byte(" S  "+disk.name+"\n"), 0o600))
		require.NoError(t, os.MkdirAll(filepath.Join(diskDir, disk.partition), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(diskDir, disk.partition, "partition"), []byte("1\n"), 0o600))
		linksDir := filepath.Join(sysDir, "dev", "block")
		require.NoError(t, os.MkdirAll(linksDir, 0o755))
		require.NoError(t, os.Symlink("../../devices/host0/block/"+disk.name, filepath.Join(linksDir, "8:"+disk.minor)))
		require.NoError(t, os.Symlink("../../devices/host0/block/"+disk.name+"/"+disk.partition, filepath.Join(linksDir, "8:"+disk.partMinor)))
	}
	ctx := context.WithValue(context.Background(), common.EnvKey, common.EnvMap{
		common.HostSysEnvKey: sysDir,
		common.HostRunEnvKey: t.TempDir(),
	})
	for minor, want := range map[uint32]string{
		0: "M_sda_S_sda", 1: "M_sda_S_sda", 16: "M_sdb_S_sdb", 17: "M_sdb_S_sdb",
	} {
		got, err := serialNumberFromDevNum(ctx, 8, minor)
		require.NoError(t, err)
		assert.Equal(t, want, got, "8:%d", minor)
	}
}
