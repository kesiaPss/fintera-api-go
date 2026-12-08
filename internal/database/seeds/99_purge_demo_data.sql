-- Purge: remove demo/seed data (go-live cleanup)
--
-- Deletes the records created by 01_seeds.sql and 02_overdue_contract_seed.sql:
-- demo sellers, clients, projects, lots, contracts (with payments, ledger
-- entries and related commission/assignment/historical rows) — while keeping
-- every admin user.
--
-- FEATURE FLAG: gated behind PURGE_DEMO_DATA (default 0). It never runs
-- automatically; trigger it explicitly against a database, ideally after
-- taking a pg_dump backup:
--
--   PURGE_DEMO_DATA=1 make seed
--
-- Scoped (not a blanket wipe): only rows tied to the seed identifiers below
-- are deleted, so any data entered afterwards is preserved. Admin users are
-- never deleted. Idempotent: re-running deletes nothing.
\if :purge_demo_data

BEGIN;

CREATE TEMP TABLE seed_user_ids AS
    SELECT id FROM users WHERE email IN (
        'vendedor@example.com',
        'cristofer@gmail.com',
        'alexander.ramos@example.com',
        'milton@example.com',
        'antonio.perez@gmail.com'
    );

CREATE TEMP TABLE seed_project_ids AS
    SELECT id FROM projects WHERE guid IN (
        'a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11', -- Portal Mar de Plata
        'b1ffcd88-8d0a-3ff7-aa5c-5cc8bd270b22'  -- Ciudad Jaguar
    );

CREATE TEMP TABLE seed_lot_ids AS
    SELECT id FROM lots WHERE project_id IN (SELECT id FROM seed_project_ids);

CREATE TEMP TABLE seed_contract_ids AS
    SELECT id FROM contracts
    WHERE lot_id            IN (SELECT id FROM seed_lot_ids)
       OR creator_id        IN (SELECT id FROM seed_user_ids)
       OR applicant_user_id IN (SELECT id FROM seed_user_ids)
       OR seller_id         IN (SELECT id FROM seed_user_ids);

-- ============================================
-- 1. Rows referencing seed users/contracts without ON DELETE CASCADE
-- ============================================

DELETE FROM credit_applications
WHERE contract_id IN (SELECT id FROM seed_contract_ids)
   OR actor_id    IN (SELECT id FROM seed_user_ids)
   OR reversed_by IN (SELECT id FROM seed_user_ids);

DELETE FROM seller_commission_credits
WHERE contract_id IN (SELECT id FROM seed_contract_ids)
   OR seller_id   IN (SELECT id FROM seed_user_ids)
   OR settled_by  IN (SELECT id FROM seed_user_ids);

DELETE FROM seller_commission_rates
WHERE seller_id IN (SELECT id FROM seed_user_ids);

DELETE FROM assignments
WHERE contract_id IN (SELECT id FROM seed_contract_ids)
   OR seller_id   IN (SELECT id FROM seed_user_ids);

DELETE FROM historical_sales
WHERE created_by  IN (SELECT id FROM seed_user_ids)
   OR validated_by IN (SELECT id FROM seed_user_ids);

DELETE FROM referral_visits
WHERE seller_id IN (SELECT id FROM seed_user_ids);

DELETE FROM audit_logs
WHERE user_id IN (SELECT id FROM seed_user_ids);

-- The demo notifications addressed to the admin survive the cascade above
-- (admins are kept), so remove them by their known seed titles.
DELETE FROM notifications
WHERE (title, message) IN (
    ('Nueva solicitud de contrato', 'Antonio Perez Martinez ha solicitado un contrato'),
    ('Contrato aprobado', 'Tu solicitud de contrato ha sido aprobada')
);

-- ============================================
-- 2. Contract children (ledger first: fk_ledger_payment references payments)
-- ============================================

DELETE FROM contract_ledger_entries
WHERE contract_id IN (SELECT id FROM seed_contract_ids);

DELETE FROM payments
WHERE contract_id IN (SELECT id FROM seed_contract_ids);

-- ============================================
-- 3. Contracts, then lots and projects (children cascade)
-- ============================================

DELETE FROM contracts WHERE id IN (SELECT id FROM seed_contract_ids);

DELETE FROM lots WHERE id IN (SELECT id FROM seed_lot_ids);

DELETE FROM projects WHERE id IN (SELECT id FROM seed_project_ids);

-- ============================================
-- 4. Demo users (remaining references cascade)
-- ============================================

DELETE FROM users WHERE id IN (SELECT id FROM seed_user_ids);

-- ============================================
-- 5. Stale analytics cache rows for deleted seed projects
--    (analytics_cache.project_id has no FK, so it needs an explicit cleanup)
-- ============================================

DELETE FROM analytics_cache WHERE project_id IN (SELECT id FROM seed_project_ids);

COMMIT;

\endif
