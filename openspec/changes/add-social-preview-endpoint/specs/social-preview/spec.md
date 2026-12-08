## ADDED Requirements

### Requirement: Public social preview endpoint
The API SHALL expose `GET /api/v1/social-preview` as a public route (no authentication) that returns an HTML document with Open Graph and Twitter Card meta tags, suitable for social network link crawlers.

#### Scenario: Request without authentication
- **WHEN** a client requests `GET /api/v1/social-preview` without an Authorization header
- **THEN** the API responds with HTTP 200 and `Content-Type: text/html; charset=utf-8`

#### Scenario: Cache policy
- **WHEN** the endpoint responds successfully
- **THEN** the response includes `Cache-Control: public, max-age=60`

### Requirement: Branding-based card content
The endpoint SHALL build the card from the global branding settings: `og:title` and `<title>` use `app_name`, `og:image` uses the configured logo, and `og:description` uses the platform description. Relative `logo_url` values SHALL be absolutized against the API public base URL so crawlers can fetch the image.

#### Scenario: Custom branding configured
- **WHEN** branding has `app_name` set to a custom name and a `logo_url` relative path such as `/uploads/branding/x.webp`
- **THEN** the HTML contains `<title>` and `og:title` with the custom name and `og:image` with an absolute URL pointing to the API public origin plus the logo path

#### Scenario: No logo uploaded
- **WHEN** branding has no `logo_url`
- **THEN** the HTML contains `og:image` pointing to the default bundled logo served by the API origin

### Requirement: App variant selection
The endpoint SHALL accept an `app` query parameter (`ui` or `portal`) and use it to select the card description and target landing URL for the requesting SPA.

#### Scenario: Portal variant
- **WHEN** the endpoint is called with `app=portal`
- **THEN** the card description and `og:url` reference the customer portal landing

#### Scenario: Missing or unknown app parameter
- **WHEN** the `app` parameter is absent or has an unknown value
- **THEN** the endpoint falls back to the `ui` variant without failing

### Requirement: Referral-aware card
The endpoint SHALL accept a `referral` query parameter. When the GUID resolves to an active seller through a read-only lookup that does NOT record a referral visit, the card title SHALL be personalized with the seller name and the app name. Invalid or expired GUIDs SHALL fall back to the generic branding card.

#### Scenario: Valid referral GUID
- **WHEN** the endpoint is called with a `referral` GUID that resolves to an active seller
- **THEN** the HTML `og:title` contains the seller name and `app_name`, and no referral visit is recorded for the GUID

#### Scenario: Invalid referral GUID
- **WHEN** the endpoint is called with a `referral` GUID that does not resolve to an active seller
- **THEN** the endpoint returns the generic branding card (HTTP 200), not an error

#### Scenario: Crawler must not inflate metrics
- **WHEN** any social-preview request resolves a referral GUID
- **THEN** the referral visit metrics remain unchanged (the lookup never writes a visit row)

### Requirement: Branding logo redirect endpoint
The API SHALL expose `GET /api/v1/branding-logo` as a public route (no authentication) that returns an HTTP 302 redirect to the currently configured branding logo, so the SPAs' static `og:image` fallbacks stay tenant-specific without a rebuild. Relative `logo_url` values SHALL be absolutized against the API public base URL (`PUBLIC_BASE_URL` when set, otherwise the forwarded request headers). When no logo is configured, or the branding lookup fails, the endpoint SHALL redirect to `GET /api/v1/social-default-logo` and SHALL NOT return a 5xx.

#### Scenario: Logo configured
- **WHEN** branding has a `logo_url` and a client requests `GET /api/v1/branding-logo` without an Authorization header
- **THEN** the API responds with HTTP 302 and an absolute `Location` pointing to the uploaded logo

#### Scenario: No logo configured
- **WHEN** branding has no `logo_url`
- **THEN** the API responds with HTTP 302 and `Location` pointing to the default bundled logo at `/api/v1/social-default-logo`

#### Scenario: Branding lookup error
- **WHEN** the branding lookup fails
- **THEN** the API still responds with HTTP 302 to the default bundled logo instead of a 5xx

#### Scenario: Cache policy
- **WHEN** the endpoint responds with its redirect
- **THEN** the response includes `Cache-Control: public, max-age=300, stale-while-revalidate=86400`

### Requirement: Swagger documentation
The endpoints SHALL carry Swagger annotations and the generated docs SHALL be regenerated and committed.

#### Scenario: Docs regeneration
- **WHEN** the endpoints are added and `make swagger` runs
- **THEN** the generated Swagger docs include the `/api/v1/social-preview`, `/api/v1/social-default-logo`, and `/api/v1/branding-logo` operations
