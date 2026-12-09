## Why

The customer portal lists each project's lots (`FinteraWeb`, `/proyectos/:guid`),
but the public lot payload omits the lot's address even though admins store one
per lot. Customers cannot tell lots apart by location, and the portal has no
address to render.

## What Changes

- Add a nullable `address` field to `PublicLotResponse`, populated from the
  stored lot address.
- Applies to `GET /api/v1/public/projects/:guid/lots` and
  `GET /api/v1/public/projects/:guid/lots/:lot_guid`.
- No privacy regression: the payload keeps excluding admin-only fields; only
  the lot's own address is added.

## Capabilities

### New Capabilities

- None.

### Modified Capabilities

- `public-project-catalog`: public lot payloads now include the lot address.

## Impact

- `internal/models/public_catalog.go`
- `internal/services/public_catalog_service.go`
- `internal/services/public_catalog_service_test.go`
- Consumers: FinteraWeb lot explorer (shows the address).
