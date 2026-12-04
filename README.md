# Juniper Tally

Juniper Tally is an independently maintained, US-English double-entry accounting
app built with Go, PocketBase/SQLite, and Vue. One Go process serves the web
app and API and runs scheduled work and background jobs. Each organization has
its own books, chart of accounts, and team.

The PocketBase migration candidate runs locally. The
[release checklist](docs/pocketbase-parity-checklist.md) tracks staging
verification, production acceptance, and the first-company cutover.

## Run from source

Use the versions in [go.mod](go.mod) and [web/.nvmrc](web/.nvmrc). From the
repository root, build the app and initialize a fresh local data directory.

```sh
(cd web && npm ci && npm run build)
go build -o ./lineledger ./cmd/lineledger
./lineledger migrate up --dir=./pb_data
./lineledger ops bootstrap --app-url=http://127.0.0.1:8090 --dir=./pb_data
./lineledger serve --http=127.0.0.1:8090 --dir=./pb_data --webDir=web/dist
```

Open <http://127.0.0.1:8090/>. For staff sign-in, connect a local SMTP capture
server and create the first staff administrator using the
[local setup guide](cmd/lineledger/README.md#local-setup). Bank statement PDF
import requires Poppler's `pdftotext`, which is included in the container image.

## Run in Docker

The PocketBase Dockerfile embeds the Vue build. Build it from the repository
root and run it locally with a named volume.

```sh
docker build -f deploy/pocketbase/Dockerfile -t juniper-tally:local .
docker run --rm -p 127.0.0.1:8090:8090 \
  --mount type=volume,source=juniper-tally-data,target=/pb/pb_data \
  juniper-tally:local
```

For staging, follow the [deployment guide](deploy/pocketbase/README.md) for
SMTP, settings encryption, operator setup, and backups. On Railway, use
[one Docker service](deploy/pocketbase/README.md#railway-single-container-deployment)
and attach the persistent volume at `/pb/pb_data` in the Railway service
settings. The image supplies the start command. Railway handles HTTPS and
PocketBase serves the app.

## Project guides

- [Development and tests](cmd/lineledger/README.md)
- [Operator runbooks](docs/operator-runbooks.md)
- [QuickBooks opening balances and full-history import](docs/pocketbase-migration-plan.md#phase-5--import-and-reconcile-quickbooks)
- [REST API](docs/api-v1.md#pocketbase-candidate) and [MCP setup](docs/pocketbase-mcp.md)
- [Migration plan](docs/pocketbase-migration-plan.md) and [release checklist](docs/pocketbase-parity-checklist.md)

## License and attribution

Juniper Tally is a personal fork of LineLedger. See the
[project notice](NOTICE.md) for attribution and corresponding source, and the
[GNU Affero General Public License v3](LICENSE) for license and warranty terms.
