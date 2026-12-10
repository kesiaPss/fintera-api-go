-- New bank contracts reference the registry bank. Legacy contracts keep a null
-- bank_id and their stored free-text bank_name.
ALTER TABLE contracts
    ADD COLUMN bank_id BIGINT REFERENCES banks(id) ON DELETE RESTRICT;

CREATE INDEX idx_contracts_bank_id ON contracts(bank_id);
