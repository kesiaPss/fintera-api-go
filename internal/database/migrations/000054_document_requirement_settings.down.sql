ALTER TABLE general_settings
    DROP COLUMN IF EXISTS require_identity_document,
    DROP COLUMN IF EXISTS require_tax_document;
