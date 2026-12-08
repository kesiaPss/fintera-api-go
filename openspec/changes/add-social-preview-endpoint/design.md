## Context

Social crawlers (WhatsApp `WhatsApp/`, Facebook `facebookexternalhit`, Twitter `Twitterbot`, Telegram, LinkedIn, Slack, Discord) fetch the shared URL and build the preview card exclusively from static HTML meta tags; they do not execute JavaScript. FinteraURL is served as SPAs whose branding (`app_name`, `logo_url`) is applied at runtime from `GET /api/v1/branding` (public, `Cache-Control: public, max-age=60`), so crawlers always see the bundled title and default icon.

The seller referral link `{portal}/r/{guid}` is the most shared URL in the product. The Go API already resolves a referral GUID to an active seller via `ReferralService.ResolveVisit` / `sellers.FindActiveByReferralGUID`, but `ResolveVisit` **writes** a visit row — a preview endpoint must not call it or seller visit metrics would be inflated by every crawler hit.

Uploads (including branding logos) are served statically from the API origin at `/uploads`; branding stores `logo_url` as a relative path.

## Goals / Non-Goals

**Goals:**
- One server-rendered HTML card generator, consumed by both SPA containers via nginx User-Agent proxying.
- Cards reflect the configured branding (app name + uploaded logo).
- Referral links produce a seller-personalized card without recording visits.
- Simple, stateless, cacheable (60s, matching `/branding`).

**Non-Goals:**
- Per-route/per-project OG cards (e.g. project images) — internal routes fall back to the app's generic card.
- Full SEO meta management or sitemap changes.
- Changing the SPA runtime branding behavior (BrandingContext, favicons) — already works in browsers.
- Client-side dynamic OG injection (crawlers do not run JS; pointless).

## Decisions

- **Single endpoint with `app` + `referral` params** instead of one endpoint per consumer: both nginx proxies point at the same route; the variant only changes description/`og:url`. Alternative considered: two routes (`/social-preview/ui`, `/social-preview/portal`) — rejected as unnecessary surface area.
- **Read-only referral lookup**: add a read-only method on `ReferralService` (e.g. `ResolveSellerForPreview(ctx, guid) (*models.User, error)`) that reuses `FindActiveByReferralGUID` without `RecordVisit`. Alternative: call `ResolveVisit` and skip counting — rejected: pollutes seller metrics and visit analytics.
- **Absolute logo URL from `PUBLIC_BASE_URL` env**, falling back to `X-Forwarded-Proto` + `X-Forwarded-Host`/`Host` when unset. The API origin serves `/uploads`, so the image URL must point there — the SPA origins do not host uploads.
- **Dynamic branding logo redirect**: `GET /api/v1/branding-logo` 302s to the configured logo (absolutized against the API public base URL) and falls back to `/api/v1/social-default-logo` when no logo is configured or branding cannot be read. It reuses the branding lookup and URL absolutization from `SocialPreviewService`, caches like `GET /branding` (`max-age=300, stale-while-revalidate=86400`), and never returns a 5xx. This lets the SPAs' static `og:image` fallback follow the tenant branding without rebuilding bundles.
- **HTML generated inline in the handler** with Go `html/template` (stdlib) and strict escaping; no new dependencies. The page contains only meta tags plus a minimal `<body>` fallback; users clicking the shared link open the original URL normally, so the body is never the user-facing page.
- **Placement**: public route on the v1 group next to `GET /branding` (`v1.GET("/social-preview", h.SocialPreview.Show)`); handler follows the existing handler → service → repository dependency direction. Branding data is read through the existing `BrandingService`.
- **Description copy**: Spanish-first strings served from constants in the service (matching the API's Spanish error-message convention); the `app` variant swaps the description and landing URL.

## Risks / Trade-offs

- [Crawler UA list drift] → Keep the nginx UA regex in the SPA repos as the source of truth for *who* gets the HTML; the API always returns HTML for any caller, so a missed UA degrades gracefully to the old behavior.
- [`PUBLIC_BASE_URL` unset in an environment] → Header fallback covers single-domain proxies; worst case the `og:image` is relative and crawlers ignore it (same as today), never a broken page.
- [WhatsApp caches previews ~7 days] → Document in the deployment notes: test with a `?v=` query param or via Facebook Sharing Debugger after deploys; no cache-busting built into the endpoint.
- [Referral GUID enumeration] → GUIDs are already public in shared links; the endpoint only exposes the seller name already disclosed in the share message. No new information leak.
- [Open redirect / injection via params] → All interpolations go through `html/template` auto-escaping; `path`/`referral` values are never reflected into URLs beyond validation-trimmed `og:url` built from configured origins only.

## Migration Plan

1. Deploy the API with `PUBLIC_BASE_URL` set (no schema changes, additive route).
2. Deploy each SPA's nginx change independently; both work before/after the other.
3. Rollback: remove the nginx proxy rules and/or the route — nothing else depends on them.
