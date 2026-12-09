## Purpose

Keep overdue interest accrual consistent with payment state and the contract
balance: interest is recorded in the ledger and on the payment together, skips
payments that were settled in the meantime, and the cached contract balance
reflects the ledger after every accrual run.

## ADDED Requirements

### Requirement: Interest accrual is atomic per batch

For each batch of overdue payments, the ledger interest entries and the
payment interest amounts SHALL be written in one transaction. A failure SHALL
leave neither written for that batch.

#### Scenario: Ledger write fails mid-batch

- **GIVEN** a batch of overdue payments and a failure while writing payment interest
- **WHEN** the accrual run processes that batch
- **THEN** no ledger interest entry for that batch persists
- **AND** the run reports the error

### Requirement: Interest skips payments settled during the run

Before writing interest, accrual SHALL re-check each payment's status inside the
transaction and SHALL NOT accrue interest on a payment that is no longer
pending.

#### Scenario: Payment approved after the batch was read

- **GIVEN** a payment read as overdue and approved before its batch is written
- **WHEN** accrual writes the batch
- **THEN** no interest entry is created for that payment

### Requirement: Contract balance is refreshed after accrual

After accrual writes interest for a contract, the contract's cached balance
SHALL equal the sum of its ledger entries.

#### Scenario: Interest added to a contract

- **GIVEN** a contract with a cached balance and a newly accrued interest entry
- **WHEN** the accrual run completes
- **THEN** the cached balance equals the ledger sum for that contract
