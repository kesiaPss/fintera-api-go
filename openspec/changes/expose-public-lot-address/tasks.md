## 1. Public payload

- [x] 1.1 Add `Address *string json:"address"` to `models.PublicLotResponse`
- [x] 1.2 Copy `lot.Address` in `services.publicLotResponse`

## 2. Tests

- [x] 2.1 Extend `internal/services/public_catalog_service_test.go` to assert the address is exposed and stays `null` when absent

## 3. Verification

- [x] 3.1 `go build ./...` passes
- [x] 3.2 `go test ./internal/services/...` passes
