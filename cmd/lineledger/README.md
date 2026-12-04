# cmd/lineledger

This Go entry point runs the Juniper Tally PocketBase candidate. It serves the
Vue workspace alongside PocketBase's native APIs, app routes, scheduler, and
durable workers. See the [migration status](../../docs/pocketbase-parity-checklist.md)
and [production deployment guide](../../deploy/pocketbase/README.md).

## Local setup

Use the Go version in [go.mod](../../go.mod) and the Node version in
[web/.nvmrc](../../web/.nvmrc). Install Poppler if you need bank statement PDF
import. From the repository root, with an empty or previously initialized
PocketBase data directory:

```sh
(cd web && npm ci && npm run build)
go build -o ./lineledger ./cmd/lineledger
./lineledger migrate up --dir=./pb_data
./lineledger ops bootstrap --app-url=http://127.0.0.1:8090 --dir=./pb_data
./lineledger serve --http=127.0.0.1:8090 --dir=./pb_data --webDir=web/dist
```

Open <http://127.0.0.1:8090/>. From another terminal, check the same instance:

```sh
curl -fsS http://127.0.0.1:8090/api/lineledger/health/ready
curl -fsS http://127.0.0.1:8090/api/v1/openapi.json
```

The no-mail setup is sufficient for building and checking the app. To sign in
as staff, start a local SMTP capture server (for example Mailpit, with SMTP on
`127.0.0.1:1025`), stop the app, and update the same data directory:

```sh
./lineledger ops bootstrap --dir=./pb_data \
  --app-url=http://127.0.0.1:8090 --sender-address=no-reply@example.test \
  --smtp-host=127.0.0.1 --smtp-port=1025
./lineledger admin:provision --dir=./pb_data \
  --name="Local Administrator" --email=admin@example.test < /path/to/protected-password-file
```

Use a protected file with a strong password on its first line. Alternatively,
`admin:provision` accepts `LINELEDGER_ADMIN_PASSWORD` from a secret manager.
This command bootstraps the initial staff site administrator once. PocketBase's
operator account at `/_/` is separate. For a fresh local installation, use its
one-time installer privately from the local server console.

Restart `serve`, sign in with the provisioned email and password, and read the
email code in the capture inbox. Accept the legal documents and use
`/welcome` for the first company or `/companies/new` to add another company.
To test only the backend, pass `--webDir` with a path that does not exist.

PocketBase stores its database, uploads, logs, and local backups under
`--dir`. The default is `pb_data` next to the binary. Keep the flag explicit
across commands. The local binary uses the supplied `web/dist` directory.
The [PocketBase image](../../deploy/pocketbase/Dockerfile) embeds the built
SPA, so its `serve` command omits `--webDir`. An empty `--webDir` also selects
the embedded assets in a source build, where the checked-in asset is a
placeholder.

## Core routes

These are the entry points to check a running instance. Every app route, with
its Laravel counterpart, is listed in the
[parity manifest](../../migration/parity-manifest.yaml).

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
| `GET /{path...}` | SPA shell from the embedded assets or the specified build directory. | Disabled by an explicit nonexistent asset directory. |

An existing asset directory must contain its root `index.html`. Missing static
assets, `/api/*`, and `/_/*` stay outside the SPA fallback. See the
[HTTP package notes](../../internal/web/README.md).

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
