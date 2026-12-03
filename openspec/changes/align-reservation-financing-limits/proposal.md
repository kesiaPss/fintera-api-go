## Why

A reservation is money the customer pays toward the down payment, so the amount
that still has to be financed is `price − prima`. The customer portal computes it
that way, but the API generated a schedule that charged the reservation twice: a
`reservation` payment, a `down_payment` payment for the **full** prima, and
installments amortizing `price − reserva − prima`. A contract approved through
the API therefore asked the customer for `precio + reserva` and showed a financed
amount smaller than the one the portal promised. The same double subtraction is
baked into the balance report and the contract PDF.

The reservation floor is also wrong in kind: `reservation_min_amount` is an
absolute figure, so it either swamps a small prima or is meaningless for a large
one, and it is only enforced on create — `PATCH` accepts a reservation below it.
Prima bounds and the installment count are not configurable at all.

## What Changes

- The payment schedule for direct financing applies the reservation to the prima:
  the `down_payment` row becomes `prima − reserva` (omitted when it is not
  positive) and the installments amortize `price − prima`. **BREAKING** for
  schedules generated before this change, which keep their stored rows.
- Bank and cash schedules are unchanged (reservation plus one balance payment at
  `max_payment_date`).
- New deployment-wide settings: `down_payment_min_percent` (20),
  `down_payment_max_percent` (80), `payment_term_min` (3), `payment_term_max` (24)
  and `reservation_min_percent` (50, a share of the prima), exposed by
  `GET /api/v1/settings` and validated by `PUT /api/v1/settings`.
- A new `ValidateContractPricing` rule runs on contract create (both the public
  portal endpoint and the authenticated one, which share the code path) and on
  `PATCH`: prima inside its percentage window, reservation inside its percentage
  share of the prima and never above it, term inside the configured range. Errors
  return `400` with `DOWN_PAYMENT_BELOW_MINIMUM`, `DOWN_PAYMENT_ABOVE_MAXIMUM`,
  `RESERVE_BELOW_MINIMUM_PERCENT`, `RESERVE_ABOVE_DOWN_PAYMENT` and
  `PAYMENT_TERM_OUT_OF_RANGE`, plus the numeric limits.
- The legacy absolute `reservation_min_amount` stops applying to contracts that
  carry a prima; it stays as the reservation floor for bank and cash, which have
  no prima to take a percentage of.
- Reports (`balance`, contract PDF, customer record PDF) compute the financed
  amount as `price − prima` and label the prima line to show the reservation is
  inside it.

## Impact

- `internal/models/general_settings.go`, `internal/services/general_settings_service.go`,
  `internal/handlers/general_settings_handler.go`: new keys, patch fields, response,
  policy snapshot and validation.
- `internal/database/migrations/000051_reservation_pricing_policy`: five columns on
  `general_settings`.
- `internal/services/payment_schedule_service.go`: direct-financing rows.
- `internal/services/contract_pricing.go` (new), `internal/services/contract_service.go`,
  `internal/handlers/contract_handler.go`: validation and error mapping.
- `internal/services/report_service.go`, `contract_pdf.go`, `balance_pdf.go`,
  `customer_record_pdf.go`: financed amount and labels.
- Consumers: FinteraUI and the FinteraWeb portal read the same settings and mirror
  the formula; no endpoint or payload shape changes.
