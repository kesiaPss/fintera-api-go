-- Negotiated prima: a configured default (half the lot price) that always sits
-- inside the admin's range, plus the 10% reference floor for deployments that
-- never changed the previous 20% reference minimum.
ALTER TABLE general_settings
    ADD COLUMN IF NOT EXISTS down_payment_default_percent NUMERIC(5,2) NOT NULL DEFAULT 50;

-- Seed the default inside each deployment's stored window so an upgrade never
-- leaves a default outside the range the admin configured.
UPDATE general_settings
SET down_payment_default_percent = LEAST(GREATEST(50, down_payment_min_percent), down_payment_max_percent);

-- Only deployments still on the old reference minimum adopt the new floor;
-- an admin who saved 20 intentionally keeps it until they change it.
UPDATE general_settings
SET down_payment_min_percent = 10
WHERE down_payment_min_percent = 20;
