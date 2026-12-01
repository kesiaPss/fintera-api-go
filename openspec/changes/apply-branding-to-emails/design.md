## Context

The API already stores the global application name in the singleton
`branding_settings` row (`app_name`, default `Fintera`) and serves it through
`BrandingService` and `GET /api/v1/branding`. The email layer predates that
feature: `EmailService` has no branding dependency and all 11 templates under
`internal/services/templates/email/` hardcode `Fintera` in the header logo text
and footer copyright, plus the account-created heading. The welcome subject in
`SendAccountCreated` is also hardcoded.

## Goals / Non-Goals

**Goals:**

- Emails always show the name the administrator configured in branding settings.
- A rename applies to the next email without restarting the API.
- Emails are never blocked or failed because branding cannot be read.
- Keep the change small: no migrations, routes, Swagger or environment changes.

**Non-Goals:**

- Rendering the uploaded branding logo image in emails. Email clients require
  an absolute public URL for images and the API has no configured public base
  URL, so the header stays text-only.
- Changing the visible sender (From) name. `FROM_EMAIL` keeps its current value.
- Caching the application name across sends (see Decisions).
- Parameterizing the footer year or other static copy.

## Decisions

### Inject a read-only branding provider through a setter

`EmailService` gets a `brandingRepo BrandingProvider` field plus
`SetBrandingRepository`. `BrandingProvider` is a one-method interface
(`Get(ctx)`) declared next to the email service, so the email layer does not
depend on the write side of branding; `repository.BrandingRepository` satisfies
it. A setter keeps `NewEmailService(cfg)` unchanged, so the many existing tests
and `cmd/test_email` keep compiling, and it matches the existing `Set...` pattern
in `ContractService`/`UserService`.

Alternative considered: add the repository as a `NewEmailService` parameter.
Rejected because it forces a mechanical update to ~10 test constructors and the
standalone email tester for no functional gain.

### Read the name per render instead of caching

Each render calls `brandingRepo.Get(ctx)` once (single-row primary-key lookup)
and trims the result. No in-process cache is kept. Emails are already
network-bound on Resend, so one indexed query is negligible, and this guarantees
that a rename is visible on the very next email, which is the behavior the
administrator expects.

Alternative considered: process-wide snapshot refreshed on `UpdateName`.
Rejected because it adds synchronization and cache-invalidation code, and a
missed invalidation would reproduce the original bug.

### Expose the name to templates through a template function

`renderTemplate` fetches the name and registers a `brandName` function before
`ParseFS`, so templates render `{{brandName}}` in the header, footer and welcome
heading. This avoids adding an `AppName` field to the 11 different anonymous
data structs.

### Fallback to the default name, never fail the email

`brandName` returns `models.DefaultAppName` when the repository is nil, the row
is missing (`gorm.ErrRecordNotFound`), the query errors, or the trimmed name is
empty. Real errors are logged with `logger.Warn`; the email is still rendered
and sent. The sender-facing behavior is "emails always go out", with the
platform default as the worst case.

## Risks / Trade-offs

- [One extra query per email] → Single-row primary-key lookup; email sends are
  dominated by the Resend HTTP call, so the cost is not measurable at current
  volume. If volume grows, a short TTL cache can be added later without
  changing the templates.
- [Database unavailable] → Branding lookup fails, the email renders with
  `Fintera`; the send still proceeds.
- [Long organization names] → The header text wraps inside the existing
  centered header; names are capped at 60 characters by the branding service.
- [Name with HTML characters] → `html/template` escapes `{{brandName}}`,
  so no markup is injected into the email.
- [Templates rendered outside the API] → `renderTemplate` is unexported and
  only used by `EmailService`, so all callers inherit the branding lookup.
  `cmd/test_email` builds `EmailService` without a branding repository and
  therefore renders the `Fintera` fallback.

## Migration Plan

No database or data migration. Deploy the API; the name is read at render time,
so existing branding rows take effect immediately. Rollback is a code revert of
the service, wiring and templates; no stored state depends on this change.

## Open Questions

None.
