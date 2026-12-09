# Development Guide

## Prerequisites

| Tool | Purpose | Required |
| --- | --- | --- |
| Go 1.27.4+ | Build and test | yes |
| PostgreSQL | Database | yes |
| `golang-migrate` | Apply migrations | yes for local DB work |
| `psql` | Seeds and DB inspection | yes for reset/seed targets |
| `air` | Hot reload (`make dev`) | optional |
| `swag` | Regenerate Swagger | when routes/annotations change |
| `golangci-lint` | Lint | recommended |
| Docker | Container builds | optional |

The Makefile installs Go tools into `$(go env GOPATH)/bin` and adds that
directory to `PATH` for its recipes. `make dev`, `make swagger`, `make
migrate-*`, `make lint`, and `make security` install their tool on demand when
it is missing. To install all tools up front:

```bash
make tools
```

If multiple Go versions are installed, select one explicitly:

```bash
make GO=/usr/local/go/bin/go build
```

## First-time setup

```bash
cp .env.example .env
# Edit DATABASE_URL and JWT_SECRET for your machine
make deps
make migrate-up
make seed            # optional sample data
make dev
```

The API reads `.env` automatically through `godotenv/autoload`. `.production.env`
is **not** loaded by the application; production values must come from the
platform environment or `.env`.

Default local port is `8080` from `internal/config/config.go`, but the sample
`.env.example` sets `PORT=8081`. Use whichever your `.env` specifies.

Useful URLs:

- Health: `http://localhost:8081/api/v1/health`
- Swagger UI: `http://localhost:8081/swagger/index.html`
- Uploaded files: `http://localhost:8081/uploads/...`

## Capturing logs to a file

Dev logs go to stdout, so a busy terminal truncates and scrolls away the lines
you need. In local runs, `LOG_FILE` writes a second copy of every structured
record (it is ignored when `ENVIRONMENT=production`, where records only go to
stdout for the platform collector):

```bash
LOG_FILE=trace.log make dev    # or make run, or go run ./cmd/api
grep '"level":"ERROR"' trace.log
```

Records keep their JSON (or `LOG_FORMAT=text`) shape in the file, so `SQL Error`,
`Slow SQL`, and `Incoming request` lines stay greppable with their full `sql`,
`error`, `route`, and `status` fields. The file is created owner-read/write only
(`0600`), is git-ignored, and is appended to across hot reloads; delete it to start
clean.

## Environment variables

Source: `internal/config/config.go`.

| Variable | Default | Notes |
| --- | --- | --- |
| `PORT` | `8080` | HTTP listen port |
| `ENVIRONMENT` | `development` | `production` enables Gin release mode and JSON logs |
| `LOG_FORMAT` | JSON | `text` switches to human-readable logs (local use) |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, or `error`. Routine SQL and per-run job completions log at `debug`; set `debug` to see them |
| `LOG_FILE` | unset | Local runs only: path that receives a copy of every record in addition to stdout, e.g. `LOG_FILE=trace.log make dev`. Ignored when `ENVIRONMENT=production` (a single warning is logged). Created if missing, appended across restarts; an unusable path warns on stderr and keeps stdout logging |
| `DATABASE_URL` | — | **Required** PostgreSQL URL |
| `JWT_SECRET` | dev fallback | Required in production |
| `JWT_EXPIRATION_HOURS` | `24` | JWT lifetime |
| `STORAGE_PATH` | `./storage` | Local upload root |
| `IDENTITY_DOCUMENTS_REQUIRED` | `false` | When `true`, a contract cannot be created unless its applicant has a DNI and an RTN on file. Keep it `false` until both frontends send the new fields |
| `MAX_JSON_BODY_BYTES` | `2097152` | Max JSON request body in bytes (multipart uploads exempt) |
| `WORKER_COUNT` | `5` | Background worker consumers |
| `JOB_TIMEOUT` | `15m` | Deadline for each background job; a job still running at the deadline is cancelled via its context and counted as failed |
| `ASYNC_QUEUE_SIZE` | `200` | Pending fire-and-forget jobs; when full, new jobs are dropped with a log warning instead of spawning goroutines |
| `TRUSTED_PROXIES` | empty | Comma-separated proxy CIDRs/addresses in front of the API. For a request from one of them the rate limiter prefers `X-Real-IP` (then `X-Forwarded-For`) as the client identity; unset means forwarding headers are ignored and the TCP peer is the key. Railway: use `0.0.0.0/0,::/0` when the service is only reachable through its public edge |
| `ALLOWED_ORIGINS` | `*` | Comma-separated CORS origins |
| `APP_URL` | `https://fintera.securexapp.com` | Used in internal/admin email links |
| `PORTAL_URL` | `https://portal.fintera.app` | Customer portal origin for email deep links (`/reserva/:guid/seguimiento`, `/mis-reservas`) |
| `RESEND_API_KEY` | empty | Email is disabled without it |
| `FROM_EMAIL` | `noreply@fintera.app` | Sender address (must be verified in Resend; use `onboarding@resend.dev` for testing) |
| `ENABLE_EMAIL_NOTIFICATIONS` | `false` | Global email switch |
| `EMAIL_OVERRIDE_TO` | empty | Redirects every outbound email to this test inbox. Use `delivered@resend.dev` (or `delivered+staging@resend.dev`) locally/staging. **Leave empty in production.** |
| `ROLLBAR_TOKEN` | empty | Error tracking disabled when empty |
| `ROLLBAR_ENVIRONMENT` | `ENVIRONMENT` | Rollbar environment label; independent from the app environment |
| `ROLLBAR_CODE_VERSION` | empty | Rollbar metadata |
| `ROLLBAR_SERVER_ROOT` | `github.com/sjperalta/fintera-api` | Rollbar metadata |
| `DEFAULT_EMAIL` | empty | Development Swagger default login |
| `DEFAULT_PASSWORD` | empty | Development Swagger default password |

Never commit real values for `JWT_SECRET`, `RESEND_API_KEY`, `ROLLBAR_TOKEN`, or
database credentials.

For step-by-step Resend setup (local test inbox, staging and production), see
[email.md](email.md).

## Make targets

| Command | Description |
| --- | --- |
| `make deps` | `go mod download` + `go mod tidy` |
| `make tools` | Install `air`, `swag`, `migrate`, `golangci-lint` (`gosec` comes from the `go.mod` tool directive) |
| `make build` | Build `bin/api` |
| `make run` | Build and run `bin/api` |
| `make dev` | Hot reload with `air` (add `LOG_FILE=path` for a file copy) |
| `make test` | `go test -v ./...` |
| `make test-cover` | Coverage profile + HTML report |
| `make fmt` | `go fmt ./...` |
| `make lint` | `golangci-lint run` |
| `make security` | `go tool gosec ./...` (version pinned in `go.mod`/`go.sum`) |
| `make migrate-up` | Apply all migrations |
| `make migrate-down` | Roll back one migration |
| `make migrate-create` | Prompt for a name and create a migration pair |
| `make seed` | Run all SQL files in `internal/database/seeds/` |
| `make drop-db-seed-migrate` | Recreate `fintera_api_development`, migrate, seed |
| `make drop-db-seed-migrate-force` | Same, terminating active connections first |
| `make swagger` | Regenerate Swagger into `docs/` |
| `make docker-build` | Build the Docker image |
| `make docker-run` | Run the Docker image with `.env` |

The DB reset targets assume the database name `fintera_api_development`.

## Database workflow

### Add a migration

```bash
make migrate-create
# enter a descriptive name, then edit the generated up/down SQL files
make migrate-up
```

Migration files follow `NNNNNN_name.up.sql` / `.down.sql`. Applied migrations
are immutable; always add a new numbered pair.

### Seeds

`make seed` runs every `*.sql` file in `internal/database/seeds/` in sorted
order through `psql -v ON_ERROR_STOP=1` (a failing statement aborts the
target). Files use numeric prefixes (`01_seeds.sql`,
`02_overdue_contract_seed.sql`) so dependent seeds run after the base seed.
The Docker image also runs seeds on container start.

### Demo data flags

The `seed` target passes two psql flags to every seed file, both defaulting to
`0`:

- `SEED_DEMO_DATA=1` enables the demo inserts in `01_seeds.sql` (demo sellers,
  clients, projects, lots, contracts, payment instructions, notifications) and
  `02_overdue_contract_seed.sql`. The admin bootstrap account
  (`admin@example.com`, password `password123` — change it before go-live) is
  always inserted because a fresh database needs a login.
- `PURGE_DEMO_DATA=1` runs `99_purge_demo_data.sql`, which deletes the known
  demo records (seed users, projects, lots, contracts and their children) in
  FK-safe order while keeping every admin user. It is scoped to the seed
  identifiers, so real data entered afterwards survives, and idempotent.

Production keeps both flags unset: container restarts never re-create demo
data, and go-live cleanup is explicit:

```bash
# Local development with sample data
SEED_DEMO_DATA=1 make seed

# Go-live cleanup (run pg_dump first!)
PURGE_DEMO_DATA=1 make seed
```

Local migration state is tracked by golang-migrate in the database.

## Background jobs

Jobs are registered in `cmd/api/main.go` (`scheduleJobs`). They run in-process
on every API instance. Do not add long-running jobs without considering:

- restarts (jobs are not persisted),
- multiple replicas (each instance runs its own schedule),
- idempotency (jobs such as reminders track `*_reminder_sent_at`).

## Swagger

Annotations live on handler methods. After changing routes or request/response
shapes:

```bash
make swagger
```

Commit the regenerated `docs/docs.go`, `docs/swagger.json`, and
`docs/swagger.yaml`. `docs/` is the only canonical Swagger location.

## Common issues

- **`DATABASE_URL is required`** — `.env` is missing or not in the working
  directory.
- **`air: No such file or directory` or tools installed but not found** —
  `$(go env GOPATH)/bin` is not on `PATH`. The Makefile adds it automatically
  for make recipes; for direct shell use, add
  `export PATH="$(go env GOPATH)/bin:$PATH"` to your shell profile.
- **Wrong Go version / `go version` shows an older release** — another Go
  install may be earlier on `PATH` (for example Homebrew vs `/usr/local/go`).
  Put the intended Go first, e.g. `export PATH=/usr/local/go/bin:$PATH`, or
  run `make GO=/usr/local/go/bin/go <target>`.
- **Migration fails** — check PostgreSQL is running and the user can create
  tables; `make drop-db-seed-migrate-force` helps with stale connections.
- **PDF generation fails** — report PDFs are rendered natively with `gofpdf`;
  treat failures as application bugs, not missing system packages.
- **Email silently skipped** — `ENABLE_EMAIL_NOTIFICATIONS=false` or
  `RESEND_API_KEY` / `FROM_EMAIL` missing.
- **Port already in use** — change `PORT` in `.env`.
- **Uploads disappear** — local storage is not persistent by default.
