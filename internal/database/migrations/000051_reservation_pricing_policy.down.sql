ALTER TABLE general_settings
    DROP COLUMN IF EXISTS down_payment_min_percent,
    DROP COLUMN IF EXISTS down_payment_max_percent,
    DROP COLUMN IF EXISTS payment_term_min,
    DROP COLUMN IF EXISTS payment_term_max,
    DROP COLUMN IF EXISTS reservation_min_percent;
