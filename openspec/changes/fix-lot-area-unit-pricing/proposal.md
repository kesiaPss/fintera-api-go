## Why

Projects can be priced per square meter (`m2`), square foot (`ft2`) or square
vara (`vara2`). The backend and the admin UI disagree on what lot `length` /
`width` mean for `ft2`/`vara2` projects, so the same lot gets two different
prices depending on where it was last touched:

- The backend treats stored dimensions as **native to the project unit**: the
  auto-generated lots get `price = 20 × 10 × price_per_square_unit` with
  20 × 10 interpreted as ft/varas, and `ProjectService.Update` even rescales
  every lot's dimensions with `ConvertLength` when the project unit changes.
- The admin UI lot forms treat the dimensions the admin types as **meters**:
  they multiply the typed `length × width` by the unit factor and save
  `price = length × width × factor × price_per_square_unit`.

For an `m2` project both formulas agree (factor = 1). For `ft2` the edited
price is 10.76× the auto price, and for `vara2` it is 1.431×. Admins see
auto-created lots "priced as if the unit were m2" and the price only changes
after editing each lot. Lots recalculated by the backend (project price
change or unit change) silently flip back to the unconverted price.

Product decision (confirmed with the owner on 2026-12-07 with a worked
example — varas² project, price per unit 100, lot 20 × 10 → expected price
28,620, i.e. the converted one): **dimensions are entered and stored in
meters; the project unit only defines the area and price units.**

## What Changes

- Redefine the lot geometry semantics: `length` / `width` are always meters
  and are never converted. The project unit change stops rescaling lot
  dimensions.
- Split the two area meanings that today share `Lot.Area()`:
  - `Lot.Area()` returns the area **in the lot's measurement unit**
    (override area as stored, otherwise `ConvertArea(length × width, "m2",
    unit)`; lots without a unit behave as `m2`).
  - new `Lot.AreaM2()` returns pure square meters.
- Auto-generated lots in `ProjectService.Create` are priced as
  `Area() × price_per_square_unit` (converted), not `200 × price`.
- Price recalculations in `ProjectService.Update` (unit change and price
  change) and `LotService.Update` use `Area() × price_per_square_unit`.
- API outputs carry the unit-native area: `LotResponse.Area`, contract
  `LotArea` and the public catalog lot area are already unit-native;
  `contract_pdf` uses `AreaM2()` for its `AreaM2` field; payment dimension
  strings are labeled with meters.
- Remove the now-unused `models.ConvertLength` helper.
- One-off data cleanup for existing projects priced with either formula
  (recalculate available, non-override lot prices; revert dimensions that a
  past unit change rescaled).
- Companion UI change in `fintera-ui-react` (`fix-lot-area-unit-pricing`)
  aligns labels, override detection and display consumers. No route,
  migration-schema or configuration changes. No **BREAKING** API change —
  field names are unchanged, the `area` field's unit is now documented as
  the project measurement unit.
