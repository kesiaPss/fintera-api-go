## ADDED Requirements

### Requirement: New projects start unpublished

The system SHALL create every project through the admin creation flow in the
draft state (`is_published = false`), regardless of the `is_published` value
sent in the request body. Publishing MUST remain an explicit action performed
through the publish endpoint.

#### Scenario: Admin creates a project without visibility fields

- **WHEN** an admin sends `POST /api/v1/projects` with valid project data and no
  `is_published` field
- **THEN** the response contains `is_published: false`
- **AND** the project is not returned by `GET /api/v1/public/projects`
- **AND** `GET /api/v1/public/projects/:guid` returns 404 for that project's GUID

#### Scenario: Admin sends is_published true while creating

- **WHEN** an admin sends `POST /api/v1/projects` with `is_published: true`
- **THEN** the project is still stored with `is_published: false`
- **AND** the response contains `is_published: false`

#### Scenario: Admin publishes a draft project

- **WHEN** an admin sends `POST /api/v1/projects/:project_id/publish` for a
  draft project
- **THEN** the project is stored with `is_published: true`
- **AND** it becomes available in the public portal catalog

### Requirement: CSV import creates unpublished projects

The system SHALL create projects imported through the CSV import in the draft
state, using the same create semantics as the admin form. Updating an existing
project through the import MUST NOT change its current visibility.

#### Scenario: CSV import of a new project

- **WHEN** an admin imports a CSV row that matches no existing project
- **THEN** the imported project is stored with `is_published: false`
- **AND** it is not returned by `GET /api/v1/public/projects`

#### Scenario: CSV import updates an existing published project

- **WHEN** an admin imports a CSV row that matches an existing published project
  and chooses to update it
- **THEN** the project remains published after the update

### Requirement: Public portal exposes only published active projects

The public portal endpoints SHALL only expose projects where `is_published` is
true and `is_active` is true. Draft projects MUST remain visible to
authenticated admin endpoints for preview and editing.

#### Scenario: Draft project is hidden from the landing

- **WHEN** the customer portal requests `GET /api/v1/public/projects`
- **THEN** the response excludes every project with `is_published: false`

#### Scenario: Draft project stays visible to admins

- **WHEN** an authenticated admin requests `GET /api/v1/projects/:project_id`
  for a draft project
- **THEN** the request succeeds and returns the project with
  `is_published: false`
