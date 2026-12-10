# contract-pricing Specification

## Purpose

Enforce the reservation-pricing policy (prima window, reservation share and term
range) on contract creation and updates, and keep the generated schedule and
reports consistent with the rule that the reservation is an advance on the prima.

## Requirements

### Requirement: Reservation applies to the down payment

A reservation SHALL be an advance credited to the contract's prima, which stores
the total down payment. Generated schedules for direct financing SHALL therefore
contain a `reservation` payment of `reserva`, a `down_payment` payment of
`prima − reserva` (omitted when not positive), and installments amortizing
`price − prima`. The payments of a schedule SHALL sum to the contract amount.

#### Scenario: Prima is reduced by the reservation

- **GIVEN** a direct contract with a price of 200,000, a prima of 60,000 and a
  reservation of 30,000
- **WHEN** the schedule is generated on approval
- **THEN** the down payment row is 30,000 and the installments sum to 140,000

#### Scenario: Reservation covers the prima

- **GIVEN** a contract whose reservation equals its prima
- **WHEN** the schedule is generated
- **THEN** no down payment row is created and the installments amortize
  `price − prima`

#### Scenario: Bank and cash are untouched

- **WHEN** a bank or cash contract is approved
- **THEN** the schedule still has the reservation row and one balance payment due
  at `max_payment_date`

### Requirement: Contract pricing validation

Creating a contract through either the public portal endpoint or the authenticated
endpoint, and updating a pending contract's amount fields, SHALL validate the
prima against `down_payment_min_percent` and `down_payment_max_percent` of the
price, the reservation against `reservation_min_percent` of the prima and against
the prima itself, and the payment term against the configured month range.

#### Scenario: Prima below the configured minimum

- **WHEN** a direct contract is created with a prima below the configured minimum
  percentage
- **THEN** the request is rejected with `400` and `code: DOWN_PAYMENT_BELOW_MINIMUM`
  including `min_percent` and `min_amount`

#### Scenario: Reservation above the prima

- **WHEN** a reservation greater than the prima is submitted
- **THEN** the request is rejected with `code: RESERVE_ABOVE_DOWN_PAYMENT`

#### Scenario: Term outside the configured range

- **WHEN** a payment term below `payment_term_min` or above `payment_term_max` is
  submitted
- **THEN** the request is rejected with `code: PAYMENT_TERM_OUT_OF_RANGE`

#### Scenario: Updating a pending contract cannot bypass the limits

- **WHEN** a pending contract is patched to a reservation below the configured
  share of its prima
- **THEN** the update is rejected and the stored contract is unchanged

#### Scenario: The lot is not claimed by a rejected reservation

- **WHEN** contract creation fails pricing validation
- **THEN** no contract row and no lot hold are created and the lot stays available

### Requirement: Reports follow the reservation rule

The balance report, the contract PDF and the customer record PDF SHALL compute the
financed amount as `price − prima` and present the prima as including the
reservation.

#### Scenario: Financed amount matches the schedule

- **WHEN** a report is rendered for a direct contract
- **THEN** the financed figure equals the sum of the installment payments and not
  `price − reserva − prima`
