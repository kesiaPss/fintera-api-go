## ADDED Requirements

### Requirement: Generated PDFs render the configured application name

Every PDF the API generates SHALL render the application name stored in the
platform branding settings (`app_name`) in its document metadata
(author/creator), the big page-1 header of the account statement, contract,
rescission and customer record documents, the small header of continuation
pages, and the footer of every page. This covers the financial report exports
(operations, commissions, income flow, overdue payments) when requested as
PDF, the account statement, the purchase promise contract, the rescission
document and the customer record.

#### Scenario: Configured name appears in report exports

- **WHEN** an administrator sets the application name to "Grupo Alpha" and
  downloads any financial report (operations, commissions, income flow,
  overdue payments) in PDF
- **THEN** the PDF metadata and footer show "Grupo Alpha" and the document
  metadata does not contain "FINTERA"

#### Scenario: Configured name appears in the account statement

- **WHEN** the application name is set to "Grupo Alpha" and the account
  statement PDF is downloaded
- **THEN** the big page-1 header shows "Grupo Alpha", every footer shows
  "Grupo Alpha", and the metadata does not contain "FINTERA"

#### Scenario: Configured name appears in contract documents

- **WHEN** the application name is set to "Grupo Alpha" and the purchase
  promise contract, rescission document or customer record PDF is downloaded
- **THEN** the big page-1 header shows "Grupo Alpha", continuation-page
  headers and footers show "Grupo Alpha", and the metadata does not contain
  "FINTERA"

#### Scenario: Rename applies to the next download without a restart

- **WHEN** an administrator changes the application name from "Fintera" to
  "Grupo Alpha"
- **THEN** the next PDF downloaded after the change shows "Grupo Alpha", with
  no API restart required

### Requirement: PDF branding falls back to the default name

Generated PDFs SHALL still be produced with the default application name
`Fintera` when the branding settings cannot be read, the row does not exist,
or the stored name is empty. A branding lookup failure SHALL NOT prevent the
PDF from being generated.

#### Scenario: Missing branding row

- **WHEN** no branding settings row exists and a PDF is generated
- **THEN** the PDF renders "Fintera" as the application name

#### Scenario: Branding read failure

- **WHEN** reading the branding settings fails with a database error and a PDF
  is generated
- **THEN** the PDF renders "Fintera" as the application name and the download
  is not blocked by the branding error

#### Scenario: Empty application name

- **WHEN** the stored application name is empty or whitespace only and a PDF
  is generated
- **THEN** the PDF renders "Fintera" as the application name
