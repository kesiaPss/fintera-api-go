-- Registry of accepted financing banks. The name is unique case-insensitively;
-- banks are deactivated rather than deleted once a contract references them.
CREATE TABLE banks (
    id BIGSERIAL PRIMARY KEY,
    name VARCHAR(120) NOT NULL,
    reference_down_payment_percent NUMERIC(5,2) NOT NULL DEFAULT 0,
    active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX idx_banks_name_ci ON banks (LOWER(name));
