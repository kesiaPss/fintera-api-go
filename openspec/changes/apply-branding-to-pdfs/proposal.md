## Why

Every generated PDF hardcodes `FINTERA` in its big header, the small header on
continuation pages, the footer and the document metadata, so rebranding the
platform through `branding_settings.app_name` changes the admin app, the portal
and the emails but every downloadable document still says `FINTERA`. An
administrator who renames the organization to "Grupo Alpha" still hands
customers an account statement, contract, rescission or report branded with the
old name.

## What Changes

- Make every native PDF generator read the configured application name from
  `branding_settings.app_name` at render time, falling back to
  `models.DefaultAppName` (`Fintera`) when the row is missing, unreadable or
  empty.
- Replace the hardcoded brand in all generated PDFs:
  - financial report exports (operations, commissions, income flow, overdue) —
    XLSX/CSV files are unaffected,
  - account statement (`user_balance_pdf`),
  - purchase promise contract (`user_promise_contract_pdf`),
  - contract rescission (`user_rescission_contract_pdf`),
  - customer record (`customer_record_pdf`).
- Apply the configured name to PDF metadata (`SetAuthor`/`SetCreator`), the
  big header, the small continuation header and the footer.
- Inject the branding repository into `ReportService` and
  `ReportExportService`, following the existing `Set...` pattern used by
  `EmailService`.
- No API, route, database or configuration changes. No **BREAKING** changes.

## Capabilities

### New Capabilities

- `pdf-branding`: every PDF the API generates renders the application name
  configured in branding settings (header, continuation header, footer and
  metadata) with a safe default when branding is unavailable, and a rename is
  visible on the next download without a restart.

### Modified Capabilities

None.

## Impact

- `internal/services/pdf_renderer.go` — shared renderer carries the brand.
- `internal/services/report_render_pdf.go`, `balance_pdf.go`,
  `contract_pdf.go`, `rescission_pdf.go`, `customer_record_pdf.go` — brand in
  metadata, headers and footers.
- `internal/services/report_service.go`,
  `internal/services/report_export_service.go`,
  `internal/services/report_export_types.go` — branding lookup and brand field
  on the document/data payloads.
- `internal/handlers/report_export_handler.go` — stamp the document brand
  before rendering.
- `internal/services/services.go` — wire `repos.Branding` into both services.
- Tests under `internal/services` and `internal/handlers`.
- `docs/architecture/data-model.md` — branding settings also drive PDFs.
- No migrations, routes, Swagger annotations or environment variables.
