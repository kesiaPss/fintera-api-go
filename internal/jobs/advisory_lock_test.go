package jobs

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib" // database/sql driver for postgres URLs
	"github.com/stretchr/testify/require"
)

// openLiveDB skips unless DATABASE_URL points at a reachable test database,
// following the skip-when-unset pattern of the live repository tests.
func openLiveDB(t *testing.T) *sql.DB {
	t.Helper()
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		t.Skip("DATABASE_URL not set; skipping live advisory-lock job test")
	}
	db, err := sql.Open("pgx", databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, db.PingContext(ctx))
	return db
}

func TestAdvisoryLocker_ExcludesConcurrentHolders(t *testing.T) {
	// Two pools model two replicas.
	dbA := openLiveDB(t)
	dbB := openLiveDB(t)
	lockerA := NewAdvisoryLocker(dbA)
	lockerB := NewAdvisoryLocker(dbB)

	name := "test:lock_exclusion"
	release, acquired := lockerA.TryLock(context.Background(), name)
	require.True(t, acquired, "first holder must acquire the lock")
	require.NotNil(t, release)

	_, acquired = lockerB.TryLock(context.Background(), name)
	require.False(t, acquired, "second replica must not acquire the same job lock")

	release()

	// Releasing lets the next contender in.
	release2, acquired := lockerB.TryLock(context.Background(), name) //nolint:revive // intentional shadow to scope the second release
	require.True(t, acquired, "lock must be acquirable after release")
	release2()

	// Double release is safe.
	release()
}

func TestAdvisoryLocker_DifferentNamesDoNotCollide(t *testing.T) {
	dbA := openLiveDB(t)
	dbB := openLiveDB(t)

	releaseA, okA := NewAdvisoryLocker(dbA).TryLock(context.Background(), "test:job_one")
	require.True(t, okA)
	defer releaseA()

	releaseB, okB := NewAdvisoryLocker(dbB).TryLock(context.Background(), "test:job_two")
	require.True(t, okB, "different job names must use different locks")
	defer releaseB()
}

// TestAdvisoryLocker_CrashReleasesLock covers the "lock holder crashes"
// scenario: the advisory lock is session-scoped, so terminating the holder's
// backend releases it and another replica can take over.
func TestAdvisoryLocker_CrashReleasesLock(t *testing.T) {
	base := os.Getenv("DATABASE_URL")
	if base == "" {
		t.Skip("DATABASE_URL not set; skipping live advisory-lock crash test")
	}
	appName := fmt.Sprintf("fintera-lock-holder-%d", time.Now().UnixNano())
	sep := "?"
	if strings.Contains(base, "?") {
		sep = "&"
	}
	holderURL := base + sep + "application_name=" + appName

	holder, err := sql.Open("pgx", holderURL)
	require.NoError(t, err)
	defer func() { _ = holder.Close() }()
	holderLocker := NewAdvisoryLocker(holder)

	watcher := openLiveDB(t)
	watcherLocker := NewAdvisoryLocker(watcher)

	name := "test:crash_release"
	release, acquired := holderLocker.TryLock(context.Background(), name)
	require.True(t, acquired)
	defer release()

	// Another replica cannot take it while the holder is alive.
	_, acquired = watcherLocker.TryLock(context.Background(), name)
	require.False(t, acquired)

	// Simulate the holder crashing: its session is terminated by the server.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var terminated bool
	require.NoError(t, watcher.QueryRowContext(ctx,
		"SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE application_name = $1", appName,
	).Scan(&terminated))
	require.True(t, terminated, "the holder backend must exist and be terminated")

	// The lock is gone with the session; the server releases it slightly after
	// pg_terminate_backend returns, so poll briefly for the takeover.
	var releaseWatch func()
	var acquiredLock bool
	deadline := time.Now().Add(5 * time.Second)
	for {
		releaseWatch, acquiredLock = watcherLocker.TryLock(context.Background(), name)
		if acquiredLock || time.Now().After(deadline) {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	require.True(t, acquiredLock, "a crashed holder's lock must be released by the server")
	releaseWatch()
}

// TestWorker_ScheduledTickRunsOnOneReplica covers the "two replicas tick at
// the same time" scenario.
func TestWorker_ScheduledTickRunsOnOneReplica(t *testing.T) {
	dbA := openLiveDB(t)
	dbB := openLiveDB(t)

	workerA := NewWorker(1)
	defer func() { _ = workerA.Shutdown(context.Background()) }()
	workerA.SetJobLocker(NewAdvisoryLocker(dbA))

	workerB := NewWorker(1)
	defer func() { _ = workerB.Shutdown(context.Background()) }()
	workerB.SetJobLocker(NewAdvisoryLocker(dbB))

	var runsA, runsB atomic.Int32
	entered := make(chan struct{})
	releaseGate := make(chan struct{})

	// Worker A starts the job and blocks inside it; B's tick must skip.
	doneA := make(chan struct{})
	go func() {
		workerA.runScheduledJob("test:single_tick", func(ctx context.Context) error {
			runsA.Add(1)
			close(entered)
			<-releaseGate
			return nil
		})
		close(doneA)
	}()

	<-entered
	workerB.runScheduledJob("test:single_tick", func(ctx context.Context) error {
		runsB.Add(1)
		return nil
	})
	require.Equal(t, int32(0), runsB.Load(), "the replica without the lock must skip the tick")

	close(releaseGate)
	<-doneA
	require.Equal(t, int32(1), runsA.Load())

	// After A finished, B can run the same job on its next tick.
	require.NoError(t, workerB.WithJobLock("test:single_tick", func() error {
		runsB.Add(1)
		return nil
	}))
	require.Equal(t, int32(1), runsB.Load())
}

func TestWorker_LockReleasedOnFailure(t *testing.T) {
	dbA := openLiveDB(t)
	dbB := openLiveDB(t)

	workerA := NewWorker(1)
	defer func() { _ = workerA.Shutdown(context.Background()) }()
	workerA.SetJobLocker(NewAdvisoryLocker(dbA))
	workerB := NewWorker(1)
	defer func() { _ = workerB.Shutdown(context.Background()) }()
	workerB.SetJobLocker(NewAdvisoryLocker(dbB))

	// A fails while holding the lock.
	boom := errorBoom("job failed")
	err := workerA.WithJobLock("test:release_on_error", func() error { return boom })
	require.ErrorIs(t, err, boom)

	// B can acquire immediately afterwards.
	ran := false
	require.NoError(t, workerB.WithJobLock("test:release_on_error", func() error {
		ran = true
		return nil
	}))
	require.True(t, ran, "the lock must be released when the job returns an error")
}

type errorBoom string

func (e errorBoom) Error() string { return string(e) }
