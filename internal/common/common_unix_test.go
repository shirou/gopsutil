// SPDX-License-Identifier: BSD-3-Clause
//go:build linux || freebsd || darwin || openbsd

package common

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubLsofInvoker struct {
	fn func(ctx context.Context, name string, arg ...string) ([]byte, error)
}

func (s stubLsofInvoker) Command(name string, arg ...string) ([]byte, error) {
	return s.fn(context.Background(), name, arg...)
}

func (s stubLsofInvoker) CommandWithContext(ctx context.Context, name string, arg ...string) ([]byte, error) {
	return s.fn(ctx, name, arg...)
}

func TestCallLsofWithContext(t *testing.T) {
	_, exit1Err := Invoke{}.CommandWithContext(t.Context(), "sh", "-c", "exit 1")
	var ee *exec.ExitError
	require.ErrorAs(t, exit1Err, &ee)
	require.Equal(t, 1, ee.ExitCode())

	_, exit2Err := Invoke{}.CommandWithContext(t.Context(), "sh", "-c", "exit 2")
	require.ErrorAs(t, exit2Err, &ee)
	require.Equal(t, 2, ee.ExitCode())

	t.Run("success parses rows after header", func(t *testing.T) {
		inv := stubLsofInvoker{
			fn: func(_ context.Context, _ string, _ ...string) ([]byte, error) {
				return []byte("COMMAND PID USER FD\nproc1 10 root 3u\n\nproc2 20 root 4u\n"), nil
			},
		}
		got, err := CallLsofWithContext(t.Context(), inv, 0, "-i", "tcp")
		require.NoError(t, err)
		assert.Equal(t, []string{"proc1 10 root 3u", "proc2 20 root 4u"}, got)
	})

	t.Run("exit status 1 with empty output returns empty slice", func(t *testing.T) {
		inv := stubLsofInvoker{
			fn: func(_ context.Context, _ string, _ ...string) ([]byte, error) {
				return nil, exit1Err
			},
		}
		got, err := CallLsofWithContext(t.Context(), inv, 1234, "-i", "tcp")
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("exit status 1 with partial output returns parsed rows", func(t *testing.T) {
		inv := stubLsofInvoker{
			fn: func(_ context.Context, _ string, _ ...string) ([]byte, error) {
				return []byte("lsof: WARNING: can't stat()\nCOMMAND PID USER FD\nproc1 10 root 3u\n"), exit1Err
			},
		}
		got, err := CallLsofWithContext(t.Context(), inv, 0, "-i", "tcp")
		require.NoError(t, err)
		assert.Equal(t, []string{"COMMAND PID USER FD", "proc1 10 root 3u"}, got)
	})

	t.Run("missing binary error is propagated", func(t *testing.T) {
		inv := stubLsofInvoker{
			fn: func(_ context.Context, _ string, _ ...string) ([]byte, error) {
				return nil, exec.ErrNotFound
			},
		}
		got, err := CallLsofWithContext(t.Context(), inv, 0)
		require.ErrorIs(t, err, exec.ErrNotFound)
		assert.Empty(t, got)
	})

	t.Run("non-exit error is propagated", func(t *testing.T) {
		inv := stubLsofInvoker{
			fn: func(_ context.Context, _ string, _ ...string) ([]byte, error) {
				return nil, os.ErrPermission
			},
		}
		got, err := CallLsofWithContext(t.Context(), inv, 0)
		require.ErrorIs(t, err, os.ErrPermission)
		assert.Empty(t, got)
	})

	t.Run("exit status other than 1 is propagated", func(t *testing.T) {
		inv := stubLsofInvoker{
			fn: func(_ context.Context, _ string, _ ...string) ([]byte, error) {
				return []byte("lsof: fatal error\nextra line\n"), exit2Err
			},
		}
		got, err := CallLsofWithContext(t.Context(), inv, 0)
		require.ErrorIs(t, err, exit2Err)
		assert.Empty(t, got)
	})

	t.Run("canceled context before invocation", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		called := false
		inv := stubLsofInvoker{
			fn: func(ctx context.Context, _ string, _ ...string) ([]byte, error) {
				called = true
				return nil, ctx.Err()
			},
		}
		got, err := CallLsofWithContext(ctx, inv, 0)
		require.ErrorIs(t, err, context.Canceled)
		assert.Empty(t, got)
		assert.False(t, called)
	})

	t.Run("canceled context with real Invoke", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		got, err := CallLsofWithContext(ctx, Invoke{}, 0)
		require.ErrorIs(t, err, context.Canceled)
		assert.Empty(t, got)
	})

	t.Run("context canceled during invocation returns context error", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		inv := stubLsofInvoker{
			fn: func(_ context.Context, _ string, _ ...string) ([]byte, error) {
				cancel()
				return []byte("COMMAND PID USER FD\nproc1 10 root 3u\n"), exit1Err
			},
		}
		got, err := CallLsofWithContext(ctx, inv, 0)
		require.ErrorIs(t, err, context.Canceled)
		assert.Empty(t, got)
	})

	t.Run("deadline exceeded before invocation", func(t *testing.T) {
		ctx, cancel := context.WithDeadline(t.Context(), time.Time{})
		defer cancel()

		got, err := CallLsofWithContext(ctx, Invoke{}, 0)
		require.ErrorIs(t, err, context.DeadlineExceeded)
		assert.Empty(t, got)
	})

	t.Run("custom invoker error is propagated", func(t *testing.T) {
		wantErr := errors.New("boom")
		inv := stubLsofInvoker{
			fn: func(_ context.Context, _ string, _ ...string) ([]byte, error) {
				return nil, wantErr
			},
		}
		got, err := CallLsofWithContext(t.Context(), inv, 0)
		require.ErrorIs(t, err, wantErr)
		assert.Empty(t, got)
	})
}
