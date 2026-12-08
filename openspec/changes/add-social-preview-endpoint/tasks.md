## 1. Service layer

- [x] 1.1 Add read-only `ResolveSellerForPreview(ctx, guid)` to `ReferralService` (reuses `FindActiveByReferralGUID`, no visit recorded) with unit tests
- [x] 1.2 Create `internal/services/social_preview_service.go`: builds the card model (title, description, image URL, target URL) from `BrandingService` data + optional seller, with `app` variant handling and logo absolutization from `PUBLIC_BASE_URL` / forwarded headers

## 2. Handler and routes

- [x] 2.1 Create `internal/handlers/social_preview_handler.go` rendering the HTML via `html/template` with Swagger annotations; wire it in `NewHandlers`
- [x] 2.2 Register the public route `v1.GET("/social-preview", ...)` in `setupRouter` next to `GET /branding`
- [x] 2.3 Handler tests: 200 + `text/html`, branding card content, absolutized `og:image`, seller-personalized title for a valid GUID, generic fallback for an invalid GUID, `Cache-Control: public, max-age=60`, no visit rows written
- [x] 2.4 Add public `GET /api/v1/branding-logo` redirect (configured logo absolutized, default fallback on missing logo or lookup error, `max-age=300` cache) with handler tests

## 3. Configuration and docs

- [x] 3.1 Add `PUBLIC_BASE_URL` to config loading (optional, with header fallback) and document it in the deployment/env docs
- [x] 3.2 Regenerate Swagger docs (`make swagger`) and commit

## 4. Verification

- [x] 4.1 `make test` green; `make lint` clean; `make security` clean
- [x] 4.2 Manual check: `curl -A "WhatsApp/2.x"` against the endpoint locally with seeded branding and a real referral GUID
