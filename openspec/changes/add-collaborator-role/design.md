# Design: add-collaborator-role

## Context

See `proposal.md` for motivation and the delta specs for the contract. Current
state that shapes the approach:

- `users.role` is a plain string column (`gorm:"default:user"`); roles are the
  constants `RoleAdmin`, `RoleSeller` and `RoleUser`. No enum or constraint
  exists, so a new value needs no schema migration.
- RBAC lives in `internal/middleware/auth.go`: `RequireAdmin`,
  `RequireRole(...)`, `RequireAdminSellerOrOwner` and `RequireAdminOrOwner`.
  Routes are grouped in `setupRouter` (`cmd/api/main.go`): a strict `admin`
  group, a `sellerAdmin` group (`admin`,`seller`), a `userData` group
  (`admin`,`seller`, owner) and the open `protected` group.
- The users list/stats/create routes currently live in the `sellerAdmin` group
  (sellers can list and create users; the handler forces sellers to create only
  `user` accounts). The `admin` group holds user delete/toggle/restore/clients,
  contract lifecycle, payment approvals, project/lot management, media,
  instructions, branding and settings.
- The `sellerAdmin` group also holds analytics, audits, commission rule reads,
  seller commission credits, commission reports, assignments, referrals,
  historical sales and the seller dashboard.
- `UserHandler.Create` restricts sellers to `role=user`; `UserHandler.Update`
  lets only admins change role, status and email; `UserHandler.Stats` returns
  explicit `admin`, `seller`, `user` and `historical` fields.

## Goals / Non-Goals

**Goals:**

- Add `collaborator` as a first-class staff role without a database migration.
- A route-group layout where the collaborator inherits operational endpoints
  but cannot reach audits, analytics, commissions or the seller workspace.
- Server-side user-account rules that prevent privilege escalation, acting on
  administrators, self-lockout and the password-reset impersonation loophole.
- A filterable and countable collaborator population for the users UI.

**Non-Goals:**

- A permissions table or per-user grants; the role remains a single string.
- Changing seller behavior or the customer portal.
- Adding an impersonation endpoint (the frontend rule is admin-only; the API
  does not implement impersonation today).

## Decisions

### D1. Role constant and helpers, no migration

Add `RoleCollaborator = "collaborator"` and helpers `IsCollaborator()` and
`IsAdminOrCollaborator()` (or equivalent middleware functions). The role column
accepts any string, so no migration is required. Rationale: the column is
already a string with a default; adding an enum or check constraint would be a
schema change with no benefit for this feature.

### D2. RBAC guards

Add `IsAdminOrCollaborator` and `RequireAdminOrCollaborator`. Extend the
owner-aware guards used for user data and `PUT /users/:user_id` to admit
collaborators (`RequireAdminSellerOrOwner` for the `/users/:user_id` tree and
`RequireAdminOrOwner` for the profile update), while keeping `RequireAdmin`
strict. Rationale: the existing guards already encode the admin/seller/owner
semantics; the collaborator is a staff actor for those resources. Keep the
middleware names if renaming would ripple through tests, but document the
collaborator admission.

### D3. Route-group layout

Restructure `setupRouter` into five groups so the collaborator inherits exactly
the intended endpoints:

| Group | Admitted roles | Contents |
| --- | --- | --- |
| `admin` | `admin` | Audits, analytics, commissions rules/exceptions/credits/payout/pay, score override, user restore, job status, assignment backfill |
| `adminCollaborator` | `admin`, `collaborator` | User delete/toggle, client portfolio list/reassign, identity-document upload, contract lifecycle/assignment/reminder/capital repayment/schedule repair, payment approve/reject/undo, project and lot management, project approve/publish/unpublish/import, media, payment instructions, branding, settings |
| `staff` | `admin`, `seller`, `collaborator` | Users list/stats/create, seller lookup, contract read/stats/detail/ledger, payment read/stats/detail, project/lot read, non-commission reports |
| `sellerAdmin` | `admin`, `seller` | Assignments inbox/accept/reject, referrals, historical sales management, seller dashboard, commission rule read, seller commission credits, commission reports, analytics, audits |
| `userData` / `protected` | admin/seller/collaborator/owner and all authenticated | User data reads, own profile, password, receipts, notifications |

Move the non-commission reports into `staff`; keep the commission reports in
`sellerAdmin`. Keep `GET /users` and `POST /users` in `staff` so sellers retain
their current behavior; the handler continues to force sellers to role `user`.
Rationale: adding `collaborator` to the whole `sellerAdmin` group would grant
audits, analytics and commissions, which is exactly the forbidden boundary.
Alternative considered: per-route `RequireRole` calls — more granular but harder
to audit and easier to misconfigure.

### D4. User-account policy

- Validate the create role against the catalog. Admin: any role. Collaborator:
  `user`, `seller`, `collaborator`. Seller: `user`. Unknown roles: `422`.
- Allow a collaborator to send `seller_id` when creating a client (same active
  seller validation as admins).
- In `Update`: keep role changes admin-only. A collaborator can update the
  profile/email of a non-administrator but cannot change the role, reset a
  password, or touch an administrator.
- Add a target policy helper used by update/delete/toggle: a collaborator
  cannot act on an administrator or on themselves.
- Keep `restore` and `score override` admin-only. Keep deletion's active-contract
  `409` behavior.
- Add `"collaborator"` to the `Stats` response and rely on the existing
  repository `CountByRole` map; no query change is needed beyond returning the
  key.

### D5. Listing and filtering

`UserHandler.Index` already forces `role=user` for sellers and passes the query
role through for everyone else. A collaborator therefore filters any role with
no handler change; add a test for `role=collaborator`. Add the stats field and
update the Swagger description of the role filter.

### D6. Auditing

The existing services write audit entries with the authenticated actor. Because
the collaborator uses the same handlers, no new audit code is expected; add
tests that approve/toggle/settings actions record the collaborator as the actor.

### D7. Documentation

Update `docs/architecture/api-and-auth.md` (roles, guards and route groups) and
regenerate Swagger when annotations change (`make swagger`).

## Risks / Trade-offs

- [Route restructuring exposes an admin-only endpoint to collaborators] → test
  every moved group with a role matrix (admin, collaborator, seller, customer)
  and keep the strict `admin` group for excluded areas.
- [A collaborator resets a seller's password and signs in as them] → password
  resets remain admin-only; test the `403`/no-op path.
- [A collaborator edits or disables an administrator] → explicit target policy
  in update/delete/toggle plus tests for the administrator and self cases.
- [Sellers lose access while moving routes] → the `staff` group admits sellers;
  keep the `role=user` list restriction and the seller create rule covered by
  tests.
- [Unknown role strings reach the database] → role whitelist on create and
  update; unknown values rejected.
- [Backend/frontend deploy skew] → ship the API first; the existing three roles
  are unaffected. Reverting the API leaves collaborator rows unassignable, so
  convert them back to `seller`/`admin` before rollback.

## Migration Plan

1. Add the role constant, guards and route-group restructuring.
2. Add the user create/update/target policies, stats field and tests.
3. Run `go build ./...`, `go test ./...`, `make swagger`, and update
   `docs/architecture/api-and-auth.md`.
4. Coordinate with the FinteraUI `add-collaborator-role` release; the frontend
   depends on this contract.
5. Rollback: revert the route/guard/policy changes; no schema migration to undo.
