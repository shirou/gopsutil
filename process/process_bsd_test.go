// SPDX-License-Identifier: BSD-3-Clause
//go:build freebsd || openbsd

package process

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGids(t *testing.T) {
	p, err := NewProcess(int32(os.Getpid()))
	require.NoError(t, err)

	gids, err := p.Gids()
	require.NoError(t, err)

	// real, effective, saved; the saved id of a plain test process is its effective id
	egid := uint32(os.Getegid())
	assert.Equal(t, []uint32{uint32(os.Getgid()), egid, egid}, gids)
}
