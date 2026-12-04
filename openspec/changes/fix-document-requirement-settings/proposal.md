## Why

Saving any section of the finance settings fails with `SQLSTATE 42703` because
`general_settings` has no `require_identity_document` or `require_tax_document`
column: the document-requirement migration was planned but never added, and
GORM's `Save` writes every model column. The deployment also no longer wants the
optional income-proof requirement.

## What Changes

- Add migration `000054_document_requirement_settings` with
  `require_identity_document` and `require_tax_document` (`DEFAULT TRUE`),
  leaving `000053` untouched.
- Remove `require_income_proof` from the settings model, patch, response, policy
  snapshot and defaults.
- Remove the income-proof branch from `IdentityDocumentService`; contract
  creation only requires DNI and/or RTN.
- Stop passing the free-form attachment count through the contract-creation
  document check.
- Update the admin portal and the customer site to remove the income-proof
  toggle, field, locale strings and tests.

## Capabilities

### New Capabilities

- `document-requirements`: per-deployment identity/tax document requirements
  and their enforcement when a contract is created.

### Modified Capabilities

None. The canonical `customer-settings` requirements are unchanged; the
document settings are specified by the new capability.

## Impact

- Database: one new migration pair on `general_settings`.
- API: `GET/PUT /api/v1/settings` no longer expose or accept
  `require_income_proof`; `422 IDENTITY_DOCUMENTS_REQUIRED` can only name `dni`
  or `rtn`.
- Code: `internal/models`, `internal/services`, `internal/handlers`,
  `internal/database/migrations`, plus the FinteraUI and customer-site
  repositories.
- No new dependencies. Existing clients that still send the field are ignored.
