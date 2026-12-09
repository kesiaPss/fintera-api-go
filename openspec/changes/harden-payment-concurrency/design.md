## Context

The money paths in `PaymentService` and `ContractService` follow a
read-check-write pattern without a transaction. Contract approval and assignment
already use `runInTx` with `FOR UPDATE`
(`FindByIDWithDetailsForUpdate`, `FindByGUIDWithDetailsForUpdate`,
`contract_repository.go`), so the transaction runner and lock helpers exist and
should be reused.

Known gaps:
- `PaymentService.Approve` loads the payment, checks `MayApprove()`, then calls
  `repo.Update` and writes ledger entries with no lock or transaction.
- `ContractService.Cancel` reads with `FindByIDWithDetails` (no lock), runs the
  FSM check, then performs `UpdateCancellation` and `UpdateStatusByContract` as
  separate writes.
- `CalculateOverdueInterest` calls `BatchUpsertInterest` (which opens its own
  transaction on `r.db`) and then `BatchUpdateInterest` (another transaction).
  The payment status is not re-checked, and `updateContractBalance` is not
  called.
- `scheduleJobs` runs each job on every replica; `Worker` has no coordination.
- `RateLimit` keys on `c.ClientIP()`, and `SetTrustedProxies` is never called,
  so Gin trusts any `X-Forwarded-For`. The sweep runs inside `mu.Lock()` on the
  request path once more than 10,000 entries exist.

## Goals / Non-Goals

**Goals**
- No double ledger credit, no cancelled contract with an approved payment, no
  interest on a settled payment.
- Scheduled jobs run once per tick across replicas.
- Rate-limit identity cannot be spoofed by untrusted peers.

**Non-Goals**
- Changing the FSM transitions or the public API shape.
- Reimplementing batching or the overdue-scan query. That is owned by
  `reduce-memory-spikes` (tasks 1.3, 1.4) and is treated as a prerequisite.
- Multi-instance rate limiting with a shared store. The limiter stays
  process-local and the spec only fixes identity and cleanup.

## Decisions

### D1. Row locks inside `runInTx`, not optimistic version columns
Use the existing `runInTx` + `clause.Locking{Strength: "UPDATE"}` pattern.
Reasoning: the code already uses it for approval and assignment, the critical
sections are short (a few writes), and it avoids a schema change. A version
column would need a migration and retry logic in every caller.

Lock order is always contract first, then payment, so approve, cancel and
accrual cannot deadlock on each other. The payment lock is taken inside the
contract lock where both are needed.

### D2. Transaction-scoped repositories, not extra *gorm.DB parameters
`BatchUpsertInterest` and `BatchUpdateInterest` currently open their own
transactions on `r.db`. Rather than duplicating each write method with a
`*gorm.DB` parameter, the service clones itself with
`WithRepositories(repos)` over the bundle returned by `RunInTx`/`WithTx`,
which already binds every repository to the transaction handle. The writes
become transaction-scoped with no repository API change; the only new
repository methods are the locking reads (`FindByIDForUpdate`,
`LockPendingIDs`, `LockByID`). This matches the established pattern in
`AssignmentService` and `ContractService`.

### D3. Re-check status inside the transaction
Approve and accrual re-read the payment under lock and re-run `MayApprove()` or
the pending check. The check done before the lock is only a fast path.

### D4. Advisory lock per job name, session-scoped on a pinned connection
Use `pg_try_advisory_lock(hashtext('job:' || name))` on a connection obtained
with `sql.DB.Conn(ctx)`, held for the job's duration and released with
`pg_advisory_unlock` in a `defer`. A session lock is used rather than
`pg_try_advisory_xact_lock` because jobs run outside a single transaction and
can be long. If the connection drops, Postgres releases the lock. Skipped ticks
log at Info with the job name.

Trade-off: the pinned connection takes one of the 50 pool slots for the job's
duration. This is acceptable because at most eight jobs run and only one
connection per job is held. Scheduled jobs that do not need the lock (the
analytics refresh, for example) remain unlocked only if explicitly marked; the
default is locked.

### D5. Trusted proxies from configuration, with a safe default
Add `TRUSTED_PROXIES` (comma-separated CIDRs or addresses, optional).
`router.SetTrustedProxies` is called from it, and the same list is passed to
the limiter. When unset, the engine trusts no proxy and the limiter ignores
every forwarding header: the TCP peer is the identity.

For a request whose peer is trusted, the limiter prefers `X-Real-IP` and falls
back to gin's `X-Forwarded-For` resolution. Railway's public edge overwrites
both headers on every forwarded request and recommends `X-Real-IP` for
client-IP rate limiting, but it does not publish a stable proxy CIDR. The
practical configuration for a service reachable only through that edge is
`TRUSTED_PROXIES=0.0.0.0/0,::/0`: external clients still cannot forge the
headers, and per-client limits work. Private networking
(`*.railway.internal`) and TCP proxies bypass the edge and can set their own
headers, so environments where other services can reach the port must use a
known proxy range or leave the variable unset (accepting shared buckets).

**Risk**: without configuration every client behind the proxy shares one
bucket. Deployment must set the variable before rollout; the operations guide
documents the Railway value and the private-network caveat, and the staging
check verifies two clients from different addresses are counted separately.

### D6. Rate-limit sweep on a ticker
Move the sweep out of the request path into a goroutine started by
`RateLimit` that runs every window and removes expired entries under the same
mutex. The per-request path only touches its own entry. The goroutine exits
when the middleware's owner context is cancelled.

### D7. Cancel reuses the locked path for both callers
`ReleaseUnpaidReservations` and the HTTP cancel handler call the same
`Cancel`, which runs in `runInTx` with the locked read. The release job keeps
its per-item error logging so one failure does not stop the batch.

### D8. A cancelled contract cannot accept money again
Cancellation marks pending/submitted payments `cancelled`, but an authenticated
receipt upload previously had no status guard: it could set a cancelled payment
back to `submitted` and approval would then post a ledger credit on a cancelled
contract. Approvals now reject `cancelled`/`closed` contracts (fast path plus a
re-check under the contract lock), and receipt uploads are refused for
cancelled payments and cancelled/closed contracts. This keeps the
"never a cancelled contract with an approved payment" invariant even though the
upload path itself stays outside this change's transaction scope.

## Risks / Trade-offs

- **Lock contention**: approvals for one contract serialize. Acceptable: a
  contract has few payments and the critical section is short.
- **Deadlock**: mitigated by the fixed lock order in D1; tested with concurrent
  approve/cancel/accrual tests.
- **Advisory lock leak**: a stuck connection holds the lock until it closes.
  The shutdown path already closes the pool; the scheduler logs skipped ticks
  so a stuck holder is visible.
- **Double-run window**: if a replica crashes after finishing work but before
  unlocking, the next tick reruns the job. Jobs must already be idempotent
  (interest upsert by payment ID, reservation cancel re-validates state).

## Migration Plan

1. Land D2/D3 and the locked `Approve`, `Reject`, `Undo`, `Cancel` behind their
   existing tests; no config needed.
2. Land the interest-accrual transaction after `reduce-memory-spikes` batching
   is merged.
3. Land the advisory-lock wrapper, enabled per job.
4. Set `TRUSTED_PROXIES` in staging and production, then land the rate-limit
   change. Rollback: unset the variable (returns to peer-only identity), which
   is safe but loses real-client keys.

## Open Questions

- Which CIDR range does Railway put in front of the service? This must be
  confirmed before step 4.
- Should the analytics refresh also take the job lock, or stay unlocked
  because `optimize-analytics-refresh` makes it idempotent?
