## Context

Projects have an `is_published` flag that gates the customer portal, exposed
through `GET /api/v1/public/projects` and related public endpoints. The admin
form presents the project as a draft until it is published, but new projects
currently appear on the portal immediately.

The behavior is caused by three defaults stacked on top of each other:

1. `ProjectService.Create` never sets `IsPublished`, so a request without the
   field binds `false`.
2. The GORM tag `gorm:"...default:true"` on `models.Project.IsPublished` makes
   GORM replace the zero value (`false`) with the tag default and also mutates
   the in-memory struct to `true` before insert.
3. Migration `000017` defines `projects.is_published BOOLEAN NOT NULL DEFAULT TRUE`,
   so inserts that omit the column (direct SQL, seeds) also publish.

The public catalog already filters with `is_published = true AND is_active = true`
in `internal/repository/contract_repository.go`, and admin preview works through
authenticated project endpoints, so no public-surface changes are needed.

## Goals / Non-Goals

**Goals:**

- New projects created via the admin API start unpublished.
- CSV-imported projects start unpublished.
- Publishing remains explicit through `POST /projects/:project_id/publish`.
- Existing project rows keep their current visibility.
- Keep the invariant enforced at service, ORM, and database level so future
  call sites cannot reintroduce the bug.

**Non-Goals:**

- Retroactively unpublishing projects that were already created and published.
- Changing `is_active` semantics or the publish/unpublish endpoints.
- Changing the public catalog payloads, routes, or filters.
- Frontend/UI copy changes (the admin UI lives in another repository).

## Decisions

### Enforce the draft state in the service

`ProjectService.Create` will set `project.IsPublished = false` unconditionally
before persisting. This guarantees the rule for both the admin form and the CSV
import (`ImportCSV` calls `Create`), even if a client sends
`is_published: true`.

Alternative considered: honor an explicit `is_published: true` from the request.
Rejected because the requirement is that creation never publishes; admins
already have a dedicated publish action.

### Align the GORM model default

The model tag changes from `default:true` to `default:false`. GORM treats a
parseable tag default as a concrete value: with `default:true` it rewrites an
explicit `false` to `true` on create. With `default:false` the explicit draft
state is preserved, and the model and database agree.

Alternative considered: remove the default tag entirely. Rejected because the
tag documents the intended schema default and keeps GORM and migration
definitions in sync.

### Change the database default with a new migration

Add `000058_default_new_projects_to_draft`:

- `up`: `ALTER TABLE projects ALTER COLUMN is_published SET DEFAULT FALSE;`
- `down`: `ALTER TABLE projects ALTER COLUMN is_published SET DEFAULT TRUE;`

This protects direct SQL inserts and tooling that bypass the service. The
migration only changes the column default; it does not touch existing rows, so
applied migration `000017` stays immutable.

### Publish demo seed projects explicitly

`internal/database/seeds/01_seeds.sql` inserts two demo projects without an
`is_published` value. They will be updated to include `is_published` as `TRUE`
so seeded/dev environments keep their portal populated instead of silently
depending on the old default.

### No changes to handlers, routes, repositories, or public services

The handler already binds and returns the field, the repository `Create` is a
plain `db.Create`, and the public queries already exclude drafts. Keeping those
layers untouched minimizes blast radius.

## Risks / Trade-offs

- **Integrations that relied on create-and-publish in one call** → They must
  now call `/publish` after creation. This is intentional and covered by the
  spec; document it in the change notes.
- **CSV bulk imports now require an explicit publish step** → Accepted; it
  prevents unreviewed inventory from reaching customers. Operators can publish
  project by project.
- **Already-published projects created during the bug remain live** → No data
  migration is performed. Admins can hide them with
  `POST /projects/:project_id/unpublish`. A one-off SQL cleanup can be run
  manually if needed, but it is not part of this change.
- **Rollback only restores the default, not visibility** → Rolling back the
  migration sets the default back to `TRUE`; projects created as drafts stay
  drafts until manually published. This is the safe direction.

## Migration Plan

1. Deploy the code and run `make migrate-up` (or let the container run
   migrations on start). The new default applies to inserts after the
   migration.
2. Verify with `POST /api/v1/projects`: the response must show
   `is_published: false` and the project must not appear in
   `GET /api/v1/public/projects`.
3. Publish through the existing endpoint and confirm the project appears.
4. Rollback: `make migrate-down` restores the database default to `TRUE`.
   Service code still forces drafts until the code is rolled back.

## Open Questions

None. Scope decisions (CSV import drafts, no retroactive unpublish) were
confirmed by the maintainer.
