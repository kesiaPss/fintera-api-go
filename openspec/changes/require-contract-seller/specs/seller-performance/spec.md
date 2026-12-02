# Seller Performance

## Purpose

Exposes per-seller sales performance for the analytics page: total sales value
and approved-contract count per seller for a selected month and project, using
the same attribution rules as commissions and the seller dashboard.

## ADDED Requirements

### Requirement: Seller performance endpoint

The system SHALL expose `GET /api/v1/analytics/sellers` for admins and
sellers with optional `project_id`, `start_date`, and `end_date` parameters,
returning one row per seller with `seller_id`, `seller_name`, `total_sales`,
and `active_contracts`.

#### Scenario: Seller performance for a period

- **WHEN** the endpoint is called with `start_date` and `end_date` covering a
  month
- **THEN** each seller row reports the sum of `contracts.amount` and the
  count of contracts whose `approved_at` falls inside the period

### Requirement: Attribution by assigned seller

Seller performance SHALL attribute each contract to the seller referenced by
`contracts.seller_id`, regardless of the assignment status, and SHALL NOT
attribute contracts to their creator when an assigned seller exists.

#### Scenario: Contract created by a customer and assigned to a seller

- **WHEN** a contract is created by a customer and assigned to seller B
- **THEN** the contract counts toward seller B's performance

#### Scenario: Contract reassigned

- **WHEN** a contract created by seller A is reassigned to seller B
- **THEN** the contract counts toward seller B only

### Requirement: Valid sales in the period

A contract SHALL count in the period when its `approved_at` timestamp falls
inside the requested range **and** its current status is `approved` or
`closed`. Contracts whose current status is `cancelled` or `rejected` SHALL NOT
count, neither in the sales value nor in the contract count. The end bound
SHALL include the full last day of the range.

#### Scenario: Contract still approved

- **WHEN** a contract was approved inside the period and its status is
  `approved`
- **THEN** it counts toward the seller's sales value and contract count

#### Scenario: Contract already closed

- **WHEN** a contract was approved inside the period and its status is
  `closed`
- **THEN** it counts toward the seller's sales value and contract count

#### Scenario: Contract approved and later cancelled

- **WHEN** a contract was approved inside the period and the client cancels it
  afterwards
- **THEN** it no longer counts in any period's seller performance, neither in
  the sales value nor in the contract count

#### Scenario: Contract approved and later rejected

- **WHEN** a contract carries an `approved_at` inside the period but its
  current status is `rejected`
- **THEN** it does not count in the seller performance

#### Scenario: Contract approved on the last day of the range

- **WHEN** a contract was approved at any time on the end date
- **THEN** it counts in the period

### Requirement: Project and seller visibility filters

When a `project_id` filter is provided, seller performance SHALL only count
contracts whose lot belongs to that project, and every seller SHALL appear in
the response (with zero totals when they have no sales), including inactive
sellers.

#### Scenario: Project filter applied

- **WHEN** the endpoint is called with a `project_id`
- **THEN** only contracts of that project are counted for each seller

#### Scenario: Seller without sales in the period

- **WHEN** a seller has no approved contracts in the period
- **THEN** the response includes the seller with zero totals

#### Scenario: Inactive seller remains visible

- **WHEN** a seller is inactive or discarded
- **THEN** the response still includes the seller with their historical
  totals for the period

### Requirement: Fresh results under filters

Seller performance SHALL bypass the analytics cache whenever any date or
project filter is present, and cached results SHALL be keyed per project so a
filtered request never returns another project's data.

#### Scenario: Filtered request is not served from cache

- **WHEN** the endpoint is called with any filter
- **THEN** the response reflects the current data instead of a cached
  snapshot

#### Scenario: Cached unfiltered result per project

- **WHEN** the endpoint is called without filters for a specific project
- **THEN** the cache entry used is the one stored for that project
