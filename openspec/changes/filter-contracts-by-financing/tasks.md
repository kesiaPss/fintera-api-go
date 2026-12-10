## 1. Model

- [x] 1.1 Add `NormalizeFinancingType` to `internal/models/contract.go`.

## 2. List endpoint

- [x] 2.1 Read `financing_type` and `bank_name` in `ContractHandler.Index` and store them in `ContractQuery.Filters`.
- [x] 2.2 Apply `financing_type` and `bank_name ILIKE` in `contractRepository.List`.
- [x] 2.3 Update the Swagger annotations for `GET /contracts`.

## 3. Statistics endpoint

- [x] 3.1 Pass `financing_type` through `ContractService.GetStats` and `contractRepository.GetStats`.
- [x] 3.2 Apply the modality predicate to every contract-derived aggregate, leaving reservations-without-contract global.
- [x] 3.3 Update the Swagger annotations for `GET /contracts/stats`.

## 4. Tests

- [x] 4.1 Handler test: financing filters reach the repository query; unknown modality is ignored.
- [x] 4.2 Handler test: `financing_type` reaches the stats call.
- [x] 4.3 Repository test: list SQL applies `financing_type` and `bank_name ILIKE`.
- [x] 4.4 Repository test: stats SQL applies `financing_type` to every aggregate.

## 5. Verification

- [x] 5.1 `go build ./...`
- [x] 5.2 `go test ./...`
- [x] 5.3 `make swagger` when Swagger annotations changed.
