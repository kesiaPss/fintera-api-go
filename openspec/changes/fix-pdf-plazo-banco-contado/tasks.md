## 1. Term in the contract renderer

- [x] 1.1 Add `pdfPaymentTermLabel` in `contract_pdf.go`: bank/cash ALWAYS derive
  months from `CreatedAt` → `MaxPaymentDate` (or the settings snapshot when a
  bank contract has no date) and never trust the stored `payment_term`; direct
  keeps `%d meses` for `PaymentTerm > 0` and "—" without term.
- [x] 1.2 Add `contractTermMonths` (deployment-zone calendar months, floored,
  minimum 1) and `policyPaymentDueMonths` / `positiveOrDefault` helpers.
- [x] 1.3 Use the helper in `prepareContractPDFData`.

## 1b. Stop storing the direct term on bank/cash contracts

- [x] 1b.1 Add `contractStoredPaymentTerm` in `contract_handler.go` and use it
  on create: bank/cash store `payment_term = 0`, discarding the
  direct-financing term the wizards send for every modality.
- [x] 1b.2 Normalize on update too: a PATCH that carries `payment_term` on a
  bank or cash contract stores `0` instead of the sent value (direct keeps the
  `>= 1` validation).

## 2. Bank and credit status in the Promesa

- [x] 2.1 Add `IsBank`, `BankName` and `BankCreditStatus` to
  `ContractPDFFinancial` and fill them for bank contracts in
  `prepareContractPDFData`.
- [x] 2.2 Add `bankCreditStatusLabel` mapping `not_started`, `pre_qualified`,
  `pre_approved` and `approved` to Spanish labels (unknown/empty → "—").
- [x] 2.3 Append the BANCO and ESTADO DEL CRÉDITO stats to the financial
  summary grid when the contract is bank-financed.

## 3. Balance PDF (Estado de Cuenta)

- [x] 3.1 Use the shared `pdfPaymentTermLabel` in
  `buildBalanceContractData` so the PLAZO stat and the subtitle show the
  derived term for bank/cash contracts.

## 4. Tests

- [x] 4.1 Bank contract with `MaxPaymentDate` = created_at + 8 months → term
  "8 meses", bank name and credit status filled.
- [x] 4.2 Bank contract without `MaxPaymentDate` → term from the injected
  policy snapshot (9 months).
- [x] 4.3 Cash contract with `MaxPaymentDate` → derived term, no bank stats.
- [x] 4.4 Direct contract without term → "—" and no bank stats; status label
  mapping covered.
- [x] 4.5 Bank contract PDF still renders as a valid PDF with the extra stats.
- [x] 4.6 Balance statement: bank contract with date shows the derived term and
  a pending bank contract shows the policy term.
- [x] 4.7 Bank contract with a stored `payment_term` of 12 → the PDF shows the
  derived months (8), not the stored term.
- [x] 4.8 `contractStoredPaymentTerm` maps bank/cash to 0 and keeps the direct
  value; a bank PATCH carrying `payment_term` stores 0.

## 5. Verification

- [x] 5.1 `go build ./...` passes.
- [x] 5.2 `go test ./internal/services/` passes.
- [x] 5.3 `go test ./internal/handlers/` passes.
