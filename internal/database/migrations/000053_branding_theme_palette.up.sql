-- 000053: optional brand theme palette for consumers (FinteraWeb).
--
-- Six nullable colors: the light and dark value of the primary, secondary and
-- accent roles. NULL means "use the consumer's bundled default", so existing
-- deployments keep their current colors without a backfill.

ALTER TABLE branding_settings
    ADD COLUMN theme_primary VARCHAR(7),
    ADD COLUMN theme_secondary VARCHAR(7),
    ADD COLUMN theme_accent VARCHAR(7),
    ADD COLUMN theme_primary_dark VARCHAR(7),
    ADD COLUMN theme_secondary_dark VARCHAR(7),
    ADD COLUMN theme_accent_dark VARCHAR(7);
