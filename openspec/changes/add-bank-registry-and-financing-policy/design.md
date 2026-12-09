## Context

See `proposal.md` for the motivation and the specs for the required behavior.
The relevant current state:

- `general_settings` is a typed singleton row (`internal/models/general_settings.go`) mirrored into `models.SettingsPolicySnapshot()`, which pricing reads without touching the database.
- Prices are established only server-side: `ContractService.Create` uses `lot.EffectivePrice()`, `applyApproveConditions`/`AdjustConditions` set negotiated amounts, and `FinancingPreviewHandler.previewContract` builds a hypothetical contract from query parameters.
- `PaymentScheduleService.GenerateSchedule` floors direct installments to whole units and gives the remainder to the **first** row; `RebuildUnpaid` uses two-decimal rounding and gives the remainder to the **last** row.
- Contracts store free-text `bank_name`; there is no bank table. Receipts are uploaded through `receiptDetailsFromRequest`, which both the authenticated and public endpoints call.
- Migrations are immutable paired SQL files; the next free sequence is `000060`.

## Goals / Non-Goals

**Goals:**

- Keep pricing validation, preview and schedule generation sharing one code path so the wizard, the contract and the reports cannot disagree.
- Make the rollout additive: old contracts and old receipts keep working without backfills beyond the project markup default.
- Keep the bank registry the single source for both bank financing and receipt bank references.

**Non-Goals:**

- Using the registry to model project payment accounts (`project_payment_instructions` stays free text).
- Enforcing a reservation target server-side; it only seeds the client input.
- Changing cash payment behavior.

## Decisions

### Settings and project markup

- Add `reservation_target_amount NUMERIC NOT NULL DEFAULT 100000` and `direct_financing_markup_percent NUMERIC(5,2) NOT NULL DEFAULT 10` to `general_settings`, plus `projects.direct_financing_markup_percent NUMERIC(5,2) NOT NULL DEFAULT 0`.
- Copy the deployment markup into the project inside `ProjectService.Create` when the request omits it; accept an explicit 0–100 value on create and update.
- Backfill 0 through the column default, not an UPDATE on contracts. Old projects therefore never change price.
- Expose the stored percentage in admin and public project responses so clients can disclose the cash-versus-financed price and compute their local fallback.
- Use `SettingsPolicySnapshot()` for the deployment default and read the project row for contract pricing.

### Bank registry

- New `banks` table: `id`, `name` (unique, case-insensitive), `reference_down_payment_percent NUMERIC(5,2)`, `active BOOLEAN DEFAULT true`, timestamps. Deactivate rather than delete; `DELETE` returns `409` when a contract references the bank.
- Admin/collaborator routes mirror the payment-instruction CRUD shape; the public listing is a separate active-only endpoint with a short cache.
- `contracts.bank_id` is a nullable FK (`ON DELETE RESTRICT`); `bank_name` stays as the readable label. New bank contracts derive the name from the registry, legacy contracts keep their text.
- Bank creation/updates resolve the bank through a service so both the contract handler and the receipt handler reuse the existence/active checks.

### Direct markup and rounding

- Helpers in the pricing layer: `ApplyDirectMarkup(listPrice, percent)` → `roundToNearest(listPrice*(1+percent/100), 1000)`, and `roundToNearest(value, step)` using `math.Round`.
- Apply the markup only in `ContractService.Create` and `previewContract`, both using the project's stored percentage. Negotiated amounts bypass the helper.
- `GenerateSchedule`: for direct, `base = roundToNearest(financed/term, 100)`; rows 1..term−1 get `base`; the last gets `financed − base*(term−1)`. If the rounded base is not positive, fall back to the exact division so tiny plans still generate.
- `Preview.Monthly` reports `base`, not the last row, so the headline matches the regular installment.
- `RebuildUnpaid` swaps `roundCents` for the same 100-step rule while keeping its last-row remainder.
- Validation runs after the amount is established, so the prima window applies to the marked-up price.

### Bank-fixed prima

- Add `pricing.BankPrima(amount, percent) = roundCents(amount * percent / 100)`.
- In `Create`, when `financing_type=bank` and `bank_id` is present, derive the prima server-side (ignoring any submitted down payment) before validation. In conditions, re-derive after the negotiated price; reject a requested percentage different from the bank's with the new `DOWN_PAYMENT_PERCENT_FIXED_BY_BANK` code.
- Contracts without `bank_id` keep the global window, so legacy updates still validate.

### Preview contract

- Add optional `project_id` and `bank_id` query parameters. `price` keeps its meaning as the **list price**; the server applies the project markup and the bank prima. Clients that compute their own markup must not send `project_id`.
- Add `list_price` to the preview summary so clients can show cash versus financed price.

### Receipts

- Add `payments.bank_id` (nullable FK) and `payments.bank_name VARCHAR(120)`. `receiptDetailsFromRequest` parses `bank_id` and `bank_name`; the service validates existence and rejects both-or-neither with `RECEIPT_BANK_REQUIRED`/`RECEIPT_BANK_INVALID`.
- Store the registry name alongside `bank_id` at upload time so later renames do not rewrite history.
- Extend `PaymentResponse` and the payment list filter; no backfill is needed.

## Risks / Trade-offs

- **Double markup** if a client sends an already marked-up price together with `project_id` → document that `preview.price` is the list price and keep the local fallback markup-free when no project id is sent.
- **Breaking bank creation** for clients that still send free text → deploy API, FinteraUI and FinteraWeb in the same release; the proposal marks the change as breaking.
- **Rounding drift** between backend and the two frontends → the shared rule is explicit in the spec, and both wizards prefer the API preview while mirroring the same formula in their local fallback.
- **Last installment edge case** when the rounded base is zero → fall back to the exact division; cover with a unit test for very small financed amounts.
- **Deactivated banks in flight** → receipts accept any existing bank id; only financing creation requires an active bank.

## Migration Plan

1. `000060_expand_general_settings_financing_policy`: settings columns + `projects.direct_financing_markup_percent`.
2. `000061_create_banks`: banks table.
3. `000062_add_contract_bank_id`: FK column and index.
4. `000063_add_payment_receipt_bank`: receipt columns and index.

Down migrations reverse the columns/table in reverse order. Deploy the API first, then FinteraUI and FinteraWeb, then enable the admin bank catalog. The default markup of 10 applies only to projects created after deployment; existing projects stay at 0.

## Open Questions

None.
