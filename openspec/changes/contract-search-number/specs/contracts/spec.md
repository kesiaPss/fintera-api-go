## ADDED Requirements

### Requirement: Paginated contracts list

`GET /api/v1/contracts` SHALL return a paginated list of contracts with
`contracts` and `pagination` keys, filterable by status, seller scope, lot,
project and creation/approval date ranges.

#### Scenario: Paginated response

- **WHEN** contracts exist and no page parameters are provided
- **THEN** the response includes the first page of contracts and a
  `pagination` object with the total count

### Requirement: Contracts search

The contracts list SHALL match `search_term` (or `search`) against the
applicant's name and email, the lot name, the project name, and the contract
GUID, case-insensitively.

#### Scenario: Search by applicant name

- **WHEN** `search_term` matches part of the applicant's name or email
- **THEN** contracts belonging to that applicant are returned

#### Scenario: Search by lot or project

- **WHEN** `search_term` matches the lot name or project name
- **THEN** contracts tied to that lot or project are returned

### Requirement: Contracts search matches the contract numeric id

The contracts list SHALL match an all-digits `search_term` against the
contract's numeric ID exactly (`contracts.id = <n>`), so the number shown in
the UI (e.g. `#56`) finds that contract and only that contract: lots whose
name contains the digits (e.g. `Lote 005`) and contracts whose id merely
contains them (e.g. `#156`) SHALL NOT match a numeric term. A `search_term`
with any non-digit character SHALL keep the substring matching below.

#### Scenario: Search by contract numeric id

- **WHEN** `search_term` is all digits and a contract has that numeric ID
  (e.g. "125")
- **THEN** exactly that contract is returned in the results

#### Scenario: Numeric term does not match lot names or partial ids

- **WHEN** `search_term` is "5" and other contracts reference "Lote 005" or
  hold numeric IDs containing 5 (e.g. #15, #156)
- **THEN** only the contract with numeric ID 5 is returned

#### Scenario: Non numeric term keeps substring matching

- **WHEN** `search_term` contains any non-digit character
- **THEN** the search matches applicant name and email, lot name, project
  name, the text form of the contract numeric id, and the GUID
  case-insensitively by substring

#### Scenario: Numeric id is not a substring trap

- **WHEN** `search_term` is "125" and no contract has numeric ID 125
- **THEN** an empty list with total 0 is returned
