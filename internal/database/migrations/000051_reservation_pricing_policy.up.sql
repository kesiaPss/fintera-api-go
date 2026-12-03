-- Reservation-pricing policy: prima/reserve percentages and payment-term range.
ALTER TABLE general_settings
    ADD COLUMN IF NOT EXISTS down_payment_min_percent NUMERIC(5,2) NOT NULL DEFAULT 20,
    ADD COLUMN IF NOT EXISTS down_payment_max_percent NUMERIC(5,2) NOT NULL DEFAULT 80,
    ADD COLUMN IF NOT EXISTS payment_term_min INTEGER NOT NULL DEFAULT 3,
    ADD COLUMN IF NOT EXISTS payment_term_max INTEGER NOT NULL DEFAULT 24,
    ADD COLUMN IF NOT EXISTS reservation_min_percent NUMERIC(5,2) NOT NULL DEFAULT 50;
