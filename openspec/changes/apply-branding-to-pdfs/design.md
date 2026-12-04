## Context

The API already stores the global application name in the singleton
`branding_settings` row (`app_name`, default `Fintera`) and exposes it through
`BrandingService` and `GET /api/v1/branding`. The email layer already renders
it: `EmailService` keeps a read-only `BrandingProvider` and resolves the name on
every render with `models.DefaultAppName` as fallback.

The PDF layer predates that wiring. The shared renderer in
`pdf_renderer.go` and the five native generators (`report_render_pdf.go`,
`balance_pdf.go`, `contract_pdf.go`, `rescission_pdf.go`,
`customer_record_pdf.go`) hardcode `FINTERA` in:

- the PDF metadata (`SetAuthor` / `SetCreator`),
- the big page-1 header of the account statement, contract, rescission and
  customer record,
- the small continuation header drawn on pages 2+,
- the footer of every page (`FINTERA · ...`).

`ContractPDFData` already declares a `Brand` field that is assigned but never
read by the renderer.

## Goals / Non-Goals

**Goals:**

- Every generated PDF shows the name the administrator configured in branding
  settings, in metadata, big header, continuation header and footer.
- A rename applies to the next download without restarting the API.
- Branding lookup never blocks or fails a PDF: worst case the file renders with
  `Fintera`.
- Keep the change small: no migrations, routes, Swagger annotations or
  environment changes.

**Non-Goals:**

- Rendering the uploaded branding logo image inside PDFs.
- Changing the legal name lines (`INVERSIONES FAMA, S.A. DE C.V.` and the
  signatory block); those are legal identifiers, not the application name.
- Changing XLSX/CSV exports, which never carried a brand.
- Parameterizing other static copy (page numbering, "generado electrónicamente").

## Decisions

### One shared brand on the renderer

`reportPDFRenderer` gains a `brand` field; `newReportPDFRenderer` takes it as a
third argument. Every generator normalizes its data brand
(`pdfBrandName(brand)`: trim, fall back to `models.DefaultAppName`) once, uses
it for `SetAuthor`/`SetCreator`/footer/header, and passes it to the renderer.
This keeps `continuationHeader` (called from `SetHeaderFunc` closures) able to
draw the brand without changing its signature at five call sites.

Alternative considered: pass the brand to `continuationHeader`/`drawFooter` as
arguments. Rejected because every generator would thread the same value through
closures, and a missed argument would silently reintroduce the default.

### Brand travels on the data payloads

- `ReportDocument.Brand` for the financial exports; `serveReportExport` stamps
  it from `ReportExportService.BrandName(ctx)` before rendering.
- `BalanceReportData.Brand`, set in `GenerateUserBalancePDF`.
- `ContractPDFData.Brand`, now actually populated from branding in
  `prepareContractPDFData` and actually used by the renderer.
- `RescissionPDFData.Brand` and `CustomerRecordPDFData.Brand`, inherited from
  the base contract payload in their `prepare...` functions.

Alternative considered: fetch branding inside each `build*PDF` function.
Rejected because they are pure functions of their payload and the tests build
them without a repository; carrying the brand on the payload keeps them
deterministic and easy to assert.

### Read-only provider injected through setters

`ReportService` and `ReportExportService` gain a `brandingRepo BrandingProvider`
field with `SetBrandingRepository`, mirroring `EmailService`. `BrandingProvider`
(the one-method `Get(ctx)` interface declared next to the email service) is
reused instead of a new interface; `repository.BrandingRepository` satisfies it.
Wiring happens in `NewServices`: `reportSvc.SetBrandingRepository(repos.Branding)`
and the same for the export service.

Alternative considered: construct both services with the branding service.
Rejected because `NewReportService`/`NewReportExportService` are called by many
tests with nils and positional arguments; a setter keeps them compiling.

### Read the name per request instead of caching

Each PDF generation calls `brandingRepo.Get(ctx)` once (single-row primary-key
lookup) and trims the result. No in-process cache is kept, mirroring the email
decision: downloads are far heavier than one indexed query, and a rename must be
visible on the very next download.

### Fallback to the default name, never fail the PDF

The shared `appNameFromBranding(ctx, repo)` helper (new file
`branding_name.go`) returns `models.DefaultAppName` when the repository is nil,
the row is missing (`gorm.ErrRecordNotFound`), the query errors, or the trimmed
name is empty. Real errors are logged with `logger.Warn`. `EmailService` is
refactored to use the same helper, so the fallback behavior has a single source
of truth.

### Long names do not break the layout

Names are capped at 60 characters by the branding service. Header/footer cells
render the brand through the existing `fit` helper, truncating with an ellipsis
instead of overrunning the reserved column widths.

## Risks / Trade-offs

- [One extra query per PDF download] → Single-row primary-key lookup; PDF
  rendering itself is orders of magnitude more expensive. No cache, so no
  invalidation to get wrong.
- [Database unavailable] → Branding lookup fails, the PDF renders with
  `Fintera`; the download still succeeds.
- [Long organization names] → `fit` truncates in the header/footer; names are
  capped at 60 characters by the branding service.
- [Brand with parentheses/backslashes] → gofpdf escapes PDF text strings when
  writing metadata and content; no manual escaping is added.
- [Tests that build PDFs without a repository] → They compile unchanged and
  exercise the `Fintera` fallback; new tests cover the configured-name path.

## Migration Plan

No database or data migration. Deploy the API; the existing branding row takes
effect immediately on the next download. Rollback is a code revert of the
service, wiring and renderer changes; no stored state depends on this change.

## Open Questions

None.
