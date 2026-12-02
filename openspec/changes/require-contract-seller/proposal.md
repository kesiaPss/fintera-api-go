# Require an Assigned Seller on Every Contract and Fix Seller Performance Analytics

## Why

The seller performance chart (`GET /analytics/sellers`) attributes contracts by
`creator_id`, but every other surface (contract listing scope, seller
dashboard, commissions report) attributes by `contracts.seller_id` with a
creator fallback. Since referrals and assignments shipped, most contracts are
created by customers or admins and assigned to a seller, so the chart shows
only the sellers who happened to create their own reservations — on staging it
shows a single seller with sales in the month.

At the same time, `contracts.seller_id` is nullable and three code paths can
leave a contract without an owner: creation while no active sellers exist, and
assignment reject/expiry when the seller pool is empty. A contract without a
seller is invisible to commissions and to this chart.

Decision (confirmed with product): `seller_id` is the single source of truth
for seller attribution, it counts regardless of the assignment status, and it
must never be null. Reassignments move the sale to the reassigned seller only.

## What Changes

- `GET /analytics/sellers` counts contracts by `contracts.seller_id` (no
  `creator_id` fallback, no `accepted` requirement), counts only valid sales
  (`approved` or `closed`; cancelled and rejected never count) whose
  `approved_at` falls inside the period, uses an inclusive end-of-day bound,
  applies the `project_id` filter, lists every seller (active or not) with
  zeros, and keys its cache by project.
- New migration `000050`: backfill `seller_id` (creator when the creator is a
  seller, otherwise round-robin among active sellers) and then enforce
  `NOT NULL` plus a foreign key to `users`.
- Reservation creation is rejected with `503 NO_ACTIVE_SELLERS` when no
  active sellers exist, instead of persisting an unowned contract.
- Assignment reject/expiry chooses the next seller before touching the
  contract; when the pool is empty the current seller stays assigned.
- No recurring backfill job; the admin endpoint
  `POST /assignments/backfill` remains the manual recovery tool.

## Capabilities

### New Capabilities

- `seller-attribution`: the invariant that every contract has exactly one
  assigned seller and how attribution transfers on reassignment.
- `seller-performance`: the seller performance analytics endpoint.

## Impact

- `internal/repository/analytics_repository.go` (+ tests)
- `internal/services/analytics_service.go` (+ tests)
- `internal/handlers/analytics_handler.go` (Swagger annotations)
- `internal/services/assignment_service.go`, `contract_service.go` (+ tests)
- `internal/handlers/contract_handler.go` (creation guard, error code)
- `internal/database/migrations/000050_*.up.sql` / `.down.sql`
- `docs/architecture/` and Swagger docs
- Coordination: `FinteraWeb` consumes the new `NO_ACTIVE_SELLERS` rejection
  (separate OpenSpec change `handle-no-active-sellers-reservation`).
