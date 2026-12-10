## Context

`GeneralSettings` has carried `require_identity_document`,
`require_tax_document` and `require_income_proof` in Go since the financing
preview change, but no migration ever created those columns. The settings
repository persists the row with `db.Save`, which writes every mapped column,
so saving any finance section fails with `SQLSTATE 42703`. The deployment does
not want the income-proof requirement at all.

The backend is Go/Gin/GORM with paired golang-migrate files. The admin portal
and the customer site consume the settings payload directly.

## Goals / Non-Goals

**Goals:**

- Make saving the finance settings work against a migrated database.
- Persist only the DNI and RTN requirements.
- Remove the income-proof setting from the API, the services and both
  frontends.
- Keep the settings row as the only source of the DNI/RTN requirement: the
  legacy `IDENTITY_DOCUMENTS_REQUIRED` override is removed by the follow-up
  change `remove-identity-documents-env-override`.

**Non-Goals:**

- Reworking the `Save`-based settings repository.
- Changing how identity documents are stored or served.
- Adding an `income` document kind or an upload slot for it.

## Decisions

**Add migration `000054`, not `000052` or `000053`.**
The planned `000052_document_requirement_settings` was never added, and `000053`
is already taken by another workstream. `000054` adds
`require_identity_document` and `require_tax_document` with `DEFAULT TRUE`, so
existing rows keep the current intended behaviour. The up migration does not add
`require_income_proof`; a manually-created column on some deployment is left
untouched and unused.

**Remove the field from the API instead of keeping it as a no-op.**
`require_income_proof` disappears from the model, patch, response and policy
snapshot. Gin ignores unknown JSON fields, so an older frontend that still sends
it receives a normal 200 instead of a 400. Keeping a dead field would leave the
toggle discoverable, which is exactly what the deployment wants removed.

**Simplify the document check to DNI/RTN.**
`RequiredKinds`, `MissingKinds` and `CheckRequirement` no longer return or accept
an income marker or an attachment count. Contract creation keeps checking
before it claims the lot or writes files, so the `422` contract is unchanged
except that `missing` can only contain `dni` or `rtn`.

**Remove the UI in both frontends.**
The admin portal removes the third toggle, its defaults, payload entry and
locale strings. The customer site removes the field from its settings snapshot
and `documentRequirements`; it never collected an income file.

## Risks / Trade-offs

- **Old frontend still shows the toggle** → The field is ignored server-side, so
  the setting has no effect; the coordinated UI deploy removes it.
- **Migration rollback drops the toggles** → The down migration removes the two
  columns; a rollback also requires rolling back the API, which then uses the
  defaults again.
- **A deployment already created `require_income_proof` manually** → The column
  stays but is not mapped; no code writes or reads it.

## Migration Plan

1. Apply `000054_document_requirement_settings` before deploying the new API.
2. Deploy the API and both frontends together.
3. Rollback: revert the API/frontends, then run `migrate down` to drop the two
   columns. The settings fall back to their defaults.
