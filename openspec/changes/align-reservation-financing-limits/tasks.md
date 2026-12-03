## 1. Financing limit settings

- [x] 1.1 Add `down_payment_min_percent` (20), `down_payment_max_percent` (80),
  `payment_term_min` (3), `payment_term_max` (24) and `reservation_min_percent`
  (50) to the `GeneralSettings` model, patch, `Apply`, response and policy
  snapshot.
- [x] 1.2 Add migration `000051_reservation_pricing_policy` (up and down) for the
  five columns with their defaults.
- [x] 1.3 Validate the new fields in `PUT /api/v1/settings`: percentages inside
  0–100, prima minimum below the maximum, term bounds inside 1–360 and ordered;
  fall back to the defaults for out-of-range stored values when reading.
- [x] 1.4 Expose the keys in the public `GET /api/v1/settings` payload and add the
  fields to the update request binding.

## 2. Reservation applied to the prima

- [x] 2.1 Change the direct-financing branch of the schedule generator so the
  `down_payment` row is `prima − reserva`, skipped when not positive, keeping the
  wider due window when a reservation exists.
- [x] 2.2 Amortize installments over `price − prima` instead of
  `price − reserva − prima`.
- [x] 2.3 Leave the bank/cash branch unchanged.
- [x] 2.4 Add schedule tests: reservation reduces the prima row, installments sum
  to `price − prima`, the whole schedule reconciles with the lot price, and the
  prima row disappears when the reservation covers it.

## 3. Contract pricing validation

- [x] 3.1 Add `ValidateContractPricing` with a typed `PricingError` carrying the
  stable code and the numeric limits the client needs.
- [x] 3.2 Run it in `ContractService.Create` after the amount is resolved from the
  lot price and before the lot is claimed, so both the public and the
  authenticated endpoints are covered.
- [x] 3.3 Run it on the contract `PATCH` path for schedule-changing edits, which
  previously validated no reservation minimum at all.
- [x] 3.4 Map `PricingError` to `400 {error, code, …limits}` in the handler.
- [x] 3.5 Stop applying the absolute `reservation_min_amount` floor to contracts
  that carry a prima; keep it for bank and cash.
- [x] 3.6 Add tests for each error code, for the boundaries, for bank/cash skipping
  the percentage rules, and for a rejected create leaving the lot available.

## 4. Reports

- [x] 4.1 Compute the financed amount as `price − prima` in the balance report data
  and the contract PDF.
- [x] 4.2 Label the prima line as including the reservation in the balance,
  contract and customer record PDFs.
- [x] 4.3 Update the report expectations that encoded `price − reserva − prima`.

## 5. Verification

- [x] 5.1 `go build ./...` and `go test -count=1 ./...`.
- [x] 5.2 `gofmt -l` and `go vet ./...` clean.
- [ ] 5.3 Against a live database: migrate up, create a direct contract through the
  portal endpoint, approve it, and confirm the generated rows and the balance
  report agree with `price − prima`.
- [ ] 5.4 Confirm `PATCH` rejects a reservation below the configured share and that
  the stored contract is unchanged.
