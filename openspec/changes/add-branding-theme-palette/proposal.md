## Why

FinteraUI is introducing a brand theme palette (frame `09b`) that must drive the FinteraWeb landing tokens at runtime. The public branding contract only exposes name and logos, so there is nowhere to persist the palette. The endpoint is also fetched on every page load with no validator, even though branding rarely changes.

## What Changes

- Extend the branding singleton and public payload with six optional theme colors: `theme_primary`, `theme_secondary`, `theme_accent`, `theme_primary_dark`, `theme_secondary_dark`, `theme_accent_dark` (`#RRGGBB`, nullable).
- Make `PUT /api/v1/branding` a partial update: provided fields are validated and merged; omitted fields keep their value. Empty or `null` theme values clear a color so consumers fall back to bundled defaults.
- Validate theme colors server-side and normalize to uppercase `#RRGGBB`.
- Add `ETag` / `If-None-Match` handling to `GET /api/v1/branding` and a longer `Cache-Control` with stale-while-revalidate, so clients and CDNs can revalidate cheaply.
- **Out of scope:** FinteraUI admin UI and FinteraWeb token application (separate changes).

## Capabilities

### New Capabilities

- `branding`: the public branding payload, admin partial updates, theme color validation, and conditional caching.

### Modified Capabilities

_None._

## Impact

- `internal/models/branding.go` (model and response).
- `internal/services/branding_service.go` (partial update and validation).
- `internal/handlers/branding_handler.go` (request binding, ETag, cache headers).
- New additive migration under `internal/database/migrations/`.
- `docs/` Swagger output (`make swagger`).
- Consumers: FinteraUI (admin write) and FinteraWeb (runtime tokens).
