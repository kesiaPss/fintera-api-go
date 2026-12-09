# Tasks: Harden Payment Concurrency

Order follows the Migration Plan in design.md. Groups 1 and 2 need no config
and can ship first. Group 3 depends on `reduce-memory-spikes` tasks 1.3–1.4
(done). Group 5 must not ship until `TRUSTED_PROXIES` is set in the target
environment.

Implementation notes (2026-12-09):

- Task 1.1 was realized with the codebase's established idiom instead of
  duplicated `*gorm.DB` repository parameters: `RunInTx`/`WithTx` already binds
  every repository in the bundle to one transaction handle, so ledger and
  payment writes become transaction-scoped by cloning the service with
  `WithRepositories(repos)`. New repository methods:
  `PaymentRepository.FindByIDForUpdate`, `PaymentRepository.LockPendingIDs`,
  `ContractRepository.LockByID`.
- All money flows lock in the same order (contract row, then payment row) so
  approve/reject/undo/cancel/accrual cannot deadlock each other.
- `ContractService.CapitalRepayment` was also converted to the locked
  transaction path: its outstanding-balance guard is the same kind of
  check-then-act race.
- Async side effects (notifications, emails, balance refresh, audit) were moved
  after commit in the reworked flows, so workers never observe half-applied
  state.

## 1. Payment approval serialization

- [x] 1.1 Transaction-scoped ledger/payment writes for the caller's transaction (see Implementation notes; achieved via the `RunInTx` bundle instead of new `*gorm.DB` variants).
- [x] 1.2 Wrap `PaymentService.Approve`, `Reject` and `Undo` in `runLocked`; lock the contract with `ContractRepository.LockByID` and the payment with `PaymentRepository.FindByIDForUpdate`, then re-run `MayApprove`/`MayReject`/FSM-undo after the lock.
- [x] 1.3 `ApproveByContract`/`RejectByContract` delegate to `h.Approve`/`h.Reject` in the handler and inherit the locked path; the only remaining non-locked payment write is `updateReceipt` (a receipt upload, not a settlement transition, out of this change's scope). `CapitalRepayment` additionally moved onto the locked path. The caller-less parallel helpers `ApprovePaymentWithLedger` and `RejectPaymentWithFSM` (unlocked, no audit, no rejection reason persisted) and their dead helper/test/docs were deleted so no future call site can bypass the locked paths.
- [x] 1.4 Concurrency test: `TestConcurrentApprovalsApplyOnce` (live `DATABASE_URL`, two pools) asserts one success, `ErrInvalidState` for the loser, and exactly one `payment` ledger entry.
- [x] 1.5 Concurrency tests: `TestConcurrentApproveRejectOneWins`, `TestConcurrentUndosApplyOnce` and `TestConcurrentUndoVsApproveLive` (ledger-net-equals-final-state invariant) assert a consistent final state and a single ledger effect.
- [x] 1.6 Response integrity: `Approve`/`Reject` reload the payment with associations after commit so `ToResponse()` still carries contract/applicant/lot/project/approver detail (the locked row has no preloads), and the approval email works on a copy instead of mutating the payment the HTTP layer may still be serializing.

## 2. Contract cancellation atomicity

- [x] 2.1 `ContractService.Cancel` runs in `runInTx` and loads with `FindByIDWithDetailsForUpdate`; `UpdateCancellation`/`UpdateStatusByContract` use the transaction-scoped repositories.
- [x] 2.2 Rollback test: `TestCancelRollsBackWhenPaymentUpdateFailsLive` injects a trigger failure on the payment status update and asserts the contract status is unchanged and no ledger entries persist.
- [x] 2.3 `ReleaseUnpaidReservations` keeps per-item error handling on the locked `Cancel`; `TestContractService_ReleaseUnpaidReservationsContinuesAfterFailure` covers the one-of-three failure.
- [x] 2.4 Live race test: `TestCancelVsReservationApprovalLive` asserts the consistent outcome (reservation cancelled, approval rejected) for a submitted contract.
- [x] 2.5 Resurrection guard: approvals reject payments whose contract is cancelled/closed (`ErrContractNotPayable`, checked on the fast path and under the contract lock), and `ValidateReceiptUpload` refuses cancelled payments and cancelled/closed contracts, so a receipt upload racing a cancellation cannot flip the payment back to `submitted`. Covered by `TestPaymentService_ApproveRejectsCancelledContract`, `TestApproveRejectedOnCancelledContractLive` and two `ValidateReceiptUpload` cases.

## 3. Overdue interest accrual consistency

- [x] 3.1 `CalculateOverdueInterest` opens one transaction per batch via `runLocked` and writes `BatchUpsertInterest` and `BatchUpdateInterest` through it.
- [x] 3.2 Batch contract ids are locked (sorted), then payments via `LockPendingIDs`; candidates that are no longer pending are skipped. `TestInterestSkipsPaymentSettledDuringRun` proves it with a real lock wait (approver commits mid-batch).
- [x] 3.3 After each committed batch, `updateContractBalance` runs for every touched contract; `TestInterestAccrualConsistency` asserts `contracts.balance` equals the ledger sum.
- [x] 3.4 `TestInterestBatchRollsBackOnPaymentFailure` fails the payment-interest write via a trigger and asserts the batch's ledger entries rolled back.
- [x] 3.5 `docs/architecture/domain-flows.md` updated (per-batch transaction, lock order, balance refresh).
- [x] 3.6 Balance refresh is a column-targeted write: new `ContractRepository.UpdateBalance` (`UPDATE contracts SET balance = ? WHERE id = ?`) replaces the full-row `Save` in `updateContractBalance`, which could revert concurrent column changes read before the write. `TestContractRepository_UpdateBalanceTouchesOnlyBalance` asserts the SQL shape, and `TestUpdateContractBalancePreservesConcurrentColumnsLive` holds an uncommitted concurrent column update and proves it survives the refresh (verified to fail against the old full-row save).
- [x] 3.7 Close uses the same treatment: `ContractService.Close` runs in `runInTx`, loads with `FindByIDWithDetailsForUpdate` (state re-checked under the lock, so a cancellation that commits first wins) and persists only `status`/`closed_at`/`active` via the new `ContractRepository.UpdateClose`. Covered by `TestContractRepository_UpdateCloseTouchesOnlyCloseColumns`, `TestClosePreservesConcurrentColumnsLive` and `TestCloseRejectsCancellationCommittedFirstLive`.

## 4. Scheduled-job coordination

- [x] 4.1 `internal/jobs/advisory_lock.go`: `JobLocker` interface + `AdvisoryLocker` pinning a connection with `sql.DB.Conn`, `pg_try_advisory_lock(hashtextextended(name, seed))`, release on unlock + connection close; `Worker.SetJobLocker` and `Worker.WithJobLock`.
- [x] 4.2 `runScheduledJob` (all `ScheduleEvery*` variants) runs under the lock; the startup backfill run takes the `startup_backfill` lock in `scheduleJobs`. No per-job opt-out exists in `scheduleJobs` today (the analytics cache refresh job from `optimize-analytics-refresh` is not yet scheduled in this tree; when it lands it will take the lock by default).
- [x] 4.3 `TestWorker_ScheduledTickRunsOnOneReplica`: two workers with separate `AdvisoryLocker`s against one database; the second tick is skipped and runs after the first releases.
- [x] 4.4 `TestWorker_LockReleasedOnFailure` asserts release after an error return; `TestAdvisoryLocker_ExcludesConcurrentHolders` covers release/double-release; `TestAdvisoryLocker_CrashReleasesLock` terminates the holder's backend and asserts another replica takes over once the server drops the session.
- [x] 4.5 `docs/architecture/domain-flows.md` (advisory-lock paragraph) and `docs/guides/operations.md` (background jobs section + skipped-tick log line).

## 5. Rate-limit identity and cleanup

- [x] 5.1 `TRUSTED_PROXIES` added to `internal/config` (comma-separated, optional, trimmed/empties dropped) with default/override/trim tests.
- [x] 5.2 `setupRouter` calls `router.SetTrustedProxies(cfg.TrustedProxies)` and passes the same list to every `RateLimit` call; invalid values log an error and fall back to no trusted proxies.
- [x] 5.3 Middleware tests: `TestRateLimit_SpoofedForwardedHeaderFromUntrustedPeer`, `TestRateLimit_SpoofedRealIPFromUntrustedPeer`, `TestRateLimit_TrustedProxyUsesForwardedIdentity` (XFF fallback), `TestRateLimit_TrustedProxyPrefersRealIP`, `TestRateLimit_TrustedProxyInvalidRealIPFallsBack`, plus `parseForwardedIP`/`isTrustedPeer` unit tests.
- [x] 5.4 The sweep moved to a janitor ticker (`rateLimiter.purge`); `TestRateLimit_SweepRunsOffTheRequestPath` asserts 12k entries are not scanned during a request.
- [x] 5.5 Documented in `docs/guides/operations.md` (production requirements + request limits, including the `X-Real-IP` precedence and the Railway `0.0.0.0/0,::/0` guidance), `docs/architecture/api-and-auth.md` (rate-limit paragraph + corrected "no rate limiting" gaps), `docs/guides/development.md` (env table), `.env.example`.

## 6. Verification

- [x] 6.1 `go test -race ./...` passes (with `DATABASE_URL` set, live tests included; no races reported).
- [x] 6.2 `gofmt` clean, `go build ./...`, `go test ./...`, `make lint` (0 issues), `make security` (0 issues).
- [x] 6.3 Live-database concurrency tests executed locally with `DATABASE_URL` set; results: 8/8 pass.
- [ ] 6.4 Staging: confirm `TRUSTED_PROXIES` matches the platform proxy, then verify two clients from different addresses get separate rate-limit counters.
- [ ] 6.5 Staging: run two replicas and confirm each scheduled job logs one run and one skipped tick per interval.
