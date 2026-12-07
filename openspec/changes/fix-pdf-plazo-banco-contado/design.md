## Context

`prepareContractPDFData` rendered the term as `%d meses` only when
`contract.PaymentTerm > 0`. Bank and cash contracts always have `PaymentTerm`
0 (their schedule is reservation + balance, not installments), so the Promesa,
the Estado de Cuenta (`buildBalanceContractData`) and the expediente del
cliente (which reuses the contract financial payload) all printed "—".

See `proposal.md`.

## Goals / Non-Goals

**Goals:**

- Show the term in months in every contract PDF for bank/cash contracts.
- Keep the printed number consistent with the deadline printed in the clauses
  (`max_payment_date`).
- Surface the bank and credit status the customer reported in the Promesa.
- One shared calculation for all three PDFs.

**Non-Goals:**

- Changing how `max_payment_date` is set, approved or persisted.
- Storing the derived term on the contract.
- Any API/schema change or new endpoint.

## Decisions

### Derive the term from the real payment date

The months shown come from `contract.CreatedAt` and `contract.MaxPaymentDate`
(whole calendar months, floored, minimum 1), not from the settings value. If
the admin later changes `bank_payment_due_months`, the PDF must still match the
date that was already printed in INCISO C. The helper
(`contractTermMonths`) works in the deployment zone: `CreatedAt` is localized
with `models.StartOfBusinessDay` and the date-only `MaxPaymentDate` column is
read with `models.StartOfStoredBusinessDay`, mirroring the overdue logic.

### Fallback to the settings snapshot for pending bank contracts

A bank contract is approved only after an admin sets `max_payment_date`, but it
can be exported as PDF while pending. In that case the term falls back to the
settings snapshot: `BankPaymentDueMonths` (default 4) for bank,
`CashPaymentDueMonths` (default 6) for cash — the same policy
`ResolveBankPaymentDate` uses to propose the provisional date, so the number is
the best available estimate.

### One shared helper for the three PDFs

`pdfPaymentTermLabel(contract)` lives in `contract_pdf.go` and is reused by
`buildBalanceContractData` (Estado de Cuenta). `customer_record_pdf.go` renders
`base.Financial.PaymentTerm`, so it is fixed by the same helper without
additional work. Direct contracts without a term still render "—".

### Bank stats only for bank contracts

`ContractPDFFinancial` gains `IsBank`, `BankName` and `BankCreditStatus`.
`financialSummary` appends the BANCO and ESTADO DEL CRÉDITO stats only when
`IsBank` is true, so direct/cash PDFs keep their current 8-stat grid.
`BankCreditStatus` is mapped by `bankCreditStatusLabel` to its Spanish label
("No iniciado", "Pre-calificado", "Pre-aprobado", "Aprobado"); empty or unknown
values render as "—". Comparing with an `IsBank` bool avoids string-matching
against the translated financing type.

## Risks / Trade-offs

- The derived month count is an approximation of the calendar window (floored);
  it is meant for display only and never feeds validation or schedules.
- A pending bank PDF shows the provisional settings window, which may differ
  from the final approved date. Acceptable: the Promesa already labels the
  balance payment as provisional until approval.

## Migration Plan

None: pure renderer change, no data or API surface touched. Deploy as usual.

## Open Questions

None.
