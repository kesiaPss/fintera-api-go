## Why

Creating a project from the admin panel publishes it immediately to the customer
portal landing, even though the UI promises the project can be reviewed as a
draft before publishing. This exposes unfinished projects (and their generated
lots) to customers as soon as they are created.

## What Changes

- New projects created through `POST /api/v1/projects` start unpublished
  (`is_published = false`), regardless of any `is_published` value in the
  request body.
- Projects imported through the CSV import also start unpublished, since the
  import reuses the same creation flow.
- Publishing remains an explicit admin action through the existing
  `POST /api/v1/projects/:project_id/publish` endpoint; unpublishing keeps
  working through `/unpublish`.
- The database default for `projects.is_published` changes from `TRUE` to
  `FALSE` through a new migration, and the GORM model default is aligned so an
  explicit `false` is never replaced with the database default.
- Demo seed projects are explicitly marked as published so seeded environments
  keep showing a populated portal.
- No change to existing project rows: projects already published stay
  published.

## Capabilities

### New Capabilities

- `project-visibility`: rules for when a project is visible in the public
  customer portal, including the draft-by-default state for newly created or
  imported projects and the explicit publish action.

### Modified Capabilities

None.

## Impact

- `internal/database/migrations/000057_default_new_projects_to_draft.{up,down}.sql`
  (new migration)
- `internal/models/project.go` (`is_published` GORM default)
- `internal/services/project_service.go` (`Create` forces draft state; covers
  the CSV import)
- `internal/database/seeds/01_seeds.sql` (demo projects explicitly published)
- `internal/services/project_service_test.go`,
  `internal/handlers/project_handler_test.go`, `internal/models/project_test.go`
- `docs/architecture/data-model.md`
- No route, handler, response-shape, or public endpoint changes. The public
  catalog already filters by `is_published = true AND is_active = true`.
