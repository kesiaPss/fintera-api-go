# Tasks — Require Contract Seller and Fix Seller Performance

## 1. Migration 000050

- [x] 1.1 Create `internal/database/migrations/000050_require_contract_seller.up.sql`: backfill (creator-if-seller, then round-robin among active sellers), `SET NOT NULL`, FK to `users`.
- [x] 1.2 Create the matching `.down.sql` (drop FK, drop NOT NULL).
- [ ] 1.3 Verify locally: `make migrate-up` on a copy of staging data; confirm zero `seller_id IS NULL` rows and FK violations reported before the fix are resolved.

## 2. Seller performance analytics

- [x] 2.1 Rewrite `GetSellerPerformance` in `internal/repository/analytics_repository.go` per the design SQL (seller_id attribution, approved_at only, exclusive end bound, project filter, all sellers).
- [x] 2.2 Add repository tests in `internal/repository/analytics_repository_test.go`: assigned-seller attribution, legacy creator rows ignored when `seller_id` exists, cancelled-after-approval counted, last-day approval counted, project filter, inactive seller visible, zero-sales seller present.
- [x] 2.3 Fix the cache key in `internal/services/analytics_service.go` to be project-scoped; add/extend the service test for cache bypass under filters.
- [x] 2.4 Update the Swagger annotation for `/analytics/sellers` (`project_id` param) and run `make swagger`.

## 3. Never write NULL seller_id

- [x] 3.1 Add `ErrNoActiveSellers` (typed, with a Spanish message) to the assignment service errors.
- [x] 3.2 In `assignment_service.go` `ApplyOnCreate`, return `ErrNoActiveSellers` when the automatic selection finds no seller instead of updating the contract to `seller_id = NULL`.
- [x] 3.3 In `reassign`, choose the next seller before updating the contract; update old→new in one call; when the pool is empty keep the current seller (audit + status none/expired) and never write NULL. Remove the seller-clearing non-pending branch.
- [x] 3.4 In `contract_service.go` / `contract_handler.go`, surface the guard as `503` + `code: NO_ACTIVE_SELLERS` (follow the `SELLER_INACTIVE` pattern); ensure no contract row is persisted when the guard fires.
- [x] 3.5 Extend assignment service tests: reject with empty pool keeps seller; expire with empty pool keeps seller; reject with candidates reassigns; creation without sellers errors before insert.

## 4. Verification and docs

- [x] 4.1 `make build`, `make test`, `make lint`, `make security`, `make swagger` all green.
- [x] 4.2 Update `docs/architecture/` (data model: `contracts.seller_id` NOT NULL + FK; analytics sellers endpoint contract).
- [ ] 4.3 Manual QA on staging: run `migrate-up`, check `GET /api/v1/analytics/sellers` for the current month returns every seller with correct totals, and verify portal reservation fails with `NO_ACTIVE_SELLERS` when all sellers are deactivated.
