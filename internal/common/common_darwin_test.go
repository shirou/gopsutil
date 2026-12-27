// SPDX-License-Identifier: BSD-3-Clause
//go:build darwin

package common_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shirou/gopsutil/v4/internal/common"
	"github.com/shirou/gopsutil/v4/internal/common/machtest"
)

func TestSMCReleasesMachPorts(t *testing.T) {
	smc, err := common.NewSMC()
	if err != nil {
		t.Skipf("SMC unavailable: %v", err)
	}
	require.NoError(t, smc.Close())

	machtest.AssertStableRefs(t, func() {
		smc, err := common.NewSMC()
		require.NoError(t, err)
		require.NoError(t, smc.Close())
	})
}
