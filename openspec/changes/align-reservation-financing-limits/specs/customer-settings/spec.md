## ADDED Requirements

### Requirement: Financing limit settings

The deployment-wide settings SHALL expose `down_payment_min_percent`,
`down_payment_max_percent`, `payment_term_min`, `payment_term_max` and
`reservation_min_percent`, defaulting to 20, 80, 3, 24 and 50, and SHALL return
them from `GET /api/v1/settings`. `PUT /api/v1/settings` SHALL accept them
partially, merging the sent fields into the singleton row.

#### Scenario: Defaults before any admin change

- **WHEN** a deployment has never saved the new fields
- **THEN** the settings response reports 20, 80, 3, 24 and 50 and contract
  validation uses those values

#### Scenario: Percentages outside the allowed band

- **WHEN** an admin saves a percentage below 0 or above 100, a prima minimum that
  is not below its maximum, or a reservation percentage outside 0–100
- **THEN** the update is rejected with `400` and the stored values are unchanged

#### Scenario: Term range is ordered

- **WHEN** an admin saves `payment_term_min` greater than `payment_term_max`, or a
  bound outside 1–360 months
- **THEN** the update is rejected with `400`

### Requirement: Reservation minimum is a share of the prima

For a contract with a prima, the minimum reservation SHALL be
`reservation_min_percent` of that prima. The legacy absolute
`reservation_min_amount` SHALL NOT additionally constrain such a contract. Contracts
without a prima (bank and cash) SHALL keep the absolute floor.

#### Scenario: Small prima is reservable below the legacy amount

- **GIVEN** a lot priced at 8,000 with a 20% prima minimum and a 50% reservation
  minimum
- **WHEN** a reservation of 800 is created against a prima of 1,600
- **THEN** the request is accepted although 800 is below `reservation_min_amount`

#### Scenario: Bank reservation keeps the absolute floor

- **WHEN** a bank or cash contract is created with a reservation below
  `reservation_min_amount`
- **THEN** the request is rejected with `RESERVE_AMOUNT_BELOW_MINIMUM`
