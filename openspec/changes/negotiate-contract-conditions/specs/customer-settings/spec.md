## MODIFIED Requirements

### Requirement: Financing limit settings

The deployment-wide settings SHALL expose `down_payment_min_percent`,
`down_payment_default_percent`, `down_payment_max_percent`, `payment_term_min`,
`payment_term_max` and `reservation_min_percent`, defaulting to 10, 50, 80, 3, 24
and 50, and SHALL return them from `GET /api/v1/settings`.
`PUT /api/v1/settings` SHALL accept them partially, merging the sent fields into
the singleton row. `down_payment_default_percent` SHALL sit inside
[`down_payment_min_percent`, `down_payment_max_percent`]; when an older payload
omits it, the system SHALL fall back to 50 clamped into the configured range.

#### Scenario: Defaults before any admin change

- **WHEN** a deployment has never saved the financing fields
- **THEN** the settings response reports 10, 50, 80, 3, 24 and 50 and contract
  validation uses those values

#### Scenario: Percentages outside the allowed band

- **WHEN** an admin saves a percentage below 0 or above 100, a prima minimum that
  is not below its maximum, or a reservation percentage outside 0–100
- **THEN** the update is rejected with `400` and the stored values are unchanged

#### Scenario: Default outside the prima range

- **WHEN** an admin saves `down_payment_default_percent` below the configured
  minimum or above the configured maximum
- **THEN** the update is rejected with `400` and the stored values are unchanged

#### Scenario: Term range is ordered

- **WHEN** an admin saves `payment_term_min` greater than `payment_term_max`, or a
  bound outside 1–360 months
- **THEN** the update is rejected with `400`

#### Scenario: Missing default falls back safely

- **WHEN** the stored settings row predates the default percentage column
- **THEN** the policy uses 50 clamped into the stored minimum and maximum
