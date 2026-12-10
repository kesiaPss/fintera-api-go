## Purpose

Defines how user accounts are created, listed, filtered, counted and modified
across the administrator, collaborator, seller and customer roles.

## ADDED Requirements

### Requirement: Role assignment and validation

User creation SHALL accept only the known roles. An administrator MAY create any
role. A collaborator MAY create `user`, `seller` and `collaborator` accounts and
MUST NOT create `admin`. A seller MUST continue to create only `user` accounts.
Unknown role values SHALL be rejected. Changing an existing user's role SHALL
remain administrator-only.

#### Scenario: Administrator creates an administrator

- **WHEN** an administrator creates a user with role `admin`
- **THEN** the account is created with role `admin`

#### Scenario: Collaborator creates an allowed role

- **WHEN** a collaborator creates a user with role `user`, `seller` or
  `collaborator`
- **THEN** the account is created with that role

#### Scenario: Collaborator attempts to create an administrator

- **WHEN** a collaborator creates a user with role `admin`
- **THEN** the API returns `403` and no account is created

#### Scenario: Unknown role is rejected

- **WHEN** a caller sends a role outside the known catalog
- **THEN** the API returns a validation error and no account is created

#### Scenario: Collaborator attempts to change a role

- **WHEN** a collaborator updates a user with a different `role`
- **THEN** the role is not changed

### Requirement: User listing, filtering and statistics

The users list SHALL accept a role filter for `admin`, `collaborator`, `seller`
and `user`, SHALL keep restricting sellers to `role=user`, and SHALL allow
administrators and collaborators to filter by any role. The users statistics
SHALL include a `collaborator` count alongside the existing role counts.

#### Scenario: Filter by collaborators

- **WHEN** an administrator or collaborator requests `GET /api/v1/users?role=collaborator`
- **THEN** the response contains only collaborator users

#### Scenario: Seller list stays client-scoped

- **WHEN** a seller requests the users list
- **THEN** the response contains only users with role `user`

#### Scenario: Statistics report collaborators

- **WHEN** a caller requests `GET /api/v1/users/stats`
- **THEN** the response includes a numeric `collaborator` field

### Requirement: Administrator and self protection

A collaborator SHALL NOT update, delete, deactivate, reactivate, restore or
change the role of an administrator. A collaborator SHALL NOT delete or
deactivate their own account. A collaborator SHALL NOT reset another user's
password.

#### Scenario: Administrator target is rejected

- **WHEN** a collaborator updates, deletes or toggles an administrator account
- **THEN** the API returns `403` and the administrator is unchanged

#### Scenario: Self target is rejected

- **WHEN** a collaborator attempts to delete or deactivate their own account
- **THEN** the API returns `403` and the account is unchanged

#### Scenario: Password reset stays administrator-only

- **WHEN** a collaborator sends a password change for another user
- **THEN** the password is not changed

#### Scenario: Collaborator edits a non-administrator

- **WHEN** a collaborator updates the profile fields of a client, seller or
  collaborator
- **THEN** the profile is updated and the role is preserved

### Requirement: Client ownership assignment

A collaborator SHALL be able to create a client and assign it to an active
seller through `seller_id`, with the same validation administrators use. The
assigned seller MUST exist, be a seller and be active.

#### Scenario: Collaborator assigns a seller

- **WHEN** a collaborator creates a client with a valid `seller_id`
- **THEN** the client is registered in that seller's portfolio

#### Scenario: Invalid seller assignment

- **WHEN** the `seller_id` does not exist, is not a seller, or is inactive
- **THEN** the API returns `422` and no client is created

### Requirement: Delete and deactivation rules

A collaborator SHALL be able to delete or toggle the status of non-administrator
users. Deletion SHALL keep failing with `409` when the user has active
contracts.

#### Scenario: Collaborator deactivates a client

- **WHEN** a collaborator toggles an active client
- **THEN** the client becomes inactive

#### Scenario: Active contracts block deletion

- **WHEN** a collaborator deletes a user with active contracts
- **THEN** the API returns `409` and the user is unchanged
