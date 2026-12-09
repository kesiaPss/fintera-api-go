DROP INDEX IF EXISTS idx_payments_bank_id;

ALTER TABLE payments
    DROP COLUMN IF EXISTS bank_name,
    DROP COLUMN IF EXISTS bank_id;
