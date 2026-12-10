-- Financing policy: a client seeding target for the reservation amount and the
-- deployment-wide direct-financing markup. Projects snapshot the markup when
-- they are created; existing projects keep the 0 default so their contracts
-- never change price.
ALTER TABLE general_settings
    ADD COLUMN reservation_target_amount NUMERIC(12,2) NOT NULL DEFAULT 100000,
    ADD COLUMN direct_financing_markup_percent NUMERIC(5,2) NOT NULL DEFAULT 10;

ALTER TABLE projects
    ADD COLUMN direct_financing_markup_percent NUMERIC(5,2) NOT NULL DEFAULT 0;
