## 1. Model: area semantics

- [x] 1.1 `internal/models/lot.go`: add `effectiveUnit()` (resolve `MeasurementUnit` via `ResolveMeasurementUnit` with an `m2` fallback; no `Project` preload dependency) and rework `Area()` to return the unit-native area — `override_area` when set, else `ConvertArea(length × width, "m2", unit)`.
- [x] 1.2 Add `AreaM2()`: `override_area / unit factor` when set, else `length × width`.
- [x] 1.3 `internal/models/units.go`: remove `ConvertLength` and `units_test.go`: remove `TestConvertLength` (its m²→unit expectations move into service tests).
- [x] 1.4 Update `models/lot_test.go` (or add one) covering: lot with unit `vara2` and 20 × 10 → `Area() == 286.2`, `AreaM2() == 200`; override area in the unit → `Area()` returns it as stored and `AreaM2()` divides by the factor; nil unit → legacy behavior.

## 2. Services: one price formula, no dimension conversion

- [x] 2.1 `internal/services/project_service.go` `Create`: auto-generated lot `Price = lot.Area() * project.PricePerSquareUnit` (replace the `* 200.0` comment-priced line); keep dimensions 20 × 10 meters.
- [x] 2.2 `ProjectService.Update` unit-change branch: remove the `ConvertLength` calls on `Length`/`Width`; keep the `ConvertArea` conversion of `override_area`; recalculate available, non-override prices with `Area() × project.PricePerSquareUnit`.
- [x] 2.3 `ProjectService.Update` price-change branch: recalculate with `Area() × project.PricePerSquareUnit`.
- [x] 2.4 `LotService.Update`: recalculate `lot.Price = lot.Area() * lot.Project.PricePerSquareUnit` when the price is zero.
- [x] 2.5 Update `project_service_test.go`: the unit-change test now asserts dimensions stay `20 × 10` while the project price converts (100 → 9.29 for ft2) and available lot prices are recalculated with the converted area; add a create test asserting auto lots in a `vara2` project with price 100 get price 28,620 (and an `ft2` case with 2152.78 × price).

## 3. Consumers of the unit-native area

- [x] 3.1 `internal/services/contract_pdf.go`: `property.AreaM2` uses `contract.Lot.AreaM2()`; `property.Area` keeps `Area()` with the unit label; keep the `"m × m"` dimensions format.
- [x] 3.2 `internal/services/report_service.go`: keep `Area()` + resolved unit (correct under the new semantics); verify the rendered label matches the unit.
- [x] 3.3 `internal/models/payment.go`: append `" m"` to the lot dimension string.
- [x] 3.4 `internal/models/contract.go` (`LotArea`) and `internal/services/public_catalog_service.go`: verify they surface `Area()` unit-native and their consumers label it with the unit; add Swagger description for `area` if the annotation mentions the unit.

## 4. Data cleanup (ops step, verified against production)

- [x] 4.1 Identify affected projects: query projects with `measurement_unit != 'm2'` and cross-check the audit log for unit-change `UPDATE` rows; confirm with the owner which projects changed unit after creation.
- [x] 4.2 For confirmed unit-changed projects only: restore `length`/`width` to meters (divide by the unit factor) in a reviewed SQL script with a backup; leave `override_area` untouched.
- [x] 4.3 Recalculate `price` for `available` lots without `override_price` in every `ft2`/`vara2` project: `price = area_in_unit × price_per_square_unit` (idempotent; script reviewed with the owner).
- [x] 4.4 Record the executed SQL and the affected project list in this change folder before archiving.

## 5. Docs and verification

- [x] 5.1 Update `docs/architecture/data-model.md`: lot `length`/`width` are meters; `override_area` is in the project unit; the API `area` field is unit-native.
- [x] 5.2 Update `docs/architecture/domain-flows.md` if it describes the project unit-change flow.
- [x] 5.3 Run `make fmt`, `go build ./...`, `go test ./...`, `make lint`; run `make swagger` only if handler annotations changed.
- [x] 5.4 Leave the exact frontend change list (labels → m, override detection, unit-change dialog copy) for the companion `fintera-ui-react` change.
