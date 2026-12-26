// SPDX-License-Identifier: BSD-3-Clause
//go:build freebsd || linux || darwin || aix

package disk

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUsageLiteralBackslash(t *testing.T) {
	path, err := os.MkdirTemp(t.TempDir(), `disk\040name`)
	require.NoError(t, err)

	usage, err := Usage(path)
	require.NoError(t, err)
	assert.Equal(t, path, usage.Path)
}
