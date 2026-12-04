## Context

`GET /api/v1/payments` (admin and seller groups both route to
`PaymentHandler.Index`) builds a `ListQuery` and delegates to
`PaymentService.List` → `paymentRepository.List` in
`internal/repository/contract_repository.go`. The search block there joins
`contracts`, `users`, `lots` and `projects` and applies a single ILIKE
predicate across applicant, description, lot and project fields. Contract
identity fields were not covered.

## Goals / Non-Goals

**Goals:**

- Make `search_term` match the contract numeric ID and GUID with the same
  term, without changing any other filter or the response shape.
- Keep one single search path for payments (admin and seller use the same
  handler and repository).

**Non-Goals:**

- Tokenizing the search term or ranking results.
- Changing other list endpoints (contracts, lots, projects already cover their
  own fields).
- Regenerating Swagger docs beyond the handler annotation.

## Decisions

### Extend the existing ILIKE predicate

`contracts` is already joined in the search block, so adding
`contracts.id::text ILIKE ?` and `contracts.guid ILIKE ?` with two extra `term`
parameters is the minimal change. The `::text` cast is mandatory in Postgres:
ILIKE is not defined for the integer `id` column. No new joins, no behavior
change when `search_term` is absent.

### Single search path verified

`internal/handlers/payment_handler.go` is the only handler that sets
`Filters["search_term"]` for payments; `IndexByContract` and
`User.Payments` do not use a free-text search. Both the admin and seller
`GET /payments` routes reuse the same handler, so one repository change covers
both.

## Risks / Trade-offs

- Broadening the match can return more rows for numeric terms that also
  collide with other ids or names; this matches user expectations when pasting
  a contract ID.
- The predicate runs on every search request over the joined tables; existing
  indexes on `contracts.guid` still apply, while `id::text` relies on the
  primary key scan that the join already performs.

## Rollback

Revert the predicate extension in `contract_repository.go`; no schema, API
shape, or route changes are involved.
