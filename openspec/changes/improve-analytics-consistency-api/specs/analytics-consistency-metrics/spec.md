## Purpose

Supplies the data the redesigned Analytics surfaces need: conversion, income
composition, per-project availability and true period-over-previous-year
growth, without changing existing fields.

## ADDED Requirements

### Requirement: Overview exposes reservations and income mix

`GET /api/v1/analytics/overview` SHALL return, for the requested window and
project filter, `reservations_count` (contracts whose `reservation` payment
was created in the window) and `income_mix` with `down_payment`,
`installments`, `late_interest` and `other` sums of collected money whose
total equals `total_revenue`. Paid late interest SHALL be attributed to
`late_interest` and excluded from the payment type it belongs to.

#### Scenario: Window with mixed collections

- **WHEN** the window contains paid down payments, installments (one with
  interest) and an advance payment
- **THEN** `income_mix` reports the four sums and their total equals
  `total_revenue`

#### Scenario: Empty window

- **WHEN** the window has no collections
- **THEN** `income_mix` is present with zero values and
  `reservations_count` is 0

### Requirement: Distribution exposes per-project counts

`GET /api/v1/analytics/distribution` SHALL include `projects`: one entry per
project with `project_id`, `project_name`, `available`, `reserved`,
`financed`, `fully_paid` and `total`, consistent with the global counts in
the same response.

#### Scenario: Rows reconcile with totals

- **WHEN** the distribution is requested (with or without `project_id`)
- **THEN** the sum over `projects` of each status equals the global count for
  that status, and a `project_id` filter yields exactly that project's entry

### Requirement: Performance reports period growth against the previous year

`GET /api/v1/analytics/performance` SHALL honor `start_date`/`end_date` and
`project_id`, and `growth_percentage` SHALL be the contracted amount (sum of
approved/closed contract amounts by `approved_at`) in the window versus the
same-length window one year earlier. Each entry SHALL also carry
`current_amount` and `previous_amount`, the contracted totals of both windows,
so clients can aggregate several projects with a true weighted average instead
of averaging percentages. `weekly_performance` SHALL NOT be returned.

#### Scenario: Growth computed over the window

- **WHEN** performance is requested for Jan 1–Nov 30 2026
- **THEN** each project's percentage compares its contracted amount in that
  window with Jan 1–Nov 30 2025

#### Scenario: Rows carry the window amounts

- **WHEN** performance entries are returned
- **THEN** each entry exposes `current_amount` and `previous_amount`, and the
  percentage over the amounts of several projects (sum of currents versus sum
  of previous) yields the same weighted growth a client would show for a
  collapsed "other projects" row

#### Scenario: No previous-year data

- **WHEN** a project has no contracted amount in the previous-year window
- **THEN** `growth_percentage` is 0 and the response carries
  `has_previous_period: false` for that project so clients show a neutral
  state instead of a fabricated increase
