## Purpose

Let an admin correct the negotiated price and down payment of an approved
contract, regenerating only the unpaid part of the payment plan while keeping
paid money, the ledger and the audit trail intact.

## ADDED Requirements

### Requirement: Adjust contract conditions

The API SHALL expose `PATCH /api/v1/contracts/:guid/conditions` for admins,
accepting `lot_price` (positive amount), `down_payment_percent` and the optional
`reserve_amount` and `payment_term`. It SHALL apply only to contracts in
`approved` or `signed` state, SHALL compute the prima as
`lot_price × down_payment_percent / 100`, store the negotiated values and return
the updated contract. The reservation SHALL be rejected with `RESERVATION_LOCKED`
when its payment is paid or awaiting review. The term SHALL be ignored for bank
and cash financing.

#### Scenario: Adjust an approved direct contract

- **WHEN** an admin sends a valid price and prima percentage for an approved
  direct contract
- **THEN** the contract amount and prima are updated and the response returns the
  updated contract

#### Scenario: Adjust a signed bank contract

- **WHEN** an admin adjusts a signed bank contract
- **THEN** the prima and the pending balance payment are recalculated from the new
  price

#### Scenario: Other states are rejected

- **WHEN** the contract is `pending`, `submitted`, `rejected`, `cancelled` or
  `closed`
- **THEN** the request is rejected and nothing is stored

#### Scenario: Non-admins are rejected

- **WHEN** a seller or customer calls the endpoint
- **THEN** the request is rejected with `403`

### Requirement: Pricing validation on adjustment

The adjustment SHALL validate the new prima against
`down_payment_min_percent` and `down_payment_max_percent` of the negotiated price,
and SHALL keep the reservation inside `reservation_min_percent` of the new prima
and never above it, using the same error codes as contract creation.

#### Scenario: Prima below the configured minimum

- **WHEN** the requested percentage is below `down_payment_min_percent`
- **THEN** the request is rejected with `400` and
  `code: DOWN_PAYMENT_BELOW_MINIMUM` including the numeric limits

#### Scenario: Prima above the configured maximum

- **WHEN** the requested percentage is above `down_payment_max_percent`
- **THEN** the request is rejected with `400` and
  `code: DOWN_PAYMENT_ABOVE_MAXIMUM`

#### Scenario: Reservation above the new prima

- **WHEN** the negotiated prima would be smaller than the stored reservation
- **THEN** the request is rejected with `code: RESERVE_ABOVE_DOWN_PAYMENT`

#### Scenario: Reservation below its share of the new prima

- **WHEN** the stored reservation is below `reservation_min_percent` of the new
  prima
- **THEN** the request is rejected with `code: RESERVE_BELOW_MINIMUM_PERCENT`

#### Scenario: Invalid price

- **WHEN** `lot_price` is missing, zero or negative
- **THEN** the request is rejected with `400`

### Requirement: Regenerate only unpaid schedule rows

Saving an adjustment SHALL preserve every paid payment and the reservation row,
delete the remaining unpaid rows and reissue them from the first unpaid due date.
The unpaid installments SHALL amortize the remaining financed amount
(`financed − paid installments`) over the remaining term
(`term − paid installments`); a term not greater than the paid installments with
financing left SHALL be rejected. An unpaid reservation row SHALL follow the new
reservation amount, and a zero reservation SHALL remove it. For direct financing
the prima balance keeps that anchor date and the installments follow the monthly
cadence; installments SHALL be rounded to cents and the last installment SHALL
absorb the rounding difference so the plan sums to
`price − prima`. For bank and cash financing the prima balance and the single
balance payment are reissued, the balance keeping `max_payment_date`.

#### Scenario: Paid installments survive

- **GIVEN** an approved contract with one paid installment and several pending
  installments
- **WHEN** the admin adjusts the price or the prima
- **THEN** the paid installment keeps its amount and date
- **AND** only the unpaid installments are regenerated

#### Scenario: Reservation row is never touched

- **WHEN** an adjustment is saved
- **THEN** the reservation payment keeps its amount, date and status

#### Scenario: Direct plan reconciles

- **WHEN** a direct contract is adjusted to a price of 400,000 with a 50% prima
  over 12 months
- **THEN** the regenerated installments sum to 200,000 and the last installment
  absorbs the cents difference

#### Scenario: Bank plan keeps its shape

- **WHEN** a bank contract is adjusted
- **THEN** the schedule still has the reservation, the prima balance and one
  balance payment due at `max_payment_date`

### Requirement: Payments in review block the adjustment

The API SHALL reject an adjustment with `409` and `code: PAYMENTS_IN_REVIEW` when
any payment of the contract is in `submitted` state, so a receipt awaiting review
is never discarded by a regeneration.

#### Scenario: Submitted receipt blocks the save

- **GIVEN** an approved contract with a payment awaiting review
- **WHEN** an admin saves an adjustment
- **THEN** the request is rejected with `409` and `PAYMENTS_IN_REVIEW`
- **AND** the contract, schedule and ledger are unchanged

### Requirement: Ledger and balance follow the new price

The adjustment SHALL write one ledger `adjustment` entry for the difference
between the new and the previous contract amount, recompute the cached balance
from the ledger and leave the paid total unchanged. An overpayment SHALL remain a
credit in the customer's favor.

#### Scenario: Price increase adds debt

- **WHEN** the negotiated price is higher than the previous amount
- **THEN** a positive-debt adjustment entry records the difference and the balance
  grows by it

#### Scenario: Price decrease reduces debt

- **WHEN** the negotiated price is lower than the previous amount
- **THEN** the adjustment entry reduces the balance by the difference

#### Scenario: Paid total is untouched

- **WHEN** an adjustment is saved
- **THEN** the sum of paid payments and the paid ledger entries are unchanged

### Requirement: Adjustment is audited and atomic

Each adjustment that changes a value SHALL write one audit entry naming the
actor, the contract, the previous and new price, prima, reservation and term, and
the number of regenerated rows. A save with no changed values SHALL not write an
audit entry. The contract update, schedule regeneration, ledger entry and audit
log SHALL commit together; a failure at any step SHALL leave the stored contract,
schedule and ledger unchanged.

#### Scenario: Audit entry records the negotiation

- **WHEN** an adjustment succeeds
- **THEN** one audit entry stores the actor, the old and new price and prima and
  the regenerated row count

#### Scenario: Failure rolls everything back

- **WHEN** any step of the adjustment fails
- **THEN** no partial contract, schedule, ledger or audit change is persisted

### Requirement: Approve with negotiated conditions

`POST /api/v1/projects/:project_id/lots/:lot_id/contracts/:contract_id/approve`
SHALL accept an optional JSON body with `lot_price`, `down_payment_percent`,
`reserve_amount` and `payment_term`. Without a body (or with an empty one) it
SHALL keep the current approval behavior. With any field present it SHALL apply
the values to the pending contract, validate them with the contract pricing
policy and approve the contract with the generated schedule and frozen
commission. The reservation SHALL be rejected with `409` and
`code: RESERVATION_LOCKED` when its payment is already `paid` or `submitted`.

#### Scenario: Approve with negotiated values

- **WHEN** an admin approves a pending contract sending a valid price,
  percentage, reservation and term
- **THEN** the contract is approved with those values
- **AND** the generated schedule uses them

#### Scenario: Approve without a body

- **WHEN** the approve request has no body or an empty body
- **THEN** the contract is approved with its stored values

#### Scenario: Reservation already paid

- **WHEN** the body changes the reservation while its payment is paid or awaiting
  review
- **THEN** the request is rejected with `409` and `RESERVATION_LOCKED`
- **AND** the contract stays pending

#### Scenario: Invalid negotiated values

- **WHEN** the prima is outside its window, the reservation is outside its share
  of the prima, or the term is outside its range
- **THEN** the request is rejected with `400` and the existing pricing codes
- **AND** the contract stays pending
