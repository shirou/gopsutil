// SPDX-License-Identifier: BSD-3-Clause
//go:build linux

package load

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shirou/gopsutil/v4/common"
)

func TestFileAvgWithContextShortLoadavg(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "loadavg"), []byte("1.00 2.00\n"), 0o600))
	ctx := context.WithValue(t.Context(), common.EnvKey, common.EnvMap{common.HostProcEnvKey: dir})

	_, err := fileAvgWithContext(ctx)
	require.ErrorContains(t, err, filepath.Join(dir, "loadavg")+": expected at least 3 fields, got 2")
}
