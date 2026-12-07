## 1. Database migration

- [x] 1.1 Add `internal/database/migrations/000057_default_new_projects_to_draft.up.sql` with `ALTER TABLE projects ALTER COLUMN is_published SET DEFAULT FALSE;`
- [x] 1.2 Add the paired `000057_default_new_projects_to_draft.down.sql` restoring `DEFAULT TRUE`
- [x] 1.3 Apply the migration against a local database with `make migrate-up` and confirm the new default with `\d projects` (skip if no local DB is available)

## 2. Model and service

- [x] 2.1 Change the `IsPublished` tag in `internal/models/project.go` to `gorm:"column:is_published;default:false"`
- [x] 2.2 In `internal/services/project_service.go`, make `ProjectService.Create` set `project.IsPublished = false` before calling the repository, with a comment stating that projects are born as drafts and published explicitly
- [x] 2.3 Confirm `ProjectService.Update` still preserves the existing visibility and that `ImportCSV` inherits the draft behavior through `Create`

## 3. Seeds

- [x] 3.1 Update the two demo project inserts in `internal/database/seeds/01_seeds.sql` to set `is_published` explicitly to `TRUE`

## 4. Tests

- [x] 4.1 Extend `TestProjectService_Create` in `internal/services/project_service_test.go` to create a project with `IsPublished: true` and assert it ends up `false`
- [x] 4.2 Extend `TestProjectHandler_Create` in `internal/handlers/project_handler_test.go` to assert the persisted project has `IsPublished == false` and the JSON response contains `"is_published": false`
- [x] 4.3 Add a model test in `internal/models/project_test.go` that parses the GORM schema and asserts the `is_published` field default resolves to `false`
- [x] 4.4 Add or extend a service test covering `ImportCSV` so newly imported projects are drafts while updates keep the existing visibility

## 5. Documentation and verification

- [x] 5.1 Update `docs/architecture/data-model.md` to document that `projects.is_published` defaults to `false` and that publishing is an explicit admin action
- [x] 5.2 Run `gofmt -w` on the touched Go files
- [x] 5.3 Run `go build ./...` and `go test ./...`
- [x] 5.4 Confirm Swagger does not need regeneration (no route, handler annotation, or response shape changed) and note the result
- [x] 5.5 Review `git diff` to confirm only the intended files are modified and no secrets or artifacts were added
