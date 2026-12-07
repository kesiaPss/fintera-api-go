## ADDED Requirements

### Requirement: Branding theme palette contract

The public branding response SHALL include six optional theme colors: `theme_primary`, `theme_secondary`, `theme_accent`, `theme_primary_dark`, `theme_secondary_dark`, `theme_accent_dark`. Each value is a normalized `#RRGGBB` string or `null` when unset.

#### Scenario: Palette configured

- **WHEN** theme colors have been saved
- **THEN** `GET /api/v1/branding` returns them in the branding payload
- **AND** unset colors are returned as `null`

#### Scenario: Palette never configured

- **WHEN** no theme colors have ever been saved
- **THEN** the branding payload includes all six keys with `null` values
- **AND** existing consumers that ignore the keys keep working unchanged

### Requirement: Admin partial branding update

`PUT /api/v1/branding` SHALL merge the fields provided in the request instead of replacing the whole row. The application name remains optional in the payload; when provided it must be non-empty and at most 60 characters. Theme colors must match a six-digit hex color (with or without a leading `#`) and are normalized to uppercase `#RRGGBB`. Empty string or `null` clears a theme color.

#### Scenario: Save only the palette

- **WHEN** an admin sends only theme color fields
- **THEN** the stored application name and logos are preserved
- **AND** the response contains the updated theme colors and the unchanged branding

#### Scenario: Invalid theme color

- **WHEN** an admin sends a theme color that is not a six-digit hex value
- **THEN** the request fails with a validation error
- **AND** no branding change is persisted

#### Scenario: Clear a theme color

- **WHEN** an admin sends `null` or an empty string for a theme color
- **THEN** that color is stored as unset and returned as `null`

#### Scenario: Rename still requires a name

- **WHEN** an admin sends an `app_name` that is empty or longer than 60 characters
- **THEN** the request fails with a validation error

### Requirement: Conditional branding GET

`GET /api/v1/branding` SHALL send an `ETag` derived from the current branding payload and honor `If-None-Match` with a `304 Not Modified` response without a body. It SHALL allow shared caching with stale-while-revalidate.

#### Scenario: Client revalidates an unchanged payload

- **WHEN** a client sends `If-None-Match` with the current ETag
- **THEN** the API responds `304 Not Modified` with no branding body

#### Scenario: Branding changed

- **WHEN** branding is updated and a client revalidates with the previous ETag
- **THEN** the API responds `200` with the new payload and a new ETag

#### Scenario: Cache headers

- **WHEN** any client requests the public branding
- **THEN** the response is cacheable by shared caches and allows serving stale content while revalidating
