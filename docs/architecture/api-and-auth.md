# API and Authorization

All routes are registered in `cmd/api/main.go`. Base path: `/api/v1`.
Swagger UI is served at `/swagger/index.html`; `/` redirects there.

## Authentication

### Login flow

| Endpoint | Body | Result |
| --- | --- | --- |
| `POST /api/v1/auth/login` | `email`, `password` | JWT + refresh token + user |
| `POST /api/v1/auth/refresh` | `refresh_token` | New JWT + rotated refresh token |
| `POST /api/v1/auth/logout` | `refresh_token` | Deletes the refresh token |

- Passwords are bcrypt-hashed (`AuthService.HashPassword`).
- Inactive or suspended users cannot log in or refresh.
- JWT uses HS256, claims: `user_id`, `email`, `role`, `exp`, `iat`.
- JWT lifetime: `JWT_EXPIRATION_HOURS` (default 24).
- Refresh tokens are random 32-byte hex strings stored in `refresh_tokens`,
  expire after 30 days, and are rotated on each refresh.
- Signing secret: `JWT_SECRET`. In development an insecure default is used;
  production requires it to be set.

### Token sources

`middleware.Auth` accepts:

1. `Authorization: Bearer <token>`
2. `?token=<token>` (used for direct download links)

Middleware stores `userID`, `userEmail`, `userRole`, and `claims` in the Gin
context.

### Public endpoints

| Method | Path |
| --- | --- |
| `GET` | `/api/v1/health` |
| `POST` | `/api/v1/auth/login` |
| `POST` | `/api/v1/auth/refresh` |
| `POST` | `/api/v1/auth/logout` |
| `POST` | `/api/v1/users/send_recovery_code` |
| `POST` | `/api/v1/users/verify_recovery_code` |
| `POST` | `/api/v1/users/update_password_with_code` |
| `GET` | `/api/v1/branding` |
| `GET` | `/api/v1/settings` |
| `GET` | `/api/v1/public/banks` |

`GET /swagger/*any`, `/`, `/uploads/*`, and `/receipts/*` are also public.

`GET /api/v1/branding` returns the application name, both logos, and the
optional theme palette (primary/secondary/accent, light and dark; `null` when
unset). It sends an `ETag` and honors `If-None-Match` with `304 Not Modified`,
and is cacheable with stale-while-revalidate. `PUT /api/v1/branding` is a
partial admin update: omitted fields keep their value, theme colors are
validated and normalized to `#RRGGBB`, and an empty value clears a color.

### General settings payload

`GET /api/v1/settings` returns the support contact, the reservation and
notification policy, the regional defaults, the legal data and the terms
content, plus `supports_partial_updates: true`. The financing policy adds
`reservation_target_amount` (default 100000) and
`direct_financing_markup_percent` (default 10).

`PUT /api/v1/settings` (admin) **merges** the provided fields: a field that is
not sent keeps its stored value, and an explicit empty string or `null` clears
it. Clients that rely on the replace behaviour of older releases must send
every field. A negative `reservation_target_amount` or a
`direct_financing_markup_percent` outside 0–100 is rejected with `400` and no
setting is stored. The target only seeds the client input; the API keeps
validating the percent-of-prima rule.

### Financing bank registry

`GET /api/v1/banks` (admin/collaborator) lists every bank, active or not.
`POST /api/v1/banks` and `PATCH /api/v1/banks/:id` create and edit a bank:
`name` is unique case-insensitively and `reference_down_payment_percent` is
required (0–100). `DELETE /api/v1/banks/:id` deactivates the bank and answers
`409` when a contract already references it.

`GET /api/v1/public/banks` returns only the active banks ordered by name, with
`id`, `name`, `reference_down_payment_percent` and `active`. New bank
reservations must send `bank_id`; the API derives `bank_name` and fixes the
prima at the bank's reference percentage.

### Minimum reservation amount

Reservation creation rejects an amount below the configured
`reservation_min_amount` with `400`:

```json
{"error": "el monto mínimo de reserva es HNL 5000.00",
 "code": "RESERVE_AMOUNT_BELOW_MINIMUM",
 "min_amount": 5000}
```

`code` is the contract; clients localise the message from `code` and
`min_amount` instead of parsing `error`.

### Reservation-pricing rules

A reservation is an **advance applied to the prima** (the down payment), which
stores the total prima with the reserve inside it. For direct financing the
API derives the schedule from:

```
saldo_prima      = prima_total − reserva
monto_financiado = precio_lote − prima_total
cuota_mensual    = cuota_regular redondeada a la centena
```

A new **direct** contract prices the lot at the list price plus the project
`direct_financing_markup_percent`, rounded to the nearest 1,000. A 0% markup
keeps the exact list price. Cash and bank contracts keep the list price, and a
negotiated price is already net and is never marked up again. Direct
installments are rounded to the nearest 100; the last installment absorbs the
remainder so the rows sum to `amount − prima`. Admin and public project
payloads expose `direct_financing_markup_percent` (including 0 for projects
created before this policy) so the portals can disclose the cash versus
financed price and mirror the local fallback.

A bank contract that references a registry bank (`bank_id`) fixes the prima at
`price × reference_down_payment_percent`, rounded to cents; the global
`down_payment_min_percent`/`down_payment_max_percent` window does not apply.
Bank contracts without `bank_id` (legacy) keep the global window. Cash
contracts keep the existing rule.

Contract creation and schedule-changing patches enforce the configured policy
and answer `400` with a stable `code` plus the offending limit:

| Code | Extra fields | Rule |
| --- | --- | --- |
| `DOWN_PAYMENT_BELOW_MINIMUM` | `min_percent`, `min_amount` | prima ≥ `down_payment_min_percent`% of price |
| `DOWN_PAYMENT_ABOVE_MAXIMUM` | `max_percent`, `max_amount` | prima ≤ `down_payment_max_percent`% of price |
| `RESERVE_BELOW_MINIMUM_PERCENT` | `min_percent`, `min_amount` | reserve ≥ `reservation_min_percent`% of the prima |
| `RESERVE_ABOVE_DOWN_PAYMENT` | `down_payment` | reserve ≤ prima (it is part of it) |
| `PAYMENT_TERM_OUT_OF_RANGE` | `payment_term_min`, `payment_term_max` | term within `[payment_term_min, payment_term_max]` |
| `RESERVE_AMOUNT_BELOW_MINIMUM` | `min_amount` | reserve ≥ `reservation_min_amount` (creation) |
| `DOWN_PAYMENT_PERCENT_FIXED_BY_BANK` | `bank_reference_percent` | a negotiated bank prima must equal the registry percentage |

`PUT /api/v1/settings` validates the new keys:
`0 < down_payment_min_percent < down_payment_max_percent ≤ 100`,
`0 < reservation_min_percent ≤ 100` and `1 ≤ payment_term_min ≤ payment_term_max`.

### Contract payload

`GET /api/v1/contracts` and the contract detail endpoints expose
`payments_in_review`: the number of the contract's payments with status
`submitted` and an uploaded receipt (`document_path` non-empty). It is `0` when
none are waiting. The field stays accurate while a receipt is under review,
even after `next_payment` advances to the following installment. The list
endpoint fills it with one batched query, so it does not add N+1 reads.

### Financing plan preview

`GET /api/v1/public/financing/preview` (no auth, inside the 60 req/min public
group) returns the schedule the same generator would produce, without writing
anything:

```
GET /api/v1/public/financing/preview?price=200000&reserve=30000&down_payment=60000&payment_term=12
```

```json
{"payments": [{"payment_type": "reservation", "amount": 30000,
               "due_date": "2026-12-10", "description": "Pago de Reserva"}],
 "summary": {"payment_count": 14, "list_price": 200000, "price": 200000,
             "financed": 140000, "monthly": 11700,
             "due_day": 10, "prima_balance": 30000,
             "reserve": 30000, "down_payment": 60000, "term": 12,
             "financing_type": "direct"}}
```

`price` is the **list price**: when `project_id` is sent, the server applies
that project's direct markup and returns it as `summary.price` while
`summary.list_price` keeps the input. Clients that compute their own markup
must not send `project_id`. For bank plans, `bank_id` selects the registry bank
whose reference percentage fixes the prima, overriding `down_payment`.

The endpoint runs the same pricing validation as contract creation, so an
invalid plan answers the table above (`400` + `code`) instead of previewing a
schedule the API would never bill. `financing_type=bank|cash` requires
`max_payment_date`. Frontends keep a local fallback for the moment the request
is pending or unreachable.

### Document requirements

Which documents a reservation must carry is configured per deployment:
`require_identity_document` (default true) and `require_tax_document` (default
true). There is no income-proof requirement. Contract creation checks the two
settings before claiming the lot or writing any file and answers `422`:

```json
{"error": "faltan documentos de identificación: dni",
 "code": "IDENTITY_DOCUMENTS_REQUIRED",
 "missing": ["dni"]}
```

A document already on file for the applicant satisfies its requirement and is
never replaced by contract creation. Free-form `documents[N]` attachments stay
available for other contract evidence, but they never satisfy a DNI/RTN
requirement.

`IDENTITY_DOCUMENTS_REQUIRED`, when it is **explicitly** configured, overrides
the DNI/RTN pair together (it predates the settings and keeps rollouts
predictable); when it is absent the settings decide.

## RBAC

The role catalog is `admin`, `collaborator`, `seller` and `user`. The role is a
plain string column (`users.role`, default `user`); adding `collaborator`
requires no schema migration. Role middleware lives in
`internal/middleware/auth.go`:

- `RequireAdmin()` — `admin` only.
- `RequireAdminOrCollaborator()` — `admin` or `collaborator` (the staff
  operational surface).
- `RequireRole(...)` — any listed role.
- `RequireAdminSellerOrOwner()` — `admin`, `collaborator`, `seller`, or the
  resource owner.
- `RequireAdminOrOwner()` — `admin`, `collaborator`, or the resource owner
  (sellers excluded). Collaborators reach the update handler, which enforces the
  administrator/self target policy.

Claimed authorization errors return `403` with `No tienes acceso a esta sección`.
Unauthenticated requests are rejected with `401` before the role is evaluated.

### Role matrix

| Capability | user | seller | collaborator | admin |
| --- | --- | --- | --- | --- |
| Own profile / password / locale / picture | yes | yes | yes | yes |
| Own contracts and payments | yes | yes | yes | yes |
| Create/update contracts | yes (own flow) | yes | yes | yes |
| Upload/download own receipts | yes | yes | yes | yes |
| List users | no | yes | yes | yes |
| Create users | no | yes (`user` only) | yes (`user`, `seller`, `collaborator`) | yes (any role) |
| View all contracts/payments/projects/lots | no | yes | yes | yes |
| Non-commission reports | no | yes | yes | yes |
| Analytics, audits, seller dashboard | no | yes | no | yes |
| Commissions rules/exceptions/credits/payout/reports | no | read rules/own credits; commission reports | no | yes |
| Delete/toggle users | no | no | non-administrator, not self | yes |
| Restore users / override score | no | no | no | yes |
| Seller client portfolio (`GET /users/:id/clients`, reassign) | no | no | yes | yes |
| Approve/reject/cancel/capital repayment contracts | no | no | yes | yes |
| Approve/reject/undo payments | no | no | yes | yes |
| Create/update/delete projects, lots, media and instructions | no | no | yes | yes |
| Branding and general settings writes | no | no | yes | yes |
| Financing bank registry (admin list/create/update/deactivate) | no | no | yes | yes |
| Job status / assignment backfill | no | no | no | yes |

The collaborator is deliberately excluded from the **Auditoría**, **Analytics**
and **Comisiones** modules. Those routes stay in the administrator or
administrator/seller groups; the frontend hides them, but the API returns `403`.

User-account rules enforced by `UserHandler`:

- An administrator may create any role. A collaborator may create `user`,
  `seller` and `collaborator` accounts but never an administrator. A seller may
  create only `user`. Unknown roles are rejected with `422`.
- A collaborator may edit the profile and email of a non-administrator, but
  cannot change a role or status, reset another user's password, or target an
  administrator. Role changes and password resets stay administrator-only.
- A collaborator may delete or toggle non-administrator users but cannot act on
  an administrator or on their own account. Deletion keeps its `409` response
  when the user has active contracts.
- A collaborator may send `seller_id` when creating a client; the seller must
  exist, be a seller and be active.

## Route reference

### Admin-only (`RequireAdmin`)

| Method | Path |
| --- | --- |
| `POST` | `/users/:user_id/restore` |
| `PATCH` | `/users/:user_id/score` |
| `GET` | `/jobs/status` |
| `POST` | `/assignments/backfill` |
| `PUT` | `/commissions/rules` |
| `GET` | `/commissions/exceptions` |
| `POST` | `/commissions/exceptions` |
| `DELETE` | `/commissions/exceptions/:id` |
| `POST` | `/commissions/credits/:id/apply` |
| `PATCH` | `/contracts/:guid/commission/pay` |
| `GET` | `/contracts/:guid/commission/payout-preview` |
| `POST` | `/historical_sales/:id/validate` |
| `POST` | `/historical_sales/:id/reject` |

### Admin or collaborator (`RequireAdminOrCollaborator`)

| Method | Path |
| --- | --- |
| `DELETE` | `/users/:user_id` |
| `PUT` | `/users/:user_id/toggle_status` |
| `GET` | `/users/clients` |
| `GET` | `/users/:user_id/clients` |
| `POST` | `/users/:user_id/clients/reassign` |
| `POST` | `/users/:user_id/identity_documents` |
| `DELETE` | `/projects/:project_id/lots/:lot_id/contracts/:contract_id` |
| `POST` | `/projects/:project_id/lots/:lot_id/contracts/:contract_id/approve` |
| `POST` | `/projects/:project_id/lots/:lot_id/contracts/:contract_id/reject` |
| `POST` | `/projects/:project_id/lots/:lot_id/contracts/:contract_id/cancel` |
| `POST` | `/projects/:project_id/lots/:lot_id/contracts/:contract_id/schedule/repair` |
| `POST` | `/projects/:project_id/lots/:lot_id/contracts/:contract_id/capital_repayment` |
| `GET` | `/contracts/:guid/assignments` |
| `POST` | `/contracts/:guid/assignments` |
| `POST` | `/contracts/:guid/reminder` |
| `PATCH` | `/contracts/:guid/conditions` |
| `POST` | `/contracts/:guid/identity_documents` |
| `POST` | `/payments/:payment_id/approve` |
| `POST` | `/payments/:payment_id/reject` |
| `POST` | `/payments/:payment_id/undo` |
| `POST` | `/projects/:project_id/lots/:lot_id/contracts/:contract_id/payments/:payment_id/approve` |
| `POST` | `/projects/:project_id/lots/:lot_id/contracts/:contract_id/payments/:payment_id/reject` |
| `POST` | `/projects` |
| `PUT` | `/projects/:project_id` |
| `DELETE` | `/projects/:project_id` |
| `POST` | `/projects/:project_id/approve` |
| `POST` | `/projects/:project_id/publish` |
| `POST` | `/projects/:project_id/unpublish` |
| `POST` | `/projects/import` |
| `GET` | `/projects/import/template` |
| `POST` | `/projects/:project_id/lots` |
| `PUT` | `/projects/:project_id/lots/:lot_id` |
| `DELETE` | `/projects/:project_id/lots/:lot_id` |
| `PUT` | `/branding` |
| `POST` | `/branding/logo` |
| `DELETE` | `/branding/logo` |
| `PUT` | `/settings` |
| `GET`/`POST` | `/banks` |
| `PATCH`/`DELETE` | `/banks/:id` |
| `GET`/`POST` | `/projects/:project_id/drawings` |
| `PATCH`/`DELETE` | `/drawings/:drawing_id` |
| `GET`/`POST` | `/projects/:project_id/photos` |
| `PATCH`/`DELETE` | `/project-photos/:photo_id` |
| `GET`/`POST` | `/projects/:project_id/lots/:lot_id/photos` |
| `PATCH`/`DELETE` | `/photos/:photo_id` |
| `GET`/`POST` | `/projects/:project_id/payment-instructions` |
| `PATCH`/`DELETE` | `/projects/:project_id/payment-instructions/:instruction_id` |

### Admin, collaborator, seller, or owner (`RequireAdminSellerOrOwner`)

| Method | Path |
| --- | --- |
| `GET` | `/users/:user_id` |
| `GET` | `/users/:user_id/contracts` |
| `GET` | `/users/:user_id/payments` |
| `GET` | `/users/:user_id/payment_history` |
| `GET` | `/users/:user_id/summary` |
| `GET` | `/users/:user_id/notifications` |
| `GET` | `/users/:user_id/promise_contract_pdf` |
| `GET` | `/users/:user_id/customer_record_pdf` |
| `GET` | `/users/:user_id/balance_pdf` |

### Admin, collaborator, or owner (`RequireAdminOrOwner`)

`PUT /users/:user_id` admits administrators and collaborators for any target and
owners for their own profile. Collaborators still cannot change a role or
status, reset a password, or edit an administrator.

### Admin, collaborator, or seller (`RequireRole("admin", "collaborator", "seller")`)

| Method | Path |
| --- | --- |
| `GET` | `/users` |
| `GET` | `/users/stats` |
| `POST` | `/users` |
| `GET` | `/sellers` |
| `GET` | `/contracts` |
| `GET` | `/contracts/stats` |
| `GET` | `/projects/:project_id/lots/:lot_id/contracts/:contract_id` |
| `GET` | `/projects/:project_id/lots/:lot_id/contracts/:contract_id/ledger` |
| `GET` | `/users/:user_id/identity_documents` |
| `GET` | `/contracts/:guid/identity_documents` |
| `GET` | `/contracts/:guid/legacy_documents/:document_id/content` |
| `GET` | `/payments` |
| `GET` | `/payments/statistics` |
| `GET` | `/payments/stats` |
| `GET` | `/payments/:payment_id` |
| `GET` | `/projects/:project_id/lots/:lot_id/contracts/:contract_id/payments` |
| `GET` | `/projects/:project_id/lots/:lot_id/contracts/:contract_id/payments/:payment_id` |
| `GET` | `/projects` |
| `GET` | `/projects/:project_id` |
| `GET` | `/projects/:project_id/lots` |
| `GET` | `/projects/:project_id/lots/:lot_id` |
| `GET` | `/reports/operations_export` |
| `GET` | `/reports/overdue_export` |
| `GET` | `/reports/income_flow_export` |
| `GET` | `/reports/user_balance_pdf` |
| `GET` | `/reports/user_promise_contract_pdf` |
| `GET` | `/reports/user_rescission_contract_pdf` |
| `GET` | `/reports/user_information_pdf` |
| `GET` | `/reports/customer_record_pdf` |

### Admin or seller (`RequireRole("admin", "seller")`)

| Method | Path |
| --- | --- |
| `GET` | `/assignments/pending` |
| `POST` | `/assignments/:id/accept` |
| `POST` | `/assignments/:id/reject` |
| `GET` | `/vendedor/referrals` |
| `GET` | `/vendedor/referrals/reservations` |
| `GET` | `/commissions/rules` |
| `GET` | `/commissions/credits` |
| `GET` | `/historical_sales` |
| `GET` | `/historical_sales/:id` |
| `POST` | `/historical_sales` |
| `PUT` | `/historical_sales/:id` |
| `POST` | `/historical_sales/import` |
| `GET` | `/historical_sales/import/template` |
| `POST` | `/historical_sales/:id/evidence` |
| `GET` | `/historical_sales/:id/evidence` |
| `GET` | `/analytics/overview` |
| `GET` | `/analytics/distribution` |
| `GET` | `/analytics/performance` |
| `GET` | `/analytics/sellers` |
| `GET` | `/reports/commissions` |
| `GET` | `/reports/commissions_export` |
| `GET` | `/dashboard/seller` |
| `GET` | `/audits` |

Collaborators receive `403` on every administrator-only group above and on the
seller workspace group; sellers keep their historical access.

#### Analytics responses

The analytics endpoints honor `project_id`, `start_date` and `end_date`
(`overview` additionally accepts `year` and `timeframe`; requests with date or
year filters bypass `analytics_cache`).

- `GET /analytics/overview` also returns `reservations_count` (contracts with a
  `reservation` payment created in the window) and `income_mix`
  (`down_payment`, `installments`, `late_interest`, `other`): collected money
  by payment type whose four values sum to `total_revenue`, with paid late
  interest (`payments.interest_amount`) reported separately and removed from
  its base type.
- `GET /analytics/distribution` also returns `projects`: one entry per project
  with `project_id`, `project_name`, `available`, `reserved`, `financed`,
  `fully_paid` and `total`, reconciling with the global counts.
- `GET /analytics/performance` honors the date window: each project entry
  carries `growth_percentage` (contracted amount of approved/closed contracts
  by `approved_at` in the window versus the same window one year back), the
  raw `current_amount` and `previous_amount` totals (so clients can weight
  aggregate rows), and `has_previous_period` (false when the previous window
  has no data, in which case the percentage is 0). `weekly_performance` was
  removed.
- `GET /payments/stats` adds `overdue.aging` (`days_30`, `days_60`,
  `days_90_plus`, each with `amount`, `previous_amount`, `installments` and
  `clients`, on the capital basis so the current buckets sum to `total_overdue`
  and the previous ones to `previous_month_total`),
  `overdue.previous_month_total` and `overdue.top_clients` (`count`, `share`)
  concentration. Bucket boundaries are shared with the overdue export.

#### Historical sales (admin and seller)

Sellers only see and edit the records they created; admins see everything.
Both `evidence` endpoints serve the seller-uploaded "respaldo" file: `GET` with
`download=1` forces an attachment, otherwise the file streams inline so the
admin can view the image in the browser. Legacy records whose `evidence_file`
is an external `http(s)` URL return `{"evidence_url": "..."}` instead of a file.

| Method | Path |
| --- | --- |
| `GET` | `/historical_sales` |
| `GET` | `/historical_sales/:id` |
| `POST` | `/historical_sales` |
| `PUT` | `/historical_sales/:id` |
| `POST` | `/historical_sales/import` |
| `GET` | `/historical_sales/import/template` |
| `POST` | `/historical_sales/:id/evidence` |
| `GET` | `/historical_sales/:id/evidence` |

Admin-only historical-sale actions: `POST /historical_sales/:id/validate` and
`POST /historical_sales/:id/reject`.

#### Report export endpoints

All four exports require `format` (`xlsx`, `csv`, or `pdf`) and return a
downloadable file: `text/csv` for CSV, `application/octet-stream` for XLSX and
PDF. Sellers are always scoped to their own operations; admins see everything.

| Path | Report | Filters |
| --- | --- | --- |
| `/reports/operations_export` | Monthly operations summary for accounting | `project_id`, `start_date`, `end_date` |
| `/reports/commissions_export` | Commissions grouped by seller (paid/pending, credits, net pending) | `start_date`, `end_date`, `seller_id` |
| `/reports/overdue_export` | Overdue payments with 1-30/31-60/61-90/90+ aging buckets (cancelled contracts excluded) | none |
| `/reports/income_flow_export` | Monthly income flow: actual vs projected collections per month/project | `project_id`, `start_date`, `end_date` |

Dates accept `AAAA-MM-DD` or RFC3339. When both dates are omitted on the
operations and income-flow exports, the period defaults to the current calendar
month; commissions keeps all periods and overdue is a current snapshot.

On `/reports/commissions_export`, admins may pass `seller_id` to limit the whole
export (commissions, credits and net pending) to one seller; an invalid value or
`0` returns `400` with `{"error": "seller_id inválido"}`. Non-admin users ignore
`seller_id` and always export their own operations.

#### Commissions list (`GET /reports/commissions`)

Returns one page of commissions and one page of seller credits. Pages hold at
most 20 rows: `per_page` and `credits_per_page` default to 20 and values above 20
are capped at 20. `page` and `credits_page` below 1 are treated as 1, and a page
past the end returns an empty list with correct pagination metadata.

| Query parameter | Meaning |
| --- | --- |
| `start_date`, `end_date` | Commission period (`AAAA-MM-DD`) |
| `seller_id` | Admin only: commissions of this seller id. Rows without a seller id are excluded when set. Credits are filtered by the same id. Invalid values or `0` return `400`. For non-admin users the parameter is ignored: the server always filters by the authenticated user's id, so sellers never receive other sellers' rows or credits. |
| `search` | Case-insensitive substring on `client_name`, `project`, `lot`, `seller` and the contract id with or without `#` (`#43` and `43` both find contract 43); it also matches `historical_sale_id`. Blank or whitespace-only values do not filter. It only narrows `commissions` and `pagination.total` / `total_pages`. |
| `page`, `per_page` | Commission page and page size (max 20) |
| `credits_page`, `credits_per_page` | Credit page and page size (max 20) |

Response keys:

| Key | Content |
| --- | --- |
| `commissions` | The requested page of commission rows, after `search`. Rows include `contract_status` (the source contract lifecycle status); cancelled contracts stay in the report so a commission that was already paid remains visible, and the export marks those rows as `contrato cancelado` |
| `pagination` | `page`, `per_page`, `total`, `total_pages` for the searched commissions, plus `period_total`: the commissions of the period before applying `search` |
| `totals` | `commission`, `amount`, `paid`, `pending`, `paid_count`, `average_rate` (`commission / amount * 100`, `0` when amount is 0), `net_pending` over the full filtered period, not the page and not affected by `search` |
| `sellers` | `id` and `name` of every seller with commissions in the period, sorted by name, built before the `seller_id` and `search` filters |
| `credits` | The requested page of seller commission credits |
| `credits_pagination` | `page`, `per_page`, `total`, `total_pages` for the credits |
| `pending_credits` | Pending total over all credits (not only the page); not affected by `search` |
| `seller_balance` | Global remaining seller credit (`amount - applied_amount`) for the selected seller, or all sellers when no seller is selected |
| `net_pending` | Same value as `totals.net_pending`, kept for compatibility and deprecated; not affected by `search` |

Each credit includes `applied_amount`, `remaining_amount`, `source`,
`applications_total`, and up to 20 active `applications`. Application
destinations use `applied_contract_id` and `applied_contract_guid`; the credit's
own `contract_id` / `contract_guid` continue to identify its origin contract.
The JSON report and CSV/PDF exports both count pending credits by their
remaining amount.

Commission rows expose `credit_applied`: the amount of that commission that was
settled with the seller's credits (cash paid = `commission - credit_applied`).
The export marks those rows as "Reajuste por crédito: L X (efectivo L Y)"; rows
without credit applications render exactly as before.

#### Seller commission payout

`PATCH /contracts/:guid/commission/pay` is admin-only. The API always consumes
the assigned seller's pending credits FIFO in the payout transaction and
responds with:

```json
{
  "payout": {
    "commission": 8000,
    "applied_total": 6000,
    "net_cash": 2000,
    "remaining_credit": 4000,
    "applications": [
      {
        "id": 41,
        "credit_id": 12,
        "applied_contract_id": 88,
        "applied_contract_guid": "contract-guid",
        "amount": 6000,
        "created_at": "..."
      }
    ]
  }
}
```

`GET /contracts/:guid/commission/payout-preview` is also admin-only and
read-only. It returns `commission`, `available_credit`, `applicable`,
`net_cash`, and `remaining_credit`. Duplicate payouts return `422`, and the
legacy manual apply endpoint returns `422` for a credit with a remaining
balance.

The totals are computed in Go after the full set is built, so the request still
loads every contract in the period; only the response size shrinks. `search`
keeps the dashboard KPIs stable while the seller narrows the visible rows.

**Migración de endpoints eliminados**

| Antes | Ahora |
| --- | --- |
| `/analytics/export?format=x` | `/reports/operations_export?format=x` |
| `/reports/commissions_csv` | `/reports/commissions_export?format=csv` |
| `/reports/total_revenue_csv` | `/reports/income_flow_export?format=csv` |
| `/reports/overdue_payments_csv` | `/reports/overdue_export?format=csv` |

`format` is required on every replacement endpoint.

The legacy paths above are no longer registered; clients still calling them
must migrate to the `*_export` equivalents.

### Any authenticated user

| Method | Path | Guard |
| --- | --- | --- |
| `PUT` | `/users/:user_id` | admin or owner |
| `PATCH` | `/users/:user_id/change_password` | authenticated |
| `POST` | `/users/:user_id/resend_confirmation` | authenticated |
| `PATCH` | `/users/:user_id/update_locale` | authenticated |
| `POST` | `/users/:user_id/picture` | authenticated |
| `POST` | `/projects/:project_id/lots/:lot_id/contracts` | authenticated |
| `PATCH` | `/projects/:project_id/lots/:lot_id/contracts/:contract_id` | authenticated |
| `POST` | `/payments/:payment_id/upload_receipt` | authenticated |
| `POST` | `/projects/:project_id/lots/:lot_id/contracts/:contract_id/payments/:payment_id/upload_receipt` | authenticated |
| `GET` | `/payments/:payment_id/download_receipt` | authenticated |
| `GET` | `/identity_documents/:id/content` | admin or seller in scope |
| `GET` | `/identity_documents/:id/preview` | admin or seller in scope |
| `GET` | `/notifications` | authenticated |
| `POST` | `/notifications/mark_all_as_read` | authenticated |
| `POST` | `/notifications/:notification_id/mark_as_read` | authenticated |
| `GET` | `/notifications/:notification_id` | authenticated |
| `DELETE` | `/notifications/:notification_id` | authenticated |

#### Receipt upload and seller collections

`POST /payments/:payment_id/upload_receipt` accepts the receipt plus the
seller's optional collection details: `amount` (declared received amount,
partial allowed), `method` (`transfer`), `payment_date` (`YYYY-MM-DD`),
`reference` (alias of `authorization_number`) and `note`. It also requires
exactly one bank reference: `bank_id` for a registry bank or `bank_name`
(1–120 characters) when the payer's bank is not in the registry. Sending both,
neither, or an unknown `bank_id` answers `400` with
`code: RECEIPT_BANK_REQUIRED` or `code: RECEIPT_BANK_INVALID`; the same rule
applies to the authenticated contract upload and the public reservation
voucher. The payment moves to `submitted`; the balance only changes when an
admin approves it, using the declared amount as the default when the approval
does not send one. Payment responses expose `bank_id` and `bank_name`, and
`GET /payments` accepts a `bank_id` filter.

#### Referral reservations

`GET /vendedor/referrals/reservations` returns the seller's attributed
reservations. With `all=true` it returns the seller's latest reservations from
every origin, each with its `origin` (`referral`, `direct`, `historical`); the
unified seller home uses this mode for its recent-reservations list.

### Identity documents (DNI and RTN)

A person has at most two identity documents, one per kind (`dni`, `rtn`), and
they live at the person level: every contract of that applicant shows the same
two. Uploading a document replaces the previous one of that kind and deletes
the replaced file; there is no version history.

| Behaviour | Rule |
| --- | --- |
| Who reads them | `admin`, and a `seller` only for contracts it created or that are assigned to it and `accepted` |
| Who never reads them | the contract owner, even for its own documents |
| Upload | replaces the document of that kind |
| Contract creation | fills the empty slots and never replaces a document already on file; the response reports the kept kinds in `already_present` |
| Requirement | enforced only when `IDENTITY_DOCUMENTS_REQUIRED=true`; a missing document answers `422` with `code: IDENTITY_DOCUMENTS_REQUIRED` and a `missing` array |
| Storage | under `STORAGE_PATH/identity_documents/`, with no static route; the files are only reachable through the authorized `content` and `preview` endpoints |
| Formats | `application/pdf`, `image/jpeg`, `image/jpg`, `image/png`, `image/webp`, `image/heic`, `image/heif`, up to 10 MB |
| Preview | a WebP downscaled copy served inline; PDF, HEIC and HEIF have no preview and fall back to the original inline |

Migrated legacy attachments (`contracts.document_paths`) are exposed as
read-only entries of the contract under `legacy` in
`GET /contracts/:guid/identity_documents`. They have no kind and are not
promoted to a person-level document.

## Request and response conventions

- JSON field names are `snake_case`.
- Responses usually wrap the resource:
  - `{ "contract": { ... } }`
  - `{ "projects": [...], "pagination": { ... } }`
  - `{ "message": "..." }`
- Admin project responses include `photos`, an ordered preview of up to ten
  gallery photos (`id`, `position`, `url`, optional `thumb_url`, optional
  `alt`), plus `cover_photo_url` matching the first preview photo.
- Uploaded raster images (gallery photos, raster plans, profile pictures,
  branding logos, image receipts) are re-encoded as lossy WebP and downscaled
  server-side; gallery thumbnails are generated by the server. SVG and PDF
  uploads are stored unchanged. Transcoding applies to new uploads only;
  `file_type` is `webp` for transcoded raster plans and `size_bytes` reflects
  the stored WebP size.
- Errors use `{ "error": "<message>" }`. Many messages are Spanish because the
  frontend is Spanish.
- List endpoints accept `page`, `per_page`, and often `search_term`, `status`,
  `sort`, `start_date`, `end_date`, and resource-specific filters.
- Pagination shapes vary slightly by handler. Contract and lot lists return
  `page`, `per_page`, `total`, `total_pages`; some lists only return `total`.
- `sort` format is `field-direction`, e.g. `created_at-desc`.
- Date filters use `YYYY-MM-DD` unless the handler documents otherwise.
- Calendar-date columns (`payments.due_date`, `payments.payment_date`,
  `contracts.max_payment_date`, `next_payment_date`,
  `commission_accrual_date`) are exposed as `YYYY-MM-DD` strings, never as
  midnight instants. A browser in any time zone renders the stored calendar
  date instead of shifting it to the previous day.
- "Overdue" is a calendar comparison in the deployment time zone
  (`general_settings.timezone`): a payment due today is not overdue today.
- Payment windows (`reservation_due_days`, `down_payment_due_days`,
  `down_payment_due_days_with_reservation`) and report periods are counted in
  the deployment time zone, so an evening reservation stays on the same
  business day even when the server process runs in UTC.
- JSON request bodies are capped globally at `MAX_JSON_BODY_BYTES` (default
  2 MiB). Endpoints that read the body directly answer `413` with a Spanish
  error; endpoints using Gin binding surface the cap as a `400` binding error.
  Multipart uploads are exempt from this cap and enforce their own
  per-endpoint body and per-file limits.
- Connection deadlines are per route: 15s read for ordinary requests
  (2 minutes for multipart bodies), and a write deadline of 30s for JSON
  responses versus 10 minutes for report exports, PDFs, downloads and the
  static upload roots. A request that exceeds its write deadline is cut off
  rather than holding the connection.
- Public routes are rate-limited per client, fixed window: the whole
  `/api/v1/public` group and `/r/:guid` allow 60 requests/minute, guest
  reservation creation and reservation access resend allow 5/hour, and public
  receipt upload allows 10/minute. Responses carry
  `X-RateLimit-Limit/-Remaining/-Reset` and `Retry-After` on `429`. The limiter
  is process-local. Its key is resolved only from forwarding headers when the
  TCP peer is listed in `TRUSTED_PROXIES`: a trusted peer's `X-Real-IP` (the
  header Railway's edge overwrites and recommends) wins, then gin's
  `X-Forwarded-For` resolution, then the peer. With the variable unset the
  peer is authoritative, so clients cannot spoof the key; behind a proxy this
  means shared buckets unless the proxy range is configured.
- Contract creation uses `multipart/form-data` with a JSON `contract` field,
  optional JSON `user` field, the applicant's `identity_document` (DNI) and
  `rtn_document` files, and optional `documents[N]` attachments. The two typed
  fields are person-level documents; the `documents[N]` fields stay free-form
  contract attachments.
- CSV/PDF endpoints set `Content-Disposition: attachment` and stream the file.

## Swagger

Annotations are declared on handler methods. Regenerate with:

```bash
make swagger
```

Output is written to `docs/` (`docs.go`, `swagger.json`, `swagger.yaml`).
`docs/` is the only canonical location; do not add duplicate specs elsewhere.

## Known gaps and caveats

- `POST /projects/:project_id/approve` is a placeholder and does not change
  project state.
- `GET /reports/user_information_pdf` currently reuses the user balance PDF.
- `GET /health` is exposed under `/api/v1` only.
- Rate limiting covers the public groups only (`/api/v1/public`, `/r/:guid`,
  with tighter windows for guest reservation creation, public receipt upload
  and resend-access). Authenticated routes and login have no limiter yet.
- Role checks are route-level; ownership checks for payments and contracts are
  performed inside handlers/services rather than uniformly in middleware.
