package jobs

import (
	"context"
	"fmt"
	"math/rand"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rollbar/rollbar-go"

	"github.com/sjperalta/fintera-api/pkg/logger"
)

// defaultJobTimeout bounds a single job when no timeout is configured.
const defaultJobTimeout = 15 * time.Minute

// Job represents a background task
type Job func(ctx context.Context) error

// Worker manages background jobs and scheduled tasks
type Worker struct {
	ctx           context.Context
	cancel        context.CancelFunc
	stopCtx       context.Context
	stopScheduler context.CancelFunc
	wg            sync.WaitGroup
	queue         chan Job
	// asyncQueue bounds the fire-and-forget backlog: a burst larger than its
	// buffer is dropped with a warning instead of spawning goroutines.
	asyncQueue     chan Job
	asyncQueueSize int
	jobTimeout     atomic.Int64 // time.Duration
	maxConcurrent  int
	stats          WorkerStats
	statsMu        sync.RWMutex
	mu             sync.RWMutex
	closed         bool
	// locker serializes scheduled jobs across replicas. When nil, jobs run on
	// every replica (single-instance and test setups).
	locker JobLocker
}

// WorkerOption customizes a Worker at construction.
type WorkerOption func(*Worker)

// WithAsyncQueueSize bounds the number of fire-and-forget jobs that may wait
// for an async worker. EnqueueAsync drops new jobs once the queue is full.
func WithAsyncQueueSize(size int) WorkerOption {
	return func(w *Worker) {
		if size > 0 {
			w.asyncQueueSize = size
		}
	}
}

// WorkerStats holds statistics about the worker. CompletedJobs counts
// successful jobs; FailedJobs counts jobs that returned an error or panicked.
type WorkerStats struct {
	ActiveJobs    int   `json:"active_jobs"`
	CompletedJobs int64 `json:"completed_jobs"`
	FailedJobs    int64 `json:"failed_jobs"`
	QueueLength   int   `json:"queue_length"`
	MaxConcurrent int   `json:"max_concurrent"`
}

// NewWorker creates a worker with N concurrent processors
func NewWorker(numWorkers int, opts ...WorkerOption) *Worker {
	ctx, cancel := context.WithCancel(context.Background())
	stopCtx, stopScheduler := context.WithCancel(context.Background())
	// Allow 2x workers for async jobs
	asyncLimit := numWorkers * 2
	if asyncLimit < 10 {
		asyncLimit = 10
	}

	w := &Worker{
		ctx:            ctx,
		cancel:         cancel,
		stopCtx:        stopCtx,
		stopScheduler:  stopScheduler,
		queue:          make(chan Job, 100),
		asyncQueueSize: 200,
		maxConcurrent:  asyncLimit,
	}
	for _, opt := range opts {
		opt(w)
	}
	w.asyncQueue = make(chan Job, w.asyncQueueSize)
	w.jobTimeout.Store(int64(defaultJobTimeout))

	// Start worker goroutines
	for i := 0; i < numWorkers; i++ {
		w.wg.Add(1)
		go w.process(i)
	}

	// Async processors drain the bounded fire-and-forget queue.
	for i := 0; i < asyncLimit; i++ {
		w.wg.Add(1)
		go w.processAsync()
	}

	return w
}

// SetJobTimeout bounds each background job's context. A non-positive value
// keeps the default. Set it before serving traffic.
func (w *Worker) SetJobTimeout(timeout time.Duration) {
	if timeout <= 0 {
		timeout = defaultJobTimeout
	}
	w.jobTimeout.Store(int64(timeout))
}

// SetJobLocker wires a locker (e.g. jobs.NewAdvisoryLocker) that makes every
// scheduled tick run on at most one replica. It is a setter to preserve the
// existing constructor used by tests.
func (w *Worker) SetJobLocker(locker JobLocker) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.locker = locker
}

// WithJobLock runs fn while holding the named lock. It returns nil without
// running fn when the lock is held elsewhere, logging the skip. With no locker
// configured it simply runs fn.
func (w *Worker) WithJobLock(name string, fn func() error) error {
	w.mu.RLock()
	locker := w.locker
	w.mu.RUnlock()
	if locker == nil {
		return fn()
	}
	release, acquired := locker.TryLock(w.stopCtx, name)
	if !acquired {
		logger.Info("Scheduled job skipped: another instance holds the lock", "job", name)
		return nil
	}
	defer release()
	return fn()
}

// Enqueue adds a job to be processed by the worker pool
func (w *Worker) Enqueue(job Job) {
	w.mu.RLock()
	if w.closed {
		w.mu.RUnlock()
		return
	}
	select {
	case w.queue <- job:
		w.mu.RUnlock()
	default:
		w.mu.RUnlock()
		logger.Warn("[Worker] Queue full, running job synchronously")
		if err := w.execute(job); err != nil {
			logger.Error(fmt.Sprintf("[Worker] Job error: %v", err))
		}
	}
}

// EnqueueAsync schedules a fire-and-forget job on the bounded async queue. When
// the queue is full the job is dropped with a warning: these jobs are
// best-effort side effects, and blocking the caller or spawning one goroutine
// per job would let a burst exhaust memory.
func (w *Worker) EnqueueAsync(job Job) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	if w.closed {
		return
	}

	select {
	case w.asyncQueue <- job:
	default:
		logger.Warn("[Worker] Async queue full, dropping job")
	}
}

// processAsync drains the bounded fire-and-forget queue.
func (w *Worker) processAsync() {
	defer w.wg.Done()
	for {
		select {
		case <-w.ctx.Done():
			return
		case job, ok := <-w.asyncQueue:
			if !ok {
				return
			}
			w.trackJobStart()
			if err := w.execute(job); err != nil {
				logger.Error(fmt.Sprintf("[Worker] Async job error: %v", err))
				w.trackJobEnd(false)
				continue
			}
			w.trackJobEnd(true)
		}
	}
}

// execute runs a job under the configured deadline and converts panics into
// errors, reporting them to Rollbar. Background goroutines are not covered by
// Gin's recovery middleware, so without this a panicking job would crash the
// whole process. A job that returns nil after its deadline is reported as a
// timeout so the caller counts it as a failure.
func (w *Worker) execute(job Job) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = panicError(r)
			reportToRollbar(err)
		}
	}()

	timeout := time.Duration(w.jobTimeout.Load())
	ctx := w.ctx
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(w.ctx, timeout)
		defer cancel()
	}

	err = job(ctx)
	if err == nil && ctx.Err() == context.DeadlineExceeded {
		return fmt.Errorf("job timed out after %s", timeout)
	}
	return err
}

// process handles jobs from the queue
func (w *Worker) process(workerID int) {
	defer w.wg.Done()
	for job := range w.queue {
		if w.ctx.Err() != nil {
			return
		}
		w.trackJobStart()
		start := time.Now()
		if err := w.execute(job); err != nil {
			logger.Error(fmt.Sprintf("[Worker %d] Job error: %v", workerID, err))
			w.trackJobEnd(false)
		} else {
			logger.Debug(fmt.Sprintf("[Worker %d] Job completed in %v", workerID, time.Since(start)))
			w.trackJobEnd(true)
		}
	}
}

// ScheduleEvery runs a job at fixed intervals. The first run happens after the interval (not at startup).
func (w *Worker) ScheduleEvery(name string, interval time.Duration, job Job) {
	w.wg.Add(1)
	go func() {
		defer w.wg.Done()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			select {
			case <-w.stopCtx.Done():
				return
			case <-ticker.C:
				w.runScheduledJob(name, job)
			}
		}
	}()
}

// ScheduleEveryImmediateJitter runs a job once shortly after startup - after a
// random delay in [0, maxJitter) - then at fixed intervals. Use it instead of
// ScheduleEveryImmediate for heavy jobs so a restart does not fire every job
// in the same second: the delayed first runs spread the startup memory and CPU
// burst and also desynchronize replicas. A delayed first run is abandoned
// (without executing) if the worker is shut down during the jitter window.
func (w *Worker) ScheduleEveryImmediateJitter(name string, interval, maxJitter time.Duration, job Job) {
	if maxJitter <= 0 {
		w.ScheduleEveryImmediate(name, interval, job)
		return
	}

	w.wg.Add(1)
	go func() {
		defer w.wg.Done()

		// Startup jitter is a timing offset to spread job loads, not a
		// security boundary, so the weak PRNG is deliberate.
		delay := time.Duration(rand.Int63n(int64(maxJitter))) // #nosec G404
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-w.stopCtx.Done():
			return
		case <-timer.C:
		}

		w.runScheduledJob(name, job)

		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-w.stopCtx.Done():
				return
			case <-ticker.C:
				w.runScheduledJob(name, job)
			}
		}
	}()
}

// ScheduleEveryImmediate runs a job once at startup, then at fixed intervals. Use this when the process
// may restart (e.g. Railway deploys) so jobs run soon after start instead of waiting for the first interval.
func (w *Worker) ScheduleEveryImmediate(name string, interval time.Duration, job Job) {
	w.wg.Add(1)
	go func() {
		defer w.wg.Done()
		w.runScheduledJob(name, job)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			select {
			case <-w.stopCtx.Done():
				return
			case <-ticker.C:
				w.runScheduledJob(name, job)
			}
		}
	}()
}

func durationMs(start time.Time) float64 {
	return float64(time.Since(start)) / float64(time.Millisecond)
}

func (w *Worker) runScheduledJob(name string, job Job) {
	// One replica runs each tick: WithJobLock skips the run when another
	// instance already holds the advisory lock for this job name.
	err := w.WithJobLock(name, func() error {
		w.trackJobStart()
		start := time.Now()
		if err := w.execute(job); err != nil {
			logger.Error("Scheduled job failed", "job", name, "durationMs", durationMs(start), "error", err)
			w.trackJobEnd(false)
		} else {
			logger.Debug("Scheduled job completed", "job", name, "durationMs", durationMs(start))
			w.trackJobEnd(true)
		}
		return nil
	})
	if err != nil {
		logger.Error("Scheduled job lock failed", "job", name, "error", err)
	}
}

// ScheduleAt runs a job once at a specific time
func (w *Worker) ScheduleAt(at time.Time, job Job) {
	w.wg.Add(1)
	go func() {
		defer w.wg.Done()
		timer := time.NewTimer(time.Until(at))
		defer timer.Stop()

		select {
		case <-w.stopCtx.Done():
			return
		case <-timer.C:
			w.trackJobStart()
			if err := w.execute(job); err != nil {
				logger.Error(fmt.Sprintf("[Scheduler] Scheduled job error: %v", err))
				w.trackJobEnd(false)
			} else {
				w.trackJobEnd(true)
			}
		}
	}()
}

// Shutdown stops scheduling, lets queued and running jobs finish, and waits for
// them until ctx is done. When ctx ends first, running jobs are cancelled and
// ctx.Err() is returned.
func (w *Worker) Shutdown(ctx context.Context) error {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return nil
	}
	w.closed = true
	w.stopScheduler()
	close(w.queue)
	close(w.asyncQueue)
	w.mu.Unlock()

	done := make(chan struct{})
	go func() {
		w.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		w.cancel()
		return nil
	case <-ctx.Done():
		w.cancel()
		return ctx.Err()
	}
}

// Context returns the worker's context for checking cancellation
func (w *Worker) Context() context.Context {
	return w.ctx
}

// GetStats returns the current worker statistics
func (w *Worker) GetStats() WorkerStats {
	w.statsMu.RLock()
	defer w.statsMu.RUnlock()
	stats := w.stats
	stats.QueueLength = len(w.queue)
	stats.MaxConcurrent = w.maxConcurrent
	return stats
}

// panicError normalizes a recover() value into an error. Plain string panics
// (panic("boom")) are the common case, and the SDK only captures a stack trace
// when the reported value implements error.
func panicError(r interface{}) error {
	if err, ok := r.(error); ok {
		return err
	}
	return fmt.Errorf("panic: %v", r)
}

// reportToRollbar sends background job panic reports to Rollbar. It is a no-op
// when no token is configured, so local and test runs never make network calls.
func reportToRollbar(err error) {
	if err == nil || rollbar.Token() == "" {
		return
	}
	rollbar.ErrorWithLevel(rollbar.ERR, err)
}

func (w *Worker) trackJobStart() {
	w.statsMu.Lock()
	defer w.statsMu.Unlock()
	w.stats.ActiveJobs++
}

// trackJobEnd finishes a job, recording whether it succeeded. CompletedJobs
// counts successes only; FailedJobs counts errors and panics.
func (w *Worker) trackJobEnd(success bool) {
	w.statsMu.Lock()
	defer w.statsMu.Unlock()
	w.stats.ActiveJobs--
	if success {
		w.stats.CompletedJobs++
		return
	}
	w.stats.FailedJobs++
}
