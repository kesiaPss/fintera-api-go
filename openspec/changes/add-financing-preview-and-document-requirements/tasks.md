## 1. Financing plan preview

- [x] 1.1 Add `PaymentScheduleService.Preview` returning the generated rows plus
  the summary (`payment_count`, `financed`, `monthly`, `due_day`,
  `prima_balance`, and the echoed inputs), reusing `GenerateSchedule`.
- [x] 1.2 Add `FinancingPreviewHandler` and register
  `GET /api/v1/public/financing/preview` in the rate-limited public group.
- [x] 1.3 Validate the query (positive price, numeric term, `max_payment_date`
  required for bank/cash) and run `ValidateContractPricing` so the endpoint
  answers the same pricing codes as contract creation.
- [x] 1.4 Tests: row/summary math for direct, reserve-covers-prima, bank/cash;
  400 for each rejected plan and for malformed inputs.

## 2. Document requirement settings

- [x] 2.1 Add `require_identity_document`, `require_tax_document` and
  `require_income_proof` to the settings model, patch, response and policy
  snapshot, with defaults true/true/false.
- [x] 2.2 Add migration `000052_document_requirement_settings` (up and down).
- [x] 2.3 Accept the three fields in `PUT /api/v1/settings` (partial merge) and
  reject non-boolean values.
- [x] 2.4 Tests: defaults exposed, partial update refreshes the policy, invalid
  value rejected.

## 3. Enforcement at contract creation

- [x] 3.1 Read the requirement per kind from the settings policy in
  `IdentityDocumentService.RequiredKinds`, keeping
  `IDENTITY_DOCUMENTS_REQUIRED` as an override only when explicitly set
  (`config.IdentityDocumentsRequiredSet`).
- [x] 3.2 `MissingKinds`/`CheckRequirement` take the request's attachment count so
  the income proof is satisfied by any free-form file; update the service and
  handler call sites.
- [x] 3.3 Keep the `422 IDENTITY_DOCUMENTS_REQUIRED` shape with the `missing`
  kinds, checked before the lot is claimed or any file is written.
- [x] 3.4 Tests: settings-driven requirement, optional documents accepted,
  already-on-file documents satisfy the requirement, income proof by attachment,
  flag override both ways.

## 4. Docs

- [x] 4.1 Regenerate Swagger (`make swagger`) for the new endpoint and fields.
- [x] 4.2 Document the preview endpoint and the document requirements in
  `docs/architecture/api-and-auth.md`.

## 5. Verification

- [x] 5.1 `go build ./...`, `go vet ./...`, `gofmt -l` clean.
- [x] 5.2 `go test -count=1 ./...`.
- [ ] 5.3 Against a live database: migrate up, save the toggles, create a
  contract without the now-required document and confirm the `422` and that the
  lot stays available.
