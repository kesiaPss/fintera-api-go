-- Revert 000057: drop the optional theme palette columns.

ALTER TABLE branding_settings
    DROP COLUMN IF EXISTS theme_primary,
    DROP COLUMN IF EXISTS theme_secondary,
    DROP COLUMN IF EXISTS theme_accent,
    DROP COLUMN IF EXISTS theme_primary_dark,
    DROP COLUMN IF EXISTS theme_secondary_dark,
    DROP COLUMN IF EXISTS theme_accent_dark;
