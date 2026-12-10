## Why

The contracts list and its KPI row only support status, date and seller
filters. Sales teams need to work one financing modality at a time and, for
bank contracts, narrow the list to a specific bank or financier. The contract
already stores `financing_type` and `bank_name`, but neither can be used as a
list filter.

## What Changes

- Accept `financing_type` (`direct`, `bank`, `cash`) on `GET /contracts`;
  unknown values are ignored instead of returning an empty page.
- Accept `bank_name` on `GET /contracts` as a partial, case-insensitive match
  over the free-text bank name reported by the customer.
- Accept `financing_type` on `GET /contracts/stats` so the status counts agree
  with the filtered list. `bank_name` does not affect the KPI row.
- Add tests at handler and repository level.

## Capabilities

### New Capabilities

- `contract-financing-filters`: filtering the contract list and statistics by
  financing modality and bank name.

### Modified Capabilities

None.

## Impact

- `internal/models/contract.go` (financing type normalizer)
- `internal/handlers/contract_handler.go`
- `internal/repository/contract_repository.go`
- `internal/services/contract_service.go`
- Tests next to the touched packages.
- Consumers: FinteraUI `/contracts` list filters.
