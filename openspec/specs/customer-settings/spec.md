# customer-settings Specification

## Purpose
TBD - created by archiving change add-general-settings-and-tracking. Update Purpose after archive.
## Requirements
### Requirement: General settings

The API SHALL store and expose a singleton general settings row with
`support_whatsapp`, `support_email` and `reservation_hold_hours` (default 48).

#### Scenario: Public read

- **WHEN** anyone requests `GET /api/v1/settings`
- **THEN** the response includes the support contact and the hold hours

#### Scenario: Admin update

- **WHEN** an admin updates the settings with a valid WhatsApp, email and hold
- **THEN** the new values are persisted and returned

#### Scenario: Invalid values

- **WHEN** the WhatsApp is not 8–20 digits, the email is malformed, or the hold
  is outside 1–720 hours
- **THEN** the API responds `400` and stores nothing

### Requirement: Configurable hold duration

Pending reservation responses SHALL compute `hold_expires_at` from the configured
`reservation_hold_hours`, and the reservation payment due date and reminder email
SHALL use the same value.

#### Scenario: Default hold

- **WHEN** no hold is configured
- **THEN** `hold_expires_at` is 48 hours after the contract creation

#### Scenario: Custom hold

- **WHEN** an admin sets the hold to 72 hours
- **THEN** new and pending reservations expose a 72-hour hold

### Requirement: Tracking timestamps

`ContractResponse` SHALL include `submitted_at`, `rejected_at`, `approved_at` and
`lot_status`.

#### Scenario: Receipt submitted

- **WHEN** the reservation receipt moves the contract to `submitted`
- **THEN** `submitted_at` is set

#### Scenario: Rejected contract

- **WHEN** an admin rejects a contract
- **THEN** `rejected_at` is set and the response includes the lot status

### Requirement: Resend account setup

`POST /api/v1/public/reservations/:guid/resend-access` SHALL regenerate the
temporary password and resend the account setup email when the customer has not
completed onboarding.

#### Scenario: Pending onboarding

- **WHEN** the applicant still has `must_change_password`
- **THEN** a new temporary password is generated, stored hashed, and emailed

#### Scenario: Already configured

- **WHEN** the applicant already changed their password
- **THEN** the API responds `409` and does not reset it

### Requirement: Financing limit settings

The deployment-wide settings SHALL expose `down_payment_min_percent`,
`down_payment_max_percent`, `payment_term_min`, `payment_term_max` and
`reservation_min_percent`, defaulting to 20, 80, 3, 24 and 50, and SHALL return
them from `GET /api/v1/settings`. `PUT /api/v1/settings` SHALL accept them
partially, merging the sent fields into the singleton row.

#### Scenario: Defaults before any admin change

- **WHEN** a deployment has never saved the new fields
- **THEN** the settings response reports 20, 80, 3, 24 and 50 and contract
  validation uses those values

#### Scenario: Percentages outside the allowed band

- **WHEN** an admin saves a percentage below 0 or above 100, a prima minimum that
  is not below its maximum, or a reservation percentage outside 0–100
- **THEN** the update is rejected with `400` and the stored values are unchanged

#### Scenario: Term range is ordered

- **WHEN** an admin saves `payment_term_min` greater than `payment_term_max`, or a
  bound outside 1–360 months
- **THEN** the update is rejected with `400`

### Requirement: Reservation minimum is a share of the prima

For a contract with a prima, the minimum reservation SHALL be
`reservation_min_percent` of that prima. The legacy absolute
`reservation_min_amount` SHALL NOT additionally constrain such a contract. Contracts
without a prima (bank and cash) SHALL keep the absolute floor.

#### Scenario: Small prima is reservable below the legacy amount

- **GIVEN** a lot priced at 8,000 with a 20% prima minimum and a 50% reservation
  minimum
- **WHEN** a reservation of 800 is created against a prima of 1,600
- **THEN** the request is accepted although 800 is below `reservation_min_amount`

#### Scenario: Bank reservation keeps the absolute floor

- **WHEN** a bank or cash contract is created with a reservation below
  `reservation_min_amount`
- **THEN** the request is rejected with `RESERVE_AMOUNT_BELOW_MINIMUM`

