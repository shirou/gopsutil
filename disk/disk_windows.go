// SPDX-License-Identifier: BSD-3-Clause
//go:build windows

package disk

import (
	"context"
	"errors"
	"fmt"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/shirou/gopsutil/v4/internal/common"
)

const (
	maxVolumeNameLength     = uint32(windows.MAX_PATH + 1) // this should be a GUID (50), but for safety I keep max_path
	maxFileSystemNameLength = uint32(windows.MAX_PATH + 1)
	maxWarningsInDrive      = 5
)

// https://learn.microsoft.com/en-us/windows/win32/api/fileapi/nf-fileapi-getvolumeinformationa#parameters
const (
	rw       = "rw"
	ro       = "ro"
	compress = "compress"
)

const (
	firstPossibleDriveLetter = 'A'
	lastPossibleDriveLetter  = 'Z'
)

var (
	procGetDiskFreeSpaceExW              = common.Modkernel32.NewProc("GetDiskFreeSpaceExW")
	procGetLogicalDriveStringsW          = common.Modkernel32.NewProc("GetLogicalDriveStringsW")
	procGetVolumeInformation             = common.Modkernel32.NewProc("GetVolumeInformationW")
	procFindFirstVolumeW                 = common.Modkernel32.NewProc("FindFirstVolumeW")
	procFindNextVolumeW                  = common.Modkernel32.NewProc("FindNextVolumeW")
	procFindVolumeClose                  = common.Modkernel32.NewProc("FindVolumeClose")
	procGetVolumePathNamesForVolumeNameW = common.Modkernel32.NewProc("GetVolumePathNamesForVolumeNameW")
)

var (
	fileFileCompression = int64(16)     // 0x00000010
	fileReadOnlyVolume  = int64(524288) // 0x00080000
)

// diskPerformance is an equivalent representation of DISK_PERFORMANCE in the Windows API.
// https://docs.microsoft.com/fr-fr/windows/win32/api/winioctl/ns-winioctl-disk_performance
type diskPerformance struct {
	BytesRead           int64
	BytesWritten        int64
	ReadTime            int64
	WriteTime           int64
	IdleTime            int64
	ReadCount           uint32
	WriteCount          uint32
	QueueDepth          uint32
	SplitCount          uint32
	QueryTime           int64
	StorageDeviceNumber uint32
	StorageManagerName  [8]uint16
	alignmentPadding    uint32 // necessary for 32bit support, see https://github.com/elastic/beats/pull/16553
}

func init() {
	// enable disk performance counters on Windows Server editions (needs to run as admin)
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\PartMgr`, registry.SET_VALUE)
	if err == nil {
		key.SetDWordValue("EnableCounterForIoctl", 1)
		key.Close()
	}
}

func UsageWithContext(_ context.Context, path string) (*UsageStat, error) {
	lpFreeBytesAvailable := int64(0)
	lpTotalNumberOfBytes := int64(0)
	lpTotalNumberOfFreeBytes := int64(0)
	diskret, _, err := procGetDiskFreeSpaceExW.Call(
		uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(path))),
		uintptr(unsafe.Pointer(&lpFreeBytesAvailable)),
		uintptr(unsafe.Pointer(&lpTotalNumberOfBytes)),
		uintptr(unsafe.Pointer(&lpTotalNumberOfFreeBytes)))
	if diskret == 0 {
		return nil, err
	}
	ret := &UsageStat{
		Path:        path,
		Total:       uint64(lpTotalNumberOfBytes),
		Free:        uint64(lpTotalNumberOfFreeBytes),
		Used:        uint64(lpTotalNumberOfBytes) - uint64(lpTotalNumberOfFreeBytes),
		UsedPercent: (float64(lpTotalNumberOfBytes) - float64(lpTotalNumberOfFreeBytes)) / float64(lpTotalNumberOfBytes) * 100,
		// InodesTotal: 0,
		// InodesFree: 0,
		// InodesUsed: 0,
		// InodesUsedPercent: 0,
	}
	return ret, nil
}

// PartitionsWithContext returns disk partitions.
// It uses procGetLogicalDriveStringsW to get drives with drive letters and procFindFirstVolumeW to get volumes without drive letters.
// Since the api calls don't have a timeout, this method uses context to set deadline by users.
func PartitionsWithContext(ctx context.Context, _ bool) ([]PartitionStat, error) {
	warnings := Warnings{Verbose: true}
	processedPaths := make(map[string]struct{})
	partitionStats := []PartitionStat{}

	// Get drives with drive letters (including remote drives, ex: SMB shares)
	drives, err := getLogicalDrives(ctx)
	if err != nil {
		return partitionStats, err
	}

	partitionStats = processLogicalDrives(ctx, drives, processedPaths, partitionStats, warnings)

	// Get volumes without drive letters (ex: mounted folders with no drive letter)
	partitionStats = processVolumesMountedAsFolders(ctx, partitionStats, warnings, processedPaths)
	return partitionStats, warnings.Reference()
}

func processVolumesMountedAsFolders(ctx context.Context, partitionStats []PartitionStat, warnings Warnings, processedPaths map[string]struct{}) []PartitionStat {
	volNameBuf := make([]uint16, maxVolumeNameLength)
	nextVolHandle, _, err := procFindFirstVolumeW.Call(
		uintptr(unsafe.Pointer(&volNameBuf[0])),
		uintptr(maxVolumeNameLength))
	if windows.Handle(nextVolHandle) == windows.InvalidHandle {
		warnings.Add(fmt.Errorf("failed to get first-volume: %w", err))
		return partitionStats
	}
	defer procFindVolumeClose.Call(nextVolHandle)
	partitionStats = processVolumeLoop(ctx, nextVolHandle, volNameBuf, processedPaths, partitionStats, warnings)
	return partitionStats
}

func processVolumeLoop(ctx context.Context, nextVolHandle uintptr, volNameBuf []uint16, processedPaths map[string]struct{}, partitionStats []PartitionStat, warnings Warnings) []PartitionStat {
	for {
		select {
		case <-ctx.Done():
			warnings.Add(fmt.Errorf("context cancelled while processing volumes: %w", ctx.Err()))
			return partitionStats
		default:
		}

		mounts, err := getVolumePaths(volNameBuf)
		if err != nil {
			warnings.Add(fmt.Errorf("failed to find paths for volume %s", windows.UTF16ToString(volNameBuf)))
		} else {
			partitionStats = processMountsForVolume(ctx, mounts, processedPaths, partitionStats, warnings)
		}

		volNameBuf = make([]uint16, maxVolumeNameLength)
		if volRet, _, err := procFindNextVolumeW.Call(
			nextVolHandle,
			uintptr(unsafe.Pointer(&volNameBuf[0])),
			uintptr(maxVolumeNameLength)); volRet == 0 {
			var errno syscall.Errno
			if errors.As(err, &errno) && errno == windows.ERROR_NO_MORE_FILES {
				break
			}
			warnings.Add(fmt.Errorf("failed to find next volume: %w", err))
			if len(warnings.List) > maxWarningsInDrive {
				break
			}
		}
	}
	return partitionStats
}

func processMountsForVolume(ctx context.Context, mounts []string, processedPaths map[string]struct{}, partitionStats []PartitionStat, warnings Warnings) []PartitionStat {
	for _, mount := range mounts {
		select {
		case <-ctx.Done():
			warnings.Add(fmt.Errorf("context cancelled while processing mount points per volume: %w", ctx.Err()))
			return partitionStats
		default:
			if _, ok := processedPaths[mount]; ok {
				continue
			}
			partitionStat, warning := buildPartitionStat(mount)
			if warning != nil {
				warnings.Add(warning)
			} else if partitionStat != nil {
				partitionStats = append(partitionStats, *partitionStat)
			}
		}
	}
	return partitionStats
}

func processLogicalDrives(ctx context.Context, drives []string, processedPaths map[string]struct{}, partitionStats []PartitionStat, warnings Warnings) []PartitionStat {
	for _, drive := range drives {
		select {
		case <-ctx.Done():
			warnings.Add(fmt.Errorf("context cancelled while processing logical drives: %w", ctx.Err()))
			return partitionStats
		default:
			if drive != "" && drive[0] >= firstPossibleDriveLetter && drive[0] <= lastPossibleDriveLetter {
				v := drive[0]
				path := string(v) + ":"
				partitionStat, warning := buildPartitionStat(path)
				if warning != nil {
					warnings.Add(warning)
				} else if partitionStat != nil {
					processedPaths[partitionStat.Mountpoint+"\\"] = struct{}{}
					partitionStats = append(partitionStats, *partitionStat)
				}
			}
		}
	}
	return partitionStats
}

// getLogicalDrives retrieves all logical drives using GetLogicalDriveStringsW.
// We first call GetLogicalDriveStringsW with a buffer length of 0 to get the required buffer size.
// https://learn.microsoft.com/en-us/windows/win32/api/fileapi/nf-fileapi-getlogicaldrivestringsw
func getLogicalDrives(ctx context.Context) ([]string, error) {
	bufferLen, _, err := procGetLogicalDriveStringsW.Call(
		uintptr(0),
		uintptr(0))
	if !errors.Is(err, windows.ERROR_SUCCESS) {
		return nil, err // The call failed with an unexpected error
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	lpBuffer := make([]uint16, bufferLen)
	// buffer can be longer than MAX_PATH
	_, _, err = procGetLogicalDriveStringsW.Call(
		uintptr(len(lpBuffer)),
		uintptr(unsafe.Pointer(&lpBuffer[0])))
	if !errors.Is(err, windows.ERROR_SUCCESS) {
		return nil, err // The call failed with an unexpected error
	}

	drives := split0(lpBuffer, int(bufferLen))
	return drives, nil
}

// buildPartitionStat returns the PartitionStat for path, or nil if there is
// nothing to report for it. A nil result with a nil error means the drive
// should be silently skipped (e.g. removable/remote/CD-ROM media that isn't
// ready); a nil result with a non-nil error means a real failure occurred.
func buildPartitionStat(path string) (*PartitionStat, error) {
	typePath, _ := windows.UTF16PtrFromString(path)
	driveType := windows.GetDriveType(typePath)

	switch driveType {
	case windows.DRIVE_UNKNOWN:
		// GetDriveType does not set the last error on failure (unlike many other
		// Win32 APIs), so windows.GetLastError() here would be stale/unrelated.
		return nil, fmt.Errorf("could not determine Windows drive type for %q", path)
	case windows.DRIVE_NO_ROOT_DIR:
		// path came from an enumerated drive/volume, so Windows disagreeing with
		// itself here is unexpected and worth a warning rather than a silent skip.
		return nil, fmt.Errorf("%q is not a valid root directory", path)
	case windows.DRIVE_REMOVABLE, windows.DRIVE_FIXED, windows.DRIVE_REMOTE, windows.DRIVE_CDROM, windows.DRIVE_RAMDISK:
		// handled below. DRIVE_RAMDISK is always backed by memory once mounted,
		// so it behaves like DRIVE_FIXED rather than the "media not ready" types.
	default:
		// GetDriveTypeW's documented return values (0-6) are all handled above;
		// this is a safety net for any undocumented/future value, not an error,
		// so nothing to report.
		return nil, nil
	}

	volPath, _ := windows.UTF16PtrFromString(path + "/")
	// The two buffer sizes passed below are counted in UTF-16 code units, not
	// in bytes, so both buffers hold uint16 like the other wide-string buffers
	// in this file.
	volumeName := make([]uint16, maxVolumeNameLength)
	fsName := make([]uint16, maxFileSystemNameLength)
	var fsFlags int64

	// https://learn.microsoft.com/en-us/windows/win32/api/fileapi/nf-fileapi-getvolumeinformationw
	ret, _, err := procGetVolumeInformation.Call(
		uintptr(unsafe.Pointer(volPath)),
		uintptr(unsafe.Pointer(&volumeName[0])),
		uintptr(len(volumeName)),
		uintptr(0), // serial number
		uintptr(0), // max component length
		uintptr(unsafe.Pointer(&fsFlags)),
		uintptr(unsafe.Pointer(&fsName[0])),
		uintptr(len(fsName)),
	)

	if ret == 0 {
		if driveType == windows.DRIVE_REMOVABLE || driveType == windows.DRIVE_REMOTE || driveType == windows.DRIVE_CDROM {
			return nil, nil // Device not ready
		}
		return nil, err
	}

	opts := []string{rw}
	if fsFlags&fileReadOnlyVolume != 0 {
		opts = []string{ro}
	}
	if fsFlags&fileFileCompression != 0 {
		opts = append(opts, compress)
	}

	return &PartitionStat{
		Mountpoint: path,
		Device:     path,
		Fstype:     windows.UTF16ToString(fsName),
		Opts:       opts,
	}, nil
}

// diskPerfTimeToSec converts a DISK_PERFORMANCE time counter from 100 ns
// units to seconds. This is the historical Windows behaviour (and matches
// current psutil); prefer diskPerfTimeToMs via WillBeDeletedOptInWindowsIOTimeMs.
func diskPerfTimeToSec(v int64) uint64 {
	if v < 0 {
		return 0
	}
	return uint64(v / 10_000_000)
}

// diskPerfTimeToMs converts a DISK_PERFORMANCE time counter from 100 ns
// units to milliseconds (same unit as Linux/Darwin/FreeBSD).
func diskPerfTimeToMs(v int64) uint64 {
	if v < 0 {
		return 0
	}
	return uint64(v / 10_000)
}

// diskPerfTimeConverter returns diskPerfTimeToMs when the caller opted in
// with WillBeDeletedOptInWindowsIOTimeMs, and diskPerfTimeToSec otherwise.
func diskPerfTimeConverter(ctx context.Context) func(int64) uint64 {
	if v, ok := ctx.Value(WillBeDeletedOptInWindowsIOTimeMs).(bool); ok && v {
		return diskPerfTimeToMs
	}
	return diskPerfTimeToSec // historical Windows unit (seconds)
}

func IOCountersWithContext(ctx context.Context, names ...string) (map[string]IOCountersStat, error) {
	// https://github.com/giampaolo/psutil/blob/544e9daa4f66a9f80d7bf6c7886d693ee42f0a13/psutil/arch/windows/disk.c#L83
	drivemap := make(map[string]IOCountersStat, 0)
	var dPerformance diskPerformance

	lpBuffer := make([]uint16, 254)
	lpBufferLen, err := windows.GetLogicalDriveStrings(uint32(len(lpBuffer)), &lpBuffer[0])
	if err != nil {
		return drivemap, err
	}
	for _, v := range lpBuffer[:lpBufferLen] {
		if v < firstPossibleDriveLetter || v > lastPossibleDriveLetter {
			continue
		}
		path := string(rune(v)) + ":"
		if len(names) != 0 && !common.StringsHas(names, path) {
			continue
		}
		typepath, _ := windows.UTF16PtrFromString(path)
		typeret := windows.GetDriveType(typepath)
		if typeret != windows.DRIVE_FIXED {
			continue
		}
		szDevice := `\\.\` + path
		const IOCTL_DISK_PERFORMANCE = 0x70020
		h, err := openIOCounterDevice(szDevice, len(names) == 0)
		if err != nil {
			return drivemap, err
		}
		if h == windows.InvalidHandle {
			continue
		}
		defer windows.CloseHandle(h)

		var diskPerformanceSize uint32
		err = windows.DeviceIoControl(h, IOCTL_DISK_PERFORMANCE, nil, 0, (*byte)(unsafe.Pointer(&dPerformance)), uint32(unsafe.Sizeof(dPerformance)), &diskPerformanceSize, nil)
		if err != nil {
			// ERROR_INVALID_FUNCTION and ERROR_NOT_SUPPORTED indicate that
			// the drive does not support IOCTL_DISK_PERFORMANCE (e.g. virtual
			// drives like Google Drive, or systems where disk performance
			// counters are disabled such as Windows Server 2016).
			// Skip the drive and continue, matching psutil behavior:
			// https://github.com/giampaolo/psutil/blob/544e9daa4f66a9f80d7bf6c7886d693ee42f0a13/psutil/arch/windows/disk.c#L146-L163
			if errors.Is(err, windows.ERROR_INVALID_FUNCTION) || errors.Is(err, windows.ERROR_NOT_SUPPORTED) {
				continue
			}
			return drivemap, err
		}

		toTime := diskPerfTimeConverter(ctx)
		drivemap[path] = IOCountersStat{
			ReadBytes:  uint64(dPerformance.BytesRead),
			WriteBytes: uint64(dPerformance.BytesWritten),
			ReadCount:  uint64(dPerformance.ReadCount),
			WriteCount: uint64(dPerformance.WriteCount),
			// DISK_PERFORMANCE Read/WriteTime are in 100 ns units.
			ReadTime:  toTime(dPerformance.ReadTime),
			WriteTime: toTime(dPerformance.WriteTime),
			Name:      path,
		}
	}
	return drivemap, nil
}

// An invalid handle without an error skips the device. Report access errors
// for drives requested by name, but keep collecting other drives in a scan.
func openIOCounterDevice(device string, skipAccessDenied bool) (windows.Handle, error) {
	h, err := windows.CreateFile(windows.StringToUTF16Ptr(device), 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || (skipAccessDenied && errors.Is(err, windows.ERROR_ACCESS_DENIED)) {
		return windows.InvalidHandle, nil
	}
	return h, err
}

func SerialNumberWithContext(_ context.Context, _ string) (string, error) {
	return "", common.ErrNotImplementedError
}

func LabelWithContext(_ context.Context, _ string) (string, error) {
	return "", common.ErrNotImplementedError
}

// getVolumePaths returns the path for the given volume name.
func getVolumePaths(volNameBuf []uint16) ([]string, error) {
	// https://learn.microsoft.com/en-us/windows/win32/api/fileapi/nf-fileapi-getvolumepathnamesforvolumenamew
	// Consider that NTFS supports paths longer than windows.MAX_PATH
	returnLen := uint32(0)
	firstResult, _, volumePathFirstErr := procGetVolumePathNamesForVolumeNameW.Call(
		uintptr(unsafe.Pointer(&volNameBuf[0])),
		uintptr(0),
		uintptr(0),
		uintptr(unsafe.Pointer(&returnLen)))
	if firstResult == 0 && !errors.Is(volumePathFirstErr, windows.ERROR_MORE_DATA) {
		return nil, fmt.Errorf("failed to get volume paths size for volume %s: %w", windows.UTF16ToString(volNameBuf), volumePathFirstErr)
	}

	volPathsBuf := make([]uint16, returnLen)
	ok, _, volumePathNamesErr := procGetVolumePathNamesForVolumeNameW.Call(
		uintptr(unsafe.Pointer(&volNameBuf[0])),
		uintptr(unsafe.Pointer(&volPathsBuf[0])),
		uintptr(returnLen),
		uintptr(unsafe.Pointer(&returnLen)))
	if ok != 0 {
		return split0(volPathsBuf, int(returnLen)), nil
	}
	return nil, fmt.Errorf("failed to get volume paths for volume %s: %w", windows.UTF16ToString(volNameBuf), volumePathNamesErr)
}

// split0 iterates through s16 upto `end` and slices `s16` into sub-slices separated by the null character (uint16(0)).
// split0 converts the sub-slices between the null characters into strings then returns them in a slice.
func split0(s16 []uint16, end int) []string {
	if end > len(s16) {
		end = len(s16)
	}

	from, ss := 0, make([]string, 0)

	for to := 0; to < end; to++ {
		if s16[to] == 0 {
			if from < to && s16[from] != 0 {
				ss = append(ss, string(utf16.Decode(s16[from:to])))
			}
			from = to + 1
		}
	}

	return ss
}
