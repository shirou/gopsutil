// SPDX-License-Identifier: BSD-3-Clause
//go:build windows

package net

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNewIOCountersStatFromIfRow2(t *testing.T) {
	row := mibIfRow2{
		InOctets:      1000,
		InUcastPkts:   10,
		InNUcastPkts:  3, // multicast and broadcast
		InDiscards:    4,
		InErrors:      5,
		OutOctets:     2000,
		OutUcastPkts:  20,
		OutNUcastPkts: 6, // multicast and broadcast
		OutDiscards:   7,
		OutErrors:     8,
	}
	want := IOCountersStat{
		Name:        "Ethernet",
		BytesSent:   2000,
		BytesRecv:   1000,
		PacketsSent: 26,
		PacketsRecv: 13,
		Errin:       5,
		Errout:      8,
		Dropin:      4,
		Dropout:     7,
	}
	assert.Equal(t, want, newIOCountersStatFromIfRow2("Ethernet", &row))
}
