## Why

Every transactional email hardcodes "Fintera" in its header, footer and welcome
message, so rebranding the platform through `branding_settings.app_name` changes
the admin app and portal but leaves customer emails showing the old name. An
administrator who renames the organization to "Grupo Alpha" still sends
"¡Bienvenido a Fintera!" and "© 2026 Fintera" to customers.

## What Changes

- Make `EmailService` read the configured application name from
  `branding_settings.app_name` on every render, falling back to
  `models.DefaultAppName` ("Fintera") when the row is missing, unreadable or
  empty.
- Replace the hardcoded brand in all 11 email templates (header logo text and
  footer copyright) with the configured name.
- Make the account-created email heading and subject dynamic:
  "¡Bienvenido a <app_name>!".
- Wire the branding repository into `EmailService` through a setter, following
  the existing `Set...` injection pattern.
- No API, route, database or configuration changes. No **BREAKING** changes.

## Capabilities

### New Capabilities

- `transactional-email`: customer-facing transactional emails render the
  configured application name (header, footer, welcome heading and subject) with
  a safe default when branding is unavailable.

### Modified Capabilities

None.

## Impact

- `internal/services/email_service.go` — branding lookup, template funcs,
  dynamic welcome subject.
- `internal/services/services.go` — inject `repos.Branding` into the email
  service.
- `internal/services/templates/email/*.html` — 11 templates.
- `internal/services/email_service_test.go` — branding and fallback coverage.
- `docs/guides/email.md`, `docs/architecture/data-model.md` — document the
  branding source for emails.
- No migrations, routes, Swagger or environment variables.
