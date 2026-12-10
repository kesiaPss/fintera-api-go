## Why

Several money-moving paths read a row, check its state, and then write without
a transaction or row lock. Two admins approving the same payment, a cancel
racing a voucher approval, or the nightly interest job racing a payment can all
interleave. The result can be a double ledger credit, a cancelled contract
with an approved payment, or interest posted to a payment that was just paid.

The scheduled jobs also run in every replica, so the same nightly work can run
twice, and the rate limiter trusts client-supplied forwarding headers, which
makes its per-IP limits easy to bypass. Load-test data is still needed to size
the fixes, but the correctness gaps are visible in the code today.

## What Changes

- Payment approval, rejection and undo run inside a transaction that locks the
  payment row (and its contract) before the state check, so a concurrent second
  request cannot pass the same check.
- Contract cancellation runs in a transaction that locks the contract row and
  re-checks the state under the lock; the HTTP handler and the unpaid-reservation
  release job share this path.
- Overdue interest accrual writes the ledger entries and the payment interest
  amounts in one transaction per batch, re-checks payment status inside that
  transaction, and refreshes `contracts.balance` for every contract it touched.
- Each scheduled job acquires a Postgres advisory lock by job name before it
  runs; a replica that does not get the lock skips that tick. Locks are released
  when the run ends or the connection drops.
- The rate limiter calls `router.SetTrustedProxies` from configuration so
  `ClientIP()` cannot be spoofed by client headers, and its expired-entry sweep
  moves out of the request path onto a periodic cleanup.

**BREAKING**: none for API consumers. Concurrent conflicting requests now
receive the existing conflict or invalid-state response instead of both
succeeding. `TRUSTED_PROXIES` becomes a new optional configuration value.

## Capabilities

### New Capabilities
- `payment-approval-concurrency`: payment approve/reject/undo serialize on the payment row and never double-apply a ledger credit.
- `contract-cancellation-concurrency`: cancellation is atomic and re-validates contract state under a row lock, for both HTTP and scheduled callers.
- `overdue-interest-accrual`: interest accrual is atomic per batch, skips payments that changed status, and keeps the contract balance cache consistent.
- `scheduled-job-coordination`: a scheduled job runs on at most one replica per tick using an advisory lock keyed by job name.
- `rate-limit-client-identity`: per-IP limits use only trusted proxy addresses for client identity (preferring `X-Real-IP`, then `X-Forwarded-For`) and do not scan the whole map on the request path.

### Modified Capabilities
<!-- None. The spec directory currently only has contract-pricing and customer-settings. -->

## Impact

- `internal/services/payment_service.go` (`Approve`, `Reject`, `Undo`, `CalculateOverdueInterest`, `updateContractBalance`), `internal/services/contract_service.go` (`Cancel`, `ReleaseUnpaidReservations`).
- `internal/repository/contract_repository.go` (`FindByIDWithDetailsForUpdate`, `FindByIDForUpdate`, `LockPendingIDs`, `LockByID`); transaction scoping reuses the existing `RunInTx`/`WithTx` repository bundle.
- `internal/jobs/worker.go` and `cmd/api/main.go` (`scheduleJobs`) for advisory-lock wrapping.
- `internal/middleware/rate_limit.go`, `cmd/api/main.go` (`SetTrustedProxies`), `internal/config/config.go` (`TRUSTED_PROXIES`).
- Overlapping work is tracked in `reduce-memory-spikes` (batched interest scan, `DISTINCT ON`) and `optimize-analytics-refresh` (indexes, analytics refresh); this change builds on their batching and does not reimplement it.
- No new routes. One documentation update each in `docs/architecture/domain-flows.md` and `docs/architecture/api-and-auth.md`, plus `docs/guides/operations.md` for `TRUSTED_PROXIES`.
