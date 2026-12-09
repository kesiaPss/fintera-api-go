DROP INDEX IF EXISTS idx_contracts_bank_id;

ALTER TABLE contracts
    DROP COLUMN IF EXISTS bank_id;
