// SPDX-License-Identifier: BSD-3-Clause
//go:build darwin && arm64

package sensors

import (
	"errors"
	"math"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shirou/gopsutil/v4/internal/common"
)

func TestIsValidTemperature(t *testing.T) {
	assert.True(t, isValidTemperature(-40))
	assert.True(t, isValidTemperature(0))
	assert.True(t, isValidTemperature(83.065))
	assert.False(t, isValidTemperature(-9202.857))
	assert.False(t, isValidTemperature(math.NaN()))
	assert.False(t, isValidTemperature(math.Inf(-1)))
}

func TestTemperaturesDarwinArm64Plausible(t *testing.T) {
	if os.Getenv("CI") != "" {
		t.Skip("Skip CI")
	}
	v, err := SensorsTemperatures()
	if errors.Is(err, common.ErrNotImplementedError) {
		t.Skip("not implemented")
	}
	require.NoError(t, err)
	for _, s := range v {
		assert.GreaterOrEqualf(t, s.Temperature, absoluteZeroCelsius, "sensor %q reports an impossible temperature", s.SensorKey)
	}
}
