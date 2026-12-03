## 1. Overview and distribution additions

- [x] 1.1 Add `reservations_count` and `income_mix` to `AnalyticsOverview` (models), computed in `computeOverview` with one type-grouped aggregate query + interest subquery; verify with service tests over a fixture window (mix sums to total_revenue; empty window yields zeros).
- [x] 1.2 Add `projects` to `LotDistribution` reusing `GetProjectLotDistributions`; verify with a repository test that per-project rows reconcile with global counts, including the `project_id` filter case.

## 2. Payments stats aging

- [x] 2.1 Extend `PaymentStats` with `overdue.aging` (days_30/days_60/days_90_plus: amount, installments, clients), `overdue.previous_month_total` and `overdue.top_clients` {count, share}, reusing the shared aging-boundary helper extracted from `overdueBucketForDays`; verify with tests: bucket sums equal `total_overdue`, zero-overdue yields three zero buckets, fewer than three clients caps `top_clients.count`.
- [x] 2.2 Add `previous_amount` to each aging bucket (capital at the end of the previous calendar month, same predicate as `previous_month_total`) so the UI can describe how the 90+ bucket moved; verify with a test that the bucket's previous amounts reconcile with `previous_month_total`.

## 3. Performance redefinition

- [x] 3.1 Rework `GetProjectPerformance` to honor `start_date/end_date`/`project_id`, compute contracted amount vs same window one year back, add `has_previous_period`, drop `weekly_performance` from model and repo; verify with tests covering normal growth, missing previous window (0 + flag, not 100%), and date filtering.

## 4. Cache-refresh job removal

- [x] 4.1 Grep FinteraUI and FinteraWeb for unfiltered analytics calls; record findings in this change; then remove the `analytics_cache_refresh` registration from `scheduleJobs` and delete `RefreshCache` if unreferenced; verify with `go build ./...`, `go test ./...` and absence of the job in the registry.

  Consumer grep (2026-12-02): FinteraUI `src/features/analytics/pages/index.jsx` sends
  `start_date/end_date` on overview/distribution/performance/sellers and `year` on the
  trend call; the dashboard (`src/features/dashboard/pages/index.jsx`) sends dates on
  `getOverview`. FinteraWeb only calls public catalog/branding endpoints — no analytics.
  No unfiltered consumer remains, so the job and `RefreshCache` (plus its
  refresh-only repo helpers `GetProjectOverviewMetrics`, `GetProjectLotDistributions`,
  `GetRevenueTrendByProject`, `GetWeeklyPerformanceByProject` and
  `ProjectRepository.FindAllSummaries`) were removed. On-demand caching is intact.

## 5. Docs and verification

- [x] 5.1 Run `make swagger`, update `docs/architecture/api-and-auth.md` response notes and `domain-flows.md` job table; verify docs match shipped shapes.
- [x] 5.2 Run `make fmt`, `go build ./...`, `go test ./...` (and `make lint` if available); verify green.
