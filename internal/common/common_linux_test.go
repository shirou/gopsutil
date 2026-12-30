// SPDX-License-Identifier: BSD-3-Clause
//go:build linux

package common

import (
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// In an LXC guest LXCFS replaces /proc/uptime with the uptime of the container,
// but btime in /proc/stat is still the boot time of the host.
func TestBootTimeInLXCGuest(t *testing.T) {
	cachedVirtMutex.Lock()
	savedVirtMap := cachedVirtMap
	cachedVirtMap = map[string]string{"system": "lxc", "role": "guest"}
	cachedVirtMutex.Unlock()
	t.Cleanup(func() {
		cachedVirtMutex.Lock()
		cachedVirtMap = savedVirtMap
		cachedVirtMutex.Unlock()
		cachedBootTime = 0
		cachedStatBootTime = 0
	})

	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "stat"), []byte("cpu  0 0 0 0\nbtime 1000\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "uptime"), []byte("60.00 60.00\n"), 0o600))
	t.Setenv("HOST_PROC", dir)

	synctest.Test(t, func(t *testing.T) {
		containerStart := uint64(time.Now().Unix() - 60)
		// The two boot times must not share a cache.
		for _, enableCache := range []bool{false, true, true} {
			got, err := BootTimeWithContext(t.Context(), enableCache)
			require.NoError(t, err)
			assert.Equal(t, containerStart, got)

			got, err = StatBootTimeWithContext(t.Context(), enableCache)
			require.NoError(t, err)
			assert.Equal(t, uint64(1000), got)
		}
	})
}
