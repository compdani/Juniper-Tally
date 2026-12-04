# cmd/lineledger

This is the runnable Go entry point for the PocketBase-based LineLedger backend
(migration plan work item 10). It embeds PocketBase v0.42.3, registers the native
CLI and explicit Go migration command, exposes application health probes, and
serves a built Vue SPA when one exists.

The binary registers the application’s identity migrations and native auth
hooks at startup. It can serve PocketBase’s native APIs and Dashboard before
the Vue build is available.

## Build and run

Build the Vue shell with the Node version in `web/.nvmrc`:

```sh
cd web
npm ci
npm run build
cd ..
```

```sh
go build -o /tmp/lineledger ./cmd/lineledger
/tmp/lineledger serve --http=127.0.0.1:8090 --dir=./pb_data
```

Build with a version stamped into liveness/readiness responses:

```sh
go build -ldflags "-X main.buildVersion=0.1.0" -o /tmp/lineledger ./cmd/lineledger
```

Useful commands:

```sh
/tmp/lineledger --help
/tmp/lineledger migrate up --dir=./pb_data
/tmp/lineledger ops bootstrap --dry-run --dir=./pb_data
/tmp/lineledger ops bootstrap --dir=./pb_data
/tmp/lineledger migrate create add_companies --dir=./pb_data
/tmp/lineledger superuser upsert operator@example.test 'change-me'
```

PocketBase writes `data.db`, auxiliary databases, logs, uploads, and backups
under `--dir`. The default is `pb_data` beside the executable; the repository
ignores `/pb_data/`.

The default build disables debug logging. Production bootstrap rejects debug mode
and requires settings encryption. See the [operator runbook](../../deploy/pocketbase/README.md).

## Current routes

| Route | Purpose | State |
|---|---|---|
| `GET /api/lineledger/health/live` | Process liveness. | `200` |
| `GET /api/lineledger/health/ready` | Fail-closed readiness. | `200` when database, schema and data version pass, otherwise `503` |
| `/api/lineledger/companies/{slug}/journal-entries` | Manual journal queries and commands. | Staff with live Accounting section access. |
| `/api/lineledger/companies/{slug}/accounts` | Paginated chart of accounts, creation, and full edits. | Staff with live Accounting section access. |
| `GET /api/lineledger/companies/{slug}/ledger/trial-balance` | Cumulative posted balances as of a date. | Staff with live Reports section access. |
| `GET /api/lineledger/companies/{slug}/reports/trial-balance` | Fiscal trial balance as of a date. | Staff with live Reports section access. |
| `GET /api/health` | PocketBase native health. | `200` |
| `/api/collections`, `/api/files`, ... | PocketBase native APIs. | Available with native auth rules |
| `/_/` | PocketBase operator Dashboard. | Available |
| `GET /{path...}` | SPA shell when `--webDir` has a build. | Not registered when no build exists |

Run without web assets:

```sh
/tmp/lineledger serve --webDir= --dir=./pb_data
```

When `--webDir` points to an existing directory, the SPA handler requires a root
`index.html`. A missing directory is treated as "frontend not built yet" and
static serving stays off. Missing assets, `/api/*`, and `/_/*` are never routed
to the SPA shell; see `internal/web/README.md`.

## Explicit migrations and automigration

`migratecmd.Register` is configured with:

```go
migratecmd.Config{
	Dir:          "migrations",
	TemplateLang: migratecmd.TemplateLangGo,
	Automigrate:  false,
}
```

`Automigrate: false` is unconditional: PocketBase will never generate migration
files from collection changes. Schema changes are explicit reviewed files.
`migrate up` applies PocketBase's system migrations plus every application
migration compiled into the binary.

### Application schema and readiness

Importing the root `migrations` package registers a single application baseline
for the first PocketBase release. It installs the collection snapshot and
standalone SQLite objects, seeds site settings, and generates an OAuth signing
key for the installation. Apply it to an empty PocketBase data directory.
The baseline cannot be rolled back with `migrate down`. Restore a backup to
recover a populated installation.

Readiness checks the data database, the compiled application migration history,
and the version marker in `site_settings`. Add future schema changes as new Go
migrations ordered after the baseline. If the data contract changes, update the
marker in the new migration and change the version required by the executable.
Keep optional integrations out of this probe.

## Native auth

The executable registers the staff password + email OTP flow, both OTP-only
portal collections, and application token policy with `auth.Register(app)`.
Staff registration starts closed. PocketBase serves the native auth routes.

Bind authorization to business routes as those routes are added. Keep the
health endpoints anonymous and validate live tenant membership inside each
business command before looking up or mutating records.

The SPA catch-all never substitutes for API authorization: `/api/*` always gets
the API behavior, never `index.html`.

## Tests

```sh
gofmt -l cmd/lineledger internal/web
go test ./cmd/lineledger ./internal/web -count=1
go vet ./cmd/lineledger ./internal/web
go build ./cmd/lineledger
```

`cmd/lineledger` tests cover the static-asset directory seam. `internal/web`
tests cover health behaviour, the strict SPA policy with synthetic `fs.FS`, and
route coexistence with PocketBase's reserved APIs using a disposable test app.
