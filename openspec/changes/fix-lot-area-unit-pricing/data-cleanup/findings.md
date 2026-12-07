# Data cleanup findings (task 4.1) — 2026-12-07

Database: `DATABASE_URL` from the repo `.env` (dev/staging).

## Affected projects

Only two projects use a non-`m2` measurement unit:

| id | name | unit | price_per_square_unit | lots | created |
|----|------|------|----------------------:|------|---------|
| 35 | Condominios Portuarios ft2 | ft2 | 2500 | 35 (all `available`, no overrides) | 2026-12-07 11:16 |
| 38 | Residencial nueva vista varas2 | vara2 | 2500 | 30 (all `available`, no overrides) | 2026-12-07 11:40 |

## Unit-change history: none

The audit log for both projects shows a `CREATE` and two `UPDATE` rows that
are renames only (`... mt2` → `... ft2` at 11:37). No lot has an
`updated_at` around those updates and no dimension shows the 65.62 / 28.62
values the old rescale flow would have produced, so **no project changed its
measurement unit after creation** and no dimension reversion is needed
(task 4.2 is a no-op).

## Price state

Prices split exactly along the two formulas of the bug:

- Form-edited lots (the converted price, correct under the new model):
  - project 35 `Con-001` (10.80 × 10.50) → 3,051,575 = 1220.63 ft² × 2500
  - project 35 `Cond-004` (20 × 10) → 5,381,950 = 2152.78 ft² × 2500
  - project 38 `Lote 001` (20 × 10) → 715,500 = 286.2 varas² × 2500
- Auto-generated / never-edited lots (the unconverted price): the rest
  (200 × 2500 = 500,000 in both projects).

The recalculation in `01_recalc_lot_prices.sql` converges the unconverted
rows onto the form-edited values (both formulas produce identical results
under the new model), so running it is idempotent: 33 rows change in
project 35 and 29 in project 38; the three form-edited rows keep their
price.

## Expected outcome

| project | rows updated | new price for 20 × 10 lots |
|---------|-------------:|---------------------------:|
| 35 | 33 | 5,381,950.00 |
| 38 | 29 | 715,500.00 |
