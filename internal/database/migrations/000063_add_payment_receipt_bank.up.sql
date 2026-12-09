-- A receipt records the bank that originated the payment: a registry reference
-- or, for "other" banks, a free-text name stored alongside it.
ALTER TABLE payments
    ADD COLUMN bank_id BIGINT REFERENCES banks(id) ON DELETE RESTRICT,
    ADD COLUMN bank_name VARCHAR(120);

CREATE INDEX idx_payments_bank_id ON payments(bank_id);
