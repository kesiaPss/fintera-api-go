## Context

The branding singleton lives in `branding_settings` (one row, id 1) and is exposed publicly at `GET /api/v1/branding` with `Cache-Control: public, max-age=60`. Admin writes go through `PUT /api/v1/branding` (name) and the logo endpoints. FinteraUI reads with `cache: "no-cache"` so an admin sees a logo upload immediately; FinteraWeb reads the same payload for its landing.

## Decisions

### Storage

- Six nullable `varchar(7)` columns on `branding_settings`, one per role and mode: `theme_primary`, `theme_secondary`, `theme_accent`, `theme_primary_dark`, `theme_secondary_dark`, `theme_accent_dark`.
- A single additive migration (`000057_branding_theme_palette`) adds and drops them. No backfill: `NULL` means "use the consumer's bundled default".
- The model stores `*string` and `ToResponse` returns them as nullable JSON fields, keeping the existing flat branding shape (`app_name`, `logo_url`, `logo_dark_url`, plus the six keys). Flat fields let clients merge and cache without a nested schema.

### Partial update

- The request struct switches to pointers (`*string`) so absent fields are distinguishable from empty ones.
- `BrandingService.Update` applies only the provided fields and preserves the rest; `UpdateName` remains the name-only path used by existing tests and can delegate to the shared apply function.
- Validation: name non-empty and ≤ 60 runes when provided; theme hex matches `^#?[0-9a-fA-F]{6}$`, normalized to uppercase `#RRGGBB`; empty string clears to `nil`.
- Audit: one `UPDATE_BRANDING` log entry describing which groups changed (name/theme), never dumping full values.

### Conditional GET

- The handler marshals the response payload and derives a weak/strong ETag from its SHA-256 (`"<hex>"`). `If-None-Match` equality (including a comma list) returns `304` with the same ETag and no body.
- `Cache-Control: public, max-age=300, stale-while-revalidate=86400`. The previous 60 s freshness was chosen for logo uploads; FinteraUI already bypasses it with `no-cache`, and FinteraWeb revalidates conditionally, so a longer max-age only reduces unnecessary transfers.
- `updated_at` is already in the response; the ETag covers every field so a palette-only write changes it.

## Risks and tradeoffs

- **Contract compatibility:** all new fields are additive and nullable; old clients ignore them. The PUT becomes partial, which is backward compatible for the current FinteraUI payload (it always sends `app_name`).
- **Cache freshness:** raising `max-age` to 300 s could delay logo changes for clients that rely on the shared cache. FinteraUI (`no-cache`) and FinteraWeb (conditional fetch on stale snapshots) are unaffected; other consumers would see at most 5 minutes of staleness.
- **ETag cost:** hashing a tiny JSON object per request is negligible.

## Migration and rollback

- `up`: `ALTER TABLE branding_settings ADD COLUMN ... VARCHAR(7) NULL` for the six columns.
- `down`: drop the six columns.
- Rollback is additive and safe: old code reads rows with extra columns without issue, and consumers treat missing/null colors as defaults.
