## Why

Bank (`bank`) and cash (`cash`) contracts have `PaymentTerm == 0` because they
do not pay monthly installments; their deadline already comes from the Finanzas
settings (`bank_payment_due_months` / `cash_payment_due_months`) and is stored
as `max_payment_date`. The PDF renderers only read `contract.PaymentTerm`, so
the PLAZO stat shows "—" in the Promesa de Compra-Venta and the Estado de
Cuenta, even though the deadline is known. Also, the bank and credit status the
customer filled in the portal (`bank_name`, `bank_credit_status`) are stored on
the contract but never printed in the Promesa.

## What Changes

- The financing term shown in the PDFs is now derived for bank/cash contracts:
  whole calendar months between the contract creation date and
  `max_payment_date`, floored, minimum 1. When a bank contract has no payment
  date yet (pending approval), the term falls back to the settings snapshot
  (`BankPaymentDueMonths` / `CashPaymentDueMonths` with their defaults).
- The term string is produced by one shared helper used by the three PDFs
  (Promesa, Estado de Cuenta, expediente del cliente).
- The Promesa de Compra-Venta financial summary shows two extra stats for bank
  contracts: BANCO (`bank_name`) and ESTADO DEL CRÉDITO
  (`bank_credit_status`, mapped to its Spanish label).
- No API, schema or migration changes; PDF payloads only.

## Capabilities

### New Capabilities

- `reports`: contract PDFs (Promesa de Compra-Venta, Estado de Cuenta) show the
  financing term in months for bank/cash contracts and the bank credit details
  captured in the portal.

### Impact

- `internal/services/contract_pdf.go` (term helper, bank fields, stats)
- `internal/services/report_service.go` (`buildBalanceContractData` reuses the
  shared term helper)
- `internal/services/contract_pdf_test.go`, `internal/services/balance_pdf_test.go`
  (new test cases)
