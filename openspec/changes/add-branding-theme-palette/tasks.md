## 1. Model and migration

- [x] 1.1 Add the six nullable theme fields to `internal/models/branding.go` (model, `BrandingResponse`, `ToResponse`).
- [x] 1.2 Add `internal/database/migrations/000053_branding_theme_palette.up.sql` and `.down.sql`.
- [x] 1.3 Add hex validation/normalization helpers in `internal/models/branding.go` or the service, with unit tests.

## 2. Service

- [x] 2.1 Add `BrandingUpdate` input with pointer fields and a partial `Update` path in `internal/services/branding_service.go`; keep `UpdateName` behavior.
- [x] 2.2 Validate name and theme colors, normalize values, clear on empty/null, and audit the change.
- [x] 2.3 Extend `internal/services/branding_service_test.go` for palette-only updates, invalid hex, clearing, and name preservation.

## 3. Handler and caching

- [x] 3.1 Bind theme fields in `internal/handlers/branding_handler.go` and call the partial update.
- [x] 3.2 Add `ETag` generation, `If-None-Match` → `304`, and the new `Cache-Control` header to `Show`.
- [x] 3.3 Add handler tests for palette update, invalid hex, ETag/304, and cache headers.

## 4. Docs and verification

- [x] 4.1 Update Swagger annotations and regenerate `docs/` with `make swagger`.
- [x] 4.2 Update `docs/architecture/` (branding contract and caching) where applicable.
- [x] 4.3 Run `go build ./...`, `go test ./...`, and `golangci-lint` (or `make lint`).
