## 1. Settings and project markup

- [x] 1.1 Add migration `000060_expand_general_settings_financing_policy` with `general_settings.reservation_target_amount` (default 100000), `general_settings.direct_financing_markup_percent` (default 10) and `projects.direct_financing_markup_percent` (default 0); verify `make migrate-up`/`-down` on a scratch database.
- [x] 1.2 Extend `internal/models/general_settings.go` (struct, patch, response, `SettingsPolicy`, defaults) with both settings and verify `go test ./internal/models/...` covers the defaults.
- [x] 1.3 Add defaulting, range validation and partial-update handling in `internal/services/general_settings_service.go` and the request struct in `internal/handlers/general_settings_handler.go`; verify settings service/handler tests cover defaults and invalid values.
- [x] 1.4 Accept and validate `direct_financing_markup_percent` in project create/update (`internal/services/project_service.go`, handlers/DTOs), copying the deployment default on create when omitted, and expose it in both admin and public project responses; verify project service/handler tests cover the snapshot, 0–100 validation and the public field.

## 2. Bank registry

- [x] 2.1 Add migration `000061_create_banks` with the unique name, reference percentage, active flag and timestamps; verify direction.
- [x] 2.2 Add `internal/models/bank.go`, repository interface/implementation, service (create/update/list/public list, name uniqueness, 0–100 validation, deactivate, delete guard) and register them in `repositories.go`/`services.go`; verify service tests.
- [x] 2.3 Add `internal/handlers/bank_handler.go` with admin/collaborator CRUD and the public active-only listing, register routes in `cmd/api/main.go`, and verify handler tests plus Swagger annotations.
- [x] 2.4 Extend the payment-instruction and contract bank-name helpers only where needed to share the registry lookup; verify no project payment-account behavior changes.

## 3. Contract bank reference and fixed prima

- [x] 3.1 Add migration `000062_add_contract_bank_id` (nullable FK, index) and the `BankID` field/response field on `internal/models/contract.go`; verify contract model tests.
- [x] 3.2 Parse and validate `bank_id` in contract create/update (`parseBankCreditDetails`/`Create`), require an active bank for `financing_type=bank`, and derive `bank_name`; verify handler/service tests for unknown, inactive, missing and legacy cases.
- [x] 3.3 Apply the fixed bank prima in `Create` and `applyApproveConditions`/`AdjustConditions`, add `DOWN_PAYMENT_PERCENT_FIXED_BY_BANK`, and keep the global window for contracts without `bank_id`; verify `contract_pricing_test.go` scenarios.
- [x] 3.4 Add `project_id`/`bank_id` to the preview handler, derive the bank prima and add `summary.list_price`; verify `financing_preview_test.go` and handler tests.
- [x] 3.5 Accept either the numeric project id or the project GUID in the preview `project_id` (the landing sends the GUID), update the Swagger annotation and docs, and add handler tests for the GUID and invalid cases; verify `go test ./...` and `make swagger`.

## 4. Direct markup and rounding

- [x] 4.1 Add the step-rounding and direct-markup helpers plus unit tests, including the nearest-1,000/100 cases and the tiny-financed fallback.
- [x] 4.2 Apply the project markup in `ContractService.Create` and `previewContract` and verify preview/creation parity tests.
- [x] 4.3 Change `GenerateSchedule` to round direct installments to 100 with the last row absorbing the remainder, make `Preview.Monthly` report the base installment, and update `RebuildUnpaid`; verify schedule tests for sums, last row and monthly summary.
- [x] 4.4 Confirm negotiated condition prices stay net (no markup) and that changing a project markup affects only new contracts; verify with service tests.

## 5. Receipt bank

- [x] 5.1 Add migration `000063_add_payment_receipt_bank` (`bank_id` nullable FK, `bank_name` 120, index) and model/response fields; verify payment model tests.
- [x] 5.2 Extend `receiptDetailsFromRequest`, `PaymentReceiptDetails`, `UpdateReceipt` and the service validation with the bank rules; verify tests for registry bank, "other" name, both-or-neither, unknown id and legacy receipts.
- [x] 5.3 Add the `bank_id` payment list filter and expose the fields in `PaymentResponse`; verify handler tests and Swagger output.

## 6. Verification and documentation

- [x] 6.1 Run `go build ./...` and `go test ./...`; fix any regressions.
- [x] 6.2 Run `make swagger` and confirm the generated docs include the new settings, banks, preview and receipt fields.
- [x] 6.3 Update `docs/architecture/data-model.md` and the contract/payment API notes with the new fields and codes; verify links and examples.
- [x] 6.4 Run `make lint` and `make security`; report any findings that predate this change.
