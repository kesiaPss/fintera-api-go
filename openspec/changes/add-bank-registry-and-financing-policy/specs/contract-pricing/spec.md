## MODIFIED Requirements

### Requirement: Contract pricing validation

Creating a contract through either the public portal endpoint or the authenticated
endpoint, and updating a pending contract's amount fields, SHALL validate the
prima against `down_payment_min_percent` and `down_payment_max_percent` of the
price, the reservation against `reservation_min_percent` of the prima and against
the prima itself, and the payment term against the configured month range. Bank
contracts that reference a registry bank SHALL validate the fixed bank prima
instead of the global window, as described in "Bank prima follows the registry
bank".

#### Scenario: Prima below the configured minimum

- **WHEN** a direct contract is created with a prima below the configured minimum
  percentage
- **THEN** the request is rejected with `400` and `code: DOWN_PAYMENT_BELOW_MINIMUM`
  including `min_percent` and `min_amount`

#### Scenario: Reservation above the prima

- **WHEN** a reservation greater than the prima is submitted
- **THEN** the request is rejected with `code: RESERVE_ABOVE_DOWN_PAYMENT`

#### Scenario: Term outside the configured range

- **WHEN** a payment term below `payment_term_min` or above `payment_term_max` is
  submitted
- **THEN** the request is rejected with `code: PAYMENT_TERM_OUT_OF_RANGE`

#### Scenario: Updating a pending contract cannot bypass the limits

- **WHEN** a pending contract is patched to a reservation below the configured
  share of its prima
- **THEN** the update is rejected and the stored contract is unchanged

#### Scenario: The lot is not claimed by a rejected reservation

- **WHEN** contract creation fails pricing validation
- **THEN** no contract row and no lot hold are created and the lot stays available

#### Scenario: Bank contract uses its bank window

- **WHEN** a bank contract references a registry bank with a 10% reference
  percentage
- **THEN** its prima is validated against that fixed percentage instead of the
  global 20%–80% window

## ADDED Requirements

### Requirement: Direct financing markup

A project SHALL store `direct_financing_markup_percent`, copied from the
deployment setting when the project is created, backfilled to 0 for projects that
already exist, and editable through the project create/update endpoints with a
0–100 range. A new direct contract SHALL set its amount to the lot's list price
plus the project markup, rounded to the nearest 1,000. Cash and bank contracts
SHALL use the list price. Changing the deployment setting or a project's markup
SHALL NOT modify contracts that already exist.

#### Scenario: New project applies the deployment default

- **GIVEN** a deployment setting of 10% and an existing project with a 0% backfill
- **WHEN** an admin creates a new project without sending a markup
- **THEN** the project stores 10%

#### Scenario: Direct price carries the markup

- **GIVEN** a lot priced at 1,000,000 in a project with a 10% markup
- **WHEN** a direct reservation is created
- **THEN** the contract amount is 1,100,000

#### Scenario: Rounding to the nearest thousand

- **GIVEN** a list price of 1,234,000 and a 10% markup
- **WHEN** a direct contract is created
- **THEN** the amount is 1,357,000 (1,357,400 rounded to the nearest 1,000)

#### Scenario: Existing projects are untouched

- **GIVEN** a project created before this change with a 0% markup
- **WHEN** a new direct contract is created for it
- **THEN** the contract amount equals the lot's list price

#### Scenario: Cash and bank use the list price

- **WHEN** a cash or bank contract is created for a lot in a project with a
  nonzero direct markup
- **THEN** the contract amount equals the lot's list price

#### Scenario: Negotiated prices are net

- **WHEN** an admin negotiates a direct contract through approve-with-conditions
  or adjust-conditions
- **THEN** the submitted price becomes the contract amount with no additional
  markup

#### Scenario: Preview matches creation

- **WHEN** the financing preview is requested for a direct plan with a project id
  and the list price
- **THEN** the preview applies the same markup and rounding as creation

### Requirement: Public project markup disclosure

Public project responses SHALL include the project's
`direct_financing_markup_percent`, including 0 for projects that predate this
change, so reservation clients can disclose the cash versus financed price and
compute their local pricing fallback without assuming the deployment default.

#### Scenario: New project exposes its snapshot

- **WHEN** a client reads a project created with a 10% markup
- **THEN** the public response includes `direct_financing_markup_percent: 10`

#### Scenario: Existing project exposes zero

- **WHEN** a client reads a project that predates this change
- **THEN** the public response includes `direct_financing_markup_percent: 0`

### Requirement: Rounded installments

Direct financing SHALL round each regular installment to the nearest 100 and
SHALL make the last installment absorb the remainder so the installments sum to
`amount − prima`. The preview's `summary.monthly` SHALL report the regular
installment, not the adjusted last row. Rebuilding unpaid installments after a
condition change SHALL follow the same rounding.

#### Scenario: Installments are rounded to hundreds

- **GIVEN** a financed amount of 880,000 over 12 months
- **WHEN** the schedule is generated
- **THEN** installments 1–11 are 73,300 and installment 12 is 73,700

#### Scenario: Rows sum to the financed amount

- **WHEN** a direct schedule is generated
- **THEN** the reservation, prima balance and installments sum to the contract
  amount

#### Scenario: Preview monthly

- **WHEN** the preview summarizes the plan above
- **THEN** `summary.monthly` is 73,300

### Requirement: Bank prima follows the registry bank

For a bank contract that references a registry bank, the prima SHALL be fixed at
`price × reference_down_payment_percent`, rounded to cents, and the global
`down_payment_min_percent`/`down_payment_max_percent` window SHALL NOT apply.
The reservation rule (`reservation_min_percent` of the prima, at most the prima)
SHALL keep applying. A negotiated price SHALL re-derive the fixed prima; a
negotiated down-payment percentage that differs from the bank's reference SHALL
be rejected with `code: DOWN_PAYMENT_PERCENT_FIXED_BY_BANK`. Bank contracts
without a `bank_id` SHALL keep the current global-window behavior.

#### Scenario: Bank prima is fixed

- **GIVEN** a bank contract referencing a bank with a 10% reference and a price
  of 1,500,000
- **WHEN** the contract is created
- **THEN** its prima is 150,000

#### Scenario: Global minimum does not reject a 10% bank

- **GIVEN** a deployment global minimum of 20%
- **WHEN** a bank contract with a 10% reference bank is created
- **THEN** the request is accepted

#### Scenario: Reservation still follows the prima

- **WHEN** the reservation of the bank contract above is below 50% of 150,000
- **THEN** the request is rejected with `RESERVE_BELOW_MINIMUM_PERCENT`

#### Scenario: Negotiated price re-derives the prima

- **WHEN** an admin negotiates the bank contract above to 1,600,000
- **THEN** the prima becomes 160,000

#### Scenario: Negotiated percentage is rejected

- **WHEN** an admin tries to negotiate a bank contract to a 15% prima for a
  bank whose reference is 10%
- **THEN** the request is rejected with `DOWN_PAYMENT_PERCENT_FIXED_BY_BANK`

#### Scenario: Preview derives the bank prima

- **WHEN** the financing preview is requested with a `bank_id` and a bank price
- **THEN** the preview reports the bank-fixed prima and its plan

#### Scenario: Preview accepts the project id or GUID

- **WHEN** the direct preview is requested with `project_id` set to either the
  numeric project id or the project GUID
- **THEN** the preview resolves the project and applies its markup

#### Scenario: Invalid project reference

- **WHEN** the direct preview is requested with a `project_id` that is neither an
  existing numeric id nor an existing GUID
- **THEN** the request is rejected with `400`

#### Scenario: Legacy bank contract keeps the window

- **GIVEN** an existing bank contract with no bank id
- **WHEN** its schedule fields are updated
- **THEN** the current global prima window still applies
