# Contributing to Juniper Tally

Juniper Tally is an independently maintained fork of LineLedger. You are free
to fork, modify, and redistribute Juniper Tally under the terms of the
[GNU Affero General Public License v3](LICENSE). You can maintain your own fork
independently.

## Pull requests and maintenance

Maintainer time is limited to issues that affect the maintainer's business
operations. Only a small number of outside changes are considered for
`main`. A pull request may go unreviewed, and merging is never guaranteed.

The [Code of Conduct](CODE_OF_CONDUCT.md) applies to project interactions.
Submit work you have permission to contribute under the AGPLv3 and preserve
applicable copyright and attribution notices. See the [project notice](NOTICE.md)
for Juniper Tally's relationship to LineLedger and the [upstream CLA](CLA.md)
for submissions to upstream LineLedger.

## Development setup

Use the Go and Node versions pinned in [go.mod](go.mod) and
[web/.nvmrc](web/.nvmrc). Follow the [local setup guide](cmd/lineledger/README.md#local-setup)
to build the Go and Vue app, start PocketBase, and configure your development
instance in **Settings → Extensions → Juniper Tally** in the PocketBase
Dashboard.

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

   See the [CI workflow](.github/workflows/tests.yml) for the automated
   checks and the [release checklist](docs/release-checklist.md) for release
   verification.
4. If you choose to submit the change here, push to your fork and open a pull
   request against `main`. Describe the problem, the change, and which checks
   you ran.
   [Juniper Tally pull requests](https://github.com/compdani/Juniper-Tally/pulls)

## Upstream changes

Fixes and features taken from newer LineLedger releases are listed in
[docs/upstream-backports.md](docs/upstream-backports.md). Update it in the same
change that adds one.

## In-app help

Edit the page content in [web/src/docs/content.ts](web/src/docs/content.ts).
Put referenced screenshots under [web/public/docs/screenshots](web/public/docs/screenshots).
The Vue build serves these images with the help pages.

## Security reports

Follow the [security policy](SECURITY.md) to report suspected vulnerabilities
privately.
