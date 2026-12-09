# Data Model

Schema source of truth: `internal/database/migrations/*.up.sql`.
Model definitions: `internal/models/*.go`.

## Entity relationships

```mermaid
erDiagram
    USERS ||--o{ REFRESH_TOKENS : has
    USERS ||--o{ CONTRACTS : applicant
    USERS ||--o{ CONTRACTS : creator
    USERS ||--o{ NOTIFICATIONS : receives
    USERS ||--o{ AUDIT_LOGS : performs
    PROJECTS ||--o{ LOTS : contains
    LOTS ||--o{ CONTRACTS : sold_via
    CONTRACTS ||--o{ PAYMENTS : schedules
    CONTRACTS ||--o{ CONTRACT_LEDGER_ENTRIES : ledger
    PAYMENTS ||--o{ CONTRACT_LEDGER_ENTRIES : references
    USERS ||--o{ IDENTITY_DOCUMENTS : owns
    CONTRACTS ||--o{ CONTRACT_IDENTITY_DOCUMENTS : links
    IDENTITY_DOCUMENTS ||--o{ CONTRACT_IDENTITY_DOCUMENTS : attached_as
```

## Tables

### `users`

Accounts and profile data. Soft deletion uses `discarded_at` (no GORM
`DeletedAt`).

Key columns: `email` (unique), `encrypted_password`, `role` (`admin`,
`seller`, `user`), `status` (`active`, `inactive`, `suspended`), `full_name`,
`phone`, `identity` (unique for non-empty values), `rtn` (unique for non-empty
values), `credit_score`, `locale` (`es`, `en`), `must_change_password`,
`profile_picture`, `profile_picture_thumb`, `created_by`, `discarded_at`.

Uniqueness of `identity` and `rtn` is enforced by partial unique indexes
(`idx_users_identity_unique`, `idx_users_rtn_unique`) that exclude `NULL` and
empty strings (migration `000046`). Clients without a tax id or identity —
e.g. historical clients created from CSV imports — are stored as `NULL` and
never collide with each other.

### `refresh_tokens`

DB-backed refresh tokens, 30-day expiry. A row is deleted when used (rotation)
or on logout.

### `projects`

Real-estate projects with pricing and commission configuration.

Key columns: `name`, `description`, `project_type`, `address`, `city`, `code`,
`lot_count`, `price_per_square_unit`, `interest_rate` (percentage, used for
overdue interest), `guid`, `commission_rate`, `commission_rate_direct`
(default 4), `commission_rate_bank` (default 6), `commission_rate_cash`
(default 7), `direct_financing_markup_percent` (default 0),
`measurement_unit`, `delivery_date`, `is_published`, `is_active`.

`direct_financing_markup_percent` is snapshotted from the deployment setting
when the project is created and can be edited on update (0–100). Direct
contracts price the lot as `round(list_price × (1 + markup/100), 1000)`; projects
that already exist keep 0, so their contracts never change price.

`is_published` defaults to `false`: projects created from the admin form or the
CSV import start as drafts and only appear in the public catalog after an
explicit admin publish action (`POST /projects/:project_id/publish`). Existing
rows keep their current visibility when the default changes.

`measurement_unit` (`m2`, `ft2`, `vara2`) is the pricing/display unit:
`price_per_square_unit` is per that unit and lot areas are surfaced in it,
while lot dimensions are always stored in meters.

`city` and `code` are optional discovery fields managed by admins. The public
catalog also derives `price_from` / `price_to` from the effective lot prices and
`drawing_count` from the project's drawings; it never exposes interest or
commission rates.

`guid` is the public identifier used by portal URLs and media endpoints. It is
`NOT NULL`, uniquely indexed, and defaults to `gen_random_uuid()::text`; legacy
rows are backfilled by migration `000024`.

### `lots`

Individual lots inside a project.

Key columns: `project_id`, `name`, `status` (`available`, `reserved`,
`financed`, `fully_paid`, `active`), `length`, `width`, `price`,
`override_price`, `override_area`, `measurement_unit`, `registration_number`,
`address`, `note`, boundary strings (`north`, `south`, `east`, `west`).

Measurement semantics: `length` and `width` are always **meters** and are
never converted; the project `measurement_unit` only defines the unit used
for areas and prices. `override_area` is stored in the project unit (the
admin enters it next to the converted area). `price_per_square_unit` is per
project unit, so a lot's price is the unit-native area times it.

Derived helpers: `Area()` uses `override_area` when set, otherwise
`length × width` converted from square meters to the lot's measurement unit
(`Area()` is unit-native); `AreaM2()` returns pure square meters;
`EffectivePrice()` uses `override_price` when set, otherwise `price`.
Changing a project's unit converts `price_per_square_unit` and
`override_area` values and recalculates available, non-override lot prices;
dimensions never change.

### `contracts`

Sales contracts linking an applicant to a lot.

Key columns: `lot_id`, `seller_id` (NOT NULL, FK to `users`; the single source
of truth for seller attribution and never null), `creator_id`,
`applicant_user_id`, `payment_term`,
`guid`, `financing_type` (`direct`, `bank`, `cash`), `status`, `amount`,
`balance`, `commission_amount`, `down_payment`, `reserve_amount`,
`max_payment_date` (required for cash, seller-managed for bank), `bank_id`
(nullable FK to `banks`, `ON DELETE RESTRICT`), `bank_name`,
`bank_credit_status` (customer-reported loan stage), `currency` (default
`HNL`), `approved_at`, `active`, `note`, `rejection_reason`, `document_paths`,
`closed_at`, `created_at`, `submitted_at`, `rejected_at`.

New bank contracts must reference an active registry bank: the service stores
`bank_id`, derives `bank_name` from the registry and fixes the prima at the
bank's `reference_down_payment_percent`. Legacy bank contracts keep `bank_id`
null and their free-text `bank_name`; they still validate against the global
prima window.

`balance` is a cached copy of the ledger balance. The ledger is authoritative;
`PaymentService.updateContractBalance` refreshes it.

### `project_payment_instructions`

Bank accounts a project offers to customers for reservation payments. Managed by
admins through `/api/v1/projects/:project_id/payment-instructions` and exposed
publicly (published projects only) through
`/api/v1/public/projects/:guid/payment-instructions`.

Key columns: `project_id`, `bank_name`, `beneficiary_name`, `account_number`,
`account_type` (`savings`, `checking`), `notes`, `position`, timestamps. Rows
are ordered by `position, id`.

The public payload only exposes `bank_name`, `beneficiary_name`,
`account_number`, `account_type` and `notes`; ids, positions and timestamps stay
admin-only. Limits enforced by the service: bank 120, beneficiary 160, account
number 60 and notes 500 characters.

### `banks`

Registry of accepted financing banks. Managed by admins and collaborators
through `/api/v1/banks`; the active-only catalog is public through
`/api/v1/public/banks`.

Key columns: `name`, `reference_down_payment_percent` (0–100),
`active` (default `true`), timestamps. The name is unique case-insensitively
(`idx_banks_name_ci` on `LOWER(name)`).

Banks are deactivated rather than deleted: `DELETE /banks/:id` sets
`active = false` and answers `409` when a contract already references the bank.
Receipts accept any existing bank id (including a deactivated one) because the
payment may predate the deactivation; new bank financing requires an active
bank.

### `payments`

Scheduled installments and ad-hoc repayment records.

Key columns: `contract_id`, `amount`, `paid_amount`, `due_date`,
`payment_date`, `status`, `payment_type`, `description`, `interest_amount`,
`approved_at`, `approved_by_user_id`, `rejection_reason`, `document_path`,
`declared_amount`, `payment_method`, `collection_note`,
`bank_id` (nullable FK to `banks`), `bank_name`,
`overdue_reminder_sent_at`, `upcoming_reminder_sent_at`.

Every new receipt upload requires exactly one bank reference: a registry
`bank_id` or a free-text `bank_name` of 1–120 characters. When `bank_id` is
sent, the registry name is stored alongside it so a later rename does not
rewrite history. Receipts created before this change keep null bank fields.

`declared_amount`, `payment_method` and `collection_note` are the seller's
declarations captured with the receipt upload. They do not affect the balance;
on approval, the admin can override the amount and the declared amount is used
as the default when none is sent.

Payment types: `reservation`, `down_payment`, `installment`, `full`,
`advance`, `capital_repayment`.

### `contract_ledger_entries`

Append-only financial ledger. Contract balance is the sum of entries.

Key columns: `contract_id`, `payment_id`, `amount`, `description`,
`entry_type`, `entry_date`.

| Entry type | Sign in code | Meaning |
| --- | --- | --- |
| `initial` | negative | Contract principal as debt |
| `payment` | positive | Approved payment reduces debt |
| `interest` | negative | Overdue interest increases debt |
| `prepayment` | positive | Capital repayment reduces debt |
| `refund` | negative | Refund on cancellation (reverses a payment) |
| `adjustment` | either | Reversal or manual correction |

> The comment in `internal/models/contract_ledger_entry.go` says the opposite
> sign convention. Trust the implementation: negative increases debt,
> positive reduces it.

### `identity_documents`

A person's identity documents: at most one row per `(user_id, kind)`, with
`kind` in (`dni`, `rtn`). This is the single place a DNI or RTN file path
lives, so every contract of that applicant shows the same two documents.

Key columns: `user_id`, `kind`, `file_path`, `preview_path`,
`original_filename`, `mime_type`, `size_bytes`, `uploaded_by`, timestamps.

Unique: `(user_id, kind)`. A new upload of a kind replaces the row and deletes
the replaced `file_path` and `preview_path`; there is no version history.
`preview_path` is a downscaled WebP copy and is `NULL` for `application/pdf`,
`image/heic` and `image/heif`, which the API does not decode.

### `contract_identity_documents`

Links a contract to the identity documents of its applicant, and carries the
files that were attached to a contract before this feature existed.

Key columns: `contract_id`, `identity_document_id`, `kind`, `source`,
`file_path`, `original_filename`, `mime_type`, `size_bytes`, `created_at`.

`source` is `upload` for a link to a person-level document and `legacy` for a
migrated file taken from `contracts.document_paths`. Legacy rows have
`kind = NULL` and `identity_document_id = NULL` because nothing says which file
was the DNI, so they are read-only, contract-scoped, and never promoted to a
person-level document.

Unique: `(contract_id, kind)`. PostgreSQL treats `NULL` as distinct, so several
legacy rows coexist in one contract while two rows claiming the same kind do
not.

### `seller_commission_credits`

Recoverable commission credit created when a paid commission is cancelled or
reassigned. Key columns: `seller_id`, `contract_id` (origin contract), `amount`,
`applied_amount`, `source` (`cancellation`, `reassignment`, `legacy`),
`status` (`pending`/`settled`), `created_at`, `settled_at`, `settled_by`.
Remaining balance is `amount - applied_amount`; a settled credit must be fully
applied. Existing credits are backfilled as `legacy`; previously settled rows
are marked fully applied.

### `credit_applications`

Auditable applications of a seller credit to a contract commission. Key
columns: `credit_id`, `contract_id` (the applied-to contract), `amount`,
`actor_id`, `created_at`, `reversed_at`, `reversed_by`. Active applications are
unique per credit and contract; reversals are soft and retain history.
Applications do not affect `contract_ledger_entries` or the customer's balance.

### `notifications`

In-app notifications. `read_at` is `NULL` until read. Type constants live in
`internal/models/common.go` (contract/payment/lot/system events).

### `audit_logs`

Manual audit trail written by `AuditService.Log` from services.

Key columns: `user_id`, `action`, `entity`, `entity_id`, `details`, `ip_address`,
`user_agent`, `created_at`.

`user_id` is nullable (migration `000043`). Entries written without an
authenticated actor (jobs, unauthenticated flows) pass `services.SystemAuditActor`
(`0`), which is stored as `NULL`.

### `analytics_cache`

JSONB cache for analytics results with an expiry timestamp. Filtered requests
bypass the cache; dashboard requests use a 15-minute TTL (30 minutes for
performance). Writes are atomic upserts keyed by `(cache_key, project_id)`; the
global scope uses a partial unique index on `cache_key` where `project_id` is
`NULL`.

### `branding_settings`

Singleton row (`CHECK (id = 1)`) holding the global application branding:
`app_name` (default `Fintera`), `logo_path`, `logo_dark_path` (relative paths
under `STORAGE_PATH`, served publicly at `/uploads/branding/...`), plus the
optional brand theme palette: `theme_primary`, `theme_secondary`,
`theme_accent` and their `_dark` variants (`#RRGGBB`, nullable; `NULL` means
the consumer uses its bundled default). Read by anyone via
`GET /api/v1/branding` (ETag + stale-while-revalidate); changed only by admins
through a partial `PUT /api/v1/branding`, where omitted fields keep their
value and an empty color clears it. Logo files live on the `STORAGE_PATH`
volume, which must be persistent in production.
Transactional emails render `app_name` in their header, footer and welcome
message, and every generated PDF (report exports, account statement, contract,
rescission and customer record) renders it in its header, footer and document
metadata. Both fall back to `Fintera` when the row is missing or empty, and
both read the value at render time, so a rename applies to the next
email/document without an API restart.

### `general_settings`

Singleton row (`id = 1`) with the deployment-wide customer settings:

- `support_whatsapp` — E.164-ish number (`+504...`) shown in the customer portal.
- `support_email` — optional support email.
- `reservation_hold_hours` — lot-hold duration, default `48` (1–720). Drives
  `hold_expires_at` on pending reservations, the release of unpaid reservations
  and the voucher reminder.
- `reservation_min_amount` — lowest amount a customer may reserve a lot for,
  default `5000`. Enforced on reservation creation.
- `reservation_target_amount` — amount the client seeds the reservation input
  with, default `100000`. The API only exposes it; reservations still validate
  against the percent-of-prima rule.
- `direct_financing_markup_percent` — deployment markup a new project snapshots
  into `projects.direct_financing_markup_percent`, default `10` (0–100).
- `reservation_due_days` — reservation payment due window, default `7` (1–365).
  Counted in the deployment time zone (`timezone`), not in the server
  process zone.
- `down_payment_due_days` — down-payment due window without a reservation,
  default `14` (1–365). Same business-calendar rule.
- `down_payment_due_days_with_reservation` — down-payment due window when the
  contract carries a reservation amount, default `21` (1–365).
- `down_payment_min_percent` / `down_payment_max_percent` — admissible prima
  window as a percentage of the lot price, defaults `10` / `80`
  (`0 < min < max ≤ 100`). Enforced on direct contract creation and
  schedule-changing patches.
- `down_payment_default_percent` — prima the reservation form opens with,
  default `50` (half the lot price), always clamped into
  `[down_payment_min_percent, down_payment_max_percent]`. Negotiable per
  contract, including after approval via `PATCH /contracts/:guid/conditions`.
- `reservation_min_percent` — minimum reservation as a percentage of the
  prima, default `50` (0–100). The reservation is an advance applied to the
  prima, so it can never exceed it.
- `payment_term_min` / `payment_term_max` — admissible direct-financing term
  range in months, defaults `3` / `24` (`1 ≤ min ≤ max ≤ 360`).
- `email_notifications_enabled` — deployment-wide switch for customer
  notification emails, default `true`. Applied on top of the per-user
  `users.email_notifications` opt-out and the `ENABLE_EMAIL_NOTIFICATIONS`
  environment kill switch.
- `overdue_reminders_enabled` — switch for the daily overdue reminder job,
  default `true`.
- `upcoming_reminder_days` — lead time of the upcoming-payment reminder,
  default `1` (0–30).
- `default_currency` — deployment currency, default `HNL`.
- `default_locale` — deployment locale, default `es` (`es` or `en`).
- `timezone` — IANA zone, default `America/Tegucigalpa`.
- `require_identity_document` — require the applicant's DNI before a contract is
  created, default `true`.
- `require_tax_document` — require the applicant's RTN before a contract is
  created, default `true`.

Read publicly via `GET /api/v1/settings`; updated only by admins via
`PUT /api/v1/settings`. The update merges the provided fields: a field that is
not sent keeps its stored value, and an explicit empty string or `null` clears
it. The response carries `supports_partial_updates: true` so a client can
detect the merge instead of probing the endpoint with a partial write.
`supports_partial_updates` is a flag, not a persisted column.

## Enumerations

| Enum | Values |
| --- | --- |
| `users.role` | `admin`, `seller`, `user` |
| `users.status` | `active`, `inactive`, `suspended` |
| `projects.project_type` | `residential` (default) |
| `lots.status` | `available`, `reserved`, `financed`, `fully_paid`, `active` |
| `contracts.status` | `pending`, `submitted`, `approved`, `signed`, `rejected`, `cancelled`, `closed` |
| `contracts.financing_type` | `direct`, `bank`, `cash` |
| `contracts.bank_credit_status` | `not_started`, `pre_qualified`, `pre_approved`, `approved` |
| `project_payment_instructions.account_type` | `savings`, `checking` |
| `payments.status` | `pending`, `submitted`, `paid`, `rejected`, `readjustment`, `cancelled` |
| `payments.payment_type` | `reservation`, `down_payment`, `installment`, `full`, `advance`, `capital_repayment` |
| ledger `entry_type` | `initial`, `payment`, `interest`, `prepayment`, `refund`, `adjustment` |
| `identity_documents.kind` | `dni`, `rtn` |
| `contract_identity_documents.kind` | `dni`, `rtn`, or `NULL` for a legacy file |
| `contract_identity_documents.source` | `upload`, `legacy` |

`contracts.status` includes `signed` in the model constants, but no transition
currently produces it.

## Migrations

Migrations are ordered SQL pairs in `internal/database/migrations/` and managed
with golang-migrate:

| Version | Change |
| --- | --- |
| 000001 | Initial consolidated schema |
| 000002 | `payments.approved_by_user_id` |
| 000003 | `contracts.max_payment_date` |
| 000004 | `analytics_cache` |
| 000005 | `payments.rejection_reason` |
| 000006 | `users.must_change_password` |
| 000007 | `payments.overdue_reminder_sent_at` |
| 000008 | `payments.upcoming_reminder_sent_at` |
| 000009 | Commission fields |
| 000010 | Profile picture fields |
| 000011 | `contracts.guid` |
| 000012 | `contracts.created_at` index |
| 000015 | `project_payment_instructions` |
| 000021 | `contracts.bank_name`, `contracts.bank_credit_status` |
| 000022 | `general_settings` |
| 000023 | `contracts.submitted_at`, `contracts.rejected_at` |
| 000024 | `projects.guid` backfill + default |
| 000026 | `payments.amount`, `payments.interest_amount` widened to `NUMERIC(15,2)` |
| 000041 | Analytics indexes and cache uniqueness |
| 000042 | `payments(contract_id, due_date)` index |
| 000047 | `identity_documents` and `contract_identity_documents` |
| 000049 | `general_settings` reservation, notification and regional policy columns |
| 000050 | `contracts.seller_id` backfill (creator-if-seller, then round-robin among active sellers) + `NOT NULL` + FK to `users` |
| 000052 | `lots.guid` and `contracts.guid` default to `gen_random_uuid()::text` (matches `projects.guid`) |
| 000053 | `payments.declared_amount`, `payments.payment_method`, `payments.collection_note` (seller collection details) |
| 000054 | `general_settings.require_identity_document` and `require_tax_document` (document requirements) |
| 000059 | `general_settings.down_payment_default_percent` (default 50, clamped into the stored range); lowers a stored `down_payment_min_percent` of 20 to the new reference 10 |
| 000060 | `general_settings.reservation_target_amount` (default 100000) and `direct_financing_markup_percent` (default 10); `projects.direct_financing_markup_percent` (default 0) |
| 000061 | `banks` registry with a case-insensitive unique name, reference percentage, active flag and timestamps |
| 000062 | `contracts.bank_id` nullable FK to `banks` + index |
| 000063 | `payments.bank_id` nullable FK to `banks`, `payments.bank_name` + index |
| 000064 | `contract_ledger_entries(contract_id) INCLUDE (amount)` covering index and `contract_ledger_entries(payment_id) WHERE entry_type = 'interest'` partial index |

Applied migrations are immutable. Add a new numbered pair instead of editing
history.

The analytics workload relies on `idx_payments_payment_date`,
`idx_payments_status_payment_date`, `idx_contracts_status_active_lot`, and
`idx_lots_project_status`; `idx_analytics_cache_key_project` is unique and
`idx_analytics_cache_global_key` is a partial unique index for the global cache
scope. `idx_payments_contract_due_date` on `payments(contract_id, due_date)`
covers contract payment history, overdue-reminder lookups, and any query that
filters by contract and sorts by due date.

The ledger balance refresh (`SUM(amount)` per contract) uses
`idx_ledger_contract_balance`, a covering index on
`contract_ledger_entries(contract_id) INCLUDE (amount)` that allows an
index-only scan; the overdue-interest upsert uses
`idx_ledger_payment_interest`, a partial index on `(payment_id)` for
`entry_type = 'interest'`. The older `idx_ledger_contract_id` and
`idx_ledger_payment_id` indexes stay: they serve the full-row lookups and
dropping them needs production evidence.

## Seeds

- `internal/database/seeds/01_seeds.sql`
- `internal/database/seeds/02_overdue_contract_seed.sql`

Files run in sorted order, so the numeric prefixes guarantee the base seed
runs before the overdue-contract seed that depends on its users and projects.
Seed inserts supply `guid` explicitly (and `seller_id` for contracts); since
migration `000052`, `lots.guid` and `contracts.guid` also have database
defaults.

Run with `make seed`, or use `make drop-db-seed-migrate` to recreate a local
database. Seeds run through `psql -v ON_ERROR_STOP=1`, so any failing
statement aborts the target instead of silently continuing. The Docker image
runs `make migrate-up && make seed` on start.

### Demo data flags

The `seed` target passes `seed_demo_data` and `purge_demo_data` psql variables
(both default `0`), which the seed files check with `\if` conditionals:

- With the flags unset, only the admin bootstrap account is inserted — the
  intended go-live state. `01_seeds.sql` gates its demo sections (sellers,
  clients, projects, lots, contracts, payment instructions, notifications)
  behind `SEED_DEMO_DATA`, and `02_overdue_contract_seed.sql` is skipped
  entirely without the flag.
- `SEED_DEMO_DATA=1 make seed` restores the full demo dataset for local
  development.
- `99_purge_demo_data.sql` (gated behind `PURGE_DEMO_DATA`) deletes the demo
  records in FK-safe order — credit applications, commission rows,
  assignments, historical sales, audit logs, ledger entries, payments,
  contracts, lots, projects, then the demo users — keeping every admin. It is
  scoped to the seed identifiers (seed emails and project GUIDs) and
  idempotent. Run `PURGE_DEMO_DATA=1 make seed` to clean an environment after
  taking a backup.
