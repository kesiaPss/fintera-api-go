## Context

`fix-document-requirement-settings` moved the DNI/RTN requirement into the
general-settings row (`require_identity_document`, `require_tax_document`,
defaults `true`) and exposed it through the settings portal. To keep the rollout
reversible it also kept a legacy override: when `IDENTITY_DOCUMENTS_REQUIRED` is
explicitly configured in the environment, it forces both requirements to the
same value, above whatever the admin saves.

Concretely today:

- `internal/config/config.go` loads `IdentityDocumentsRequired` and
  `IdentityDocumentsRequiredSet` from the environment.
- `internal/services/identity_document_service.go` stores them as
  `required` / `requiredSet`; `RequiredKinds()` starts from
  `models.SettingsPolicySnapshot()` and lets the env pair win when
  `requiredSet` is true.
- `internal/services/services.go` and `cmd/backfill/main.go` thread the two
  values through `NewIdentityDocumentService`.
- Five test files build the service with `required`/`requiredSet` to pin the
  legacy semantics.
- `.env.example` and `docs/guides/development.md` still advertise the variable.

The settings snapshot pattern (`Get()` on boot populates the process-wide
policy; every consumer reads it) is already how the prima limits, due days and
reminders work. Identity documents only differ because of this override.

## Goals / Non-Goals

**Goals:**

- Settings are the single source of truth for the DNI/RTN requirement; admin
  toggles always take effect.
- Remove `IDENTITY_DOCUMENTS_REQUIRED` from `.env.example` and all docs, and
  delete its config/service plumbing.
- Keep the `422` response shape (`code: IDENTITY_DOCUMENTS_REQUIRED`,
  `missing` kinds) unchanged.

**Non-Goals:**

- Any change to the settings schema, migrations, or endpoints.
- Changing the `IDENTITY_DOCUMENTS_REQUIRED` error-code string.
- Archiving `fix-document-requirement-settings` (only editing its artifacts so
  they no longer promise the override).

## Decisions

1. **Delete the override instead of documenting it away.** Leaving the env var
   half-documented keeps the failure mode where an admin toggles settings and
   nothing changes. Removing `required`/`requiredSet` from
   `IdentityDocumentService` and the fields from `config` makes the settings row
   the only input, matching `DownPaymentMinPercent` and the rest of the policy.
   Alternative considered: keep the code but drop it from `.env.example` —
   rejected because the undocumentged override is the actual bug.

2. **Constructor signature shrinks, tests seed the snapshot.**
   `NewIdentityDocumentService` loses its two trailing parameters. Tests that
   passed `required`/`requiredSet` now save and restore
   `models.SetSettingsPolicy`/`SettingsPolicySnapshot()` with
   `t.Cleanup`, the same pattern already used by
   `payment_schedule_service_test.go` and `contract_pricing_test.go`.
   Alternative: keep optional variadic parameters — rejected, dead API surface.

3. **Docs updated in the same change.** `docs/guides/development.md` (env
   table), `docs/architecture/api-and-auth.md` (settings/contract-creation
   sections), `docs/architecture/domain-flows.md` (contract flow) drop the env
   reference. The `fix-document-requirement-settings` design/spec/proposal are
   edited to remove the override scenario so archiving both changes produces a
   coherent spec.

## Risks / Trade-offs

- [Deployment with `IDENTITY_DOCUMENTS_REQUIRED=false` in its env file loses
  the override after this ships] → The stored settings (default `true`) then
  decide, so the requirement turns on unless an admin disables it. Call this
  out in the release notes; the deployment checklist is: remove the env var,
  verify `GET /api/v1/settings` before traffic.
- [Rollback] → Reverting the branch restores the override; no data or schema
  changes exist to undo, and settings values are preserved either way.
- [Local dev `.env` files carrying the flag] → Nothing crashes: the variable
  simply stops being read. `go vet`/grep checks confirm no other consumer.

## Migration Plan

1. Land the code + docs change on the branch; `go build ./...` and
   `go test ./...` must pass.
2. On deploy: remove `IDENTITY_DOCUMENTS_REQUIRED` from the environment
   (`development`, `production` env files, container definitions).
3. Verify the intended requirement state via `GET /api/v1/settings`
   (`require_identity_document` / `require_tax_document`).
4. Rollback: `git revert` the branch and re-add the env var if needed.

## Open Questions

(none)
