## Why

The API only knows the `admin`, `seller` and `user` roles. Operations staff who
need to manage users, approve payments and contracts, maintain projects and
financing, and configure settings must currently be given full admin access,
which also grants the audit log, analytics and commissions endpoints. The
FinteraUI change `add-collaborator-role` introduces a `collaborator` role, and
the API must be the source of truth for its permissions: hiding menus in the
browser is not authorization.

## What Changes

- Add the `collaborator` role (`models.RoleCollaborator`). `users.role` is a
  string column with a default, so no schema migration is required; the value
  must be accepted by user creation/update, returned in user payloads, accepted
  as a list/filter value, and counted by the users statistics endpoint.
- Add role helpers and RBAC middleware: `IsCollaborator`, `IsAdminOrCollaborator`,
  `RequireAdminOrCollaborator`, and an owner-aware guard for profile access
  that also admits collaborators. Extend the existing admin/seller/owner guards
  where the collaborator needs the same resource access.
- Restructure the route groups in `cmd/api/main.go` so the collaborator gets the
  operational surface without inheriting the excluded modules:
  - **Collaborator + admin:** user list/stats/create, seller lookup, contract
    read/stats/detail, payment read/stats/detail, project/lot read, non-commission
    reports, user data (admin/collaborator/seller/owner), profile update, user
    delete/toggle, client portfolio listing and reassignment, identity-document
    upload, contract approve/reject/cancel/delete/schedule repair/capital
    repayment/assignment/reminder, payment approve/reject/undo, project create/
    update/delete/publish/unpublish/import/template, lot create/update/delete,
    project media, payment instructions, branding, and general settings.
  - **Admin only (unchanged boundary):** audit log, analytics, commissions rules
    and exceptions, commission credits and payout/payment, score override, user
    restore, job status, and assignment backfill. The frontend hides these
    modules for the collaborator, but the API MUST reject them with `403`.
  - **Seller only (unchanged):** seller workspace routes (assignments,
    referrals, historical sales, seller dashboard, commission rule read and
    seller commission credits).
- User-account rules enforced server-side:
  - A collaborator can create `user`, `seller` and `collaborator` accounts and
    MUST NOT create `admin`.
  - A collaborator can edit non-administrator users, including assigning the
    seller that owns a new client, but MUST NOT change any user's role, reset
    another user's password, or edit an administrator account.
  - A collaborator can delete or toggle the status of non-administrator users,
    but MUST NOT delete, deactivate or restore an administrator or themselves.
  - Impersonation remains administrator-only (and is not implemented in this
    repository yet; the rule applies if/when it is added).
- Write audit entries with the actual actor for the state changes a
  collaborator performs (contracts, payments, projects, lots, settings,
  branding, users).
- Update Swagger annotations and `docs/architecture/api-and-auth.md` with the
  new role, guards and route groups.

## Capabilities

### New Capabilities

- `access-control`: the backend role catalog, RBAC middleware semantics, module
  exclusions, and the route-group matrix that decides which role can call each
  endpoint area.
- `user-accounts`: role assignment and validation, collaborator user-management
  constraints, administrator read-only targets, and the users list/filter/stats
  contract.

### Modified Capabilities

_None. The repository's OpenSpec store currently has no authentication or users
capability to amend; this change establishes them under the two new capabilities
above. Unrelated existing capabilities are untouched._

## Impact

- `internal/models/user.go`: `RoleCollaborator` constant, role helpers, and the
  seller-default hook remains seller-only.
- `internal/middleware/auth.go` (+ tests): collaborator-aware RBAC guards.
- `cmd/api/main.go`: route-group restructuring for the admin/collaborator,
  admin-only and seller-only surfaces.
- `internal/handlers/user_handler.go`: create/update/delete/toggle rules,
  administrator/self target guards, seller assignment for collaborators, and
  the `collaborator` stats field.
- `internal/services/user_service.go` and `internal/repository/user_repository.go`:
  any role validation/count/filter support required by the handlers.
- Tests: middleware matrix, user handler/service rules, stats/filter, and
  endpoint authorization for allowed and excluded routes.
- `docs/architecture/api-and-auth.md`, `docs/` Swagger output.
- Consumer: FinteraUI `add-collaborator-role` (role slug, stats field, filters,
  and the `403` boundaries).
