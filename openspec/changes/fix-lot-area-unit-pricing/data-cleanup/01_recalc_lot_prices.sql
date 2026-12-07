-- Recalculates lot prices for projects priced in ft2/vara2 so every
-- available lot without an override price is priced as
--   price = (length * width m2 converted to the project unit)
--           * project.price_per_square_unit
-- matching the admin UI formula and the fixed backend formula
-- (openspec change fix-lot-area-unit-pricing).
--
-- Idempotent: rows already priced this way are left untouched.
-- Dimensions and override areas are never modified.
--
-- Factors: 1 m2 = 10.7639 ft2 = 1.431 vara2 (models/units.go).

-- Preview (run first): rows that would change, with old and new price.
WITH target AS (
  SELECT l.id,
         l.price AS old_price,
         round(round(l.length * l.width *
           CASE p.measurement_unit
             WHEN 'ft2'   THEN 10.7639
             WHEN 'vara2' THEN 1.431
             ELSE 1
           END, 2) * p.price_per_square_unit, 2) AS new_price
  FROM lots l
  JOIN projects p ON p.id = l.project_id
  WHERE p.measurement_unit IN ('ft2', 'vara2')
    AND l.status = 'available'
    AND coalesce(l.override_price, 0) = 0
)
SELECT l.id, l.project_id, l.name, l.length, l.width,
       t.old_price, t.new_price
FROM target t
JOIN lots l ON l.id = t.id
WHERE l.price IS DISTINCT FROM t.new_price
ORDER BY l.project_id, l.id;

-- Apply.
WITH target AS (
  SELECT l.id,
         round(round(l.length * l.width *
           CASE p.measurement_unit
             WHEN 'ft2'   THEN 10.7639
             WHEN 'vara2' THEN 1.431
             ELSE 1
           END, 2) * p.price_per_square_unit, 2) AS new_price
  FROM lots l
  JOIN projects p ON p.id = l.project_id
  WHERE p.measurement_unit IN ('ft2', 'vara2')
    AND l.status = 'available'
    AND coalesce(l.override_price, 0) = 0
)
UPDATE lots l
SET price = t.new_price,
    updated_at = now()
FROM target t
WHERE l.id = t.id
  AND l.price IS DISTINCT FROM t.new_price;

-- Verify: every recalculated lot must now match the formula, and form-edited
-- lots must be unchanged.
SELECT p.id AS project_id, p.measurement_unit, count(*) AS lots,
       count(*) FILTER (
         WHERE l.price <> round(round(l.length * l.width *
           CASE p.measurement_unit WHEN 'ft2' THEN 10.7639 WHEN 'vara2' ELSE 1 END
           , 2) * p.price_per_square_unit, 2)
       ) AS mismatches
FROM lots l
JOIN projects p ON p.id = l.project_id
WHERE p.measurement_unit IN ('ft2', 'vara2')
GROUP BY p.id, p.measurement_unit;
