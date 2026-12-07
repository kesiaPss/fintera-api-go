## Context

Projects store `price_per_square_unit` in their own measurement unit
(`m2` = 1, `ft2` = 10.7639, `vara2` = 1.431 m² per unit). A project unit
change converts the price per unit (`ConvertPricePerArea`) so the economics
survive. Lots carry `length`, `width`, an optional `override_area` and an
optional `measurement_unit` that resolves against the project unit.

Today `Lot.Area()` is a single value used for both meanings:

- **m² area** — used by `contract_pdf.go` (`property.AreaM2`), which prints
  it next to an "M2" label,
- **unit-native area** — used by `ToResponse().Area`, contract responses,
  the public catalog and the reports, which print it next to the project
  unit label.

That single value is `length × width` (or the override), i.e. m² only if the
dimensions are meters. The backend's `ProjectService.Update` unit-change
flow assumes dimensions are unit-native and rescales them with
`ConvertLength`, while the admin lot forms assume they are meters and
multiply the area by the factor before saving a price. The result is the
reported bug: auto-generated lots in `ft2`/`vara2` projects get
`price = 200 × price_per_square_unit` ("the m2 price") and only change after
someone edits each lot, which saves the converted price.

The report PDFs already assume the meters interpretation: dimensions are
formatted as `"%.2f m × %.2f m"` (`report_service.go`,
`contract_pdf.go`). The admin UI forms validate the converted price against
reality. The owner confirmed the meters-canonical model.

## Goals / Non-Goals

**Goals:**

- One pricing formula everywhere: `lot price = area in the lot's unit ×
  project price per square unit`.
- One geometry rule everywhere: dimensions are meters, never converted.
- `area` values surfaced by the API are unit-native so every consumer that
  labels them with the unit is correct.
- Existing data converges: lots priced by either formula end at the same
  value.

**Non-Goals:**

- No route, schema or configuration changes; no new API fields.
- No frontend work in this repo (companion change in `fintera-ui-react`).
- No change to override pricing: admin-entered `override_price` and
  `override_area` are never recalculated.

## Decisions

### D1 — Dimensions are meters (canonical)

`length` / `width` store meters for every project unit. The unit-change flow
drops its `ConvertLength` calls. Auto-generated lots keep their default
20 × 10 meters. This matches how the admin forms save dimensions and how the
PDFs already label dimensions. `ConvertLength` becomes unused and is
removed.

### D2 — `Lot.Area()` is unit-native, `Lot.AreaM2()` is square meters

`Area()` resolves the lot unit (`ResolveMeasurementUnit(lot unit, project
unit)`, falling back to `m2` when both are empty) and returns
`override_area` if set, else `ConvertArea(length × width, "m2", unit)`.
Override areas stay unit-native: the admin forms already save them that way
and the unit-change flow already converts them with `ConvertArea`, which is
correct under this model.

`AreaM2()` returns square meters: `length × width`, or the override divided
by the unit factor. `contract_pdf` uses it for its `AreaM2` field.

Resolution must not depend on `Project` being preloaded: lots persist their
own `measurement_unit` in every create/update path, so a nil lot unit falls
back to `m2` (factor 1) and legacy rows behave exactly as today.

### D3 — One price formula in every recalculation path

`ProjectService.Create` (auto lots), `ProjectService.Update` (unit change
and price change), and `LotService.Update` (price 0) all compute
`Area() × price_per_square_unit` for `available` lots without an
`override_price`. Because the admin form saves the same formula, prices stop
flipping between the two interpretations.

### D4 — Data cleanup runs as a verified ops step, not a migration

Existing rows were priced with either formula, and a project whose unit was
changed after creation has rescaled dimensions that must be divided back by
the factor. Restoring old values is not possible from a migration, so the
cleanup is a reviewed SQL step executed against production with a backup,
documented inside this change instead of an immutable migration pair.

Cleanup rules:

1. For every project whose unit was changed after creation, the flow
   rescaled each lot's `length` and `width` by the unit factor; divide them
   back by the factor to restore meters. `override_area` was converted
   unit-to-unit, which is correct under the new model and stays untouched.
2. Recalculate `price` for every `available` lot without `override_price`:
   `price = area_in_unit × project.price_per_square_unit`. This is
   idempotent — lots the admin already priced through the form keep their
   value; auto-generated and backend-recalculated lots converge to it.

Affected projects are identified from the audit log and by inspecting
projects whose stored unit differs from `m2` before the SQL runs.

## Risks

- **Mixed historical data** — mitigated by the idempotent price recalc and
  by identifying unit-changed projects before touching dimensions.
- **API consumers of `area`** — the field is now unit-native. The admin UI
  handles this correctly after the companion change; PDFs and reports
  already label the value with the unit. Contract responses
  (`lot_measurement_unit`, `lot_area`) and the public catalog are consistent
  under the new semantics.
- **Legacy lots with a nil unit** — factor 1 keeps their current behavior.
