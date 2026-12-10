## Purpose

Defines the API's role catalog, RBAC middleware semantics, and the endpoint
authorization matrix shared by administrators, collaborators, sellers and
customers.

## ADDED Requirements

### Requirement: Role catalog and middleware

The API SHALL recognize four roles: `admin`, `collaborator`, `seller` and
`user`. The `collaborator` role SHALL be a staff role admitted by the
admin-or-collaborator guard, and SHALL NOT be admitted by the strict admin
guard. Unauthenticated requests SHALL be rejected before any role check.

#### Scenario: Collaborator passes the staff guard

- **WHEN** a collaborator calls an endpoint protected by the admin-or-collaborator
  guard
- **THEN** the request reaches the handler

#### Scenario: Collaborator fails the strict admin guard

- **WHEN** a collaborator calls an endpoint protected by the strict admin guard
- **THEN** the API returns `403`

#### Scenario: Seller fails the staff guard

- **WHEN** a seller calls an endpoint protected by the admin-or-collaborator
  guard
- **THEN** the API returns `403`

#### Scenario: Missing session is rejected first

- **WHEN** a request without a valid token calls a protected endpoint
- **THEN** the API returns `401` before evaluating the role

### Requirement: Operational endpoint access

A collaborator SHALL be able to use the operational endpoint areas: user
listing, statistics and creation; seller lookup; user data and profile updates;
contract reads and lifecycle actions; payment reads, approvals, rejections and
undo; project and lot reads and management; project media and payment
instructions; branding; general settings; non-commission reports; and the user
data used by financing.

#### Scenario: Collaborator manages users and clients

- **WHEN** a collaborator lists users, reads the statistics, creates a user,
  edits a non-administrator, or reassigns seller clients
- **THEN** the request succeeds

#### Scenario: Collaborator operates contracts and payments

- **WHEN** a collaborator approves a contract or approves/rejects a payment
- **THEN** the request succeeds and the state transition is applied

#### Scenario: Collaborator manages projects and settings

- **WHEN** a collaborator creates or edits a project or lot, manages media or
  payment instructions, updates branding, or saves general settings
- **THEN** the request succeeds

### Requirement: Excluded modules are administrator-only

The API SHALL reject collaborator access to the Auditoría, Analytics and
Comisiones endpoint areas. This includes the audit log, analytics overview and
reports, commission rules and exceptions, commission credits, commission payout
previews and payment, and commission reports.

#### Scenario: Collaborator calls the audit log

- **WHEN** a collaborator calls `GET /api/v1/audits`
- **THEN** the API returns `403`

#### Scenario: Collaborator calls analytics

- **WHEN** a collaborator calls any `/api/v1/analytics/*` endpoint
- **THEN** the API returns `403`

#### Scenario: Collaborator calls commissions

- **WHEN** a collaborator calls a commissions rules, exceptions, credits,
  payout-preview, pay-commission or commission-report endpoint
- **THEN** the API returns `403`

#### Scenario: Administrator keeps access

- **WHEN** an administrator calls an excluded endpoint
- **THEN** the request succeeds

### Requirement: Seller workspace stays seller-scoped

The seller workspace endpoints (assignment inbox and accept/reject, referral
metrics, historical sales management, seller dashboard, commission rule read
and seller commission credits) SHALL keep admitting only administrators and
sellers. Collaborators SHALL receive `403`.

#### Scenario: Collaborator calls a seller workspace endpoint

- **WHEN** a collaborator calls an assignments, referrals, historical-sales or
  seller-dashboard endpoint
- **THEN** the API returns `403`

### Requirement: Collaborator state changes are audited

State changes performed by a collaborator SHALL record the collaborator as the
actor in the audit log, using the same audit entries administrators produce.

#### Scenario: Collaborator approves a payment

- **WHEN** a collaborator approves a payment
- **THEN** an audit entry records the collaborator as the actor

#### Scenario: Collaborator updates settings

- **WHEN** a collaborator saves a settings section
- **THEN** the audit trail records the change with the collaborator as the actor
