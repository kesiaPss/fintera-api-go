-- 000050: require an assigned seller on every contract.
--
-- contracts.seller_id is the single source of truth for seller attribution
-- (contract listing scope, seller dashboard, commissions, seller performance),
-- so it must never be null.
--
-- Backfill pass 1 keeps historical credit: when the creator is a seller they
-- become the owner, even if that user was later discarded.
-- Backfill pass 2 distributes the remaining rows among the active sellers
-- deterministically: contracts are ordered by id and the sellers (ordered by
-- id) take them round-robin. Plain SQL on purpose: migrations run before the
-- API serves traffic and cannot depend on application code.
--
-- Edge case: with zero active sellers, pass 2 leaves those rows null and the
-- SET NOT NULL below fails loudly. The operation cannot proceed without
-- sellers; fix the data and re-run the migration.

-- Pass 1: a creator with the seller role keeps the historical credit.
UPDATE contracts c
SET seller_id = c.creator_id
FROM users u
WHERE c.seller_id IS NULL
  AND c.creator_id IS NOT NULL
  AND u.id = c.creator_id
  AND u.role = 'seller';

-- Pass 2: round-robin the remaining rows among the active sellers. The seller
-- count CTE filters out the empty-pool case so the modulo is never evaluated
-- against zero; with no active sellers the rows stay null and the
-- SET NOT NULL below fails loudly.
WITH active_sellers AS (
    SELECT id,
           ROW_NUMBER() OVER (ORDER BY id) - 1 AS slot
    FROM users
    WHERE role = 'seller'
      AND status = 'active'
      AND discarded_at IS NULL
),
seller_count AS (
    SELECT total
    FROM (SELECT COUNT(*) AS total FROM active_sellers) counts
    WHERE total > 0
),
remaining AS (
    SELECT id,
           ROW_NUMBER() OVER (ORDER BY id) - 1 AS n
    FROM contracts
    WHERE seller_id IS NULL
)
UPDATE contracts c
SET seller_id = s.id
FROM remaining r
CROSS JOIN seller_count sc
JOIN active_sellers s ON s.slot = r.n % sc.total
WHERE c.id = r.id;

ALTER TABLE contracts ALTER COLUMN seller_id SET NOT NULL;

ALTER TABLE contracts
    ADD CONSTRAINT fk_contracts_seller
    FOREIGN KEY (seller_id) REFERENCES users(id);
