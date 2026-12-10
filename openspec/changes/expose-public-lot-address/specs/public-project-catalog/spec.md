## ADDED Requirements

### Requirement: Public lot payload includes the lot address

`GET /api/v1/public/projects/:guid/lots` and
`GET /api/v1/public/projects/:guid/lots/:lot_guid` SHALL return each lot's
`address` when the lot has one, and `null` when it does not.

#### Scenario: Lot with an address

- **WHEN** a visitor requests the public lot list of a published project
- **THEN** every lot that has an address includes it in the payload

#### Scenario: Lot without an address

- **WHEN** a published project's lot has no address
- **THEN** the lot payload has `address` set to `null`

#### Scenario: Lot detail by GUID

- **WHEN** a visitor requests one public lot by GUID
- **THEN** its `address` matches the stored lot address
