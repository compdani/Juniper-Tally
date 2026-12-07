# Contributing to Juniper Tally

Juniper Tally is an independently maintained fork of LineLedger. Focused
fixes are welcome. The [Code of Conduct](CODE_OF_CONDUCT.md) applies to
project interactions.

## Licensing

Juniper Tally is distributed under the [GNU Affero General Public License
v3](LICENSE). Submit work you have permission to contribute under that license
and preserve applicable copyright and attribution notices. The
[project notice](NOTICE.md) explains the relationship to upstream LineLedger.
The inherited [LineLedger CLA](CLA.md) governs submissions to upstream
LineLedger.

## Development setup

Use the Go and Node versions pinned in [go.mod](go.mod) and
[web/.nvmrc](web/.nvmrc). Follow the [local setup guide](cmd/lineledger/README.md#local-setup)
to build the Go and Vue app, start PocketBase, and configure your development
instance in **Settings → Extensions → Juniper Tally** in the PocketBase
Dashboard.

The retained [Laravel app](old/README.md) is the parity reference. The
Juniper Tally app runs on Go, PocketBase, and Vue. Use the Laravel guide for
checks specific to changes under `old/`.

## Making changes

1. Branch from `main` in the Juniper Tally repository.
2. Keep each change focused and add or update tests for behavior changes.
   Format Go changes with `gofmt`.
3. Run the relevant checks. From the repository root, run:

   ```sh
   go test ./...
   go vet ./...
   (cd web && npm ci && npm test && npm run build)
   ```

   For changes to parity rows, also run:

   ```sh
   python3 migration/check_parity_manifest.py
   python3 migration/check_schema_map.py
   ```

   See the [migration-parity workflow](.github/workflows/migration-parity.yml)
   for the CI checks and the [release checklist](docs/pocketbase-parity-checklist.md)
   for release verification.
4. Push to your fork and open a pull request against `main`. Describe what
   changed, why, and which checks you ran.
   [Juniper Tally pull requests](https://github.com/compdani/Juniper-Tally/pulls)

## In-app help

The help generator uses the retained Blade copy with PocketBase-specific
overrides. Edit the source or the relevant override in
[migration/build_docs.py](migration/build_docs.py), run
`python3 migration/build_docs.py`, and include the regenerated
`web/src/docs/content.ts` in the change. The Vue build copies the referenced
screenshots.

## Security reports

Follow the [security policy](SECURITY.md) to report suspected vulnerabilities
privately.
