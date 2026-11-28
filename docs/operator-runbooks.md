# Operator runbooks

These runbooks describe what the Go/PocketBase build can do today. Anything
that depends on a feature that is still being ported is marked **TODO** and is
not a supported procedure yet. Commands assume the binary is `lineledger` and
the data directory is `--dir=/var/lib/lineledger/pb_data`.

Do not put SMTP passwords, PocketBase settings keys, API keys or Stripe secrets
in command arguments or shell history. Use environment variables or protected
files as described in [the operator bootstrap](../internal/ops/README.md) and
[deploy/pocketbase/README.md](../deploy/pocketbase/README.md).

## 1. New installation onboarding

1. Deploy the image with one persistent volume and the canonical HTTPS origin.
   The Caddy example terminates TLS and keeps `/_/` on the operator network.
2. Create `/run/secrets/lineledger-smtp-password` (mode `0400`) and a
   32-character settings key in your secret manager.
3. Run the bootstrap in production mode:
   ```sh
   export LINELEDGER_ENV=production
   export LINELEDGER_PB_SETTINGS_KEY='<32-character secret>'
   export LINELEDGER_SMTP_USERNAME='mailer'
   export LINELEDGER_SMTP_PASSWORD_FILE=/run/secrets/lineledger-smtp-password
   lineledger ops bootstrap --dev=false --encryptionEnv=LINELEDGER_PB_SETTINGS_KEY \
     --dir=/var/lib/lineledger/pb_data \
     --app-url=https://ledger.example.com \
     --sender-address=no-reply@example.com \
     --smtp-host=smtp.example.com \
     --smtp-port=587 \
     --superuser-ips=203.0.113.0/24
   ```
   The command is idempotent. Use `--dry-run` first on a restored copy.
4. Start the service and confirm:
   - `/api/health` and `/api/lineledger/health/ready` return success;
   - `/api/lineledger/health/live` returns success without dependencies;
   - an anonymous `/api/lineledger/me` returns `401`;
   - the superuser Dashboard is reachable only from the allowlisted network.
5. Sign in as a staff user (password plus email OTP). **TODO:** company
   creation and the setup wizard are not wired to the Vue shell yet. Until they
   are, create the first company and memberships with the operator tooling
   planned in item 14, or import through the QuickBooks wizard after the company
   exists.
6. **TODO:** staff invitations, portal enrollment and site-admin provisioning
   still need the item 11/14 commands.
7. Record the image digest, configuration revision and the bootstrap report.

## 2. Credential recovery

### Staff password or email factor

1. Staff can use **Forgot password** on the sign-in page. The link is a
   PocketBase password-reset token delivered to the mailbox; no operator action
   is needed.
2. If the mailbox is also lost, an owner or site administrator must change the
   staff email in PocketBase and trigger a new reset.
3. To sign out every device, a staff member uses **Sign out other devices** on
   the profile page. The route is `POST /api/lineledger/auth/logout-all`; it
   checks the password and rotates the token key, so every other session stops
   authenticating. Issuing or
   revoking API keys and similar privileged actions require a recent password
   confirmation (10 minutes) or a live token issued within three hours of it.
   If the account is compromised and the password is unknown, disable the staff
   user instead and reset it through the superuser recovery above.

### Operator superuser

1. If the password is known but the OTP mailbox is unavailable, issue a
   short-lived native OTP on the host that owns the data directory:
   ```sh
   lineledger superuser otp operator@example.com --dir=/var/lib/lineledger/pb_data \
     --encryptionEnv=LINELEDGER_PB_SETTINGS_KEY
   ```
   The command prints the OTP id, passcode and lifetime. Treat that terminal
   output as a secret.
2. If the password is lost, PocketBase's `superuser update <email> <password>`
   requires the new password as an argument. Run it only on an isolated
   loopback instance with a temporary strong password, then rotate through the
   Dashboard. Never paste a production password into a shared shell history.
3. Superuser sign-in requires password plus email OTP in production. Confirm
   SMTP first, or temporarily use a loopback-only local instance to recover.
4. Never disable superuser MFA in production; the bootstrap rejects it.

### API keys

1. Staff issue and revoke tenant API keys in the staff API. A revoked key stops
   authenticating immediately.
2. **TODO:** the API-key management screen is not in the Vue shell yet; use the
   authenticated `/api/lineledger` routes from a trusted client until it lands.

## 3. Exchange-rate and mail health

### Rates

1. Check the public health projection:
   ```sh
   curl -fsS https://ledger.example.com/health/fx
   ```
   It reports the provider, the expected currency pairs, the last fetch time and
   stale pairs. `EXCHANGE_RATE_HEALTH_MAX_AGE_HOURS` sets the staleness window
   (default 26 hours).
2. Manual rates can be saved from **Settings → Currencies**. A missing rate for
   a document date blocks posting with a validation error; the operator should
   add a manual rate or wait for the next provider fetch.
3. **TODO:** the scheduled `rates.fetch` and `rates.health` jobs and the staff
   rate-management screen are not complete. Until then, verify `/health/fx`
   after each deployment and save manual rates when a pair is stale.

### Mail

1. Staff sign-in, recovery, email change and portal OTP all use the configured
   SMTP relay through PocketBase.
2. Test mail by requesting a staff password reset for a controlled mailbox and
   confirming delivery and the link host.
3. **TODO:** there is no product-mail health endpoint or failed-job mail alert
   yet. Check the PocketBase request logs and the operator mailbox manually.
4. On relay credential rotation, update the protected file and re-run
   `ops bootstrap`. Do not restart with the old environment value.

## 4. Backup and restore

### Backup

1. PocketBase writes native backups to its configured backup directory. Use the
   operator Dashboard or the PocketBase backup API from the operator network.
2. Copy backups to a separate S3-compatible bucket. A backup on the same volume
   is not a recovery point.
3. Before an upgrade or import, take a fresh backup and record its timestamp and
   size.
4. **TODO:** hourly/daily retention automation and the timed restore rehearsal
   are release gates, not implemented runbook steps yet.

### Restore

1. Stop the service. Restore the PocketBase data directory and uploaded files
   from the same backup set.
2. Restore the settings-encryption key. A backup restored without its key cannot
   decrypt PocketBase settings.
3. Start the service and verify:
   ```sh
   lineledger ops audit-verify <company-slug> --dir=/var/lib/lineledger/pb_data
   lineledger ops ledger-check <company-slug> --dir=/var/lib/lineledger/pb_data
   ```
   Both commands exit nonzero on a defect and make no repairs.
4. Confirm `/api/lineledger/health/ready` and `/api/health`, sign in, and spot
   check the trial balance, AR/AP aging and the bank reconciliation state.
5. **TODO:** the versioned tenant bundle export/import/restore (`export.tenant-*`)
   is not implemented. Use PocketBase backups only.

## 5. Cheque printing

**TODO — not implemented.** The current build records and posts cheques but has
no cheque PDF, printer calibration or stock layout (`web.cheques.print`,
`export.document-cheque-pdf`). Do not promise cheque printing to a company.
Until it lands, print cheque details from the Banking screen and write cheques
manually, or keep the legacy installation for cheque output.

## 6. Tenant export

**TODO — not implemented.** There is no supported operator command that exports,
imports or restores a tenant bundle, and no attachment bundle. Do not run ad hoc
SQL exports against a live volume. The release gate expects
`export.tenant-backup-zip` and `export.tenant-restore`; track them in the parity
manifest.

## 7. Provider reconnection

### Exchange-rate provider

Frankfurter is a public provider with no credentials. If it is unavailable,
rates stop refreshing; add manual rates and keep posting. `FRANKFURTER_BASE_URL`
can point at a compatible mirror.

### SMTP relay

Rotate the protected password file, re-run `ops bootstrap`, and send a test
reset. No database migration is required.

### Stripe Connect

**TODO — not implemented.** Onboarding, webhooks and payment application are
still open (`web.stripe.*`). Do not configure Stripe for a company yet.

### QuickBooks

Re-running the wizard is the supported reconnection path. A committed run can
be rolled back before re-importing, and the worker refuses a second concurrent
run for the same company. Keep the original QuickBooks export files until the
company signs off.

## 8. PocketBase upgrades

1. Pin the Go module and the build image. The current baseline is PocketBase
   v0.42.3. Do not track `latest`.
2. Read the upstream release notes and check for collection, auth and migration
   changes that affect `internal/access/manifest.go`.
3. Restore a production backup to a disposable volume. Run the upgraded binary
   against that copy first:
   ```sh
   lineledger migrate up --dir=/tmp/lineledger-upgrade
   lineledger serve --http=127.0.0.1:8090 --dir=/tmp/lineledger-upgrade
   ```
4. Run `go test -race ./...`, `go vet ./...`, the manifest and schema checks,
   and the container smoke script. Confirm readiness, SPA deep links, native
   auth, the OpenAPI endpoint and `/health/fx`.
5. The pinned v0.42.3 `tools/cron` shutdown race remains an open platform gate.
   Do not treat an upgrade as release-ready until the upstream fix is verified.
6. Back up production, deploy the same image digest, watch the first scheduler
   tick and the first sign-in, and keep the previous image available for
   rollback.

## 9. Bank statement PDF import (pdftotext)

PDF statements are read with poppler's `pdftotext -layout -nopgbrk`, exactly
like the Laravel application. The production image installs `poppler-utils`, so
normally there is nothing to configure. Verify it inside the container:

```sh
docker exec <container> pdftotext -v
```

If the executable is missing, PDF uploads fail with
`503 PDF statement import requires poppler's pdftotext...`; CSV, XLS, XLSX, OFX,
QFX and QBO imports keep working. Build images from
`deploy/pocketbase/Dockerfile`, which now includes `poppler-utils`; do not add
the package at runtime with `apk add` because the container runs as a
non-root user.

Extraction has a 60-second timeout and bounded output. Scanned image PDFs and
PDFs that need a real user password cannot be read; the importer returns the
user-facing guidance to upload a CSV or OFX export instead. Owner-password
"permission" PDFs are readable because poppler ignores that advisory flag.

Every staged import keeps the original upload in a **protected** PocketBase file
field (`bank_statement_imports.file`). PocketBase never serves it from
`/api/files`; staff download it through
`GET /api/lineledger/companies/{slug}/bank-statement-imports/{id}/original`
after the normal banking-section authorization check. The bytes are never
written to logs. Password-protected Excel workbooks are refused, matching the
Laravel reader (OpenSpout does not decrypt), and a supplied password is never
stored.
