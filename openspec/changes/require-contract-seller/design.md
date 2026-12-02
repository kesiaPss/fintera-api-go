# Design — Require Contract Seller and Fix Seller Performance

## Layers affected

### Repository — `internal/repository/analytics_repository.go`

Rewrite `GetSellerPerformance` (lines 715-747):

```sql
SELECT u.id AS seller_id, u.full_name AS seller_name,
       COALESCE(SUM(c.amount), 0) AS total_sales,
       COUNT(c.id) AS active_contracts
FROM users u
LEFT JOIN contracts c
  ON c.seller_id = u.id
 AND c.approved_at IS NOT NULL
 AND c.status IN ('approved', 'closed')         -- cancelled/rejected never count
 AND c.approved_at >= :start
 AND c.approved_at <  :end_exclusive          -- end_date + 1 day
 AND (:project IS NULL OR c.lot_id IN (SELECT id FROM lots WHERE project_id = :project))
WHERE u.role = 'seller'
GROUP BY u.id, u.full_name
```

- Valid sales only: a contract counts when `approved_at` is inside the period
  **and** its current status is `approved` or `closed`. Cancelled or rejected
  contracts never count, neither in the value nor in the count.
- The accounting reports keep their own rule (approved-in-period regardless of
  the later status plus a separate cancelled column); this is a business metric
  of valid sales, not an audit tally.
- No `assignment_status` predicate (confirmed: count regardless of accepted).
- No `creator_id` fallback.
- No `users.status`/`discarded_at` filter (inactive sellers stay visible).
- Keep the LEFT JOIN so sellers with zero sales appear.

### Service — `internal/services/analytics_service.go`

`GetSellerPerformance` cache key becomes `"analytics_sellers"` + project id
via `GetCache/SetCache`'s existing project dimension instead of the hardcoded
`nil`. Date/project filters already bypass the cache.

### Handler — `internal/handlers/analytics_handler.go`

Document `project_id` in the Swagger annotation for `/analytics/sellers`;
regenerate docs with `make swagger`.

### Assignments — `internal/services/assignment_service.go`

- `ApplyOnCreate` (lines 148-162): when the automatic selection finds no
  seller, return a typed error (`ErrNoActiveSellers`) instead of persisting
  `seller_id = NULL`.
- `reassign` (lines 634-684): pick the next seller **first**; update the
  contract from old seller to new seller in one `UpdateContractAssignment`
  call. When the pool is empty, keep the current seller assigned (status
  none/expired) and audit it — never write NULL.
- The non-pending branch (lines 647-655) stops clearing the seller.

### Contract creation — `internal/services/contract_service.go`,
`internal/handlers/contract_handler.go`

- `CreateWithAssignment` propagates `ErrNoActiveSellers` before insert where
  possible (pre-check the active-seller pool) so no contract row is created.
- Handler maps the error to `503` with body
  `{"error": "No hay vendedores activos", "code": "NO_ACTIVE_SELLERS"}`,
  following the existing `SELLER_INACTIVE` pattern (422).

### Migration — `internal/database/migrations/000050_require_contract_seller.{up,down}.sql`

Up:

1. Backfill pass 1: `seller_id = creator_id` where `seller_id IS NULL` and
   the creator has role `seller`.
2. Backfill pass 2: distribute the remaining null rows among active sellers
   deterministically (`ROW_NUMBER() OVER (ORDER BY id)` modulo seller count,
   ordered by contract id) — plain SQL, no Go fairness algorithm needed.
3. `ALTER TABLE contracts ALTER COLUMN seller_id SET NOT NULL`.
4. `ALTER TABLE contracts ADD CONSTRAINT fk_contracts_seller FOREIGN KEY
   (seller_id) REFERENCES users(id)`.

Down: drop the constraint and the NOT NULL (backfilled data is not reverted).

Deployment note: golang-migrate runs before the API serves traffic; the
migration must not depend on application code. The Go-side guards (creation
error, reassign ordering) prevent new NULLs from the first deploy onwards.

## Edge cases

- **Zero sellers at deploy time**: migration pass 2 leaves those rows null →
  `SET NOT NULL` fails loudly. Acceptable: the operation cannot proceed
  without sellers; the DBA fixes the data and re-runs. Documented in the
  migration header comment.
- **Seller with a discarded user as seller_id**: pass-1 backfill only picks
  creators with role `seller` regardless of `discarded_at` (historical credit
  is preserved); the FK only requires the user to exist.
- **`signed` legacy status**: `signed` is treated like `approved` only if a
  legacy row still holds it; with the `approved|closed` filter it is excluded
  (the FSM no longer reaches `signed`).
- **Public sellers endpoint vs. pool**: `GET /public/sellers` lists active
  sellers; the API is the source of truth when the portal list is stale.

## Tradeoffs and rollback

- Blocking creation without sellers is the strictest option but matches the
  product decision ("siempre se debe asignar un seller_id"). If the org ever
  wants a "queue reservations" mode, it replaces the guard, not the schema.
- The round-robin backfill is intentionally not the fairness algorithm: it
  runs once on legacy/test data and must be deterministic in SQL.
- Rollback: revert code changes; run migration `.down.sql` to relax the
  schema. The analytics fix and the schema change are independent — the
  analytics fix can ship alone if the migration is postponed.
- Coordination: deploy FinteraAPI first, then `FinteraWeb`
  (`handle-no-active-sellers-reservation`); in between, the portal shows the
  generic error message when no sellers exist.

## Testing

- Repository (sqlmock): assigned-seller attribution, creator-legacy rows,
  reassignment, approved and closed count, cancelled/rejected excluded,
  last-day boundary, project filter, inactive seller visible, zero-sales seller
  present.
- Service: cache key per project, filter bypass.
- Assignment service: no-seller creation error, reject/expiry with empty pool
  keeps seller, reject/expiry with candidates moves the contract.
- Handler: 503 + `NO_ACTIVE_SELLERS` mapping.
- `make build`, `go test ./...`, `make lint`, `make swagger`.
