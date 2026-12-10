## Purpose

Let clients narrow the contract list to one financing modality and, for bank
financing, to the bank or financier the customer named, while keeping the KPI
row consistent with the filtered list.

## ADDED Requirements

### Requirement: Filter contracts by financing type

`GET /contracts` SHALL accept a `financing_type` query parameter restricted to
`direct`, `bank` or `cash`. The comparison SHALL be case-insensitive and
trimmed. An empty value SHALL leave the list unfiltered. An unknown value SHALL
be ignored.

#### Scenario: Filter by bank financing

- **WHEN** a client requests `/contracts?financing_type=bank`
- **THEN** only contracts with `financing_type=bank` are returned

#### Scenario: Unknown modality

- **WHEN** a client requests `/contracts?financing_type=lottery`
- **THEN** the filter is ignored and the unfiltered page is returned

### Requirement: Filter contracts by bank name

`GET /contracts` SHALL accept a `bank_name` query parameter and return only the
contracts whose `bank_name` contains the value, case-insensitively. An empty
value SHALL leave the list unfiltered.

#### Scenario: Partial bank name

- **WHEN** a client requests `/contracts?financing_type=bank&bank_name=atl`
- **THEN** bank contracts whose stored bank name contains "atl" (any casing)
  are returned

### Requirement: Statistics respect the financing type

`GET /contracts/stats` SHALL accept the same `financing_type` parameter and
apply it to every contract-derived aggregate (status counts, active count,
pending balance, overdue amount and count). The reservations-without-contract
count SHALL remain global.

#### Scenario: Counts for one modality

- **WHEN** a client requests `/contracts/stats?financing_type=cash`
- **THEN** the status counts and money aggregates only include cash contracts

#### Scenario: Bank name does not affect statistics

- **WHEN** a client requests `/contracts/stats?bank_name=atl`
- **THEN** the counts are unchanged because only `financing_type` scopes them
