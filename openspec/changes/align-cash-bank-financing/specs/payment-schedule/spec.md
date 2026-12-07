## ADDED Requirements

### Requirement: Schedule follows the financing modality
The payment schedule SHALL be generated from the contract's financing type:
direct contracts keep the existing reservation + prima-balance + installment
plan; cash contracts WITH a declared prima SHALL produce a reservation
payment, a `down_payment` payment of `prima − reserve` and a single `full`
payment of `price − prima`; bank contracts SHALL produce the same three rows.
Legacy contracts with a zero prima SHALL produce a reservation payment plus
one `full` payment of `price − reserve`.

#### Scenario: Cash schedule
- **WHEN** a cash contract of 300,000 with a 45,000 reserve is approved
- **THEN** the schedule has a reservation payment of 45,000 and one `full`
  payment of 255,000 due on the contract's `max_payment_date`

#### Scenario: Cash schedule with prima
- **WHEN** a cash contract of 300,000 with a 90,000 prima and a 45,000
  reserve is approved
- **THEN** the schedule has a reservation payment of 45,000, a
  `down_payment` payment of 45,000 and one `full` payment of 210,000

#### Scenario: Legacy schedules without prima stay compatible
- **WHEN** a legacy bank or cash contract carries a zero prima
- **THEN** the schedule has the reservation payment and one `full` payment
  of `price − reserve`, and no `down_payment` row

### Requirement: Reserve derives from the policy prima for cash and bank
For cash and bank contracts the reserve SHALL be validated against the prima
the plan charges: bank against the declared prima and cash against the prima
the policy derives from the price (`price × down_payment_min_percent / 100`)
when the contract declares none, or against its own declared prima once it
does. The reserve SHALL be at least `reservation_min_percent` of that prima
and at most the prima itself. The flat `reservation_min_amount` SHALL NOT
apply to any modality.

#### Scenario: Reserve below the derived minimum
- **WHEN** a cash contract of 300,000 (prima 30%, reserve 50%) is created
  with a reserve of 5,000
- **THEN** the request is rejected with a minimum-reserve error

#### Scenario: Reserve inside the derived range
- **WHEN** a cash contract of 300,000 is created with a reserve of 45,000
- **THEN** the request is accepted

### Requirement: Bank approval without a date uses a provisional date
When a bank contract without `max_payment_date` is approved, the system SHALL
set a provisional date on the contract — `today + bank_payment_due_months`,
never earlier than the prima-balance window — and generate the schedule with
it, instead of failing.

#### Scenario: Bank approved without a date
- **WHEN** a bank contract with no `max_payment_date` is approved and the
  configured bank window is 6 months
- **THEN** the contract gets a provisional `max_payment_date` about 6 months
  out and a schedule whose `full` payment is due on that date

#### Scenario: Window shorter than the prima window
- **WHEN** the configured bank window is shorter than the prima-balance
  window
- **THEN** the provisional date never falls before the prima-balance date

### Requirement: Approval is atomic
Contract approval SHALL generate the payment schedule before the `approved`
status is persisted. If schedule generation fails, the contract SHALL NOT be
left in the `approved` state.

#### Scenario: Schedule failure does not approve
- **WHEN** schedule generation fails during approval
- **THEN** the contract keeps its previous status and the client receives an
  error that can be retried

### Requirement: Bank date can be updated after approval
An approved bank contract's `max_payment_date` SHALL be editable. Saving a
new date SHALL move the pending `full` payment's due date to it; payments
already approved or paid SHALL NOT change.

#### Scenario: Bank confirms a disbursement date
- **WHEN** an admin sets a new date on an approved bank contract whose full
  payment is still pending
- **THEN** only that pending payment's due date moves to the new date

### Requirement: Missing schedules can be repaired
An approved contract without a generated schedule SHALL be repairable: the
system SHALL regenerate the missing payments (using the provisional bank date
rule when applicable) without duplicating payments that already exist.

#### Scenario: Approved contract stuck without payments
- **WHEN** the repair action runs on an approved bank contract that only has
  its reservation payment
- **THEN** the missing prima-balance and full payments are created, the
  reservation payment is kept once, and no duplicates are written

### Requirement: Preview matches the real schedule
The financing preview SHALL produce, for every modality, the same payments
the approval would generate, including the bank's `down_payment` row and the
single `full` payment, and its summary SHALL report `financed` as
`price − prima` for bank and `price − reserve` for cash.

#### Scenario: Bank preview
- **WHEN** the preview is requested for a bank plan of 300,000 with a 90,000
  prima and a 45,000 reserve
- **THEN** the payments list has reservation, `down_payment` and `full`
  rows, and the summary reports `financed` of 210,000
