# Third-Party Services

Product-wide inventory of the external services Fintera depends on, which
applications use them, and where each is configured. The product has three
deployable parts:

| Application | Repo | What it is |
| --- | --- | --- |
| **FinteraAPI** | `FinteraAPI` (this repo) | Go / Gin REST backend |
| **FinteraUI** | `FinteraUI` | Admin/seller panel (React + Vite) |
| **FinteraWeb** | `FinteraWeb` | Customer portal: lot selection, reservations, account (React + Vite) |

## Summary

| Service | Provides | FinteraAPI | FinteraUI | FinteraWeb |
| --- | --- | :-: | :-: | :-: |
| [Railway](#railway) | Hosting and deployment | ✅ | ✅ | ✅ |
| [Resend](#resend-api-only) | Transactional email | ✅ | — | — |
| [Rollbar](#rollbar-all-three) | Error tracking + Session Replay | ✅ | ✅ | ✅ |
| [PostHog](#posthog-finteraweb-only) | Product analytics + logs | — | — | ✅ |

## Railway

All three applications run on Railway as Docker containers. Railway injects
`PORT`; the API and both frontends listen on it (8080 default).

- **FinteraAPI**: two-stage `Dockerfile` (Go build → alpine runtime). The
  container start command runs `make migrate-up && make seed && ./main`, so
  migrations and idempotent seeds run on every start/deploy. Demo seed data is
  disabled by default (`SEED_DEMO_DATA=0`); starts insert nothing beyond the
  admin bootstrap account. Health checks
  target `/api/v1/health`. `STORAGE_PATH` must point at a persistent Railway
  volume, otherwise receipts, contract documents and profile pictures are lost
  on redeploy. The PostgreSQL database (`DATABASE_URL`) also runs on Railway.
  See [operations.md](operations.md#docker).
- **FinteraUI / FinteraWeb**: static Vite bundles served by nginx. Because
  Vite bakes `VITE_*` values at build time, service tokens are passed as
  Docker build args (visible in each repo's `Dockerfile`).

## Resend (FinteraAPI only)

Transactional email: account setup and confirmations, password recovery,
payment receipts and scheduled reminders.

- **Integration:** `resend-go/v2` in `internal/services/email_service.go`;
  sends are enqueued through the worker pool, not sent inline.
- **Configuration:**

  | Variable | Meaning |
  | --- | --- |
  | `RESEND_API_KEY` | API key; sending errors if unset |
  | `FROM_EMAIL` | Verified sender (default `noreply@fintera.app`) |
  | `EMAIL_OVERRIDE_TO` | Overrides every recipient — for non-production environments |
  | `ENABLE_EMAIL_NOTIFICATIONS` | Master switch, default `false` |

- The From domain must be verified in the Resend dashboard. Without
  `RESEND_API_KEY`/`FROM_EMAIL` the API logs a warning and email stays
  disabled.
- Test utility: `go run ./cmd/test_email`. Full setup in
  [email.md](email.md).

## Rollbar (all three)

Error tracking for backend and both frontends. Reporting is opt-in
everywhere: no token, no reports, no network calls.

- **FinteraAPI** (`rollbar-go`, wired in `cmd/api/main.go`):
  - Reports panics (Gin recovery middleware, with request context, then
    re-panics) and background job errors (`internal/jobs/worker.go`).
  - `ROLLBAR_ENVIRONMENT` falls back to `ENVIRONMENT`;
    `ROLLBAR_CODE_VERSION` and `ROLLBAR_SERVER_ROOT` tag releases.
  - Credentials and session keys are scrubbed from payloads; flushed with
    `rollbar.Wait()` on graceful shutdown. Test utility:
    `go run ./cmd/test_rollbar`.
- **FinteraUI** (`@rollbar/react` + `rollbar/replay`, `src/lib/rollbarConfig.js`):
  - Environment falls back `VITE_ROLLBAR_ENVIRONMENT` → `VITE_APP_ENV` →
    `MODE` → `development`; code version is `VITE_APP_VERSION`.
  - Source maps enabled. Session Replay is restricted to money/contract flows
    (`/contracts`, `/payments`, `/financing`, contract creation) with password
    input masking, so admin screens are not recorded.
- **FinteraWeb** (`@rollbar/react` + `rollbar/replay`, `src/shared/services/rollbar.js`):
  - Also accepts the legacy `VITE_PUBLIC_ROLLBAR_TOKEN` name.
  - Scrubs passwords, tokens, receipts and file payloads from events;
    `captureIp: false`; ignores browser-extension noise and expected
    `AbortError`s from cancelled requests.
- Browser tokens (`VITE_*`) are the public `post_client_item` token — they
  ship in the bundle by design. Never place a server-side Rollbar token in a
  `VITE_*` variable.

## PostHog (FinteraWeb only)

Product analytics and logs for the customer portal. No other application
sends analytics.

- **Integration:** `posthog-js` initialized in
  `FinteraWeb/src/shared/services/posthog.js` with
  `VITE_POSTHOG_KEY` and `VITE_POSTHOG_HOST`.
- `capture_exceptions: true` feeds uncaught errors to PostHog in addition to
  Rollbar; logs are exported under service name `fintera-web`.
- Only events emitted through the exported `posthogLogger`
  (`info`/`warn`/`error`) are exported to PostHog Logs; observability failures
  never interrupt customer flows.
- Disabled when either variable is missing (dev builds log a console error).

## Configuration reference by application

| Application | Variables |
| --- | --- |
| FinteraAPI | `RESEND_API_KEY`, `FROM_EMAIL`, `EMAIL_OVERRIDE_TO`, `ENABLE_EMAIL_NOTIFICATIONS`, `ROLLBAR_TOKEN`, `ROLLBAR_ENVIRONMENT`, `ROLLBAR_CODE_VERSION`, `ROLLBAR_SERVER_ROOT` (Railway: `DATABASE_URL`, `PORT`, `STORAGE_PATH`, etc.) |
| FinteraUI | `VITE_ROLLBAR_ACCESS_TOKEN`, `VITE_ROLLBAR_ENVIRONMENT`, `VITE_APP_VERSION` (build args) |
| FinteraWeb | `VITE_ROLLBAR_ACCESS_TOKEN`, `VITE_ROLLBAR_ENVIRONMENT`, `VITE_ROLLBAR_CODE_VERSION`, `VITE_POSTHOG_KEY`, `VITE_POSTHOG_HOST` (build args) |

Frontend `VITE_*` values are baked into the bundle at build time — change them
in the deployment's build settings, not at runtime.

## Data-handling notes

- Email recipients are masked in API logs (`j***@example.com`); use
  `EMAIL_OVERRIDE_TO` outside production so real customers never receive test
  email.
- Rollbar payloads are scrubbed on all three apps; PostHog only receives
  customer-portal product analytics.
- Rotation of any of these keys follows the secrets guidance in
  [operations.md](operations.md#secrets).

Per-application deep dives live in each repo (FinteraAPI:
[email.md](email.md), [operations.md](operations.md); FinteraWeb:
`ARCHITECTURE.md`).
