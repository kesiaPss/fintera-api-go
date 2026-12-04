## Why

Both frontends show a payment plan while the buyer or the seller tunes the
financing, and each computes it locally by repeating the rules of the schedule
generator. That duplication drifts: the portals already disagreed about the
reservation being credited to the prima before the previous change, and any
future change to the schedule (due windows, installment rounding) would silently
diverge from what the API actually bills.

The documents a reservation must carry are also decided in the frontends: the
portal hardcodes identity and RTN as required, the admin wizard treats them as
optional, and the API only has one all-or-nothing environment flag
(`IDENTITY_DOCUMENTS_REQUIRED`) that cannot express "identity required, income
proof optional". A deployment therefore cannot configure its own KYC bar, and a
client that bypasses the UI can create a contract without the documents the
business needs.

## What Changes

- New public endpoint `GET /api/v1/public/financing/preview` that returns the
  schedule a plan would generate, produced by the same code that generates the
  real schedule, plus the summary figures the portals print. It validates the
  plan with the same pricing rule as contract creation, so a preview can never
  show a plan the API would refuse.
- New deployment-wide settings: `require_identity_document` (true),
  `require_tax_document` (true) and `require_income_proof` (false), replacing the
  single environment flag as the source of truth for which documents a
  reservation needs.
- Contract creation enforces those settings: a missing required document answers
  `422 IDENTITY_DOCUMENTS_REQUIRED` with the `missing` kinds (`dni`, `rtn`,
  `income`) before the lot is claimed or any file is written. Documents already
  on file satisfy the requirement, as before.
- `IDENTITY_DOCUMENTS_REQUIRED` keeps working as a deployment override for the
  DNI and the RTN pair, but only when it is explicitly set, so a rollout that
  already toggles it is not changed by an admin saving the form. The income
  proof is never controlled by that flag.
- The income proof has no dedicated document slot: it is satisfied by any
  free-form attachment carried by the request.

## Impact

- `internal/services/payment_schedule_service.go`: new `Preview` and its summary
  types; `GenerateSchedule` is unchanged.
- `internal/handlers/financing_preview_handler.go` (new), `internal/handlers/handlers.go`,
  `cmd/api/main.go`: the public route, inside the existing 60 req/min public group.
- `internal/models/general_settings.go`, `internal/services/general_settings_service.go`,
  `internal/handlers/general_settings_handler.go`: the three settings.
- `internal/database/migrations/000052_document_requirement_settings`: new columns.
- `internal/config/config.go`, `internal/services/services.go`, `cmd/backfill/main.go`:
  the flag-presence override.
- `internal/services/identity_document_service.go`, `internal/services/contract_service.go`,
  `internal/handlers/contract_handler.go`: per-kind requirement checks;
  `MissingKinds`/`CheckRequirement` take the attachment count.
- `docs/`: regenerated Swagger for the endpoint and the new settings fields.
- Consumers: FinteraUI and the customer portal switch their plan preview to this
  endpoint and bind their document copy to the new settings.
