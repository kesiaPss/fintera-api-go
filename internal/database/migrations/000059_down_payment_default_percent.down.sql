UPDATE general_settings
SET down_payment_min_percent = 20
WHERE down_payment_min_percent = 10;

ALTER TABLE general_settings
    DROP COLUMN IF EXISTS down_payment_default_percent;
