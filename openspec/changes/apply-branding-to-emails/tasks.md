## 1. Email service branding lookup

- [x] 1.1 Add a `brandingRepo BrandingProvider` read-only interface, a `SetBrandingRepository` setter to `EmailService` in `internal/services/email_service.go`, and implement `brandName(ctx)` (read `branding_settings`, trim, fall back to `models.DefaultAppName`, warn on real errors without failing the send).
- [x] 1.2 Change `renderTemplate` to accept `ctx` and register a `brandName` template function before `ParseFS`; update all 11 call sites to pass `ctx`.
- [x] 1.3 Make the account-created subject and log line dynamic: `¡Bienvenido a <app_name>!`.
- [x] 1.4 Wire `emailSvc.SetBrandingRepository(repos.Branding)` in `NewServices` (`internal/services/services.go`).

## 2. Email templates

- [x] 2.1 Replace the hardcoded `Fintera` header and footer text with `{{brandName}}` in all 11 templates under `internal/services/templates/email/` (`account_created`, `reset_code`, `contract_submitted`, `contract_approved`, `contract_rejected`, `reservation_approved`, `reservation_reminder`, `payment_approved`, `payment_rejected`, `overdue_payment`, `upcoming_payment`); keep the `<a>` wrapper in `reservation_reminder.html`.
- [x] 2.2 Replace the account-created heading with `<h1>¡Bienvenido a {{brandName}}!</h1>`.
- [x] 2.3 Confirm no remaining `Fintera` literal in the email templates (`grep -ri fintera internal/services/templates/email`).

## 3. Tests

- [x] 3.1 Add a fake `BrandingProvider` and tests in `internal/services/email_service_test.go` for a configured name ("Grupo Alpha"), HTML escaping, and fallback on nil provider, `gorm.ErrRecordNotFound`, read error, and empty/whitespace name.
- [x] 3.2 Assert the rendered account-created body and subject contain the configured name and do not contain `Fintera`.

## 4. Docs

- [x] 4.1 Update `docs/guides/email.md` with the branding source for email text (`branding_settings.app_name`, fallback `Fintera`, applies on the next send).
- [x] 4.2 Update the `branding_settings` section in `docs/architecture/data-model.md` to mention that emails render this name.

## 5. Verification

- [x] 5.1 Run `make fmt` (or `gofmt`), `go build ./...` and `go test ./...`.
- [x] 5.2 Run `make lint` if `golangci-lint` is available.
- [x] 5.3 Run `openspec validate apply-branding-to-emails`.
