// SPDX-License-Identifier: BSD-3-Clause
//go:build windows

package load

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type seqCounter struct {
	mu sync.Mutex
	n  float64
}

func (s *seqCounter) GetValue() (float64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.n += 10
	return s.n, nil
}

func TestAvgWithContextKeepsSamplingAfterCallerCancel(t *testing.T) {
	s := newWinLoadSampler()
	life, stop := context.WithCancel(context.Background())
	s.life = life
	t.Cleanup(stop)
	s.every = 15 * time.Millisecond
	s.open = func() (queueCounter, error) {
		return &seqCounter{}, nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	_, err := s.avg(ctx)
	require.NoError(t, err)

	var before float64
	require.Eventually(t, func() bool {
		got, err := s.avg(context.Background())
		if err != nil || got.Load1 <= 0 {
			return false
		}
		before = got.Load1
		return true
	}, time.Second, 5*time.Millisecond)

	cancel()

	require.Eventually(t, func() bool {
		got, err := s.avg(context.Background())
		return err == nil && got.Load1 > before
	}, time.Second, 5*time.Millisecond)
}

func TestAvgWithContextReturnsCounterError(t *testing.T) {
	s := newWinLoadSampler()
	life, stop := context.WithCancel(context.Background())
	s.life = life
	t.Cleanup(stop)
	s.open = func() (queueCounter, error) {
		return nil, errors.New("pdh add failed")
	}

	require.Eventually(t, func() bool {
		_, err := s.avg(context.Background())
		return err != nil && err.Error() == "pdh add failed"
	}, time.Second, 5*time.Millisecond)
}

func TestAvgWithContextReturnsCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := AvgWithContext(ctx)
	assert.ErrorIs(t, err, context.Canceled)
}
