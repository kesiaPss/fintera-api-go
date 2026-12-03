## ADDED Requirements

### Requirement: Paginated payments list

`GET /api/v1/payments` SHALL return a paginated list of payments with
`payments` and `pagination` keys, filterable by `status`, `start_date` and
`end_date`.

#### Scenario: Filter by status

- **WHEN** the request includes `status=paid`
- **THEN** only payments with that status are returned

#### Scenario: Filter by date range

- **WHEN** the request includes `start_date` and/or `end_date`
- **THEN** only payments whose payment date (or due date when unpaid) falls
  inside the range are returned

### Requirement: Payments search by applicant, lot, project or description

The payments list SHALL match `search_term` (or `search`/`applicant`) against
the applicant's name, email, phone and identity, the payment description, the
lot name and address, and the project name and address, case-insensitively.

#### Scenario: Search by applicant name

- **WHEN** `search_term` matches part of the applicant's name
- **THEN** payments of contracts belonging to that applicant are returned

#### Scenario: Search by lot or project

- **WHEN** `search_term` matches the lot name/address or project name/address
- **THEN** payments of contracts tied to that lot or project are returned

### Requirement: Payments search matches contract numeric id or guid

The payments list SHALL also match `search_term` against the contract's
numeric ID and the contract's GUID, case-insensitively.

#### Scenario: Search by contract numeric id

- **WHEN** `search_term` matches the text form of a contract's numeric ID
  (e.g. "135")
- **THEN** payments belonging to that contract are returned

#### Scenario: Search by contract guid

- **WHEN** `search_term` matches a contract's GUID (e.g. "ab00d37c-...")
- **THEN** payments belonging to that contract are returned

#### Scenario: No match

- **WHEN** `search_term` matches no applicant, lot, project, description,
  contract id or guid
- **THEN** an empty list with total 0 is returned
