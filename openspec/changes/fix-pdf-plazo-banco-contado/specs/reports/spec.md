## Purpose

Contract PDFs (Promesa de Compra-Venta, Estado de Cuenta) communicate the
financing term and, for bank-financed reservations, the bank and credit stage
the customer reported in the portal.

## ADDED Requirements

### Requirement: PDF term for bank and cash contracts

Contract PDFs SHALL show a financing term in whole calendar months for `bank`
and `cash` contracts, computed between the contract creation date and its
`max_payment_date` (floored, minimum 1), and SHALL NOT use the stored
`payment_term` for those modalities: the wizards send the direct-financing
term for every modality, so a stored value must never override the derived
months. When a `bank` contract has no payment date yet, the term SHALL use the
configured `bank_payment_due_months` window from the settings snapshot. Direct
contracts keep their `payment_term` ("N meses") and render "—" without one.
The Estado de Cuenta SHALL apply the same term value in its PLAZO stat.

#### Scenario: Bank contract with a payment date

- **WHEN** a PDF is generated for a bank contract created on 2026-03-15 whose
  `max_payment_date` is 2026-11-15
- **THEN** the term shown is "8 meses"

#### Scenario: Stored term does not override the real dates

- **WHEN** a PDF is generated for a bank contract that stores
  `payment_term = 12` but whose `max_payment_date` is eight months after its
  creation date
- **THEN** the term shown is "8 meses", not "12 meses"

#### Scenario: Bank contract pending approval

- **WHEN** a PDF is generated for a bank contract without `max_payment_date`
  and `bank_payment_due_months` is 4
- **THEN** the term shown is "4 meses"

#### Scenario: Cash contract with a payment date

- **WHEN** a PDF is generated for a cash contract whose `max_payment_date` is
  six calendar months after its creation date
- **THEN** the term shown is "6 meses"

#### Scenario: Direct contract without a term

- **WHEN** a PDF is generated for a direct contract with `PaymentTerm` 0
- **THEN** the term shown remains "—" and no bank details are printed

#### Scenario: Account statement shows the same term

- **WHEN** the Estado de Cuenta is generated for a bank contract with a
  `max_payment_date`
- **THEN** the PLAZO stat shows the same derived months as the Promesa

### Requirement: Bank credit details in the contract PDF

The Promesa de Compra-Venta SHALL include a BANCO stat with
`contract.bank_name` and an ESTADO DEL CRÉDITO stat with
`contract.bank_credit_status` mapped to its Spanish label (`not_started` →
"No iniciado", `pre_qualified` → "Pre-calificado", `pre_approved` →
"Pre-aprobado", `approved` → "Aprobado") when it is generated for a `bank`
contract. Non-bank contracts SHALL NOT include those stats.

#### Scenario: Bank contract prints the bank details

- **WHEN** a bank contract has `bank_name` "Banco Atlántida" and
  `bank_credit_status` "pre_qualified"
- **THEN** the financial summary shows BANCO "Banco Atlántida" and ESTADO DEL
  CRÉDITO "Pre-calificado"

#### Scenario: Bank contract without reported details

- **WHEN** a bank contract has null `bank_name` or an unknown
  `bank_credit_status`
- **THEN** the corresponding stat renders "—"

#### Scenario: Non-bank contract omits bank details

- **WHEN** a `direct` or `cash` contract PDF is generated
- **THEN** the financial summary has no BANCO or ESTADO DEL CRÉDITO stats
