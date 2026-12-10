package jobs

import (
	"context"
	"errors"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExecuteRecoversStringPanic(t *testing.T) {
	w := NewWorker(1)
	defer func() { _ = w.Shutdown(context.Background()) }()

	err := w.execute(func(context.Context) error {
		panic("boom")
	})

	require.Error(t, err)
	require.Contains(t, err.Error(), "panic: boom")
}

func TestExecutePreservesErrorPanic(t *testing.T) {
	w := NewWorker(1)
	defer func() { _ = w.Shutdown(context.Background()) }()

	sentinel := errors.New("kaboom")
	err := w.execute(func(context.Context) error {
		panic(sentinel)
	})

	require.ErrorIs(t, err, sentinel)
}

func TestExecuteReturnsJobError(t *testing.T) {
	w := NewWorker(1)
	defer func() { _ = w.Shutdown(context.Background()) }()

	sentinel := errors.New("job failed")
	err := w.execute(func(context.Context) error {
		return sentinel
	})

	require.ErrorIs(t, err, sentinel)
}

func TestEnqueueAsyncSurvivesPanicAndTracksFailure(t *testing.T) {
	w := NewWorker(1)
	defer func() { _ = w.Shutdown(context.Background()) }()

	started := make(chan struct{})
	w.EnqueueAsync(func(context.Context) error {
		close(started)
		panic("async boom")
	})

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("async job did not start")
	}

	require.Eventually(t, func() bool {
		stats := w.GetStats()
		return stats.FailedJobs == 1 && stats.CompletedJobs == 0
	}, 2*time.Second, 10*time.Millisecond)
}

func TestScheduledJobSurvivesPanic(t *testing.T) {
	w := NewWorker(1)
	defer func() { _ = w.Shutdown(context.Background()) }()

	started := make(chan struct{})
	w.ScheduleEveryImmediate("test", time.Hour, func(context.Context) error {
		close(started)
		panic("scheduled boom")
	})

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("scheduled job did not run")
	}

	require.Eventually(t, func() bool {
		stats := w.GetStats()
		return stats.FailedJobs == 1 && stats.CompletedJobs == 0
	}, 2*time.Second, 10*time.Millisecond)
}

func TestShutdownWaitsForRunningJobsWithinTimeout(t *testing.T) {
	w := NewWorker(1)

	finished := make(chan struct{})
	w.EnqueueAsync(func(context.Context) error {
		time.Sleep(50 * time.Millisecond)
		close(finished)
		return nil
	})
	time.Sleep(10 * time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	require.NoError(t, w.Shutdown(ctx))

	select {
	case <-finished:
	default:
		t.Fatal("running job did not finish before Shutdown returned")
	}
}

func TestShutdownCancelsJobsAfterTimeout(t *testing.T) {
	w := NewWorker(1)

	cancelled := make(chan struct{})
	started := make(chan struct{})
	w.EnqueueAsync(func(ctx context.Context) error {
		close(started)
		<-ctx.Done()
		close(cancelled)
		return ctx.Err()
	})
	<-started

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	err := w.Shutdown(ctx)

	require.ErrorIs(t, err, context.DeadlineExceeded)
	select {
	case <-cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("job context was not cancelled after the shutdown timeout")
	}
}

func TestShutdownStopsScheduledRuns(t *testing.T) {
	w := NewWorker(1)

	var runs atomic.Int32
	w.ScheduleEvery("test", 5*time.Millisecond, func(context.Context) error {
		runs.Add(1)
		return nil
	})
	require.Eventually(t, func() bool { return runs.Load() >= 2 }, 2*time.Second, 5*time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	require.NoError(t, w.Shutdown(ctx))

	stopped := runs.Load()
	time.Sleep(30 * time.Millisecond)
	assert.Equal(t, stopped, runs.Load())
}

func TestScheduleEveryImmediateJitterRunsAfterDelayAndRepeats(t *testing.T) {
	w := NewWorker(1)
	defer func() { _ = w.Shutdown(context.Background()) }()

	var runs atomic.Int32
	w.ScheduleEveryImmediateJitter("test", 20*time.Millisecond, 100*time.Millisecond, func(context.Context) error {
		runs.Add(1)
		return nil
	})

	require.Eventually(t, func() bool { return runs.Load() >= 2 }, 2*time.Second, 10*time.Millisecond)
}

func TestScheduleEveryImmediateJitterAbandonsPendingRunOnShutdown(t *testing.T) {
	w := NewWorker(1)

	var runs atomic.Int32
	// The random first-run delay lives in [0, 1h), so it is virtually certain
	// to still be pending when shutdown begins.
	w.ScheduleEveryImmediateJitter("test", time.Hour, time.Hour, func(context.Context) error {
		runs.Add(1)
		return nil
	})

	time.Sleep(200 * time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	require.NoError(t, w.Shutdown(ctx))

	assert.Zero(t, runs.Load(), "jittered first run must not execute after shutdown")
}

// TestWorkerStatsSeparateSuccessAndFailure asserts the documented semantics:
// CompletedJobs counts successes, FailedJobs counts errors/panics.
func TestWorkerStatsSeparateSuccessAndFailure(t *testing.T) {
	w := NewWorker(1)
	defer func() { _ = w.Shutdown(context.Background()) }()

	done := make(chan struct{})
	w.EnqueueAsync(func(context.Context) error {
		close(done)
		return nil
	})
	<-done
	require.Eventually(t, func() bool {
		stats := w.GetStats()
		return stats.CompletedJobs == 1 && stats.FailedJobs == 0
	}, 2*time.Second, 10*time.Millisecond)

	started := make(chan struct{})
	w.EnqueueAsync(func(context.Context) error {
		close(started)
		return errors.New("boom")
	})
	<-started
	require.Eventually(t, func() bool {
		stats := w.GetStats()
		return stats.CompletedJobs == 1 && stats.FailedJobs == 1
	}, 2*time.Second, 10*time.Millisecond)
}

// TestExecuteTimesOutBlockedJob covers task 4.2: a job still running at the
// deadline is cancelled through its context and reported as a timeout.
func TestExecuteTimesOutBlockedJob(t *testing.T) {
	w := NewWorker(0)
	defer func() { _ = w.Shutdown(context.Background()) }()
	w.SetJobTimeout(20 * time.Millisecond)

	start := time.Now()
	err := w.execute(func(ctx context.Context) error {
		<-ctx.Done()
		return nil
	})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "timed out")
	assert.Less(t, time.Since(start), 2*time.Second)
}

func TestExecuteTimeoutKeepsJobError(t *testing.T) {
	w := NewWorker(0)
	defer func() { _ = w.Shutdown(context.Background()) }()
	w.SetJobTimeout(10 * time.Millisecond)

	sentinel := errors.New("job failed")
	err := w.execute(func(ctx context.Context) error {
		<-ctx.Done()
		return sentinel
	})

	require.ErrorIs(t, err, sentinel)
}

// TestEnqueueAsyncDropsWhenQueueFull covers task 4.3: once every async consumer
// is busy and the buffer holds one job, further enqueues are dropped instead of
// spawning more goroutines.
func TestEnqueueAsyncDropsWhenQueueFull(t *testing.T) {
	w := NewWorker(1, WithAsyncQueueSize(1))
	defer func() { _ = w.Shutdown(context.Background()) }()

	started := make(chan struct{}, 10)
	release := make(chan struct{})
	for i := 0; i < 10; i++ {
		w.EnqueueAsync(func(context.Context) error {
			started <- struct{}{}
			<-release
			return nil
		})
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("async consumer did not start the blocking job")
		}
	}

	// All consumers are busy and the buffer is empty; one job fits, the next
	// is dropped.
	var ran atomic.Int32
	w.EnqueueAsync(func(context.Context) error { ran.Add(1); return nil })
	w.EnqueueAsync(func(context.Context) error { ran.Add(1); return nil })

	close(release)
	require.NoError(t, w.Shutdown(context.Background()))

	assert.Equal(t, int32(1), ran.Load(), "the buffered job runs and the dropped job never does")
}

func TestEnqueueAsyncBoundsGoroutines(t *testing.T) {
	w := NewWorker(1, WithAsyncQueueSize(50))
	defer func() { _ = w.Shutdown(context.Background()) }()

	base := runtime.NumGoroutine()
	for i := 0; i < 10000; i++ {
		w.EnqueueAsync(func(context.Context) error { return nil })
	}

	require.LessOrEqual(t, runtime.NumGoroutine(), base+50,
		"a burst of enqueues must not spawn one goroutine per job")
}
