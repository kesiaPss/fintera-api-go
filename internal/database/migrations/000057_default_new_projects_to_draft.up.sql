-- Projects are created as drafts and become visible in the customer portal
-- only after an explicit publish action. Existing rows keep their visibility.
ALTER TABLE projects ALTER COLUMN is_published SET DEFAULT FALSE;
