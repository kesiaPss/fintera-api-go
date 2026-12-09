## ADDED Requirements

### Requirement: Bank catalog

The API SHALL store a bank registry with a unique name, a reference
down-payment percentage between 0 and 100, and an active flag. Admins and
collaborators SHALL be able to list, create, update and deactivate banks through
`/api/v1/banks`; names are unique and the percentage is required.

#### Scenario: Create a bank

- **WHEN** an admin creates a bank named "BAC Credomatic" with a reference
  percentage of 10
- **THEN** the bank is stored as active and returned with its id

#### Scenario: Duplicate name

- **WHEN** an admin creates a bank whose name already exists
- **THEN** the request is rejected with `400` and no bank is stored

#### Scenario: Invalid percentage

- **WHEN** a bank is created or updated with a percentage below 0 or above 100
- **THEN** the request is rejected with `400`

#### Scenario: Deactivate instead of delete

- **WHEN** an admin deactivates a bank
- **THEN** the bank remains stored, is returned with `active: false`, and is no
  longer offered for new financing

### Requirement: Public bank listing

`GET /api/v1/public/banks` SHALL return the active banks only, ordered by name,
with `id`, `name`, `reference_down_payment_percent` and `active`. Deactivated
banks SHALL NOT be returned.

#### Scenario: Active banks are listed

- **WHEN** a client requests the public bank listing
- **THEN** only active banks are returned with their reference percentage

### Requirement: Bank financing references a registry bank

A contract with `financing_type=bank` SHALL store the selected bank as a
nullable `bank_id` foreign key and SHALL derive `bank_name` from the registry.
Creation and updates SHALL reject an inactive or unknown `bank_id` with `400`.
Legacy contracts MAY keep `bank_id` null and their stored free-text `bank_name`.

#### Scenario: Bank contract stores the registry bank

- **WHEN** a bank reservation is created with the id of an active bank
- **THEN** the contract stores `bank_id` and the registry bank's name

#### Scenario: Unknown or inactive bank

- **WHEN** a bank reservation is created with an id that does not exist or is
  inactive
- **THEN** the request is rejected with `400` and no contract is created

#### Scenario: Free text is rejected for new bank contracts

- **WHEN** a bank reservation is created without `bank_id`
- **THEN** the request is rejected with `400`

#### Scenario: Legacy bank contract still reads

- **WHEN** a contract created before this change has no `bank_id`
- **THEN** it keeps its stored `bank_name` and remains readable and filterable
