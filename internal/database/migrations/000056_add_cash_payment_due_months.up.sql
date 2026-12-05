-- Months the admin configures for a cash contract's balance payment: the
-- customer gets no date picker, the due date is today + these months.
ALTER TABLE general_settings
    ADD COLUMN IF NOT EXISTS cash_payment_due_months INTEGER NOT NULL DEFAULT 6;
