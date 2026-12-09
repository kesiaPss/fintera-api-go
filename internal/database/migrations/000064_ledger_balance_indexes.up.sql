-- Balance cache refresh (PaymentService.updateContractBalance) runs
-- SUM(amount) per contract after every payment and every interest batch. The
-- covering index lets the planner answer it with an index-only scan: on a
-- 500k-row sample (500 entries per contract) the balance query went from
-- 0.55 ms / 506 buffers (bitmap heap scan) to 0.06 ms / 7 buffers
-- (index-only, 0 heap fetches) after VACUUM.
CREATE INDEX IF NOT EXISTS idx_ledger_contract_balance
    ON contract_ledger_entries (contract_id) INCLUDE (amount);

-- BatchUpsertInterest looks entries up by (payment_id, entry_type =
-- 'interest'). Interest entries are a small fraction of the ledger, so the
-- partial index stays small while matching the query predicate exactly; on the
-- same sample the lookup went from 2.17 ms with a two-index bitmap intersection
-- (50k rows scanned per side) to 1.13 ms over a 5k-row partial index.
-- idx_ledger_payment_id and idx_ledger_contract_id stay: they serve the other
-- ledger reads (full-row lookups by payment/contract) and dropping them needs
-- production evidence.
CREATE INDEX IF NOT EXISTS idx_ledger_payment_interest
    ON contract_ledger_entries (payment_id)
    WHERE entry_type = 'interest';
