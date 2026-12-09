## ADDED Requirements

### Requirement: Financing policy settings

`GET /api/v1/settings` SHALL expose `reservation_target_amount` (default
100000) and `direct_financing_markup_percent` (default 10). `PUT
/api/v1/settings` SHALL accept them partially, merging the sent fields into the
singleton row, and SHALL reject a negative target amount or a markup outside
0–100 with `400` without storing anything.

#### Scenario: Defaults before any admin change

- **WHEN** a deployment has never saved the new fields
- **THEN** the public settings report a target amount of 100000 and a markup of 10

#### Scenario: Partial update

- **WHEN** an admin saves only `direct_financing_markup_percent` set to 15
- **THEN** the markup is persisted and every other setting keeps its stored value

#### Scenario: Invalid values

- **WHEN** an admin saves a negative target amount or a markup above 100
- **THEN** the API responds `400` and the stored settings are unchanged

#### Scenario: Reserve target is guidance only

- **WHEN** a client reads the settings and builds a reservation
- **THEN** the API returns the target amount but does not reject a reservation
  that differs from it, as long as it satisfies the percent-of-prima rule
