// SPDX-License-Identifier: BSD-3-Clause
//go:build linux

package common

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shirou/gopsutil/v4/common"
)

func TestGetOSReleaseQuoting(t *testing.T) {
	cases := []struct {
		name     string
		content  string
		platform string
		version  string
	}{
		{"single quotes", "ID='opensuse-leap'\nVERSION_ID='15.5'\n", "opensuse-leap", "15.5"},
		{"mismatched quotes", "ID='foo\"\nVERSION_ID=1\n", "'foo\"", "1"},
		{"equals in value", "ID=foo\nVERSION_ID=\"1.0=beta\"\n", "foo", "1.0=beta"},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(dir, "os-release"), []byte(tt.content), 0o600))
			ctx := context.WithValue(context.Background(), common.EnvKey, common.EnvMap{common.HostEtcEnvKey: dir})
			platform, version, err := GetOSReleaseWithContext(ctx)
			require.NoError(t, err)
			assert.Equal(t, tt.platform, platform)
			assert.Equal(t, tt.version, version)
		})
	}
}
