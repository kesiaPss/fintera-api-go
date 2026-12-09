## 1. Shared formatting

- [x] 1.1 Add `FormatInDeployment(t time.Time, layout string) string` to `internal/models/general_settings.go` and verify with a unit test pinned to `America/Tegucigalpa`.
- [x] 1.2 Use `FormatInDeployment` for `contract.CreatedAt`, `HoldExpiresAt`, `contract.ApprovedAt` and `payment.ApprovedAt` in `internal/services/email_service.go`; verify the email tests pass.

## 2. Generated timestamps

- [x] 2.1 Replace `time.Now()` with `models.BusinessNow()` in `internal/services/commissions_report.go`, `overdue_report.go`, `operations_report.go`, `income_flow_report.go`.
- [x] 2.2 Pass `models.BusinessNow()` into `prepareBalancePDFData` in `internal/services/report_service.go`; verify the balance report tests pass.
- [x] 2.3 Add a test asserting a report document's `GeneratedAt` uses `models.DeploymentLocation()`.

## 3. Verification

- [x] 3.1 Run `go build ./...` and `go test ./...` and confirm they succeed.
- [x] 3.2 Run `openspec validate display-timestamps-in-deployment-timezone --strict`.
