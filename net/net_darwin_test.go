// SPDX-License-Identifier: BSD-3-Clause
package net

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	assert "github.com/stretchr/testify/require"
)

const (
	netstatTruncated = `Name  Mtu   Network       Address            Ipkts Ierrs     Ibytes    Opkts Oerrs     Obytes  Coll Drop
lo0   16384 <Link#1>                         31241     0    3769823    31241     0    3769823     0   0
lo0   16384 ::1/128     ::1                  31241     -    3769823    31241     -    3769823     -   -
lo0   16384 127           127.0.0.1          31241     -    3769823    31241     -    3769823     -   -
lo0   16384 fe80::1%lo0 fe80:1::1            31241     -    3769823    31241     -    3769823     -   -
gif0* 1280  <Link#2>                             0     0          0        0     0          0     0   0
stf0* 1280  <Link#3>                             0     0          0        0     0          0     0   0
utun8 1500  <Link#88>                          286     0      27175        0     0          0     0   0
utun8 1500  <Link#90>                          286     0      29554        0     0          0     0   0
utun8 1500  <Link#92>                          286     0      29244        0     0          0     0   0
utun8 1500  <Link#93>                          286     0      28267        0     0          0     0   0
utun8 1500  <Link#95>                          286     0      28593        0     0          0     0   0`
	netstatNotTruncated = `Name  Mtu   Network       Address            Ipkts Ierrs     Ibytes    Opkts Oerrs     Obytes  Coll Drop
lo0   16384 <Link#1>                      27190978     0 12824763793 27190978     0 12824763793     0   0
lo0   16384 ::1/128     ::1               27190978     - 12824763793 27190978     - 12824763793     -   -
lo0   16384 127           127.0.0.1       27190978     - 12824763793 27190978     - 12824763793     -   -
lo0   16384 fe80::1%lo0 fe80:1::1         27190978     - 12824763793 27190978     - 12824763793     -   -
gif0* 1280  <Link#2>                             0     0          0        0     0          0     0   0
stf0* 1280  <Link#3>                             0     0          0        0     0          0     0   0
en0   1500  <Link#4>    a8:66:7f:dd:ee:ff  5708989     0 7295722068  3494252     0  379533492     0 230
en0   1500  fe80::aa66: fe80:4::aa66:7fff  5708989     - 7295722068  3494252     -  379533492     -   -`
)

func TestParseNetstatLineHeader(t *testing.T) {
	stat, linkIkd, err := parseNetstatLine(`Name  Mtu   Network       Address            Ipkts Ierrs     Ibytes    Opkts Oerrs     Obytes  Coll Drop`)
	assert.Nil(t, linkIkd)
	assert.Nil(t, stat)
	assert.Error(t, err)
	assert.Equal(t, errNetstatHeader, err)
}

func TestParseNetstatLineInvalidColumnCount(t *testing.T) {
	for _, line := range []string{
		"",
		"lo0",
		"lo0 16384",
		"lo0 16384 <Link#1> 0 0 0 0 0 0 0",
		"lo0 16384 <Link#1> address 0 0 0 0 0 0 0 0 0 0",
	} {
		t.Run(line, func(t *testing.T) {
			stat, linkID, err := parseNetstatLine(line)
			assert.Nil(t, stat)
			assert.Nil(t, linkID)
			assert.Error(t, err)
		})
	}
}

func assertLoopbackStat(t *testing.T, err error, stat *IOCountersStat) {
	t.Helper()
	assert.NoError(t, err)
	assert.Equal(t, uint64(869107), stat.PacketsRecv)
	assert.Equal(t, uint64(0), stat.Errin)
	assert.Equal(t, uint64(169411755), stat.BytesRecv)
	assert.Equal(t, uint64(869108), stat.PacketsSent)
	assert.Equal(t, uint64(1), stat.Errout)
	assert.Equal(t, uint64(169411756), stat.BytesSent)
}

func TestParseNetstatLineNoAddressWithDrop(t *testing.T) {
	stat, linkID, err := parseNetstatLine(
		`gif0* 1280  <Link#2>                             5     0          0        0     0          0     0   3`,
	)
	assert.NoError(t, err)
	assert.NotNil(t, linkID)
	assert.Equal(t, uint64(3), stat.Dropout)
}

func TestParseNetstatLineLink(t *testing.T) {
	stat, linkID, err := parseNetstatLine(
		`lo0   16384 <Link#1>                        869107     0  169411755   869108     1  169411756     0   0`,
	)
	assertLoopbackStat(t, err, stat)
	assert.NotNil(t, linkID)
	assert.Equal(t, uint(1), *linkID)
}

func TestParseNetstatLineIPv6(t *testing.T) {
	stat, linkID, err := parseNetstatLine(
		`lo0   16384 ::1/128     ::1                 869107     -  169411755   869108     1  169411756     -   -`,
	)
	assertLoopbackStat(t, err, stat)
	assert.Nil(t, linkID)
}

func TestParseNetstatLineIPv4(t *testing.T) {
	stat, linkID, err := parseNetstatLine(
		`lo0   16384 127           127.0.0.1         869107     -  169411755   869108     1  169411756     -   -`,
	)
	assertLoopbackStat(t, err, stat)
	assert.Nil(t, linkID)
}

func TestParseNetstatOutput(t *testing.T) {
	nsInterfaces := parseNetstatOutput(netstatNotTruncated)
	assert.Len(t, nsInterfaces, 8)
	for index := range nsInterfaces {
		assert.NotNilf(t, nsInterfaces[index].stat, "Index %d", index)
	}

	assert.NotNil(t, nsInterfaces[0].linkID)
	assert.Equal(t, uint(1), *nsInterfaces[0].linkID)

	assert.Nil(t, nsInterfaces[1].linkID)
	assert.Nil(t, nsInterfaces[2].linkID)
	assert.Nil(t, nsInterfaces[3].linkID)

	assert.NotNil(t, nsInterfaces[4].linkID)
	assert.Equal(t, uint(2), *nsInterfaces[4].linkID)

	assert.NotNil(t, nsInterfaces[5].linkID)
	assert.Equal(t, uint(3), *nsInterfaces[5].linkID)

	assert.NotNil(t, nsInterfaces[6].linkID)
	assert.Equal(t, uint(4), *nsInterfaces[6].linkID)

	assert.Nil(t, nsInterfaces[7].linkID)

	mapUsage := newMapInterfaceNameUsage(nsInterfaces)
	assert.False(t, mapUsage.isTruncated())
	assert.Len(t, mapUsage.notTruncated(), 4)
}

func TestParseNetstatOutputSkipsMalformedLines(t *testing.T) {
	diagnosticOutput := "netstat: sysctl IFDATA_SUPPLEMENTAL: Operation not permitted\nnetstat:"

	for _, test := range []struct {
		name      string
		output    string
		wantCount int
	}{
		{name: "diagnostics only", output: diagnosticOutput},
		{name: "diagnostics before table", output: diagnosticOutput + "\n" + netstatNotTruncated, wantCount: 8},
		{name: "diagnostics after table", output: netstatNotTruncated + "\n" + diagnosticOutput, wantCount: 8},
	} {
		t.Run(test.name, func(t *testing.T) {
			nsInterfaces := parseNetstatOutput(test.output)
			assert.Len(t, nsInterfaces, test.wantCount)
		})
	}
}

func TestParseNetstatTruncated(t *testing.T) {
	nsInterfaces := parseNetstatOutput(netstatTruncated)
	assert.Len(t, nsInterfaces, 11)
	for index := range nsInterfaces {
		assert.NotNilf(t, nsInterfaces[index].stat, "Index %d", index)
	}

	const truncatedIface = "utun8"

	assert.NotNil(t, nsInterfaces[6].linkID)
	assert.Equal(t, uint(88), *nsInterfaces[6].linkID)
	assert.Equal(t, truncatedIface, nsInterfaces[6].stat.Name)

	assert.NotNil(t, nsInterfaces[7].linkID)
	assert.Equal(t, uint(90), *nsInterfaces[7].linkID)
	assert.Equal(t, truncatedIface, nsInterfaces[7].stat.Name)

	assert.NotNil(t, nsInterfaces[8].linkID)
	assert.Equal(t, uint(92), *nsInterfaces[8].linkID)
	assert.Equal(t, truncatedIface, nsInterfaces[8].stat.Name)

	assert.NotNil(t, nsInterfaces[9].linkID)
	assert.Equal(t, uint(93), *nsInterfaces[9].linkID)
	assert.Equal(t, truncatedIface, nsInterfaces[9].stat.Name)

	assert.NotNil(t, nsInterfaces[10].linkID)
	assert.Equal(t, uint(95), *nsInterfaces[10].linkID)
	assert.Equal(t, truncatedIface, nsInterfaces[10].stat.Name)

	mapUsage := newMapInterfaceNameUsage(nsInterfaces)
	assert.True(t, mapUsage.isTruncated())
	assert.Lenf(t, mapUsage.notTruncated(), 3, "en0, gif0 and stf0")
}

type fakeNetstatInvoke struct {
	netstatAll   string
	ifconfigList string
	perIface     map[string]string
}

func (f fakeNetstatInvoke) Command(name string, arg ...string) ([]byte, error) {
	return f.CommandWithContext(context.Background(), name, arg...)
}

func (f fakeNetstatInvoke) CommandWithContext(_ context.Context, name string, arg ...string) ([]byte, error) {
	switch filepath.Base(name) {
	case "netstat":
		if slices.Equal(arg, []string{"-ibdnW"}) {
			return []byte(f.netstatAll), nil
		}
		if len(arg) == 1 {
			if iface, ok := strings.CutPrefix(arg[0], "-ibdnWI"); ok {
				if out, exists := f.perIface[iface]; exists {
					return []byte(out), nil
				}
				return nil, fmt.Errorf("unexpected netstat interface: %v", arg)
			}
		}
		return nil, fmt.Errorf("unexpected netstat args: %v", arg)
	case "ifconfig":
		if slices.Equal(arg, []string{"-l"}) {
			return []byte(f.ifconfigList), nil
		}
		return nil, fmt.Errorf("unexpected ifconfig args: %v", arg)
	default:
		return nil, fmt.Errorf("unexpected command: %s %v", name, arg)
	}
}

func useFakeNetstat(t *testing.T, fake fakeNetstatInvoke) {
	t.Helper()
	old := invoke
	invoke = fake
	t.Cleanup(func() { invoke = old })
}

func TestIOCountersWithContextTruncatedPrefixCollision(t *testing.T) {
	const header = "Name  Mtu   Network       Address            Ipkts Ierrs     Ibytes    Opkts Oerrs     Obytes  Coll Drop\n"
	// utun80 appears before utun8 in `netstat -ibdnW`, both truncated to "utun8".
	netstatAll := header +
		"lo0   16384 <Link#1>                           100     0       1000      100     0       1000     0   0\n" +
		"utun8 1500  <Link#80>                          800     0       8000      800     0       8000     0   0\n" +
		"utun8 1500  <Link#8>                            80     0        800       80     0        800     0   0\n" +
		"en0   1500  <Link#4>    a8:66:7f:dd:ee:ff      400     0       4000      400     0       4000     0   0\n"

	perIface := map[string]string{
		"utun8":  header + "utun8 1500  <Link#8>                            80     0        800       80     0        800     0   0\n",
		"utun80": header + "utun8 1500  <Link#80>                          800     0       8000      800     0       8000     0   0\n",
	}

	t.Run("exact prefix before non-truncated interface does not panic", func(t *testing.T) {
		useFakeNetstat(t, fakeNetstatInvoke{
			netstatAll:   netstatAll,
			ifconfigList: "lo0 utun8 en0 utun80\n",
			perIface:     perIface,
		})

		stats, err := IOCountersWithContext(t.Context(), true)
		assert.NoError(t, err)
		assert.Len(t, stats, 4)
		assert.Equal(t, "lo0", stats[0].Name)
		assert.Equal(t, uint64(1000), stats[0].BytesRecv)
		assert.Equal(t, "utun8", stats[1].Name)
		assert.Equal(t, uint64(800), stats[1].BytesRecv)
		assert.Equal(t, "en0", stats[2].Name)
		assert.Equal(t, uint64(4000), stats[2].BytesRecv)
		assert.Equal(t, "utun80", stats[3].Name)
		assert.Equal(t, uint64(8000), stats[3].BytesRecv)
	})

	t.Run("truncated interface before non-truncated interface is not overwritten", func(t *testing.T) {
		useFakeNetstat(t, fakeNetstatInvoke{
			netstatAll:   netstatAll,
			ifconfigList: "lo0 utun8 utun80 en0\n",
			perIface:     perIface,
		})

		stats, err := IOCountersWithContext(t.Context(), true)
		assert.NoError(t, err)
		assert.Len(t, stats, 4)
		assert.Equal(t, "lo0", stats[0].Name)
		assert.Equal(t, uint64(1000), stats[0].BytesRecv)
		assert.Equal(t, "utun8", stats[1].Name)
		assert.Equal(t, uint64(800), stats[1].BytesRecv)
		assert.Equal(t, "utun80", stats[2].Name)
		assert.Equal(t, uint64(8000), stats[2].BytesRecv)
		assert.Equal(t, "en0", stats[3].Name)
		assert.Equal(t, uint64(4000), stats[3].BytesRecv)

		all, err := IOCountersWithContext(t.Context(), false)
		assert.NoError(t, err)
		assert.Len(t, all, 1)
		assert.Equal(t, "all", all[0].Name)
		assert.Equal(t, uint64(13800), all[0].BytesRecv)
		assert.Equal(t, uint64(1380), all[0].PacketsRecv)
	})
}

func TestIOCountersWithContextTruncatedRemovedInterfaces(t *testing.T) {
	const header = "Name  Mtu   Network       Address            Ipkts Ierrs     Ibytes    Opkts Oerrs     Obytes  Coll Drop\n"
	// gif0 disappears before `ifconfig -l`; utun81 disappears before `netstat -ibdnWIutun81`.
	netstatAll := header +
		"lo0   16384 <Link#1>                           100     0       1000      100     0       1000     0   0\n" +
		"gif0* 1280  <Link#2>                             0     0          0        0     0          0     0   0\n" +
		"utun8 1500  <Link#80>                          800     0       8000      800     0       8000     0   0\n" +
		"utun8 1500  <Link#81>                          810     0       8100      810     0       8100     0   0\n"

	useFakeNetstat(t, fakeNetstatInvoke{
		netstatAll:   netstatAll,
		ifconfigList: "lo0 utun80 utun81\n",
		perIface: map[string]string{
			"utun80": header + "utun8 1500  <Link#80>                          800     0       8000      800     0       8000     0   0\n",
			"utun81": header,
		},
	})

	stats, err := IOCountersWithContext(t.Context(), true)
	assert.NoError(t, err)
	assert.Len(t, stats, 2)
	assert.Equal(t, "lo0", stats[0].Name)
	assert.Equal(t, uint64(1000), stats[0].BytesRecv)
	assert.Equal(t, "utun80", stats[1].Name)
	assert.Equal(t, uint64(8000), stats[1].BytesRecv)
}

func TestIOCountersWithContextNotTruncated(t *testing.T) {
	useFakeNetstat(t, fakeNetstatInvoke{
		netstatAll: netstatNotTruncated,
	})

	stats, err := IOCountersWithContext(t.Context(), true)
	assert.NoError(t, err)
	assert.Len(t, stats, 4)
	assert.Equal(t, "lo0", stats[0].Name)
	assert.Equal(t, "gif0", stats[1].Name)
	assert.Equal(t, "stf0", stats[2].Name)
	assert.Equal(t, "en0", stats[3].Name)
}
