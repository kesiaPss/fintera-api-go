-- Match projects.guid (000024): lots.guid and contracts.guid are NOT NULL
-- but had no database default, so raw SQL inserts (seeds, backfills) that
-- omit guid failed with a not-null violation. The application fills guid
-- via GORM hooks; this default covers every non-GORM write path.
ALTER TABLE lots ALTER COLUMN guid SET DEFAULT gen_random_uuid()::text;

ALTER TABLE contracts ALTER COLUMN guid SET DEFAULT gen_random_uuid()::text;
