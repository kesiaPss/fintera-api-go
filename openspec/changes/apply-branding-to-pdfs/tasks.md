## 1. Branding lookup

- [x] 1.1 Add `internal/services/branding_name.go` with `appNameFromBranding(ctx, repo BrandingProvider)`: trim the configured name, fall back to `models.DefaultAppName` on nil repo, `gorm.ErrRecordNotFound`, read error or empty name, and log real errors with `logger.Warn`.
- [x] 1.2 Refactor `EmailService.brandName` (`internal/services/email_service.go`) to delegate to the shared helper; keep the existing behavior and tests green.

## 2. Renderer carries the brand

- [x] 2.1 `internal/services/pdf_renderer.go`: add a `brand` field to `reportPDFRenderer`, take it in `newReportPDFRenderer`, add a `pdfBrandName(brand string)` normalizer, and draw the brand in `continuationHeader` through `fit`.
- [x] 2.2 `internal/services/report_render_pdf.go`: render `doc.Brand` in metadata, continuation header and footer, falling back to the default when empty.
- [x] 2.3 `internal/services/balance_pdf.go`: render `data.Brand` in metadata, big header, continuation header and footer.
- [x] 2.4 `internal/services/contract_pdf.go`: render `data.Brand` (already a field) in metadata, big header, continuation header and footer.
- [x] 2.5 `internal/services/rescission_pdf.go`: add `Brand` to `RescissionPDFData` and render it in metadata, big header, continuation header and footer.
- [x] 2.6 `internal/services/customer_record_pdf.go`: add `Brand` to `CustomerRecordPDFData` and render it in metadata, big header, continuation header and footer.

## 3. Branding flows into the payloads

- [x] 3.1 `internal/services/report_service.go`: add a `brandingRepo BrandingProvider` field with `SetBrandingRepository` and an `appName(ctx)` helper; set the brand in `GenerateUserBalancePDF` and `prepareContractPDFData`, and inherit it in `prepareCustomerRecordPDFData` and `prepareRescissionPDFData`.
- [x] 3.2 `internal/services/report_export_types.go`: add `Brand` to `ReportDocument`.
- [x] 3.3 `internal/services/report_export_service.go`: add a `brandingRepo` field with `SetBrandingRepository` and an exported `BrandName(ctx)` helper.
- [x] 3.4 `internal/handlers/report_export_handler.go`: stamp `document.Brand` from the export service before rendering in `serveReportExport`.
- [x] 3.5 `internal/services/services.go`: wire `repos.Branding` into both `ReportService` and `ReportExportService`.

## 4. Tests

- [x] 4.1 Add `internal/services/branding_name_test.go`: configured name ("Grupo Alpha"), nil repo, `gorm.ErrRecordNotFound`, read error and empty/whitespace fallbacks.
- [x] 4.2 Extend `internal/services/report_render_test.go`: a PDF rendered with `doc.Brand = "Grupo Alpha"` embeds the name in metadata and contains no `FINTERA`; an empty brand falls back.
- [x] 4.3 Extend the PDF tests (`balance_pdf_test.go` covered via `report_service_test.go`, `contract_pdf_test.go`, `customer_rescission_pdf_test.go`): building with a configured brand embeds the name; a report service with a fake branding repo stamps `Brand` on the payloads (balance, contract, rescission, customer record).
- [x] 4.4 Extend `internal/handlers/report_export_handler_test.go`: `serveReportExport` sets the document brand from the service and renders PDF metadata with it.
- [x] 4.5 Confirm no remaining hardcoded `"FINTERA"` brand in the PDF generators (`grep -rn "FINTERA" internal/services` shows no hits outside tests/legal names).

## 5. Docs and verification

- [x] 5.1 Update `docs/architecture/data-model.md` (branding section) to note that generated PDFs render `app_name` with the `Fintera` fallback.
- [x] 5.2 Run `gofmt`/`make fmt`, `go build ./...` and `go test ./...`.
- [x] 5.3 Run `make lint` if `golangci-lint` is available.
- [x] 5.4 Run `openspec validate apply-branding-to-pdfs`.
