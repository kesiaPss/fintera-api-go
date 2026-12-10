## Why

The current financing policy cannot express the business rules: bank financing uses one global prima window (20%–80%), so banks that require 10/15/20% are rejected; there is no catalog of accepted banks; direct financing is sold at the same price as cash even though it must carry a markup; and receipts do not record the bank that originated the payment. This change makes the pricing policy configurable and adds the bank registry that financing and receipts share.

## What Changes

- Add deployment settings `reservation_target_amount` (default 100000) and `direct_financing_markup_percent` (default 10), exposed by `GET /api/v1/settings`.
- Add a per-project `direct_financing_markup_percent` snapshotted from the deployment setting when the project is created, editable through project create/update, and backfilled to 0 for existing projects. Direct contracts use the project percentage; existing contracts are untouched.
- Add a `banks` registry (name, reference down-payment percent, active flag) with admin CRUD and a public active-only listing. Bank financing requires an active registry bank: the contract stores `bank_id` and derives `bank_name`; the prima becomes fixed at `price × reference_percent`, overriding the global prima window. **BREAKING**: bank contracts no longer accept a free-text `bank_name`; clients must send `bank_id`.
- Direct financing price is the lot price plus the project markup, rounded to the nearest 1,000. Installments are rounded to the nearest 100 and the last installment absorbs the remainder (currently the first does). Cash and bank keep the list price. Negotiated prices are net and are not marked up again.
- Payment receipts require a bank reference: a registry `bank_id` or, for "other" banks, a free-text `bank_name`. Receipt uploads without a bank reference are rejected. Payment responses expose both fields.
- The reserve target is a client seeding rule; the API only exposes the setting and keeps today's percent-of-prima validation.

## Capabilities

### New Capabilities
- `bank-registry`: admin-managed catalog of accepted financing banks, their reference down-payment percentage, activation, and public listing.
- `payment-receipts`: receipt uploads carry the bank that originated the payment, as a registry reference or a free-text "other" name.

### Modified Capabilities
- `customer-settings`: adds `reservation_target_amount` and `direct_financing_markup_percent`.
- `contract-pricing`: direct markup and rounding, project-level markup, and fixed bank prima derived from the registry.

## Impact

- Migrations after `000059`: `general_settings` columns, `projects.direct_financing_markup_percent`, `banks` table, `contracts.bank_id`, `payments.bank_id`/`bank_name`.
- New model/repository/service/handler/routes for the bank registry, registered in `NewRepositories`, `NewServices`, `NewHandlers` and `setupRouter`.
- Pricing: `ContractService.Create`, `applyApproveConditions`/`AdjustConditions`, `FinancingPreviewHandler.previewContract`, `ValidateContractPricing`, `PaymentScheduleService.GenerateSchedule`/`UpdateReceipt`/`RebuildUnpaid`.
- Receipts: `receiptDetailsFromRequest`, `PaymentService.UpdateReceipt`, `PaymentResponse`, payment list filters.
- Swagger docs regenerate with `make swagger`; contract and payment responses gain bank fields.
- FinteraUI and FinteraWeb consume the new settings, the public banks endpoint and the response fields.
