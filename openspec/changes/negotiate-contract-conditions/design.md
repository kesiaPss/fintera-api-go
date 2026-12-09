## Context

See `proposal.md` for motivation. Current state that shapes the approach:

- `ContractHandler.Update` only accepts schedule-changing fields while the
  contract is `pending`, `rejected` or `submitted`; approved contracts can only
  change `max_payment_date` through `UpdatePaymentDate`.
- `PaymentScheduleService.GenerateSchedule` builds the plan from
  `Amount`, `DownPayment`, `ReserveAmount`, `PaymentTerm` and the policy snapshot;
  direct installments use `math.Floor` with the first row absorbing the remainder.
- `ContractService.RepairSchedule` shows the keep-existing-rows pattern;
  `Reassign` shows the transaction pattern (`runInTx` +
  `FindByGUIDWithDetailsForUpdate`) and the audit convention
  (`AuditService.Log(ctx, actor, "REASSIGN", "Contract", id, details, …)`).
- `ValidateContractPricing` already enforces the prima window and the reservation
  share with typed `PricingError` codes mapped by `writePricingError`.
- The ledger is authoritative (`EntryTypeAdjustment` exists); `contracts.balance`
  is a cache recomputed from `LedgerRepository.CalculateBalance`.
- Settings live in the singleton `general_settings` row with a process-wide
  `SettingsPolicy` snapshot; the latest migration is `000058`.
- Prerequisite: `align-reservation-financing-limits` is implemented but not
  archived; its `contract-pricing` and financing-limit requirements must be synced
  into main specs before this change archives.

## Goals / Non-Goals

**Goals:**

- One transactional endpoint that corrects price and prima after approval without
  touching paid money.
- Deterministic regeneration the FinteraUI preview can mirror.
- Ledger, balance and audit stay consistent with the negotiated price.

**Non-Goals:**

- Editing the term, the reservation or the financing type (the sheet keeps them
  read-only).
- Adjusting pending reservations (the existing `PATCH` path covers them).
- Changing the lot's listed price: the negotiated price is contract-specific.
- Reworking legacy schedule generation rounding (only regeneration uses the new
  cents rule).

## Decisions

### 1. Endpoint and authorization

`admin.PATCH("/contracts/:guid/conditions", h.Contract.AdjustConditions)` in the
admin group of `cmd/api/main.go`, next to the assignment/reminder routes. The
handler parses the GUID, loads the contract, binds
`{ lot_price, down_payment_percent }` and calls one service method. Sellers and
customers get `403` from the route group. Swagger annotations follow the
surrounding handlers.

### 2. Service method and transaction

`ContractService.AdjustConditions(ctx, guid, input)` runs inside `runInTx` and
locks the contract with `FindByGUIDWithDetailsForUpdate`, mirroring `Reassign`.
Steps inside the transaction:

1. Guard state: only `approved`/`signed`; otherwise a typed state error (`422`).
2. Load payments; any `submitted` row → typed `PAYMENTS_IN_REVIEW` error (`409`).
3. Compute `prima = round2(lot_price × percent / 100)`; build a candidate contract
   with the new `Amount`/`DownPayment` and run `ValidateContractPricing` so the
   prima window and the reservation share reuse the existing codes.
4. Persist the contract amount and prima.
5. Write one ledger `adjustment` entry for `newAmount − oldAmount` (skip when 0),
   recompute the balance cache from the ledger.
6. Regenerate the unpaid rows (decision 3).
7. `AuditService.Log(ctx, actorID, "ADJUST_CONDITIONS", "Contract", id, details…)`
   with old/new price, old/new prima percent and amount, and the regenerated count.

The actor comes from the authenticated admin (middleware context), like the other
admin handlers.

### 3. Regeneration algorithm

- Keep every `paid` row and the `reservation` row regardless of status.
- Delete the remaining unpaid rows (`pending`, `rejected`, `readjustment`).
- Anchor = earliest due date among the deleted rows; when none exists, fall back
  to the policy window from `BusinessNow`.
- Direct: reissue the prima balance (`prima − reserva`, omitted when ≤ 0) at the
  anchor, then monthly installments starting one month after the anchor. The
  installments amortize `financed − paid installments` over
  `term − paid installments`; base = `round2(remaining / remaining term)` and the
  last installment absorbs the remainder so the plan sums exactly.
- The unpaid reservation row follows the new reservation amount (removed at
  zero); a paid or submitted reservation blocks the change. A save that changes
  no value returns the contract without writing the ledger, schedule or audit.
- Bank/cash: reissue the prima balance at the anchor and the single balance
  payment at `max_payment_date` (resolve the provisional bank date when missing,
  as `RepairSchedule` does).
- A helper on `PaymentScheduleService` (e.g. `RegenerateUnpaid`) owns this so the
  approval generator and the adjustment share the row shapes.

Trade-off: legacy generation keeps `math.Floor` + first-row remainder; regeneration
uses cents + last-row remainder to match the FinteraUI preview. Stored legacy rows
are never rewritten except by an explicit adjustment.

### 4. Settings and migration

- Add `DownPaymentDefaultPercent float64` (column `down_payment_default_percent`,
  default 50) to the model, patch struct, response and `SettingsPolicy`; change
  `DefaultDownPaymentMinPercent` to 10.
- `validateGeneralSettings`: percentage inside 0–100 and inside
  `[min, max]`; policy snapshot clamps a missing/legacy default into the range.
- Migration `000059_down_payment_default_percent`: add the column with default 50;
  `UPDATE general_settings SET down_payment_min_percent = 10 WHERE
  down_payment_min_percent = 20` so deployments that never changed the reference
  adopt the new floor. Down: drop the column and restore 20 where the value is 10.

### 5. Errors and response

- Pricing failures reuse `writePricingError` (`400` + code + limits).
- State guard → `422 {error}`; review guard → `409 {error, code:
  PAYMENTS_IN_REVIEW}`; invalid price → `400`.
- Success → `200 {contract: ToResponse(), message}`; the UI reloads the contract
  and schedule through the existing GET, so no new payload shape is required.

## Risks / Trade-offs

- **Concurrent receipt submission** → the row lock plus the `submitted` guard
  inside the transaction reject the adjustment instead of discarding a review.
- **Rounding drift between preview and stored rows** → regeneration and the UI
  preview share the cents rule; legacy rows keep their stored amounts.
- **Reservation larger than the negotiated prima** → pricing validation rejects
  with the existing codes instead of silently breaking the reserve share.
- **Balance cache divergence** → the cache is recomputed from the ledger inside
  the same transaction; reports read the ledger/amounts, not the cache.
- **Migration lowering a deliberate 20% minimum** → the update only touches rows
  equal to the old reference value; an admin who saved 20 intentionally keeps it
  until they change it (documented in the migration comment).

## Migration Plan

1. Sync/archive `align-reservation-financing-limits` into main specs.
2. Ship migration `000059` + settings key/validation/response/policy.
3. Ship the service/handler/route and tests; regenerate Swagger.
4. FinteraUI enables the sheet once the endpoint answers (it hides the action on
   `404/405`).
5. Rollback: revert the route/handler/service; the settings column is additive and
   safe to keep; the down migration restores the previous reference minimum.

### 6. Approve with negotiated conditions

`ContractHandler.Approve` reads an optional body (`ContentLength != 0`) with
`lot_price`, `down_payment_percent`, `reserve_amount` and `payment_term`. If no
field is present it keeps calling `ContractService.Approve` untouched. Otherwise
it calls `ApproveWithConditions`, which wraps the existing approval flow:

1. Load the contract and keep the `MayApprove` guard.
2. `applyApproveConditions`: if the reservation changes, load the payments and
   reject with `ErrReservationLocked` when the reservation row is `paid` or
   `submitted`; apply the price, compute the prima, set the reservation and term;
   run `ValidateContractPricing`.
3. Continue with the existing approval flow (commission, schedule generation,
   ledger, payments) using the negotiated values, so the schedule is generated
   with them and no partial second write is needed.

Errors: pricing → `400` with the shared codes; `RESERVATION_LOCKED` → `409`; the
rest stays `422`. An empty `{}` body is treated as "no conditions" so legacy
contracts whose stored values predate the pricing policy still approve.
