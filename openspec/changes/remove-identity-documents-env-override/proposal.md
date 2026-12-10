## Why

The identity-document requirement is configured by the admin through the
general-settings portal (`require_identity_document` / `require_tax_document`),
but a legacy environment variable, `IDENTITY_DOCUMENTS_REQUIRED`, silently
overrides whatever the admin saves whenever it is explicitly set. That makes the
settings toggles appear broken (the admin flips them and nothing changes) and
forces every deployment to carry a rollout flag that `README`-level docs still
advertise in `.env.example`. The document requirements should work exactly like
every other policy field (prima limits, due days, reminders): the settings row
is the single source of truth.

## What Changes

- **BREAKING (ops)**: `IDENTITY_DOCUMENTS_REQUIRED` is no longer read. Any
  deployment that sets it must remove it and configure the requirement through
  `PUT /api/v1/settings` instead.
- Remove the `Identity documents` block from `.env.example` and its row from
  `docs/guides/development.md`.
- Remove `IdentityDocumentsRequired` / `IdentityDocumentsRequiredSet` from
  `internal/config`.
- Remove the `required` / `requiredSet` fields and constructor parameters from
  `IdentityDocumentService`; `RequiredKinds()` reads only
  `models.SettingsPolicySnapshot()`.
- Update wiring in `internal/services/services.go` and `cmd/backfill/main.go`.
- Migrate tests that forced the legacy flag to seed the settings snapshot
  instead (same pattern used by the prima/schedule tests).
- Update `docs/architecture/api-and-auth.md` and
  `docs/architecture/domain-flows.md`; resolve the active change
  `fix-document-requirement-settings`, whose design/spec/proposal describe the
  override.

The `422` error code `IDENTITY_DOCUMENTS_REQUIRED` is unrelated to the
environment variable and stays unchanged.

## Capabilities

### New Capabilities

(none)

### Modified Capabilities

- `document-requirements`: the "Explicit environment override" scenario is
  removed; the settings row is the only source for the DNI/RTN requirement.

## Impact

- `internal/config/config.go`, `internal/services/identity_document_service.go`,
  `internal/services/services.go`, `cmd/backfill/main.go` and their tests.
- Docs: `.env.example`, `docs/guides/development.md`,
  `docs/architecture/api-and-auth.md`, `docs/architecture/domain-flows.md`.
- OpenSpec: delta against `document-requirements` (currently only present as a
  delta in `fix-document-requirement-settings`); that change's artifacts are
  updated so the two changes do not contradict each other.
- Deployment note: environments with `IDENTITY_DOCUMENTS_REQUIRED=false` in
  their env file lose the override; the stored settings (default `true`) then
  decide the requirement.
