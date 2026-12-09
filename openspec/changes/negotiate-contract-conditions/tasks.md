## 1. Prerequisites and settings

- [x] 1.1 Sync or archive `align-reservation-financing-limits` so `contract-pricing` and the financing-limit requirements exist in main specs; verify with `openspec validate --specs`
- [x] 1.2 Add `DownPaymentDefaultPercent` (50) to `internal/models/general_settings.go`, the patch struct, the response and `SettingsPolicy`; set `DefaultDownPaymentMinPercent` to 10 and clamp a missing default into the range; verify with model/policy tests
- [x] 1.3 Add migration `000059_down_payment_default_percent` (up: column default 50 + lower stored minima equal to 20; down: drop column + restore 20 where 10); verify the pair applies and rolls back on a dev database
- [x] 1.4 Validate the default inside `[min, max]` in `internal/services/general_settings_service.go` and accept/expose it in `internal/handlers/general_settings_handler.go`; verify with handler/service tests for the new key and the out-of-range rejection

## 2. Adjustment service

- [x] 2.1 Add `ContractService.AdjustConditions` with the transaction + row lock, the `approved`/`signed` state guard and the `submitted` payments guard (`PAYMENTS_IN_REVIEW`); verify with service tests for each rejected state and the review guard
- [x] 2.2 Compute the prima from the negotiated price, reject invalid prices and reuse `ValidateContractPricing` for the prima window and reservation share; verify tests for each pricing code and for a reservation above the new prima
- [x] 2.3 Add the unpaid-regeneration helper to `internal/services/payment_schedule_service.go` (keep paid + reservation rows, anchor at the first unpaid due date, cents rounding with last-row remainder, bank/cash balance at `max_payment_date`); verify with schedule tests for direct, bank and cash plans and the rounding sum
- [x] 2.4 Write the ledger `adjustment` entry for the price delta and recompute the balance cache inside the transaction; verify tests for increase, decrease, zero delta and unchanged paid total
- [x] 2.5 Write the `ADJUST_CONDITIONS` audit entry with old/new values and regenerated count, and prove a mid-transaction failure rolls everything back; verify with service tests using a failing repository step

## 3. Handler and route

- [x] 3.1 Add `ContractHandler.AdjustConditions` with Swagger annotations, GUID lookup, body binding and error mapping (`writePricingError`, `409`, `422`, `400`); verify with handler tests for success and each error shape
- [x] 3.2 Register `admin.PATCH("/contracts/:guid/conditions", …)` in `cmd/api/main.go`; verify seller/customer requests get `403` and admin requests reach the handler

## 4. Verification and documentation

- [x] 4.1 Run `go build ./...` and `go test -count=1 ./...` and fix any regression
- [x] 4.2 Run `gofmt -l .` and `go vet ./...` clean
- [x] 4.3 Regenerate Swagger (`make swagger`) and update `docs/architecture/domain-flows.md` / `api-and-auth.md` with the adjustment flow and the new setting
- [x] 4.4 Against a live database with FinteraUI: adjust a direct, a bank and a cash approved contract, confirm paid rows survive, the audit entry is written, the ledger/balance reconcile and the UI sheet previews match the stored plan

## 5. Approve with negotiated conditions

- [x] 5.1 Extend `ContractHandler.Approve` to accept the optional conditions body, treat an empty body as the direct approval path, and map `RESERVATION_LOCKED`/pricing errors; verify with handler tests
- [x] 5.2 Add `ApproveWithConditions` + `applyApproveConditions` (reservation lock, price/prima/reserve/term, `ValidateContractPricing`) and verify with service tests
- [x] 5.3 Add the approve-with-conditions requirement/scenarios and design notes; regenerate Swagger and update `domain-flows.md` / `api-and-auth.md`; run `go build ./...`, `go test ./...`, `gofmt` and `go vet`

## 6. Adjustment ranges and remaining-term regeneration

- [x] 6.1 Accept optional `reserve_amount` and `payment_term` in `PATCH /contracts/:guid/conditions`, reject reservation changes with `RESERVATION_LOCKED` when its payment is paid/submitted, and assign on the handler/service requests; verify with handler/service tests
- [x] 6.2 Regenerate unpaid installments over `financed − paid installments` and `term − paid installments`, update or remove the unpaid reservation row, skip writes/audit when no value changes, and include reservation/term in the `ADJUST_CONDITIONS` and approval audit details; verify with service tests
- [x] 6.3 Regenerate Swagger, update `domain-flows.md`, and run `go build ./...`, `go test -count=1 ./...`, `gofmt -l .` and `go vet ./...`
