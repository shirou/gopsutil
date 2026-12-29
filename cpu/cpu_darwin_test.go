// SPDX-License-Identifier: BSD-3-Clause
//go:build darwin

package cpu

import (
	"context"
	"os"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shirou/gopsutil/v4/internal/common/machtest"
)

func TestTimesWithContextCanceled(t *testing.T) {
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	expired, stop := context.WithTimeout(t.Context(), 0)
	defer stop()

	for _, percpu := range []bool{false, true} {
		times, err := TimesWithContext(canceled, percpu)
		require.ErrorIs(t, err, context.Canceled)
		assert.Nil(t, times)

		times, err = TimesWithContext(expired, percpu)
		require.ErrorIs(t, err, context.DeadlineExceeded)
		assert.Nil(t, times)
	}
}

func TestTimesReleasesMachPorts(t *testing.T) {
	machtest.AssertStableRefs(t, func() {
		_, err := Times(false)
		require.NoError(t, err)
		_, err = Times(true)
		require.NoError(t, err)
	})
}

func TestInfo_AppleSilicon(t *testing.T) {
	if runtime.GOARCH != "arm64" {
		t.Skip("wrong cpu type")
	}

	v, err := Info()
	require.NoErrorf(t, err, "cpu info should be implemented on darwin systems")

	for _, vv := range v {
		assert.NotEmptyf(t, vv.ModelName, "could not get CPU info: %v", vv)
		if vv.Mhz <= 0 && os.Getenv("CI") != "true" {
			t.Errorf("could not get frequency of: %s", vv.ModelName)
		}
		assert.LessOrEqualf(t, vv.Mhz, float64(6000), "cpu frequency is absurdly high value: %f MHz", vv.Mhz)
	}
}
