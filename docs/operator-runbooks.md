# Operator runbooks

These procedures apply to the Juniper Tally PocketBase candidate. See the
[deployment guide](../deploy/pocketbase/README.md) for production environment
variables, direct HTTPS, and the staged deployment checks. These examples
use a host data directory at `/var/lib/lineledger/pb_data`. The reference image
uses `/pb/pb_data` by default inside the container. On Railway, use the
service's configured volume mount path for operator commands.

Keep SMTP passwords, encryption keys, API keys and Stripe secrets in the
deployment secret manager or protected files. Include the same `--dir` and
`--encryptionEnv` flags whenever a command targets an encrypted data directory.

## 1. New installation onboarding

1. On the staging host, provision a fresh persistent volume, canonical HTTPS,
   the operator VPN/allowlist, protected SMTP credentials, and a settings
   encryption key. Follow [production bootstrap](../deploy/pocketbase/README.md#3-production-bootstrap).
2. With the service stopped, run `lineledger migrate up`, validate and apply
   `lineledger ops bootstrap`, and provision the initial staff account with
   `lineledger admin:provision`. The initial staff site admin and the native
   PocketBase operator superuser are separate accounts.
3. Start the service. Check `/api/lineledger/health/live`,
   `/api/lineledger/health/ready`, and `/api/health`. Confirm that anonymous
   `/api/lineledger/me` returns `401`. Verify the native superuser IP restriction
   and the Dashboard path restriction if one is configured at the edge. Check
   email delivery and the canonical origin in links from the deployed stack.
4. Sign in as staff using the password and emailed code. Accept the legal
   documents, then run the first US company wizard at `/welcome`. Choose the
   QuickBooks import mode during setup if bringing in existing books. Use
   `/companies/new` for an additional company.
5. In **Company settings → Invitations**, add the required staff after
   confirming the posting boundary. Review the public-registration setting
   before inviting a recipient who needs to create a staff account. Enroll
   customer and employee portal users from the relevant contact workflows
   when the company is ready for them.
6. Record the image digest, configuration revision, bootstrap summary, and
   rehearsal results. [Release checklist](pocketbase-parity-checklist.md)

## 2. Credential recovery

### Staff password or email factor

1. Staff can use **Forgot password** on the sign-in page. The link is a
   PocketBase password-reset token delivered to the mailbox; no operator action
   is needed.
2. If the mailbox is also lost, a site administrator can verify the
   recovery request, update the email from Site Admin, and send a reset.
3. To sign out every device, a staff member uses **Sign out other devices** on
   the profile page. The route is `POST /api/lineledger/auth/logout-all`; it
   checks the password and rotates the token key, so every other session stops
   authenticating. Issuing or
   revoking API keys and similar privileged actions require a recent password
   confirmation (10 minutes) or a live token issued within three hours of it.
   If the account is compromised and the password is unknown, disable the staff
   user first. Use the operator recovery procedure below if the operator
   account itself needs recovery.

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

An eligible company owner or admin issues and revokes tenant keys through the
[staff API](api-v1.md#pocketbase-candidate). The management endpoints require
recent password confirmation. Store the plaintext returned at creation in a
secret manager. Revocation takes effect on the next request. Create a
replacement, update the client, then revoke the previous key.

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
3. The service schedules provider fetching at 06:00 UTC and the rate-health
   check at 08:30 UTC. On the host, `lineledger rates:fetch` and
   `lineledger rates:health` run the corresponding operator checks on demand.
   Check provider results after a deployment, and save a manual rate when
   required for an entry.

### Mail

1. Staff sign-in, recovery, email change and portal OTP all use the configured
   SMTP relay through PocketBase.
2. Test mail by requesting a staff password reset for a controlled mailbox and
   confirming delivery and the link host.
3. Check the PocketBase request logs, the outbox/worker, and the operator
   mailbox. The failed-jobs monitor can deliver an alert when configured.
   Check the relay directly if it cannot deliver the alert itself.
4. On relay credential rotation, update the protected file and re-run
   `ops bootstrap`. Do not restart with the old environment value.

## 4. Full-instance backup and restore

1. Use native PocketBase backups from the restricted Dashboard or backup API.
   Keep an off-host copy and record the backup timestamp, image digest,
   storage configuration and secret references. Include any externally stored
   files in the recovery plan.
2. Restore the complete backup to a separate, isolated installation first.
   Restore the matching settings encryption key, payroll key if configured,
   and other required credentials. Keep the restored service off public
   routes and disable delivery to real recipients during the rehearsal.
3. Confirm readiness and verify each relevant company on the restored copy.
   These checks exit nonzero on a defect. The repair flag is opt-in.

   ```sh
   lineledger ops audit-verify COMPANY_SLUG --dir=/var/lib/lineledger/pb_data \
     --encryptionEnv=LINELEDGER_PB_SETTINGS_KEY
   lineledger ops ledger-check COMPANY_SLUG --dir=/var/lib/lineledger/pb_data \
     --encryptionEnv=LINELEDGER_PB_SETTINGS_KEY
   ```

4. Spot-check trial balances, AR/AP aging, bank reconciliation and the
   download of protected files. Record the recovery point and time.
   The first-release recovery targets are one hour and four hours,
   respectively. [Release thresholds](../migration/release-evidence.md#release-checks)

## 5. Check printing

Open the check or payroll check and use its print action. The PDF supports
preprinted check stock with per-company calibration. Print a test page on
plain paper at actual size (100%), compare the field positions with the stock,
and apply the company's offsets before issuing payable checks. Confirm that
the resulting PDF shows the intended payee, date and amount.

## 6. Tenant export and restore

A tenant bundle is an application-level backup. Use the full-instance backup
for server disaster recovery.

1. A company owner opens **Settings → Backup and export** and requests the
   backup. Complete the security confirmation when prompted and download the
   signed ZIP when it is ready. Download it before the seven-day expiry.
2. From the organization picker, open **Restore from backup**
   (`/companies/restore`). Upload the signed archive, review the preview, then
   confirm. Restore creates a separate company. Compare its counts, opening
   and closing balances, audit chain and attachments before anyone uses it.
3. Credentials and external destinations must be set up independently.
   For cross-installation restore, get the source's public verification key
   with `lineledger backup:public-key` and add it to the target's
   `LINELEDGER_BACKUP_TRUSTED_KEYS`. Use the same protected base64-encoded
   32-byte `LINELEDGER_BACKUP_ENCRYPTION_KEY` on both installations *before*
   exporting a bundle containing sensitive fields. Validate on a disposable
   target with `lineledger backup:import BUNDLE.zip --dry-run`.

## 7. Provider reconnection

### Exchange-rate provider

Frankfurter needs no account credential. Use manual company rates if the feed
is unavailable. `FRANKFURTER_BASE_URL` can select a compatible provider.
Check `/health/fx` after restoring service.

### SMTP relay

Update the protected password file, re-run `ops bootstrap` against the same
data directory, and send a test message and password reset.

### Stripe Connect

The owner reconnects from **Online payments** in Company settings. Verify the
OAuth callback, connected-account webhook, paid Checkout Session, posted
receipt and ledger entry in test mode. See
[Stripe setup](../deploy/pocketbase/README.md#stripe-connect) for the
credentials, callback and supported currency conditions.

### QuickBooks

For an unfinished run, use the dashboard's import banner or the wizard link
in Company settings. Confirm the mode before committing steps. Abandoning
opening-balance mode retains work already committed; abandoning full history
rolls back its replayed transactions and reconstructed documents. A finalized
run is a completed cutover record. Keep the source exports and reconcile any
new import before opening posting. [First-company plan](pocketbase-migration-plan.md#phase-5--import-and-reconcile-quickbooks)

## 8. PocketBase upgrades

1. The first release starts on the fresh-install baseline. Subsequent schema
   changes use new, ordered Go migrations. Review the pinned dependency change,
   collection policy, and release notes before changing an installation.
2. Restore the full backup and keys onto an isolated volume. Run the upgraded
   binary against that copy:

   ```sh
   lineledger app:upgrade --dry-run --dir=/tmp/lineledger-upgrade \
     --encryptionEnv=LINELEDGER_PB_SETTINGS_KEY
   lineledger app:upgrade --verify --dir=/tmp/lineledger-upgrade \
     --encryptionEnv=LINELEDGER_PB_SETTINGS_KEY
   ```

3. Verify the pinned image on the restored data, including scheduler startup
   and shutdown, protected files, logs, native auth, and health probes.
   Record the digest and evidence before using the image for production.
4. Keep the pre-upgrade image, backup and matching keys. If rollback is
   necessary, stop writes and restore that set. The initial baseline refuses
   `migrate down`.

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
