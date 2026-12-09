## Why

Real negotiations move the lot price and the down payment ("prima") after a
reservation is approved, but the API only accepts schedule-changing edits while a
contract is `pending`, `rejected` or `submitted`. An approved contract therefore
cannot be corrected without cancelling and recreating it, losing the reservation
payment and the audit trail. The FinteraUI change `negotiate-contract-conditions`
adds the adjustment sheet (`02i`) and needs a backend endpoint that recalculates
the plan and rewrites only the unpaid installments.

The prima policy also changes: direct financing defaults to half the lot price
and is negotiable down to a 10% floor, instead of the current 20% minimum with no
configured default.

## What Changes

- The approve endpoint SHALL accept optional negotiated values (price, prima,
  reservation and term) and apply them while approving, so a pending contract is
  reviewed and approved in one operation. Reservation changes are rejected once
  its payment is paid or awaiting review.
- New admin endpoint `PATCH /api/v1/contracts/:guid/conditions` accepting
  `{ lot_price, down_payment_percent }`. It applies to `approved` and `signed`
  contracts, recomputes the prima from the negotiated price, regenerates the
  unpaid schedule rows, keeps every paid row and the reservation row, writes a
  ledger adjustment for the price difference and one audit entry, all in a single
  transaction.
- Adjustment guards: contracts in any other state are rejected; a contract with
  payments in `submitted` (awaiting review) is rejected with `409`
  `PAYMENTS_IN_REVIEW`; the new prima must stay inside the configured percentage
  window and keep the reservation inside its share of the prima, reusing the
  existing pricing validation and error codes.
- Regeneration keeps the first unpaid due date as the anchor: direct financing
  reissues the prima balance and monthly installments (cents rounding, last
  installment absorbs the remainder); bank/cash reissue the prima balance and the
  single balance payment at `max_payment_date`.
- Settings: new `down_payment_default_percent` (50) exposed by
  `GET /api/v1/settings` and accepted by `PUT /api/v1/settings`, validated inside
  `[down_payment_min_percent, down_payment_max_percent]`. The reference minimum
  moves from 20 to 10; a migration lowers stored minima that still equal the old
  reference value. **BREAKING** for deployments relying on the 20% reference
  default.
- Reports and PDFs keep reading the stored contract amounts, so they follow the
  adjusted price without changes.

## Capabilities

### New Capabilities

- `contract-conditions`: admin adjustment of a contract's negotiated price and
  prima, schedule regeneration, ledger/balance reconciliation and audit.

### Modified Capabilities

- `customer-settings`: financing limit settings gain the default prima percentage
  and the 10% reference minimum, with range validation for the default.

## Impact

- `internal/models/general_settings.go`, `internal/services/general_settings_service.go`,
  `internal/handlers/general_settings_handler.go`: new key, patch field, response,
  policy snapshot and validation.
- `internal/database/migrations/000059_down_payment_default_percent`: new column
  and the conditional minimum migration.
- `internal/services/contract_service.go` (new `AdjustConditions`),
  `internal/services/payment_schedule_service.go` (regeneration helper),
  `internal/handlers/contract_handler.go`, `cmd/api/main.go` (admin route).
- Consumers: FinteraUI `negotiate-contract-conditions` calls the endpoint and
  reads the new setting; FinteraWeb may seed its wizard from the default.
- Prerequisite: `align-reservation-financing-limits` must be synced/archived so
  `contract-pricing` and the financing-limit requirements exist in main specs.
