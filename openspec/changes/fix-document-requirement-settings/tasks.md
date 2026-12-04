## 1. Database migration

- [x] 1.1 Add `000054_document_requirement_settings.up.sql` with
  `require_identity_document` and `require_tax_document` (`DEFAULT TRUE`).
- [x] 1.2 Add the reversible `000054_document_requirement_settings.down.sql`.
- [x] 1.3 Leave `000053` untouched.

## 2. Settings model and API

- [x] 2.1 Remove `RequireIncomeProof` / `DefaultRequireIncomeProof` from
  `internal/models/general_settings.go` (model, patch, response, policy,
  defaults and `ToPolicy`).
- [x] 2.2 Remove `require_income_proof` from the settings handler request and
  patch in `internal/handlers/general_settings_handler.go`.
- [x] 2.3 Confirm `GET/PUT /api/v1/settings` expose only
  `require_identity_document` and `require_tax_document`.

## 3. Contract-creation enforcement

- [x] 3.1 Make `IdentityDocumentService.RequiredKinds` return only DNI and RTN.
- [x] 3.2 Remove the income branch and the attachment count from
  `MissingKinds`/`CheckRequirement`.
- [x] 3.3 Update `ContractService.CheckIdentityRequirement` and
  `CreateWithIdentityDocuments`, and the handler call site.
- [x] 3.4 Remove `DocumentRequirementIncome` from `internal/services/errors.go`.

## 4. Backend tests

- [x] 4.1 Update settings handler tests for the removed field and the
  financing-save regression.
- [x] 4.2 Update identity-document and policy tests for the DNI/RTN-only
  signatures.
- [x] 4.3 Remove income-proof-only test cases and keep the DNI/RTN cases.

## 5. Frontends

- [x] 5.1 Admin portal: remove the income-proof toggle, defaults, payload entry,
  locale strings and tests.
- [x] 5.2 Customer site: remove the field from the settings snapshot,
  `documentRequirements`, comments and tests.

## 6. Docs and generated API docs

- [x] 6.1 Update `docs/architecture/api-and-auth.md` to drop the income proof.
- [x] 6.2 Update `docs/architecture/data-model.md` with the two settings columns
  and migration `000054`.
- [x] 6.3 Run `make swagger` and commit the regenerated `docs/` files.

## 7. Verification

- [x] 7.1 `go build ./...`
- [x] 7.2 `go test ./...`
- [x] 7.3 `make lint` (when golangci-lint is available)
- [x] 7.4 Apply `000054` with `make migrate-up` and save a finance section.
  Applied after `000053` landed; a real GORM `Save` against the migrated schema
  succeeds.
- [x] 7.5 Save the two document toggles and confirm the settings row updates.
