## Why

The admin contracts list (FinteraUI) sends `search_term` to
`GET /api/v1/contracts` to search by applicant, lot, project or contract
GUID. The UI shows each contract as `#<numeric id>` (e.g. `#125`), so users
paste that number as the search term. The contract search in
`contractRepository.List` does not match `contracts.id`, so searching "125"
returns unrelated matches by lot/project/name and not contract #125.

## What Changes

- Extend the `search_term` predicate in `contractRepository.List`
  (`internal/repository/contract_repository.go`) to also match
  `contracts.id::text ILIKE ?` (cast required for ILIKE over the integer
  column), reusing the same search term parameter (6 parameters total).
- Add a sqlmock repository test asserting the search SQL includes the
  `contracts.id::text ILIKE $5` predicate with all six search-term
  parameters.

## Capabilities

### New Capabilities

- `contracts`: observable behavior of the paginated contracts list,
  including `search_term` matching.

### Modified Capabilities

None.

## Impact

- `internal/repository/contract_repository.go` (contracts list search block)
- `internal/repository/contract_repository_test.go` (new test)
- No route, schema, or migration changes. Both the admin listing
  (`GET /api/v1/contracts`) and the seller listing
  (`GET /api/v1/seller/contracts`) use the same `Contract.Index` handler and
  repository search, so both benefit from the fix.
