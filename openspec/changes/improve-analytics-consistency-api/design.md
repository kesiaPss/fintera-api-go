## Context

See the FinteraUI change `improve-analytics-consistency` design.md for the
full contract (D4–D6). Current implementation: `analytics_service.go`
(computeOverview, RefreshCache), `analytics_repository.go`
(GetProjectLotDistributions, GetSellerPerformance, GetProjectPerformance),
`contract_repository.go` (PaymentStats), `overdue_report.go`
(overdueBucketForDays), job registry in `cmd/api/main.go` `scheduleJobs`.

## Goals / Non-Goals

**Goals:** additive JSON fields; date-honoring performance; shared bucket
boundaries between export and stats; removal of dead scheduled work.

**Non-Goals:** no new endpoints; no cache-key redesign; no changes to sellers
attribution, exports, or the overdue-interest job.

## Decisions

- **Income mix in one aggregate query** grouped by `payment_type` over paid
  payments in the window, with `late_interest = SUM(interest_amount)` of the
  same rows subtracted from its base type, so the four values sum exactly to
  `total_revenue`. Alternative (ledger-based) rejected: ledger `payment`
  entries are per-contract and would need re-joining to types anyway.
- **`reservations_count`** counts distinct contracts with a
  `payment_type='reservation'` payment created in the window (mirrors how a
  reservation is modeled); project scope via `contracts.lot → lots.project_id`.
- **Per-project distribution** reuses `GetProjectLotDistributions` and is
  appended to the same response; global counts remain authoritative and the
  array must reconcile (test-enforced).
- **Performance growth**: window contracted amount vs same window shifted one
  year, both from `contracts.amount` where `approved_at` in window and
  `status IN ('approved','closed')`. `has_previous_period` flag when the
  previous window total is zero. `weekly_performance` dropped from the model.
- **Aging** reuses `overdueBucketForDays` (extracted into a shared helper)
  over pending overdue payments; `days_90_plus` folds 61–90 and 90+ per the
  UI's three-bucket panel — boundaries documented beside the helper to avoid
  drift with the four-bucket export.
- **Job removal**: delete the `analytics_cache_refresh` registration; keep
  `RefreshCache` method only if tests reference it — otherwise delete it too.
  Verification: grep FinteraUI/FinteraWeb for unfiltered analytics calls
  before merge (FinteraUI dashboard sends dates; FinteraWeb portal does not
  call analytics).

## Risks / Trade-offs

- [Performance semantics change breaks unknown consumers] → grep showed only
  FinteraUI `GrowthByProject`; deploy before the UI switch.
- [Aging query cost] → bounded by `status='pending' AND due_date < now` with
  the existing due_date index; acceptable for a stats endpoint.
