# Seller Attribution

## Purpose

Guarantees that every contract in the system has exactly one assigned seller,
defines `contracts.seller_id` as the single source of truth for seller
attribution, and describes how attribution moves when a contract is
reassigned.

## ADDED Requirements

### Requirement: Every contract has an assigned seller

Every contract SHALL carry a non-null `seller_id` referencing an existing
user with the seller role, enforced by the database schema and by every
creation and assignment path.

#### Scenario: Reservation created while sellers exist

- **WHEN** a reservation is created through any flow (customer portal,
  referral link, back office) and at least one active seller exists
- **THEN** the contract persists with a `seller_id`

#### Scenario: Reservation created while no sellers exist

- **WHEN** a reservation is attempted while no active sellers exist
- **THEN** the API rejects the request with HTTP 503 and code
  `NO_ACTIVE_SELLERS`
- **AND** no contract row is persisted for that attempt

#### Scenario: Assignment rejected with an empty seller pool

- **WHEN** the assigned seller rejects an assignment and no other seller is
  available
- **THEN** the contract keeps the rejecting seller as its current `seller_id`
- **AND** the admin assignment backfill endpoint can offer the contract again
  later

#### Scenario: Pending assignment expires with an empty seller pool

- **WHEN** a pending assignment expires and no other seller is available
- **THEN** the contract keeps the expired seller as its current `seller_id`

#### Scenario: Legacy contracts without a seller

- **WHEN** the migration runs against contracts whose `seller_id` is null
- **THEN** contracts whose creator is a seller take their creator as seller
- **AND** the remaining contracts are distributed among active sellers
- **AND** the column becomes `NOT NULL` with a foreign key to `users`

### Requirement: Reassignment moves attribution to the new seller

When a contract is reassigned, the sale SHALL be attributed to the
reassigned seller only, and the previous seller SHALL NOT keep attribution in
seller-scoped counts.

#### Scenario: Contract reassigned from seller A to seller B

- **WHEN** an admin reassigns a contract from seller A to seller B
- **THEN** seller-scoped analytics count the contract for B only
- **AND** commission side effects continue to follow the reassigned seller

## MODIFIED Requirements

(none)
