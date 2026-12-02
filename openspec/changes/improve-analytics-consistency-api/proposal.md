## Why

The Analytics UI redesign (`improve-analytics-consistency` in FinteraUI,
design proposal `07b`) classifies every statistic as either a period aggregate
or a point-in-time snapshot. Four data gaps block the new surfaces, and one
scheduled job becomes pure waste once every UI request carries date filters.

## What Changes

- `GET /analytics/overview` gains `reservations_count` (reservations sent in
  the window) and `income_mix` (collected money split into `down_payment`,
  `installments`, `late_interest`, `other`, summing to `total_revenue`).
- `GET /analytics/distribution` gains a per-project `projects` array (reusing
  the batch query the refresh job already runs).
- `GET /payments/stats` gains `overdue.aging` (30/60/90+ buckets with amount,
  installments and client counts, capital basis), `overdue.previous_month_total`
  and `overdue.top_clients` concentration.
- **BREAKING** `GET /analytics/performance` is redefined: it honors
  `start_date/end_date` and `growth_percentage` becomes contracted amount in
  the window vs the same window one year back (today it is sold-lots/total-lots
  occupancy ignoring dates). `weekly_performance` is removed (its only UI
  consumer is being deleted).
- The `analytics_cache_refresh` scheduled job is removed: after the UI change
  every consumer sends date filters, which bypass `analytics_cache`, so the
  15-minute pre-warm computes data nothing reads. On-demand caching for
  unfiltered requests stays.

## Capabilities

### New Capabilities
- `analytics-consistency-metrics`: the additional overview fields, per-project
  distribution and the date-honoring growth endpoint.
- `payments-overdue-stats`: overdue aging buckets, previous-month total and
  client concentration on `GET /payments/stats`.
- `analytics-cache-refresh`: lazy-only caching of unfiltered analytics results
  (no scheduled pre-warm).

### Modified Capabilities
<!-- Main specs only contain `customer-settings`; the analytics capabilities
     referenced by active changes (`analytics-metric-accuracy`,
     `analytics-refresh-performance`) are not archived yet, so nothing is
     modified here. The refresh-job removal is expressed as the new
     `analytics-cache-refresh` capability. -->
- (none)

## Impact

- `internal/models/analytics.go` (new response fields),
  `internal/services/analytics_service.go`, `internal/repository/analytics_repository.go`,
  `internal/repository/contract_repository.go` (PaymentStats),
  `internal/services/overdue_report.go` (shared bucket boundaries),
  `cmd/api/main.go` (job registry), Swagger and `docs/architecture/*`.
- Consumers: FinteraUI analytics page (companion change); FinteraWeb portal
  does not consume these endpoints (verified before removing the job).
