-- Revert 000050: relax the schema only. Backfilled seller_id values are
-- historical credit and are not reverted.

ALTER TABLE contracts DROP CONSTRAINT IF EXISTS fk_contracts_seller;

ALTER TABLE contracts ALTER COLUMN seller_id DROP NOT NULL;
