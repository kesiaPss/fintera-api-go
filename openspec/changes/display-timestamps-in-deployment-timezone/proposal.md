## Why

The deployment exposes `general_settings.timezone` and already uses it for
business-calendar logic, but timestamps rendered by the backend (notification
emails and generated reports) are formatted with the process time zone. The
process runs in UTC, so a deployment configured for `America/Tegucigalpa` shows
hours six hours ahead in emails and "Generado el ..." report metadata.

## What Changes

- Notification emails format contract creation, reservation hold expiry and
  approval timestamps in the deployment time zone.
- Generated reports (commissions, overdue, operations, income flow, balance
  statement) use the deployment time zone for their "generated at" timestamp and
  period label.
- A shared formatting helper localizes stored instants before formatting, so
  future email/report code cannot reintroduce the UTC drift.
- No API shape, request/response contract, or database change.

## Capabilities

### New Capabilities

<!-- None -->

### Modified Capabilities

- `customer-settings`: timestamps shown in backend-generated content (emails and
  reports) must render in the configured deployment time zone.

## Impact

- `internal/models/general_settings.go` (formatting helper).
- `internal/services/email_service.go`.
- `internal/services/commissions_report.go`, `overdue_report.go`,
  `operations_report.go`, `income_flow_report.go`, `report_service.go`.
- Tests for timestamp localization.
