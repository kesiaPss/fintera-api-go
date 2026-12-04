## Why

The admin Payments page (FinteraUI) sends `search_term` to
`GET /api/v1/payments` to search by applicant, lot, project, payment
description — and, in practice, users also paste a contract numeric ID
(e.g. "135") or a contract GUID (e.g. "ab00d37c-..."). The payment search in
`paymentRepository.List` does not match either field, so those searches return
an empty list even though the contract exists.

## What Changes

- Extend the `search_term` predicate in `paymentRepository.List`
  (`internal/repository/contract_repository.go`) to also match
  `contracts.id::text` (cast required for ILIKE over the integer column) and
  `contracts.guid`, reusing the same search term parameter.
- Update the Swagger `@Param search_term` annotation on the payments index
  handler to document the new searchable fields.
- Add a sqlmock repository test asserting the joined search SQL covers the
  contract id and guid.

## Capabilities

### New Capabilities

- `payments-listing`: observable behavior of the paginated payments list,
  including `search_term` matching.

### Modified Capabilities

None.

## Impact

- `internal/repository/contract_repository.go` (payment search block)
- `internal/handlers/payment_handler.go` (Swagger annotation only)
- `internal/repository/contract_repository_test.go` (new test)
- No route, schema, or migration changes. No `make swagger` regeneration
  strictly required; the annotation change is documentation-only.
