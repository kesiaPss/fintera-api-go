## ADDED Requirements

### Requirement: Document requirement settings

The API SHALL store and expose a deployment-wide requirement for the identity
document (`require_identity_document`, default `true`) and the tax document
(`require_tax_document`, default `true`) in the singleton general settings. The
API SHALL NOT expose, accept or persist `require_income_proof`.

#### Scenario: Defaults

- **WHEN** anyone requests `GET /api/v1/settings`
- **THEN** `require_identity_document` and `require_tax_document` are `true`
- **AND** the payload has no `require_income_proof` field

#### Scenario: Admin updates one requirement

- **WHEN** an admin sends `PUT /api/v1/settings` with
  `{"settings":{"require_identity_document":false}}`
- **THEN** the response has `require_identity_document: false`
- **AND** `require_tax_document` keeps its stored value

#### Scenario: Saving an unrelated finance section

- **WHEN** an admin saves reservation, down-payment or payment-term fields
- **THEN** the request succeeds and persists the values
- **AND** the response does not fail with a missing database column

#### Scenario: Older client sends the removed field

- **WHEN** a client sends `require_income_proof` in the update payload
- **THEN** the API ignores the unknown field and responds `200`
- **AND** the settings payload never exposes it again

### Requirement: Contract creation document check

Before claiming a lot or writing any uploaded file, the API SHALL check the
documents required by the deployment settings. When a required document is
missing, the API SHALL respond `422` with code `IDENTITY_DOCUMENTS_REQUIRED` and
the missing kinds. The income proof SHALL NOT be treated as a requirement.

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
