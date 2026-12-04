-- Document requirements for contract creation. The Go model has carried these
-- columns since the financing preview change, but no migration created them,
-- so every general-settings save failed with SQLSTATE 42703 (undefined_column).
-- The income-proof requirement is intentionally not part of the schema.
ALTER TABLE general_settings
    ADD COLUMN IF NOT EXISTS require_identity_document BOOLEAN NOT NULL DEFAULT TRUE,
    ADD COLUMN IF NOT EXISTS require_tax_document BOOLEAN NOT NULL DEFAULT TRUE;
