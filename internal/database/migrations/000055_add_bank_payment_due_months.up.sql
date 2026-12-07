-- Provisional window, in months, for a bank contract's balance payment when
-- the bank has not confirmed a date.
ALTER TABLE general_settings
    ADD COLUMN IF NOT EXISTS bank_payment_due_months INTEGER NOT NULL DEFAULT 4;
