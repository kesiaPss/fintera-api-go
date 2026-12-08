# Tasks: add-collaborator-role

## 1. Role constants and RBAC

- [x] 1.1 Add `RoleCollaborator = "collaborator"` and `IsCollaborator`/`IsAdminOrCollaborator` helpers in `internal/models/user.go`; verify with model tests for the role helpers and the seller-only default hook.
- [x] 1.2 Add `IsAdminOrCollaborator` and `RequireAdminOrCollaborator` in `internal/middleware/auth.go`, and admit collaborators in the owner-aware guards used for user data and profile updates; verify the four-role middleware matrix (admin, collaborator, seller, customer, unauthenticated).
- [x] 1.3 Restructure `setupRouter` in `cmd/api/main.go` into the `admin`, `adminCollaborator`, `staff`, `sellerAdmin` and `userData`/`protected` groups described in `design.md`; verify with route-matrix tests that collaborators reach operational endpoints and get `403` on audits, analytics, commissions and seller workspace endpoints.

## 2. User-account rules

- [x] 2.1 Validate the create role whitelist in `internal/handlers/user_handler.go` and apply the actor rules (admin any role, collaborator `user|seller|collaborator`, seller `user`, unknown `422`); verify with handler/service tests for each actor/role pair.
- [x] 2.2 Allow a collaborator to send `seller_id` when creating a client (active-seller validation) and keep the administrator-only behavior elsewhere; verify valid and invalid seller assignments.
- [x] 2.3 Update `UserHandler.Update`: collaborators can edit non-administrator profiles but cannot change the role, reset another password, or target an administrator or themselves; verify `403`/unchanged outcomes for each forbidden case.
- [x] 2.4 Update `UserHandler.Delete` and `ToggleStatus` with the administrator/self target policy while preserving the active-contract `409`; verify each allowed and rejected case.
- [x] 2.5 Add the `collaborator` field to `UserHandler.Stats` from the existing role counts; verify the stats payload and the `role=collaborator` list filter.

## 3. Audit and exclusions

- [x] 3.1 Confirm `GET /audits`, `/analytics/*`, commission rules/exceptions/credits/payout/pay and commission reports remain administrator-only after the route restructuring; verify collaborators get `403` and administrators/sellers keep their current access.
- [x] 3.2 Confirm contract/payment/project/settings/branding/user state changes performed by collaborators record the collaborator as the audit actor; verify with service/handler tests.

## 4. Verification and documentation

- [x] 4.1 Run `gofmt -l .`, `go build ./...` and `go test ./...`; fix any regression.
- [x] 4.2 Update `docs/architecture/api-and-auth.md` with the role catalog, guards and route groups, and regenerate Swagger with `make swagger` if annotations changed.
- [x] 4.3 Validate OpenSpec: `openspec validate add-collaborator-role --strict` and `openspec validate --specs` pass.
- [ ] 4.4 Smoke-test the contract with FinteraUI: create a collaborator, sign in, exercise an allowed action, and confirm the excluded modules return `403`.
