## Purpose

Breaks the overdue balance on `GET /api/v1/payments/stats` into aging buckets
and concentration data so the Analytics mora panel and the overdue export
never disagree.

## ADDED Requirements

### Requirement: Overdue aging buckets on payments stats

`GET /api/v1/payments/stats` SHALL return `overdue.aging` with `days_30`,
`days_60` and `days_90_plus`, each carrying `amount`, `previous_amount`,
`installments` and `clients`. Bucket boundaries SHALL reuse the overdue
report's aging boundaries (1–30, 31–60, 61–90, 90+; 61–90 folded into
`days_90_plus` together with 90+). The bucket amounts SHALL be overdue capital
and SHALL sum to `total_overdue`; `previous_amount` SHALL be the same bucket
measured at the end of the previous calendar month and SHALL sum to
`previous_month_total`.

#### Scenario: Buckets sum to the total

- **WHEN** payments are overdue by 10, 45 and 120 days
- **THEN** they land in `days_30`, `days_60` and `days_90_plus` and the three
  amounts sum to `total_overdue`

#### Scenario: Previous-month bucket source

- **WHEN** the previous month-end had 50 in the 1–30 bucket and 450 in 90+
- **THEN** `days_30.previous_amount` is 50 and `days_90_plus.previous_amount`
  is 450, and their sum is the `previous_month_total`

#### Scenario: Nothing overdue

- **WHEN** no payment is overdue
- **THEN** `overdue.aging` is present with three zero buckets

### Requirement: Overdue trend and concentration fields

`GET /api/v1/payments/stats` SHALL also return `overdue.previous_month_total`
(overdue capital as of the end of the previous calendar month) and
`overdue.top_clients` with the count and share of the three clients holding
the largest overdue balances.

#### Scenario: Month-over-month delta source

- **WHEN** the current overdue total is 1,985,948 and the previous month-end
  total was 1,838,000
- **THEN** `overdue.previous_month_total` is 1,838,000

#### Scenario: Fewer clients than the top count

- **WHEN** only two clients hold overdue balances
- **THEN** `top_clients.count` is 2 and `share` is 100
