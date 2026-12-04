## 1. Repository

- [x] 1.1 Extend the `search_term` predicate in `contractRepository.List`
      (`internal/repository/contract_repository.go`) with
      `contracts.id::text ILIKE ?` (sixth search parameter).
- [x] 1.2 Make an all-digits `search_term` match `contracts.id` exactly
      (`contracts.id = ?`, no joins), so a numeric term never pulls lot
      names or ids that merely contain the digits; non-numeric terms keep
      the substring predicate.

## 2. Tests

- [x] 2.1 Add `TestContractRepository_ListSearchTermIncludesContractID`
      (`internal/repository/contract_repository_test.go`) asserting the
      search SQL includes `contracts.id::text ILIKE $5` and that the six
      search-term parameters carry the `%term%` pattern.
- [x] 2.2 Cover both branches: numeric `search_term` produces the exact
      `contracts.id = ?` predicate without JOINs, and a non-numeric term
      keeps the six-parameter substring predicate.

## 3. Documentation

- [x] 3.1 Update the `@Param search_term` Swagger annotation in
      `internal/handlers/contract_handler.go` to mention the contract
      numeric id, and run `make swagger`.

## 4. Verification

- [x] 4.1 `go build ./...`
- [x] 4.2 `go vet ./internal/repository/...`
- [x] 4.3 `go test ./internal/repository/ -run Contract -count=1`
- [x] 4.4 `go test ./...` full suite.
- [x] 4.5 `openspec validate --changes contract-search-number`
