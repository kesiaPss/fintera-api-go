## Purpose

Make contract cancellation atomic and validated under a contract row lock, so a
cancellation cannot leave a contract cancelled while its payments or ledger say
otherwise, whether it was requested by an operator or by the unpaid-reservation
job.

## ADDED Requirements

### Requirement: Cancellation is atomic

Cancelling a contract SHALL update the contract, its unpaid payments and its
cached balance in one transaction. If any step fails, none of the changes SHALL
persist.

#### Scenario: Failure during payment update

- **GIVEN** a pending contract whose payment-status update fails
- **WHEN** cancellation is requested
- **THEN** the contract status, its note and its balance are unchanged
- **AND** the caller receives an error

### Requirement: Cancellation re-validates state under lock

Cancellation SHALL lock the contract row and check its state after the lock is
acquired. A contract that was approved or had a payment approved between the
initial read and the lock SHALL NOT be cancelled.

#### Scenario: Voucher approved during cancellation

- **GIVEN** a submitted reservation and a concurrent payment approval on the same contract
- **WHEN** cancellation and approval run at the same time
- **THEN** the outcome is consistent: either the cancellation succeeds and the approval is rejected, or the approval succeeds and the cancellation is rejected

#### Scenario: Late receipt upload after cancellation

- **GIVEN** a cancelled contract whose pending payment was marked cancelled
- **WHEN** a seller uploads a receipt for that payment and an admin tries to approve it
- **THEN** both the upload and the approval are rejected
- **AND** the payment stays cancelled and the ledger is unchanged

### Requirement: Unpaid-reservation release uses the same path

The scheduled release of unpaid reservations SHALL cancel each reservation
through the same locked, atomic cancellation used by the HTTP endpoint. A
failure on one reservation SHALL NOT stop the others.

#### Scenario: One reservation fails during release

- **GIVEN** three unpaid reservations where the second cancellation fails
- **WHEN** the release job runs
- **THEN** the first and third reservations are cancelled
- **AND** the failure is logged with the contract identifier
