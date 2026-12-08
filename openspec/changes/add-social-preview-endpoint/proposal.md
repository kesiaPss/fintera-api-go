## Why

Social networks (WhatsApp, Facebook, X, Telegram) generate link preview cards without executing JavaScript, so any FinteraURL shared on WhatsApp shows a generic title ("Fintera", "FinteraWeb - Dashboard") with the default icon, never the configured brand name or uploaded logo. The same problem affects the seller referral links (`{portal}/r/{guid}`), which are the links sellers share most on WhatsApp. Fixing this requires server-rendered Open Graph HTML that the SPA containers cannot produce on their own.

## What Changes

- Add a **public endpoint** `GET /api/v1/social-preview` that renders a minimal HTML page with Open Graph and Twitter Card meta tags (`og:title`, `og:description`, `og:image`, `og:url`, `og:type`, `twitter:card`).
- The card content comes from the global branding settings (`app_name`, `logo_url`), with `logo_url` absolutized against the API's public base URL so crawlers can fetch it.
- Accepts a `referral` GUID parameter: when the GUID resolves to an active seller (read-only lookup, **without** recording a visit), the card is personalized with the seller name ("Soy {seller}, tu asesor de {appName}"). Invalid or expired GUIDs fall back to the generic branding card.
- Accepts an `app` parameter (`ui` | `portal`) so the two SPA containers can request their own card variant.
- Add a **public redirect endpoint** `GET /api/v1/branding-logo` that 302s to the configured branding logo (absolute URL) or to the bundled default logo when none is configured or branding lookup fails, so the SPAs' static `og:image` fallback is dynamic per tenant.
- Response uses `Content-Type: text/html` and `Cache-Control: public, max-age=60` (same policy as `/api/v1/branding`).

## Capabilities

### New Capabilities
- `social-preview`: Server-rendered Open Graph card generation for shared links, including branding-based cards and read-only referral-aware cards.

### Modified Capabilities

- None (branding settings themselves do not change; this endpoint only consumes them).

## Impact

- New handler (`internal/handlers/social_preview_handler.go`), service logic, and route registration in `cmd/api/main.go` (public route on the v1 group, no auth middleware).
- Reads from the branding repository and the sellers repository (existing `FindActiveByReferralGUID` lookup).
- Requires a new environment variable (e.g. `PUBLIC_BASE_URL`) to absolutize relative `logo_url` values; falls back to `X-Forwarded-Proto`/`Host` when unset.
- Consumed by the nginx configuration of `fintera-ui-react` and `fintera-customer-site`, which proxy social-crawler user agents to this endpoint.
- Swagger annotations must be added and `make swagger` regenerated (committed docs).
