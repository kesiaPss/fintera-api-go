## MODIFIED Requirements

### Requirement: Cash balance months window
The general settings SHALL carry `cash_payment_due_months` (default 6): the
months the admin configures for a cash contract's balance payment. It SHALL be
between 1 and 100, and the schedule SHALL date the balance at today + those
months (the customer gets no date picker).

#### Scenario: Public read includes the months window
- **WHEN** anyone requests `GET /api/v1/settings`
- **THEN** the response includes the cash months window

#### Scenario: Admin update with a valid window
- **WHEN** an admin updates the settings with a valid months value
- **THEN** the new value is persisted and returned

#### Scenario: Invalid values
- **WHEN** the WhatsApp is not 8–20 digits, the email is malformed, the hold
  is outside 1–720 hours, the bank payment window is outside 1–100 months, or
  the cash months window is outside 1–100
- **THEN** the API responds `400` and stores nothing
