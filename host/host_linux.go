// SPDX-License-Identifier: BSD-3-Clause
//go:build linux

package host

import (
	"context"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/shirou/gopsutil/v4/internal/common"
)

type lsbStruct struct {
	ID          string
	Release     string
	Codename    string
	Description string
}

// from utmp.h
const (
	user_PROCESS = 7 //nolint:revive //FIXME
)

func HostIDWithContext(ctx context.Context) (string, error) {
	sysProductUUID := common.HostSysWithContext(ctx, "class/dmi/id/product_uuid")
	machineID := common.HostEtcWithContext(ctx, "machine-id")
	procSysKernelRandomBootID := common.HostProcWithContext(ctx, "sys/kernel/random/boot_id")
	switch {
	// In order to read this file, needs to be supported by kernel/arch and run as root
	// so having fallback is important
	case common.PathExists(sysProductUUID):
		lines, err := common.ReadLines(sysProductUUID)
		if err == nil && len(lines) > 0 && lines[0] != "" {
			return strings.ToLower(lines[0]), nil
		}
		fallthrough
	// Fallback on GNU Linux systems with systemd, readable by everyone
	case common.PathExists(machineID):
		lines, err := common.ReadLines(machineID)
		if err == nil && len(lines) > 0 && len(lines[0]) == 32 {
			st := lines[0]
			return fmt.Sprintf("%s-%s-%s-%s-%s", st[0:8], st[8:12], st[12:16], st[16:20], st[20:32]), nil
		}
		fallthrough
	// Not stable between reboot, but better than nothing
	default:
		lines, err := common.ReadLines(procSysKernelRandomBootID)
		if err == nil && len(lines) > 0 && lines[0] != "" {
			return strings.ToLower(lines[0]), nil
		}
	}

	return "", nil
}

func numProcs(ctx context.Context) (uint64, error) {
	return common.NumProcsWithContext(ctx)
}

func BootTimeWithContext(ctx context.Context) (uint64, error) {
	return common.BootTimeWithContext(ctx, enableBootTimeCache)
}

func UptimeWithContext(_ context.Context) (uint64, error) {
	sysinfo := &unix.Sysinfo_t{}
	if err := unix.Sysinfo(sysinfo); err != nil {
		return 0, err
	}
	return uint64(sysinfo.Uptime), nil
}

func UsersWithContext(ctx context.Context) ([]UserStat, error) {
	utmpfile := common.HostVarWithContext(ctx, "run/utmp")

	file, err := os.Open(utmpfile)
	if err != nil {
		if os.IsNotExist(err) {
			// utmp is no longer populated on some newer distributions
			// (e.g. Debian 13), which track sessions via systemd-logind
			// instead. Fall back to loginctl in that case. If it fails too,
			// return the original utmp error so callers can still rely on
			// os.IsNotExist.
			if users, lerr := usersFromLoginctlWithContext(ctx); lerr == nil {
				return users, nil
			}
		}
		return nil, err
	}
	defer file.Close()

	buf, err := io.ReadAll(file)
	if err != nil {
		return nil, err
	}

	count := len(buf) / sizeOfUtmp

	ret := make([]UserStat, 0, count)

	for i := 0; i < count; i++ {
		b := buf[i*sizeOfUtmp : (i+1)*sizeOfUtmp]

		var u utmp
		copy(unsafe.Slice((*byte)(unsafe.Pointer(&u)), sizeOfUtmp), b)
		if u.Type != user_PROCESS {
			continue
		}
		user := UserStat{
			User:     common.IntToString(u.User[:]),
			Terminal: common.IntToString(u.Line[:]),
			Host:     common.IntToString(u.Host[:]),
			Started:  int(u.Tv.Sec),
		}
		ret = append(ret, user)
	}

	return ret, nil
}

// usersFromLoginctlWithContext lists logged-in users through systemd-logind.
// It is used when utmp is not available. The plain column output of
// list-sessions is parsed on purpose: -o json is ignored since systemd 256 and
// --json only exists from 256 on, while the first column has been the session
// id in every version. loginctl always queries the local systemd-logind, so
// HOST_VAR / HOST_ROOT are ignored here.
func usersFromLoginctlWithContext(ctx context.Context) ([]UserStat, error) {
	ctx, cancel := context.WithTimeout(ctx, common.Timeout)
	defer cancel()

	out, err := invoke.CommandWithContext(ctx, "loginctl", "list-sessions", "--no-legend", "--no-pager")
	if err != nil {
		return nil, err
	}

	var ids []string
	for _, line := range strings.Split(string(out), "\n") {
		// The session column is right-aligned, so use Fields to drop padding.
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		ids = append(ids, fields[0])
	}

	ret := make([]UserStat, 0, len(ids))
	var lastErr error
	failed := 0
	for _, id := range ids {
		stat, ok, err := loginctlShowSessionWithContext(ctx, id)
		if err != nil {
			// Sessions can close between list-sessions and show-session.
			lastErr = err
			failed++
			continue
		}
		if ok {
			ret = append(ret, stat)
		}
	}
	if len(ids) > 0 && failed == len(ids) {
		return nil, lastErr
	}

	return ret, nil
}

// loginctlShowSessionWithContext returns the session as a UserStat. The bool is
// false for sessions that who (gnulib read_utmp_from_systemd) would not list as
// USER_PROCESS: those whose class does not start with "user" (e.g. "manager",
// "greeter"), and those that have neither a seat nor a tty, unless their type is
// "tty" or "web" and they have a service. The latter covers SSH logins: since
// systemd 256, pam_systemd turns PAM_TTY=ssh, which sshd passes, into an empty
// tty, so logind does not know the pty of any SSH session.
func loginctlShowSessionWithContext(ctx context.Context, id string) (UserStat, bool, error) {
	out, err := invoke.CommandWithContext(ctx, "loginctl", "show-session", id,
		"-p", "Name", "-p", "TTY", "-p", "RemoteHost", "-p", "Timestamp", "-p", "Class", "-p", "Seat",
		"-p", "Type", "-p", "Service")
	if err != nil {
		return UserStat{}, false, err
	}

	var stat UserStat
	var class, seat, sessionType, service string
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		key, value, found := strings.Cut(line, "=")
		if !found {
			continue
		}
		switch key {
		case "Name":
			stat.User = value
		case "TTY":
			stat.Terminal = value
		case "RemoteHost":
			stat.Host = value
		case "Class":
			class = value
		case "Seat":
			seat = value
		case "Type":
			sessionType = value
		case "Service":
			service = value
		case "Timestamp":
			// Format: "Mon 2026-01-22 14:51:57 CET". The zone abbreviation can be
			// numeric (e.g. +0330), which time.Parse rejects, so only read the wall
			// clock and interpret it in the local zone.
			if f := strings.Fields(value); len(f) >= 3 {
				if t, err := time.ParseInLocation("2006-01-02 15:04:05", f[1]+" "+f[2], time.Local); err == nil {
					stat.Started = int(t.Unix())
				}
			}
		}
	}

	if !strings.HasPrefix(class, "user") {
		return UserStat{}, false, nil
	}

	switch {
	case stat.Terminal != "":
	case seat != "":
		// Graphical logins have no tty; utmp-based tools such as who show the seat.
		stat.Terminal = seat
	case (sessionType == "tty" || sessionType == "web") && service != "":
		// Logins without a known tty, e.g. over SSH; who shows the service
		// (e.g. "sshd"). For "tty" it also appends a pty guessed from /dev/pts,
		// which is not done here.
		stat.Terminal = service
	default:
		return UserStat{}, false, nil
	}

	return stat, true, nil
}

func getlsbStruct(ctx context.Context) (*lsbStruct, error) {
	ret := &lsbStruct{}
	if common.PathExists(common.HostEtcWithContext(ctx, "lsb-release")) {
		contents, err := common.ReadLines(common.HostEtcWithContext(ctx, "lsb-release"))
		if err != nil {
			return ret, err // return empty
		}
		for _, line := range contents {
			field := strings.SplitN(line, "=", 2)
			if len(field) < 2 {
				continue
			}
			switch field[0] {
			case "DISTRIB_ID":
				ret.ID = lsbReleaseValue(field[1])
			case "DISTRIB_RELEASE":
				ret.Release = lsbReleaseValue(field[1])
			case "DISTRIB_CODENAME":
				ret.Codename = lsbReleaseValue(field[1])
			case "DISTRIB_DESCRIPTION":
				ret.Description = lsbReleaseValue(field[1])
			}
		}
	} else if common.PathExists("/usr/bin/lsb_release") {
		out, err := invoke.Command("/usr/bin/lsb_release")
		if err != nil {
			return ret, err
		}
		for _, line := range strings.Split(string(out), "\n") {
			field := strings.Split(line, ":")
			if len(field) < 2 {
				continue
			}
			switch field[0] {
			case "Distributor ID":
				ret.ID = strings.ReplaceAll(field[1], `"`, ``)
			case "Release":
				ret.Release = strings.ReplaceAll(field[1], `"`, ``)
			case "Codename":
				ret.Codename = strings.ReplaceAll(field[1], `"`, ``)
			case "Description":
				ret.Description = strings.ReplaceAll(field[1], `"`, ``)
			}
		}

	}

	return ret, nil
}

// lsbReleaseValue strips the quotes around a value read from /etc/lsb-release.
// Values may be wrapped in single quotes as well as double quotes.
func lsbReleaseValue(s string) string {
	if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
		return s[1 : len(s)-1]
	}
	return strings.ReplaceAll(s, `"`, ``)
}

func PlatformInformationWithContext(ctx context.Context) (platform, family, version string, err error) {
	lsb, err := getlsbStruct(ctx)
	if err != nil {
		lsb = &lsbStruct{}
	}

	switch {
	case common.PathExistsWithContents(common.HostEtcWithContext(ctx, "oracle-release")):
		platform = "oracle"
		contents, err := common.ReadLines(common.HostEtcWithContext(ctx, "oracle-release"))
		if err == nil {
			version = getRedhatishVersion(contents)
		}

	case common.PathExistsWithContents(common.HostEtcWithContext(ctx, "enterprise-release")):
		platform = "oracle"
		contents, err := common.ReadLines(common.HostEtcWithContext(ctx, "enterprise-release"))
		if err == nil {
			version = getRedhatishVersion(contents)
		}
	case common.PathExistsWithContents(common.HostEtcWithContext(ctx, "slackware-version")):
		platform = "slackware"
		contents, err := common.ReadLines(common.HostEtcWithContext(ctx, "slackware-version"))
		if err == nil {
			version = getSlackwareVersion(contents)
		}
	case common.PathExistsWithContents(common.HostEtcWithContext(ctx, "debian_version")):
		switch lsb.ID {
		case "Ubuntu":
			platform = "ubuntu"
			version = lsb.Release
		case "LinuxMint":
			platform = "linuxmint"
			version = lsb.Release
		case "Kylin":
			platform = "Kylin"
			version = lsb.Release
		case `"Cumulus Linux"`:
			platform = "cumuluslinux"
			version = lsb.Release
		case "uos":
			platform = "uos"
			version = lsb.Release
		case "Deepin":
			platform = "Deepin"
			version = lsb.Release
		default:
			if common.PathExistsWithContents("/usr/bin/raspi-config") {
				platform = "raspbian"
			} else {
				platform = "debian"
			}
			contents, err := common.ReadLines(common.HostEtcWithContext(ctx, "debian_version"))
			if err == nil && len(contents) > 0 && contents[0] != "" {
				version = contents[0]
			}
		}
	case common.PathExistsWithContents(common.HostEtcWithContext(ctx, "neokylin-release")):
		contents, err := common.ReadLines(common.HostEtcWithContext(ctx, "neokylin-release"))
		if err == nil {
			version = getRedhatishVersion(contents)
			platform = getRedhatishPlatform(contents)
		}
	case common.PathExistsWithContents(common.HostEtcWithContext(ctx, "redhat-release")):
		contents, err := common.ReadLines(common.HostEtcWithContext(ctx, "redhat-release"))
		if err == nil {
			version = getRedhatishVersion(contents)
			platform = getRedhatishPlatform(contents)
		}
	case common.PathExistsWithContents(common.HostEtcWithContext(ctx, "system-release")):
		contents, err := common.ReadLines(common.HostEtcWithContext(ctx, "system-release"))
		if err == nil {
			version = getRedhatishVersion(contents)
			platform = getRedhatishPlatform(contents)
		}
	case common.PathExistsWithContents(common.HostEtcWithContext(ctx, "gentoo-release")):
		platform = "gentoo"
		contents, err := common.ReadLines(common.HostEtcWithContext(ctx, "gentoo-release"))
		if err == nil {
			version = getRedhatishVersion(contents)
		}
	case common.PathExistsWithContents(common.HostEtcWithContext(ctx, "SuSE-release")):
		contents, err := common.ReadLines(common.HostEtcWithContext(ctx, "SuSE-release"))
		if err == nil {
			version = getSuseVersion(contents)
			platform = getSusePlatform(contents)
		}
		// TODO: slackware detection
	case common.PathExistsWithContents(common.HostEtcWithContext(ctx, "arch-release")):
		platform = "arch"
		version = lsb.Release
	case common.PathExistsWithContents(common.HostEtcWithContext(ctx, "alpine-release")):
		platform = "alpine"
		contents, err := common.ReadLines(common.HostEtcWithContext(ctx, "alpine-release"))
		if err == nil && len(contents) > 0 && contents[0] != "" {
			version = contents[0]
		}
	case common.PathExistsWithContents(common.HostEtcWithContext(ctx, "os-release")):
		p, v, err := common.GetOSReleaseWithContext(ctx)
		if err == nil {
			platform = p
			version = v
		}
	case lsb.ID == "RedHat":
		platform = "redhat"
		version = lsb.Release
	case lsb.ID == "Amazon":
		platform = "amazon"
		version = lsb.Release
	case lsb.ID == "ScientificSL":
		platform = "scientific"
		version = lsb.Release
	case lsb.ID == "XenServer":
		platform = "xenserver"
		version = lsb.Release
	case lsb.ID != "":
		platform = strings.ToLower(lsb.ID)
		version = lsb.Release
	}

	platform = strings.Trim(platform, `"`)

	switch platform {
	case "debian", "ubuntu", "linuxmint", "raspbian", "Kylin", "cumuluslinux", "uos", "Deepin":
		family = "debian"
	case "fedora":
		family = "fedora"
	case "oracle", "centos", "redhat", "scientific", "enterpriseenterprise", "amazon", "xenserver", "cloudlinux", "ibm_powerkvm", "rocky", "almalinux":
		family = "rhel"
	case "suse", "opensuse", "opensuse-leap", "opensuse-tumbleweed", "opensuse-tumbleweed-kubic", "sles", "sled", "caasp":
		family = "suse"
	case "gentoo":
		family = "gentoo"
	case "slackware":
		family = "slackware"
	case "arch":
		family = "arch"
	case "exherbo":
		family = "exherbo"
	case "alpine":
		family = "alpine"
	case "coreos":
		family = "coreos"
	case "solus":
		family = "solus"
	case "neokylin":
		family = "neokylin"
	case "anolis":
		family = "anolis"
	case "nixos":
		family = "nixos"
	}

	return platform, family, version, nil
}

func KernelVersionWithContext(_ context.Context) (version string, err error) {
	var utsname unix.Utsname
	err = unix.Uname(&utsname)
	if err != nil {
		return "", err
	}
	return unix.ByteSliceToString(utsname.Release[:]), nil
}

func getSlackwareVersion(contents []string) string {
	c := strings.ToLower(strings.Join(contents, ""))
	c = strings.Replace(c, "slackware ", "", 1)
	return c
}

var redhatishReleaseMatch = regexp.MustCompile(`release (\w[\d.]*)`)

func getRedhatishVersion(contents []string) string {
	c := strings.ToLower(strings.Join(contents, ""))

	if strings.Contains(c, "rawhide") {
		return "rawhide"
	}
	if matches := redhatishReleaseMatch.FindStringSubmatch(c); matches != nil {
		return matches[1]
	}
	return ""
}

func getRedhatishPlatform(contents []string) string {
	c := strings.ToLower(strings.Join(contents, ""))

	if strings.Contains(c, "red hat") {
		return "redhat"
	}
	f := strings.Split(c, " ")

	return f[0]
}

var (
	suseVersionMatch    = regexp.MustCompile(`VERSION = ([\d.]+)`)
	susePatchLevelMatch = regexp.MustCompile(`PATCHLEVEL = (\d+)`)
)

func getSuseVersion(contents []string) string {
	version := ""
	for _, line := range contents {
		if matches := suseVersionMatch.FindStringSubmatch(line); matches != nil {
			version = matches[1]
		} else if matches = susePatchLevelMatch.FindStringSubmatch(line); matches != nil {
			version = version + "." + matches[1]
		}
	}
	return version
}

func getSusePlatform(contents []string) string {
	c := strings.ToLower(strings.Join(contents, ""))
	if strings.Contains(c, "opensuse") {
		return "opensuse"
	}
	return "suse"
}

func VirtualizationWithContext(ctx context.Context) (string, string, error) {
	return common.VirtualizationWithContext(ctx)
}
