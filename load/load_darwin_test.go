// SPDX-License-Identifier: BSD-3-Clause
//go:build darwin

package load

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shirou/gopsutil/v4/internal/common"
)

type psStateInvoker struct{ common.Invoke }

func (psStateInvoker) CommandWithContext(context.Context, string, ...string) ([]byte, error) {
	return []byte("STAT\nR+  \nSs  \nU   \nT   \nZ   \nR   \n"), nil
}

func TestMiscWithContextProcessStates(t *testing.T) {
	old := invoke
	invoke = psStateInvoker{}
	t.Cleanup(func() { invoke = old })

	misc, err := MiscWithContext(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 6, misc.ProcsTotal)
	assert.Equal(t, 2, misc.ProcsRunning)
	assert.Equal(t, 1, misc.ProcsBlocked)
}
