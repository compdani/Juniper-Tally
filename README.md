# Juniper Tally

Juniper Tally is an independently maintained, US-English double-entry accounting
app built with Go, PocketBase/SQLite, and Vue. One Go process serves the web
app and API and runs scheduled work and background jobs. Each organization has
its own books, chart of accounts, and team.

Current version: **0.1.0**. See the [changelog](CHANGELOG.md).

The [release checklist](docs/release-checklist.md) covers staging verification,
production acceptance, and the first-company cutover.

## Install and set up

Follow the standard PocketBase deployment process using the Juniper Tally
binary or container, which includes the app's schema and Dashboard extension.
Start with a persistent data directory and create the first PocketBase
superuser using the private installer link printed on first boot.
[PocketBase production guide](https://pocketbase.io/docs/going-to-production/)

In the PocketBase Dashboard at `/_/`, open **Settings → Extensions → Juniper
Tally**. Set the public URL and SMTP, save, and use **Send a test sign-in code
email** to confirm delivery. Use **Create the first site admin** to create
the separate Juniper Tally staff account. Sign in at the app root with that
account and its emailed code.

For HTTPS, settings encryption, production mode, and the full first-run
sequence, follow the [deployment guide](deploy/pocketbase/README.md).

### Run from source

Use the versions in [go.mod](go.mod) and [web/.nvmrc](web/.nvmrc). From the
repository root:

```sh
(cd web && npm ci && npm run build)
go build -o ./lineledger ./cmd/lineledger
./lineledger serve --http=127.0.0.1:8090 --dir=./pb_data --webDir=web/dist
```

Open <http://127.0.0.1:8090/>. Use that same origin as the public URL in the
Dashboard. For staff sign-in, use a local SMTP capture server. See the
[local setup guide](cmd/lineledger/README.md#local-setup). Bank statement PDF
import requires Poppler's `pdftotext`, which is included in the container image.

### Run in Docker

The PocketBase Dockerfile embeds the Vue build. From the repository root,
start the reference Compose service, which binds to loopback and uses a named
volume:

```sh
docker compose -f deploy/pocketbase/compose.yaml up -d --build
docker compose -f deploy/pocketbase/compose.yaml logs app
```

Open the first-superuser installer link privately, then follow the Dashboard
steps above. Use an SMTP server the container can reach.

## Deploy on Railway

Deploy one service with a persistent volume and use the image's default start
command. The [Railway deployment guide](deploy/pocketbase/README.md#railway-single-container-deployment)
lists the service settings and explains when to enable production mode on a
fresh volume.

## Repository layout

| Path | Holds |
| --- | --- |
| `cmd/lineledger` | The server binary: `serve`, `migrate`, `ops` and admin commands |
| `internal/` | Go packages: ledger, access, auth, REST API, MCP, jobs, reporting, web handlers |
| `migrations/` | PocketBase schema migrations |
| `api/` | The OpenAPI contract embedded by the REST API |
| `web/` | The Vue app, built into `web/dist` and served by the binary |
| `deploy/pocketbase/` | Container image, entry point and compose file |
| `docs/` | Operator runbooks, API and MCP guides, QuickBooks import, release checklist, and upstream backports |
| `testdata/` | Shared regression fixtures for accounting and QuickBooks imports |

## Project guides

- [Development and tests](cmd/lineledger/README.md)
- [Operator runbooks](docs/operator-runbooks.md)
- [QuickBooks opening balances and full-history import](docs/quickbooks-import.md)
- [REST API](docs/api-v1.md#api-keys-on-pocketbase) and [MCP setup](docs/pocketbase-mcp.md)
- [Release checklist](docs/release-checklist.md) and [changelog](CHANGELOG.md)
- [Upstream backports](docs/upstream-backports.md): what came from newer LineLedger releases and what is left
- [Contributing](CONTRIBUTING.md), [Code of Conduct](CODE_OF_CONDUCT.md), and [Security policy](SECURITY.md)

## Forking and attribution

You are free to fork and modify Juniper Tally under the
[GNU Affero General Public License v3](LICENSE). Maintainer time is limited to
issues that affect the maintainer's business operations, and pull requests
carry no guarantee of review or merge. [Contribution policy](CONTRIBUTING.md)

Juniper Tally is a personal fork of LineLedger.
[Attribution and corresponding source](NOTICE.md)
