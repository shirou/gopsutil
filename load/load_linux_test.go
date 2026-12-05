// SPDX-License-Identifier: BSD-3-Clause
//go:build linux

package load

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shirou/gopsutil/v4/common"
)

func TestParseLoadAvg(t *testing.T) {
	t.Parallel()

	t.Run("valid", func(t *testing.T) {
		t.Parallel()

		stat, err := parseLoadAvg([]string{"1.50", "2.25", "3.00", "1/100", "12345"})
		require.NoError(t, err)
		assert.Equal(t, &AvgStat{Load1: 1.5, Load5: 2.25, Load15: 3}, stat)
	})

	t.Run("fewer than three fields", func(t *testing.T) {
		t.Parallel()

		stat, err := parseLoadAvg([]string{"1.50", "2.25"})
		require.ErrorContains(t, err, "expected at least 3 fields")
		assert.Nil(t, stat)
	})
}

func TestFileAvgWithContextEmptyLoadavg(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "loadavg"), nil, 0o600))
	ctx := context.WithValue(t.Context(), common.EnvKey, common.EnvMap{common.HostProcEnvKey: dir})

	_, err := fileAvgWithContext(ctx)
	require.Error(t, err)
}
