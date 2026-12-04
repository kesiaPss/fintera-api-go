## ADDED Requirements

### Requirement: Financing plan preview

The API SHALL expose `GET /api/v1/public/financing/preview` without
authentication, accepting `price`, `reserve`, `down_payment`, `payment_term`,
`financing_type` and, for bank/cash, `max_payment_date`. It SHALL return the
payment rows the schedule generator would produce for that plan — each with
`payment_type`, `amount`, `due_date` and `description` — and a `summary` with
`payment_count`, `price`, `reserve`, `down_payment`, `prima_balance`,
`financed`, `monthly`, `term`, `due_day` and `financing_type`. The preview SHALL
not persist anything.

#### Scenario: Preview matches the generated schedule

- **GIVEN** a direct plan with a price of 200,000, a prima of 60,000 and a
  reservation of 30,000
- **WHEN** the preview is requested
- **THEN** the rows are a reservation of 30,000, a down payment of 30,000 and 12
  installments, and the summary reports `financed` 140,000 with
  `prima_balance` 30,000

#### Scenario: Preview skips the prima row when the reserve covers it

- **GIVEN** a plan whose reservation equals its prima
- **WHEN** the preview is requested
- **THEN** no down payment row is returned and `prima_balance` is 0

#### Scenario: Bank and cash plans

- **GIVEN** a bank or cash plan with a `max_payment_date`
- **WHEN** the preview is requested
- **THEN** the rows are the reservation and one balance payment due on that date,
  and `financed` is `price − reserve`

### Requirement: Preview rejects plans the policy refuses

The preview SHALL validate the submitted plan with the same pricing rule as
contract creation and SHALL answer `400` with the same error code and limit
details (`DOWN_PAYMENT_BELOW_MINIMUM`, `DOWN_PAYMENT_ABOVE_MAXIMUM`,
`RESERVE_BELOW_MINIMUM_PERCENT`, `RESERVE_ABOVE_DOWN_PAYMENT`,
`PAYMENT_TERM_OUT_OF_RANGE`). Malformed or non-positive inputs SHALL also answer
`400`.

#### Scenario: Reserve below the configured share

- **GIVEN** a reservation under `reservation_min_percent` of the prima
- **WHEN** the preview is requested
- **THEN** the response is `400` with `code: RESERVE_BELOW_MINIMUM_PERCENT`

#### Scenario: Missing price

- **WHEN** the preview is requested without a positive `price`
- **THEN** the response is `400` and no schedule is returned

## MODIFIED Requirements

### Requirement: General settings

The API SHALL store and expose a singleton general settings row with
`support_whatsapp`, `support_email`, `reservation_hold_hours` (default 48), the
financing limits and the document requirements `require_identity_document`
(default true), `require_tax_document` (default true) and
`require_income_proof` (default false).

#### Scenario: Public read

- **WHEN** anyone requests `GET /api/v1/settings`
- **THEN** the response includes the support contact, the hold hours, the
  financing limits and the document requirements

#### Scenario: Admin update

- **WHEN** an admin updates the settings with a valid WhatsApp, email, hold and
  document requirements
- **THEN** the new values are persisted and returned

#### Scenario: Invalid values

- **WHEN** the WhatsApp is not 8–20 digits, the email is malformed, the hold is
  outside 1–720 hours, or a document requirement is not a boolean
- **THEN** the API responds `400` and stores nothing

#### Scenario: Document requirements are partial

- **WHEN** an admin saves only `require_income_proof`
- **THEN** the other document requirements keep their stored values and the
  process-wide policy is refreshed without a restart
