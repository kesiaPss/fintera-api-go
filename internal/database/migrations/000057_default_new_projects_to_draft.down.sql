-- Restore the previous default that published new projects automatically.
ALTER TABLE projects ALTER COLUMN is_published SET DEFAULT TRUE;
