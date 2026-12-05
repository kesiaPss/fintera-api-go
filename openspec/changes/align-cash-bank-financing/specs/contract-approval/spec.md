## ADDED Requirements

### Requirement: Approval never leaves a stuck contract
Contract approval SHALL be atomic with respect to the payment schedule: the
schedule is produced before the `approved` status is persisted, and a failure
SHALL leave the contract in its previous state.

#### Scenario: Retry after a failure
- **WHEN** an approval fails during schedule generation and is retried
- **THEN** the retry is processed as a first approval, not rejected with
  "contract cannot be approved in current state"

### Requirement: Repair action for approved contracts without a schedule
An admin SHALL be able to regenerate the payment schedule of an approved
contract that has no schedule. The regeneration SHALL keep existing payments
(including the reservation payment) and SHALL only create the missing ones.

#### Scenario: Repairing a bank contract with only its reservation
- **WHEN** the repair action runs on an approved bank contract whose only
  payment is the reservation
- **THEN** the missing payments are created with the contract's current
  amounts, applying the provisional bank date when no date is set

### Requirement: Bank date editing on approved contracts
An admin SHALL be able to set or update the bank payment date of an approved
bank contract from the API. The update SHALL reprogram only the pending
balance payment.

#### Scenario: Updating the bank date
- **WHEN** an admin updates `max_payment_date` on an approved bank contract
  with a pending full payment
- **THEN** the full payment's due date becomes the new date and other
  payments keep theirs
