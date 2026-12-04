-- Seller-declared collection details captured with the receipt upload.
-- declared_amount is what the seller says was received (may be partial);
-- it only becomes paid_amount after an admin approves the payment.
ALTER TABLE payments ADD COLUMN declared_amount NUMERIC(15,2);

ALTER TABLE payments ADD COLUMN payment_method VARCHAR(30);

ALTER TABLE payments ADD COLUMN collection_note TEXT;
