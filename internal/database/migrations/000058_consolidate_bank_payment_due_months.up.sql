-- Consolidation for deployments that already applied 000055 with the old
-- day-based window: convert it to months and drop the days column.
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM information_schema.columns
        WHERE table_name = 'general_settings' AND column_name = 'bank_payment_due_days'
    ) THEN
        ALTER TABLE general_settings
            ADD COLUMN IF NOT EXISTS bank_payment_due_months INTEGER NOT NULL DEFAULT 4;
        UPDATE general_settings
            SET bank_payment_due_months = GREATEST(1, LEAST(100, ROUND(bank_payment_due_days / 30.0)));
        ALTER TABLE general_settings
            DROP COLUMN IF EXISTS bank_payment_due_days;
    ELSE
        ALTER TABLE general_settings
            ADD COLUMN IF NOT EXISTS bank_payment_due_months INTEGER NOT NULL DEFAULT 4;
    END IF;
END $$;
