-- Reverse the financing policy columns in the opposite order.
ALTER TABLE projects
    DROP COLUMN IF EXISTS direct_financing_markup_percent;

ALTER TABLE general_settings
    DROP COLUMN IF EXISTS direct_financing_markup_percent,
    DROP COLUMN IF EXISTS reservation_target_amount;
