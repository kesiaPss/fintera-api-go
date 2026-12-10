## ADDED Requirements

### Requirement: Required documents at contract creation

Creating a contract SHALL require the documents the deployment marks required:
`require_identity_document` for the DNI, `require_tax_document` for the RTN and
`require_income_proof` for an income proof. A document already on file for the
applicant satisfies its requirement, and any free-form attachment carried by the
request satisfies the income proof. The check SHALL run before the lot is
claimed or any file is written.

#### Scenario: Missing required identity document

- **GIVEN** `require_identity_document` is true and the applicant has no DNI
- **WHEN** a contract is created without one
- **THEN** the response is `422` with `code: IDENTITY_DOCUMENTS_REQUIRED` and
  `missing: ["dni"]`, and no contract or lot hold is created

#### Scenario: Optional documents stay optional

- **GIVEN** `require_tax_document` is false
- **WHEN** a contract is created without an RTN
- **THEN** the contract is created

#### Scenario: Documents already on file

- **GIVEN** `require_identity_document` is true and the applicant already has a
  DNI stored
- **WHEN** a contract is created without uploading one
- **THEN** the requirement is satisfied and the stored document is not replaced

#### Scenario: Income proof satisfied by an attachment

- **GIVEN** `require_income_proof` is true
- **WHEN** a contract is created carrying at least one free-form attachment
- **THEN** the income requirement is satisfied; without any attachment the
  response lists `income` among the missing kinds

### Requirement: Deployment flag compatibility

**Superseded by `remove-identity-documents-env-override`.** The legacy
`IDENTITY_DOCUMENTS_REQUIRED` override was removed: the settings row is the
only source of the DNI/RTN requirement, and no environment variable overrides
it. The income proof never existed as a requirement.

#### Scenario: Admin toggle always decides

- **GIVEN** any `require_identity_document` / `require_tax_document` values
  saved through `PUT /api/v1/settings`
- **WHEN** a contract is created
- **THEN** contract creation enforces exactly those stored values
- **AND** no environment configuration changes the outcome
