## MODIFIED Requirements

### Requirement: Contract creation document check

Before claiming a lot or writing any uploaded file, the API SHALL check the
documents required by the deployment settings. When a required document is
missing, the API SHALL respond `422` with code `IDENTITY_DOCUMENTS_REQUIRED` and
the missing kinds. The income proof SHALL NOT be treated as a requirement. The
settings row SHALL be the only source of the requirement: no environment
variable SHALL override it.

#### Scenario: Missing identity document

- **WHEN** `require_identity_document` is `true` and the applicant has no DNI on
  file or in the request
- **THEN** the API responds `422` with `missing: ["dni"]`
- **AND** the lot is not claimed and no file is written

#### Scenario: Document already on file

- **WHEN** the applicant already has the required DNI on file
- **THEN** contract creation succeeds without re-uploading it

#### Scenario: Optional documents absent

- **WHEN** both document requirements are `false` and the request carries no
  identity documents
- **THEN** contract creation succeeds

#### Scenario: Income proof never blocks

- **WHEN** a request carries only the required DNI and RTN and no free-form
  attachment
- **THEN** contract creation succeeds

#### Scenario: Admin toggle always decides

- **WHEN** an admin saves any value for `require_identity_document` or
  `require_tax_document` through `PUT /api/v1/settings`
- **THEN** contract creation enforces exactly those stored values
- **AND** no environment configuration changes the outcome
