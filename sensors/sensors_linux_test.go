// SPDX-License-Identifier: BSD-3-Clause

package sensors

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTemperaturesMixedHwmonLayouts(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOST_SYS", root)
	for _, sensor := range []struct{ dir, name, input string }{
		{"hwmon0", "nvme", "42000"},
		{"hwmon0/device", "nvme", "41000"}, // Prefer the reading in hwmon0.
		{"hwmon1/device", "coretemp", "38500"},
	} {
		dir := filepath.Join(root, "class", "hwmon", sensor.dir)
		require.NoError(t, os.MkdirAll(dir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "name"), []byte(sensor.name), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "temp1_input"), []byte(sensor.input), 0o600))
	}

	temps, err := TemperaturesWithContext(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []TemperatureStat{
		{SensorKey: "nvme", Temperature: 42},
		{SensorKey: "coretemp", Temperature: 38.5},
	}, temps)

	ex, err := NewExLinux().TemperatureWithContext(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []ExTemperature{{SensorKey: "nvme"}, {SensorKey: "coretemp"}}, ex)
}
