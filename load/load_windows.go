// SPDX-License-Identifier: BSD-3-Clause
//go:build windows

package load

import (
	"context"
	"errors"
	"math"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/internal/common"
)

// queueCounter is the Windows processor-queue sample source.
// Win32PerformanceCounter.GetValue satisfies it.
type queueCounter interface {
	GetValue() (float64, error)
}

// winLoadSampler keeps a process-lifetime EMA of the processor queue.
// The sampler context is not the caller's context: AvgWithContext is used
// from request handlers, and canceling that request must not freeze later
// load averages at the last sample.
type winLoadSampler struct {
	mu    sync.RWMutex
	once  sync.Once
	life  context.Context
	stop  context.CancelFunc
	every time.Duration
	open  func() (queueCounter, error)

	err                  error
	load1, load5, load15 float64
}

func newWinLoadSampler() *winLoadSampler {
	life, stop := context.WithCancel(context.Background())
	return &winLoadSampler{
		life:  life,
		stop:  stop,
		every: 5 * time.Second,
		open: func() (queueCounter, error) {
			return common.ProcessorQueueLengthCounter()
		},
	}
}

var windowsLoad = newWinLoadSampler()

func (s *winLoadSampler) avg(ctx context.Context) (*AvgStat, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.once.Do(func() {
		go s.loop(s.life)
	})
	s.mu.RLock()
	defer s.mu.RUnlock()
	return &AvgStat{
		Load1:  s.load1,
		Load5:  s.load5,
		Load15: s.load15,
	}, s.err
}

func (s *winLoadSampler) loop(ctx context.Context) {
	counter, err := s.open()
	if err != nil || counter == nil {
		if err == nil {
			err = errors.New("processor queue length counter unavailable")
		}
		s.mu.Lock()
		s.err = err
		s.mu.Unlock()
		return
	}

	every := s.every
	if every <= 0 {
		every = 5 * time.Second
	}
	ticker := time.NewTicker(every)
	defer ticker.Stop()

	s.sample(counter, every)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.sample(counter, every)
		}
	}
}

func (s *winLoadSampler) sample(counter queueCounter, every time.Duration) {
	current, err := counter.GetValue()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.err = err
	if err != nil {
		return
	}
	factor1 := 1 / math.Exp(every.Seconds()/time.Minute.Seconds())
	factor5 := 1 / math.Exp(every.Seconds()/(5*time.Minute).Seconds())
	factor15 := 1 / math.Exp(every.Seconds()/(15*time.Minute).Seconds())
	s.load1 = s.load1*factor1 + current*(1-factor1)
	s.load5 = s.load5*factor5 + current*(1-factor5)
	s.load15 = s.load15*factor15 + current*(1-factor15)
}

// Avg for Windows may return 0 values for the first few 5 second intervals.
func Avg() (*AvgStat, error) {
	return AvgWithContext(context.Background())
}

func AvgWithContext(ctx context.Context) (*AvgStat, error) {
	return windowsLoad.avg(ctx)
}

func Misc() (*MiscStat, error) {
	return MiscWithContext(context.Background())
}

func MiscWithContext(_ context.Context) (*MiscStat, error) {
	return &MiscStat{}, common.ErrNotImplementedError
}
