## 1. Repository

- [x] 1.1 Extend the `search_term` predicate in `paymentRepository.List`
      (`internal/repository/contract_repository.go`) with
      `contracts.id::text ILIKE ?` and `contracts.guid ILIKE ?`.

## 2. Tests

- [x] 2.1 Add `TestPaymentRepository_ListSearchTermIncludesContractIDAndGUID`
      (`internal/repository/contract_repository_test.go`) asserting the joined
      search SQL covers contract id and guid for a numeric and a GUID term.

## 3. Documentation

- [x] 3.1 Update the `@Param search_term` Swagger annotation in
      `internal/handlers/payment_handler.go` to mention contract id/guid.
- [x] 3.2 Regenerate Swagger docs with `make swagger` (optional; annotation is
      documentation-only) and update `docs/architecture/api-and-auth.md` if the
      searchable-fields list mentions payments.

## 4. Verification

- [x] 4.1 `go build ./...`
- [x] 4.2 `go vet ./internal/repository/...`
- [x] 4.3 `go test ./internal/repository/ -run TestPayment -count=1`
- [x] 4.4 `go test ./...` full suite.
- [x] 4.5 `openspec validate --changes payments-search-contract-id`
