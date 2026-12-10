## ADDED Requirements

### Requirement: Displayed timestamps use the deployment timezone

Timestamps shown to users in backend-generated content SHALL be rendered in the
deployment time zone configured in the general settings (`timezone`), not in the
server process time zone.

#### Scenario: Notification email timestamp

- **WHEN** the deployment time zone is `America/Tegucigalpa` and the process
  runs in UTC
- **THEN** email timestamps such as the contract creation, hold expiry and
  approval time show the `America/Tegucigalpa` wall clock

#### Scenario: Generated report timestamp

- **WHEN** a commissions, overdue, operations, income flow or balance statement
  document is generated
- **THEN** its "generated at" timestamp and default period label use the
  deployment time zone

#### Scenario: Default timezone

- **WHEN** the deployment has never configured a time zone
- **THEN** displayed timestamps fall back to the default
  `America/Tegucigalpa` zone
