## 1. Config and service plumbing

- [x] 1.1 Remove `IdentityDocumentsRequired` and `IdentityDocumentsRequiredSet` from `internal/config/config.go` (struct fields, comments, and the two env reads).
- [x] 1.2 In `internal/services/identity_document_service.go`, drop the `required` / `requiredSet` fields and the two trailing constructor parameters; make `RequiredKinds()` return only `models.SettingsPolicySnapshot().RequireIdentityDocument` / `.RequireTaxDocument`; update surrounding comments.
- [x] 1.3 Update wiring in `internal/services/services.go` (drop the config arguments) and `cmd/backfill/main.go`; confirm `go build ./...` fails only in tests that still pass the old signature.

## 2. Tests

- [x] 2.1 Update `internal/services/identity_document_service_test.go`: remove `requiredSet` from the fixture helper and seed the settings snapshot (`models.SetSettingsPolicy` + `t.Cleanup`) where the flag previously forced semantics.
- [x] 2.2 Update `internal/services/identity_document_contract_test.go` (`newIdentityCreationFixtureWithOverride`) and `internal/services/financing_preview_test.go` (`newIdentityTestServiceWithOverride`) the same way.
- [x] 2.3 Update `internal/handlers/identity_document_handler_test.go` and `internal/services/document_requirement_policy_test.go`: delete scenarios that assert the env override, replace them with snapshot-based equivalents (settings decide; no override).
- [x] 2.4 Grep for `requiredSet`, `IdentityDocumentsRequired`, `IDENTITY_DOCUMENTS_REQUIRED` outside the 422 error-code string and openspec records; all remaining hits must be intentional.

## 3. Docs and openspec records

- [x] 3.1 Remove the `Identity documents` block (lines 15-18) from `.env.example`.
- [x] 3.2 Remove the `IDENTITY_DOCUMENTS_REQUIRED` row from the env table in `docs/guides/development.md`.
- [x] 3.3 Update `docs/architecture/api-and-auth.md` (settings/contract-creation sections and the requirement table) and `docs/architecture/domain-flows.md` (contract flow step) so the settings row is the only source.
- [x] 3.4 Edit `openspec/changes/fix-document-requirement-settings/` (`design.md`, `specs/document-requirements/spec.md`, `proposal.md`) to drop the env override scenario/decision so both changes archive to a coherent spec.

## 4. Verification

- [x] 4.1 `go build ./...` passes.
- [x] 4.2 `go test ./...` passes (full suite, including handlers and services).
- [x] 4.3 `make fmt` and `make lint` pass.
- [x] 4.4 `git diff` review: no unrelated files, no secrets, error-code string `IDENTITY_DOCUMENTS_REQUIRED` unchanged.
