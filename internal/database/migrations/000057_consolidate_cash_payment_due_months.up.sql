-- Consolidation for deployments that already applied 000056 with the old
-- min/max pair: replace it with the single month window.
ALTER TABLE general_settings
    DROP COLUMN IF EXISTS cash_payment_due_months_min,
    DROP COLUMN IF EXISTS cash_payment_due_months_max,
    ADD COLUMN IF NOT EXISTS cash_payment_due_months INTEGER NOT NULL DEFAULT 6;
