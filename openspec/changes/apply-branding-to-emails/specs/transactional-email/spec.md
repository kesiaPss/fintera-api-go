## ADDED Requirements

### Requirement: Transactional emails render the configured application name

Every customer-facing transactional email SHALL render the application name
stored in the platform branding settings (`app_name`) in its header and footer.
The account-created email SHALL also use that name in its heading and subject.

#### Scenario: Configured name appears in all email types

- **WHEN** an administrator sets the application name to "Grupo Alpha" and the
  API sends any transactional email (account created, recovery code, contract
  submitted/approved/rejected, reservation approved, reservation reminder,
  payment approved/rejected, overdue payment, upcoming payment)
- **THEN** the rendered header and footer show "Grupo Alpha" and the body does
  not contain "Fintera"

#### Scenario: Welcome email heading and subject use the configured name

- **WHEN** the account-created email is sent after the application name was set
  to "Grupo Alpha"
- **THEN** the heading is "¡Bienvenido a Grupo Alpha!" and the subject is
  "¡Bienvenido a Grupo Alpha!"

#### Scenario: Rename applies to the next email without a restart

- **WHEN** an administrator changes the application name from "Fintera" to
  "Grupo Alpha"
- **THEN** the next transactional email sent after the change uses "Grupo
  Alpha", with no API restart required

#### Scenario: Name is HTML-escaped

- **WHEN** the configured application name contains HTML special characters
- **THEN** the email renders the escaped text and no markup from the name is
  executed by the mail client

### Requirement: Email branding falls back to the default name

Emails SHALL still be sent with the default application name `Fintera` when the branding settings cannot be read, the row does not exist, or the stored name is empty.

#### Scenario: Missing branding row

- **WHEN** no branding settings row exists and an email is sent
- **THEN** the email renders "Fintera" as the application name and is sent
  normally

#### Scenario: Branding read failure

- **WHEN** reading the branding settings fails with a database error and an
  email is sent
- **THEN** the email renders "Fintera" as the application name and the send is
  not blocked by the branding error

#### Scenario: Empty application name

- **WHEN** the stored application name is empty or whitespace only and an email
  is sent
- **THEN** the email renders "Fintera" as the application name
