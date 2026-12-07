## ADDED Requirements

### Requirement: Lot dimensions are stored and kept in meters

Lot `length` and `width` SHALL be interpreted and stored as meters for every
project measurement unit, and the system SHALL NOT rescale them when the
project measurement unit changes. Auto-generated lots SHALL default to
20 × 10 meters.

#### Scenario: Auto-generated lots keep metric dimensions

- **WHEN** an administrator creates a project with any measurement unit and a
  lot count greater than zero
- **THEN** every generated lot has `length = 20`, `width = 10` and those
  values are meters regardless of the project unit

#### Scenario: Changing the project unit keeps dimensions

- **WHEN** an administrator changes a project's measurement unit from `m2` to
  `vara2` (or `ft2`) or back
- **THEN** the project's price per square unit is converted so the economics
  are preserved, and every lot keeps its stored `length` and `width`

### Requirement: Lot price is the unit-native area times the project price per unit

A lot's calculated price SHALL equal its area expressed in the lot's
measurement unit multiplied by the project `price_per_square_unit`, where the
area in the unit is the override area when set, otherwise
`length × width` converted from square meters to the unit. Every backend
recalculation path (project creation with a lot count, project unit change,
project price change, and lot update with a zero price) SHALL use this
formula for `available` lots without an `override_price`, and SHALL never
recalculate lots that have an `override_price`.

#### Scenario: Auto-generated lots are priced with the converted area

- **WHEN** an administrator creates a `vara2` project with a price per square
  unit of 100 and a lot count of 8
- **THEN** each generated lot is priced 28,620 (200 m² = 286.2 varas² × 100)

#### Scenario: An ft2 project prices auto-generated lots with the conversion

- **WHEN** an administrator creates an `ft2` project with a price per square
  unit of 100 and auto-generated lots
- **THEN** each generated lot is priced 215,278 (200 m² = 2152.78 ft² × 100)

#### Scenario: Manual lot prices are preserved

- **WHEN** a lot has an `override_price` set and the administrator changes the
  project price per unit or measurement unit
- **THEN** the lot keeps its `override_price`

#### Scenario: Repricing converges with the admin form

- **WHEN** the project price per unit changes and the backend recalculates an
  available lot without an override price
- **THEN** the recalculated price equals the price the admin UI form computes
  and saves for the same dimensions

### Requirement: API surfaces the area in the project measurement unit

Lot area values returned by the API SHALL be expressed in the lot's resolved
measurement unit — `area` in lot responses, `lot_area` in contract responses,
and the public catalog lot area — while square-meter figures (such as the
contract PDF `AreaM2` field) SHALL be computed independently in square
meters.

#### Scenario: Lot response area matches the displayed unit

- **WHEN** the API returns a lot that belongs to a `vara2` project with
  dimensions 20 × 10 meters and no override area
- **THEN** `area` is 286.2 and `measurement_unit` is `vara2`, so the value is
  correct when labeled "varas²"

#### Scenario: Contract PDF reports both units correctly

- **WHEN** a contract PDF is generated for a lot of a `ft2` project with
  dimensions 20 × 10 meters and no override area
- **THEN** the document shows the area as 2152.78 ft² and the square-meter
  figure as 200.00 m²
