// SPDX-License-Identifier: BSD-3-Clause
//go:build linux

package net

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shirou/gopsutil/v4/common"
)

func protoCountersFromSnmp(t *testing.T, content string, protocols []string) ([]ProtoCountersStat, error) {
	t.Helper()
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "net"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "net", "snmp"), []byte(content), 0o600))
	ctx := context.WithValue(context.Background(), common.EnvKey, common.EnvMap{common.HostProcEnvKey: root})
	return ProtoCountersWithContext(ctx, protocols)
}

func TestProtoCountersMalformedSnmp(t *testing.T) {
	cases := []struct {
		name    string
		content string
	}{
		{"header without data line", "Udp: InDatagrams NoPorts\n"},
		{"short data line", "Udp: InDatagrams NoPorts\nUd\n"},
		{"data line of another protocol", "Udp: InDatagrams NoPorts\nTcp: 1 2\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var err error
			assert.NotPanics(t, func() {
				_, err = protoCountersFromSnmp(t, tc.content, []string{"udp"})
			})
			assert.Error(t, err)
		})
	}
}

func TestProtoCountersSnmp(t *testing.T) {
	content := "Ip: Forwarding DefaultTTL\nIp: 1 64\nUdp: InDatagrams NoPorts\nUdp: 10 2\n"
	stats, err := protoCountersFromSnmp(t, content, []string{"udp"})
	require.NoError(t, err)
	require.Len(t, stats, 1)
	assert.Equal(t, "udp", stats[0].Protocol)
	assert.Equal(t, map[string]int64{"InDatagrams": 10, "NoPorts": 2}, stats[0].Stats)
}
