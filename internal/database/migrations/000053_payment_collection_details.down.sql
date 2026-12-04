ALTER TABLE payments DROP COLUMN IF EXISTS collection_note;

ALTER TABLE payments DROP COLUMN IF EXISTS payment_method;

ALTER TABLE payments DROP COLUMN IF EXISTS declared_amount;
