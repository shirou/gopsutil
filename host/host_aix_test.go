// SPDX-License-Identifier: BSD-3-Clause
//go:build aix

package host

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeInvoker returns canned outputs per command for testing.
type fakeInvoker struct {
	outputs map[string][]byte
}

func (i fakeInvoker) Command(name string, arg ...string) ([]byte, error) {
	return i.CommandWithContext(context.Background(), name, arg...)
}

func (i fakeInvoker) CommandWithContext(_ context.Context, name string, arg ...string) ([]byte, error) {
	key := name
	if len(arg) > 0 {
		key += " " + strings.Join(arg, " ")
	}
	if out, ok := i.outputs[key]; ok {
		return out, nil
	}
	return nil, fmt.Errorf("unexpected command: %s", key)
}

func setTestInvoker(t *testing.T, outputs map[string][]byte) {
	t.Helper()
	testInvoker = fakeInvoker{outputs: outputs}
	t.Cleanup(func() { testInvoker = nil })
}

// setTestEuid overrides the effective uid for the duration of the test.
func setTestEuid(t *testing.T, euid int) {
	t.Helper()
	geteuid = func() int { return euid }
	t.Cleanup(func() { geteuid = os.Geteuid })
}

func TestBootTimeWithContext(t *testing.T) {
	// This is a wrapper function that delegates to common.BootTimeWithContext
	// Actual implementation testing is done in common_aix_test.go
	bootTime, err := BootTimeWithContext(context.TODO())
	require.NoError(t, err)
	assert.Positive(t, bootTime)
}

func TestUptimeWithContext(t *testing.T) {
	// This is a wrapper function that delegates to common.UptimeWithContext
	// Actual implementation testing is done in common_aix_test.go
	uptime, err := UptimeWithContext(context.TODO())
	require.NoError(t, err)
	assert.Positive(t, uptime)
}

func TestPlatformInformationWithContext(t *testing.T) {
	// e.g. "7.3.0.0", whatever the installed technology level
	platform, family, version, err := PlatformInformationWithContext(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "AIX", platform)
	assert.Equal(t, "AIX", family)
	assert.Regexp(t, `^\d+\.\d+\.0\.0$`, version)
}

// The fix level is not the service pack: SP 7200-05-04-2220 ships
// bos.rte 7.2.5.103.
func TestKernelVersionWithContextNonRoot(t *testing.T) {
	setTestInvoker(t, map[string][]byte{
		"lslpp -Lqc bos.rte": []byte("bos:bos.rte:7.2.5.103: : :C:F:Base Operating System Runtime: : : : : : :0:0:/:2220\n"),
	})
	setTestEuid(t, 1)

	version, err := KernelVersionWithContext(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "7200-05-2220", version)
}

// oslevel -s gives the exact service pack.
func TestKernelVersionWithContextRoot(t *testing.T) {
	setTestInvoker(t, map[string][]byte{
		"oslevel -s": []byte("7200-05-04-2220\n"),
	})
	setTestEuid(t, 0)

	version, err := KernelVersionWithContext(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "7200-05-04-2220", version)
}

// Root falls back to bos.rte when oslevel fails.
func TestKernelVersionWithContextRootFallback(t *testing.T) {
	setTestInvoker(t, map[string][]byte{
		"lslpp -Lqc bos.rte": []byte("bos:bos.rte:7.2.5.103: : :C:F:Base Operating System Runtime: : : : : : :0:0:/:2220\n"),
	})
	setTestEuid(t, 0)

	version, err := KernelVersionWithContext(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "7200-05-2220", version)
}

// An empty build date is omitted.
func TestKernelVersionWithContextNoBuildDate(t *testing.T) {
	setTestInvoker(t, map[string][]byte{
		"lslpp -Lqc bos.rte": []byte("bos:bos.rte:7.2.5.103: : :C:F:Base Operating System Runtime: : : : : : :0:0:/:\n"),
	})
	setTestEuid(t, 1)

	version, err := KernelVersionWithContext(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "7200-05", version)
}

func TestKernelVersionWithContextInvalidOutput(t *testing.T) {
	// Missing fields in the lslpp output should result in an error
	setTestInvoker(t, map[string][]byte{
		"lslpp -Lqc bos.rte": []byte("bos:bos.rte:7.2.5.103\n"),
	})
	setTestEuid(t, 1)

	_, err := KernelVersionWithContext(context.Background())
	require.Error(t, err)
}

func TestKernelVersionWithContextInvalidLevel(t *testing.T) {
	// A non-numeric level should result in an error
	setTestInvoker(t, map[string][]byte{
		"lslpp -Lqc bos.rte": []byte("bos:bos.rte:unknown: : :C:F:Base Operating System Runtime: : : : : : :0:0:/:2220\n"),
	})
	setTestEuid(t, 1)

	_, err := KernelVersionWithContext(context.Background())
	require.Error(t, err)
}
