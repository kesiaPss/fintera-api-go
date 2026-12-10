## Context

See `proposal.md` — Why. `models.DeploymentLocation()` already resolves the
configured `timezone` and refreshes when settings are loaded or saved. Business
rules (overdue, payment windows) use it through `BusinessNow()` and
`StartOfBusinessDay`.

The remaining gap is presentation. `AuditLog` and other API payloads carry
instants, but emails and report documents build human strings with
`time.Format(...)` on values that carry the process zone (UTC in Docker). The
same applies to "now" timestamps created with `time.Now()`.

## Goals / Non-Goals

**Goals:**

- Localize stored instants before formatting them in emails and reports.
- Use the business clock for "generated at" timestamps and default periods.
- Provide one helper so the rule is enforced consistently.

**Non-Goals:**

- Changing API payloads, database columns, or job scheduling.
- Localizing API JSON timestamps (clients do that themselves).
- Changing date-only columns, which are already exposed as `YYYY-MM-DD`.

## Decisions

### `models.FormatInDeployment(time, layout)`

Add a small helper next to `DateOnlyPtr`:

```go
func FormatInDeployment(t time.Time, layout string) string {
    return t.In(DeploymentLocation()).Format(layout)
}
```

Emails call it for stored instants (`contract.CreatedAt`,
`models.HoldExpiresAt(...)`, `contract.ApprovedAt`, `payment.ApprovedAt`).
Alternative considered: convert at each call site with `.In(...)` — rejected
because the rule is easy to forget, which is how the bug appeared.

### `BusinessNow()` for generated timestamps

Report builders that currently start with `time.Now()` use
`models.BusinessNow()` instead. The time carries the deployment location, so
existing `.Format(...)` calls and `reportPeriodLabel(..., now)` render the
business wall clock without touching the renderers.

Alternative considered: keep `time.Now()` and convert in every renderer —
rejected because the document model would still carry a process-zone time and
each renderer would need the conversion.

## Risks / Trade-offs

- **Report builders called with an explicit time in tests** → Existing tests use
  `reportPeriodLabel(nil, nil, doc.GeneratedAt)` and the fixture dates; moving
  to the business clock keeps the same calendar day for the default zone.
- **Nil approval pointers** → Approval emails only run after the timestamp is
  set; the helper does not change nil handling relative to the current direct
  `Format` call.
- **Deployment zone changed while a job is running** → `DeploymentLocation()` is
  read per call and the settings service refreshes it on save, so new content
  uses the new zone without a restart.
