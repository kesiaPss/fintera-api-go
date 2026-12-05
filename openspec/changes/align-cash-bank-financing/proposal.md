## Why

Direct financing already prices the reservation from the configured prima and
reserve percentages, but cash and bank contracts still fall back to the legacy
flat reserve minimum and the schedule ignores the prima entirely. On top of
that, approving a bank contract without a bank payment date persists the
contract as `approved` and then fails to build the schedule, leaving an
approved contract with no payments that can never be approved again.

## What Changes

- Payment schedule per modality (300,000 lot, prima 30%, reserve 50%):
  - **Cash**: once it declares a prima, reservation + prima balance + one
    full payment of `price − prima` due on the date the customer computes from
    a months selector (`cash_payment_due_months_min/max`, default 1–12).
    Legacy cash with no prima keeps reservation + one full payment of
    `price − reserve`.
  - **Bank**: reservation (45,000) + prima balance (45,000) + one full
    payment (210,000) for `price − prima`.
- The reserve for cash and bank is derived from the policy prima
  (`down_payment_min_percent` of the price) and `reservation_min_percent`; the
  flat `reservation_min_amount` applies to no modality anymore.
- Bank contracts carry a prima and are validated with the same prima and
  reserve rules as direct contracts; cash mirrors bank once it declares a
  prima and keeps the policy-prima reserve rule without one.
- A bank contract approved without a bank payment date gets a **provisional
  date** from the policy, stored on the contract, so the schedule can be
  generated.
- Approval is atomic: the schedule is generated before the `approved` status
  is persisted, so a failure never leaves an approved contract without
  payments.
- The bank payment date can be updated after approval; only the pending full
  payment is rescheduled, never paid ones.
- A repair path regenerates the missing schedule for approved contracts that
  have no payments, without duplicating existing ones.
- A new finance setting `bank_payment_due_months` (1–100 months, default 4)
  sets the provisional window for the bank's balance payment; the prima
  complement keeps its own configured window.
- The financing preview answers the same rules for bank and cash.

## Capabilities

### New Capabilities
- `payment-schedule`: schedule generation and preview per financing modality
  (direct, bank, cash), including the derived reserve/prima amounts, the
  provisional bank date and rescheduling the pending balance payment.
- `contract-approval`: atomic approval (schedule before status), and the
  repair path for approved contracts that are missing their schedule.

### Modified Capabilities
- `customer-settings`: the general settings singleton gains the
  `bank_payment_due_months` finance field, validated and exposed like the other
  due windows.

## Impact

- `internal/services/payment_schedule_service.go` — modality branches,
  provisional bank date, preview summary.
- `internal/services/contract_service.go` — `Approve` ordering, schedule
  regeneration for stuck contracts, rescheduling on date change.
- `internal/services/contract_pricing.go` — pricing rules applied to bank.
- `internal/handlers/contract_handler.go` — create/update/approve guards,
  repair endpoint, date update on approved contracts.
- `internal/handlers/financing_preview_handler.go` — unchanged inputs; the
  generated schedule changes.
- `internal/models/general_settings.go`,
  `internal/services/general_settings_service.go`,
  `internal/handlers/general_settings_handler.go` and migration
  `000055_add_bank_payment_due_months` — the new bank payment window.
- Tests: `payment_schedule_service_test.go`, `contract_pricing_test.go`,
  contract service/handler tests, settings service tests.
