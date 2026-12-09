## Purpose

Guarantee that concurrent approve, reject and undo requests on the same payment
are serialized, so a payment's ledger effect is applied at most once and every
request observes the state written by the request that won.

## ADDED Requirements

### Requirement: Concurrent approvals apply once

Approving a payment SHALL lock the payment row for the duration of the state
check, the payment update and the ledger write. A second approval of the same
payment that starts while the first is in progress SHALL NOT apply a ledger
credit.

#### Scenario: Two admins approve the same payment at once

- **GIVEN** a pending payment and two concurrent approval requests from different admins
- **WHEN** both requests are processed
- **THEN** exactly one request succeeds with the approved payment
- **AND** the other request receives the invalid-state response
- **AND** the contract ledger contains one credit for the payment

#### Scenario: Approval waits for an in-flight rejection

- **GIVEN** a pending payment with an in-flight rejection
- **WHEN** an approval request for the same payment arrives
- **THEN** the approval observes the rejected state and receives the invalid-state response

### Requirement: Reject and undo use the same serialization

Rejecting and undoing a payment SHALL serialize on the same payment row lock as
approval, and every payment action SHALL re-check the payment's state after the
lock is acquired.

#### Scenario: Undo races with approve

- **GIVEN** a paid payment and concurrent undo and approve requests
- **WHEN** both are processed
- **THEN** the final payment state and the ledger are consistent with exactly one of the two actions having been applied
