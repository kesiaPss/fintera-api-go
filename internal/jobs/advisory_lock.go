package jobs

import (
	"context"
	"database/sql"
	"time"

	"github.com/sjperalta/fintera-api/pkg/logger"
)

// JobLocker grants exclusive, cluster-wide permission to run a named job.
// Implementations must be cheap to probe: a replica that cannot take the lock
// skips the tick instead of waiting.
type JobLocker interface {
	// TryLock attempts to acquire the lock for name. On success it returns the
	// release function the caller must defer; on failure acquired is false and
	// release is nil. The lock is tied to the returned release's lifetime (or
	// the underlying connection), so a crashed holder releases it when the
	// server drops the connection.
	TryLock(ctx context.Context, name string) (release func(), acquired bool)
}

// AdvisoryLocker serializes named jobs across replicas using PostgreSQL
// session-level advisory locks keyed by hashtextextended(job name).
type AdvisoryLocker struct {
	db *sql.DB
}

// NewAdvisoryLocker creates a locker bound to the given database pool.
func NewAdvisoryLocker(db *sql.DB) *AdvisoryLocker {
	return &AdvisoryLocker{db: db}
}

// lockSeed namespaces job locks: it is the seed argument of
// hashtextextended(job name, seed), so our keyspace cannot collide with other
// hashtextextended-based advisory lock users in the database.
const lockSeed int64 = 0x46494e54 // "FINT"

// TryLock pins one pooled connection, takes pg_try_advisory_lock for the job
// name on it, and returns a release that unlocks and returns the connection.
// Because the lock is session-scoped, it is also released automatically if the
// connection dies (process crash, network drop).
func (l *AdvisoryLocker) TryLock(ctx context.Context, name string) (func(), bool) {
	if l == nil || l.db == nil {
		return func() {}, true
	}
	conn, err := l.db.Conn(ctx)
	if err != nil {
		return nil, false
	}

	var acquired bool
	// #nosec G201 -- the query text is constant; the name is a bound parameter.
	if err := conn.QueryRowContext(ctx,
		"SELECT pg_try_advisory_lock(hashtextextended($1, $2))",
		"fintera:job:"+name, lockSeed).Scan(&acquired); err != nil {
		_ = conn.Close()
		return nil, false
	}
	if !acquired {
		_ = conn.Close()
		return nil, false
	}

	releaseOnce := false
	release := func() {
		if releaseOnce {
			return
		}
		releaseOnce = true
		// Unlock on a bounded context so a stuck shutdown cannot hang here.
		unlockCtx, cancel := context.WithTimeout(context.Background(), unlockTimeout)
		defer cancel()
		var unlocked bool
		if err := conn.QueryRowContext(unlockCtx,
			"SELECT pg_advisory_unlock(hashtextextended($1, $2))",
			"fintera:job:"+name, lockSeed).Scan(&unlocked); err != nil {
			// The connection close below still drops the session lock.
			logger.Warn("jobs: releasing advisory lock failed", "job", name, "error", err)
		}
		_ = conn.Close()
	}
	return release, true
}

// unlockTimeout bounds the final unlock query during shutdown.
const unlockTimeout = 5 * time.Second
