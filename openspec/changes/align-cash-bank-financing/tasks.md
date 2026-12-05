## 1. Schedule generation

- [x] 1.1 Split the bank/cash branch in `internal/services/payment_schedule_service.go`: cash = reservation + one `full` payment of `amount − reserve`; bank = reservation + `down_payment` of `prima − reserve` + one `full` payment of `amount − prima`, falling back to the current two-row plan when the bank prima is zero.
- [x] 1.2 Add the provisional bank date: when a bank contract has no `max_payment_date`, set it to `now + DownPaymentDueDaysWithReservation` on the contract before generating. (Superseded by task 6.4: the window moves to the new `bank_payment_due_months` setting.)
- [x] 1.3 Update `Preview` summary: bank reports `financed = price − prima` and `prima_balance = prima − reserve`; cash reports `financed = price − reserve`.
- [x] 1.4 Update `internal/services/payment_schedule_service_test.go`: cash rows, bank rows with and without prima, provisional date, preview summary.

## 2. Pricing validation

- [x] 2.1 Extend `internal/services/contract_pricing.go`: bank contracts with a declared prima get the direct prima/reserve checks; cash gets the reserve range derived from the policy prima; zero-prima bank contracts keep today's skip.
- [x] 2.2 Remove the non-direct flat-minimum check in `internal/handlers/contract_handler.go`: the derived reserve rule is the only one (task 8.7).
- [x] 2.3 Update `internal/services/contract_pricing_test.go` and handler tests for bank/cash pricing codes.

## 3. Atomic approval

- [x] 3.1 Reorder `Approve` in `internal/services/contract_service.go`: FSM transition in memory → generate the schedule (with the provisional bank date) → persist status + ledger → create payments; on generation failure nothing is written.
- [x] 3.2 Add tests: forced schedule failure leaves the previous status and the approval can be retried; a successful bank approval without a date produces a full schedule.

## 4. Date update and repair

- [x] 4.1 Add a service method that updates `max_payment_date` and moves only pending `full` payments of bank/cash contracts to the new date.
- [x] 4.2 Relax the update guard in `internal/handlers/contract_handler.go`: allow `max_payment_date` edits for approved bank/cash contracts (keep reserve/prima/term edits restricted to pending states).
- [x] 4.3 Add the repair service method (regenerate missing payments, keep existing ones, apply the provisional bank date) and the admin endpoint `POST /projects/{p}/lots/{l}/contracts/{id}/schedule/repair` with audit logging; register it in `cmd/api/main.go`.
- [x] 4.4 Regenerate Swagger docs with `make swagger`.
- [x] 4.5 Tests: date update moves only the pending full payment; repair is idempotent and does not duplicate the reservation payment.

## 5. Verification

- [x] 5.1 `go build ./...`
- [x] 5.2 `go test ./...`
- [x] 5.3 `make lint` (golangci-lint) and `make security` if available
- [x] 8.7 Drop the flat `reservation_min_amount` from the bank/cash reserve rule: remove the non-direct check in the create handler; the derived reserve rule is the only one.

## 10. Cash mirrors bank with a months window

- [x] 10.1 Migration `000056_add_cash_payment_due_months` (up/down): `cash_payment_due_months` (default 6) on `general_settings`. The intermediate min/max consolidation (`000057`) was removed: those variants never shipped, so 0056 owns the final column.
- [x] 10.2 Model/patch/response/policy + defaults; service defaults and validation (1–100, `ErrInvalidCashPaymentWindow`); handler accepts the field.
- [x] 10.3 `GenerateSchedule`: cash with a prima produces reservation + `down_payment` + one `full` of `price − prima`; legacy cash without a prima keeps two rows. `Preview` summary mirrors bank for cash.
- [x] 10.4 `ValidateContractPricing`: cash with a prima gets the direct prima/reserve checks; without one keeps the policy-prima reserve rule.
- [x] 10.5 Tests: cash schedule rows (with/without prima), preview summary, settings validation; `make swagger`.
- [x] 10.6 Single admin-controlled months value: the customer and seller get no selector, the due date is today + `cash_payment_due_months`; spec updated to 1–100.

## 9. Verification

- [ ] 5.4 Manual check with a seeded deployment: create a bank reservation from the customer portal (no date), approve it, verify the three-row schedule and the provisional date; update the date from the admin and verify the pending payment moves.

## 6. Bank payment window setting

- [x] 6.1 Migration `000055_add_bank_payment_due_months` (up/down): `bank_payment_due_months INTEGER NOT NULL DEFAULT 4` on `general_settings`. The intermediate day-based consolidation (`000058`) was removed: those variants never shipped, so 0055 owns the final column.
- [x] 6.2 `internal/models/general_settings.go`: column + JSON field, request DTO, `SettingsPolicy` + snapshot, `DefaultBankPaymentDueMonths = 4`.
- [x] 6.3 `internal/services/general_settings_service.go`: validate 1–100 months; `internal/handlers/general_settings_handler.go`: accept the field.
- [x] 6.4 `ProvisionalBankDate` uses `BankPaymentDueMonths`, never falling before the prima-balance window; update the resolve tests.
- [x] 6.5 Settings service/handler tests for the new field; `make swagger`.
