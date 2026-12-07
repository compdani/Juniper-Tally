# Deploy Juniper Tally on PocketBase

Follow the standard PocketBase installation process with the Juniper Tally
build. It includes the app migrations, the accounting API and workers, and the
Juniper Tally extension for the native PocketBase Dashboard.
[PocketBase production guide](https://pocketbase.io/docs/going-to-production/)

## 1. Install and start PocketBase

Run one writable instance with a persistent data directory for the database,
uploads, logs, and local backups. Start a new installation with an empty
directory. Use the same directory on restarts and upgrades. Keep the service
restricted to operators during first setup.

Before starting a production installation, generate a 32-character
settings encryption key with `openssl rand -base64 24`. Store it as
`LINELEDGER_PB_SETTINGS_KEY` in your deployment secret manager and retain it
with your restore credentials. Use the same key and `--encryptionEnv` for
every command that opens the encrypted data directory. The container entry
point supplies `--encryptionEnv=LINELEDGER_PB_SETTINGS_KEY` automatically.
Payroll uses the settings key for employee tax IDs unless
`LINELEDGER_PAYROLL_TAX_ID_KEY` supplies a separate 32-byte key.

For a fresh, Dashboard-managed install, leave `LINELEDGER_ENV` and the
`LINELEDGER_*` Dashboard settings overrides unset for the initial start.
Setting `LINELEDGER_ENV=production` triggers full validation at startup,
which requires a saved or environment-provided HTTPS public URL and valid
SMTP settings. The settings encryption key should be present from the first
start, so the mail credential is encrypted when saved.

Use the startup instructions for your host below. `serve` applies the
compiled migrations on startup. On first boot, privately open the
short-lived installer link from the service logs to create the first
PocketBase superuser, then sign in to the Dashboard at `/_/`.

## 2. Configure Juniper Tally in the Dashboard

1. Open **Settings → Extensions → Juniper Tally**. In **Site**, set
   **Public URL** to the canonical origin, such as `https://ledger.example.com`,
   with no path. Staff sign-in links and passkeys use this origin. The local
   Compose example can use `http://127.0.0.1:8090`.
2. In **Mail**, set your verified sender address, enable SMTP, and enter the
   relay settings. Use the provider's port and encryption mode, commonly
   STARTTLS on 587 or implicit TLS on 465. Select **Save settings**, then
   **Send a test sign-in code email** and confirm receipt. Staff password
   sign-in, password recovery, and superuser MFA depend on email delivery.
3. In **Dashboard and proxy**, retain at least one day of request logs.
   If you use a **Superuser IP allowlist**, include the operator address
   PocketBase sees. Verify the address through your proxy before relying on
   the allowlist. Leave **Superuser two-factor (emailed code)** set to
   **Automatic (on in production)** or enable it explicitly after testing mail.
4. For production, set `LINELEDGER_ENV=production` and restart or redeploy
   against the same volume and key. Startup validates the saved settings and
   enables superuser MFA when the policy is automatic. Sign back into the
   PocketBase Dashboard with the superuser password and emailed code.
5. Under **Create the first site admin**, enter the name, email and password
   for the separate Juniper Tally staff account. Sign in at the app root with
   that account and its emailed code. Add subsequent site admins from the
   Juniper Tally site admin console. For company onboarding, see the
   [operator runbooks](../../docs/operator-runbooks.md#1-new-installation-onboarding).

The page also has a **Staff sign-in** section for passkeys and the optional
OAuth2 / OpenID Connect server. Register trusted clients under **Collections →
users → Options → OAuth2 server** before enabling that server.

### Environment-managed setup and CLI

Settings supplied through `LINELEDGER_*` variables are applied on every
start and appear read-only on the Dashboard. With a fresh volume and
`LINELEDGER_ENV=production` set from the first boot, supply the complete
production URL, sender, and SMTP settings along with the encryption key.
See the [environment variable reference](../../internal/ops/README.md#environment-variables).

For unattended or recovery work, the CLI provides `ops bootstrap`,
`ops bootstrap --dry-run`, and `admin:provision`. Run commands that write to
the data directory with the service stopped and use its `--dir` and
`--encryptionEnv`. See the [bootstrap CLI](../../internal/ops/README.md#cli)
and [staff admin CLI](../../cmd/lineledger/README.md#local-setup).

## Host and container options

### Serve directly with PocketBase

Build the binary and Vue assets using the [source build
instructions](../../README.md#run-from-source). Put the binary and assets on
the server, install Poppler if you use bank statement PDF import, and run the
service under a dedicated account with access to its data directory. For
direct HTTPS, point DNS at the host, open TCP 80 and 443 for certificate
validation and HTTPS, and give that account permission to bind the ports.
PocketBase obtains and renews certificates for the hostname. Use a service
manager such as systemd to keep it running.
[PocketBase host deployment](https://pocketbase.io/docs/going-to-production/#minimal-setup)

```sh
/opt/juniper-tally/lineledger serve ledger.example.com \
  --origins=https://ledger.example.com --dev=false \
  --encryptionEnv=LINELEDGER_PB_SETTINGS_KEY \
  --dir=/var/lib/lineledger/pb_data --webDir=/opt/juniper-tally/web/dist
```

Keep forwarded-header trust off for direct HTTPS. When moving an existing
instance off a proxy, clear **Trust X-Forwarded-For** before switching. To
restrict access to the Dashboard page itself, enforce that restriction at
your network edge.

### Local Docker Compose

From the repository root:

```sh
docker compose -f deploy/pocketbase/compose.yaml up -d --build
docker compose -f deploy/pocketbase/compose.yaml logs app
```

The reference Compose service binds to loopback on port 8090, mounts a named
volume at `/pb/pb_data`, and serves the embedded Vue build. For staff sign-in,
use a local SMTP capture server reachable from the container. Complete the
[Dashboard setup](#2-configure-juniper-tally-in-the-dashboard).

For a release image, set the build argument `SOURCE_URL` (or
`JUNIPER_TALLY_SOURCE_URL` with Compose) to the corresponding source for the
exact build. See the [project notice](../../NOTICE.md).

Run [container-smoke.sh](container-smoke.sh) to check first boot, readiness,
SPA routes, staff API authentication, and persistence on a disposable volume.

### Railway single-container deployment

Deploy one service from the repository root using the [PocketBase
Dockerfile](Dockerfile). Railway terminates HTTPS and forwards traffic to the
container on port 8090.
[Railway Dockerfile builds](https://docs.railway.com/builds/dockerfiles) ·
[Railway public networking](https://docs.railway.com/networking/public-networking)

| Railway setting | Value |
|---|---|
| Source root directory | Repository root |
| `RAILWAY_DOCKERFILE_PATH` | `/deploy/pocketbase/Dockerfile` |
| Replicas | `1` |
| `PORT` and public domain target port | `8090` |
| Healthcheck path | `/api/lineledger/health/ready` |
| Persistent volume mount path | `/pb/pb_data` for a new Railway service |
| `RAILWAY_RUN_UID` | `0` for Railway's root-owned volume |
| `LINELEDGER_PB_SETTINGS_KEY` | The 32-character secret generated before first boot |
| Custom Start Command | Leave blank to use the image's entry point |

Attach the volume before the first deployment. Keep an existing volume
attached at its current mount path. The image starts `/pb/pocketbase` and uses
`RAILWAY_VOLUME_MOUNT_PATH` when present. Use the same mount path as `--dir`
for operator commands. If startup reports `unable to open database file (14)`,
check the mount path and whether `RAILWAY_RUN_UID=0` is applied.
[Railway volumes](https://docs.railway.com/volumes)

Keep access operator-only during setup. In the first-boot logs, find the
private installer link. If it shows a container address, replace only the
origin with the service's HTTPS origin and keep the entire installer path and
fragment. Complete the
[Dashboard setup](#2-configure-juniper-tally-in-the-dashboard), including the
production redeploy after saving and testing mail. Railway supports outbound
SMTP on Pro and above.
[Railway SMTP](https://docs.railway.com/networking/outbound-networking#email-delivery)

Railway documents `X-Real-IP` for the client address. Juniper Tally's
optional proxy setting trusts `X-Forwarded-For`. Keep that setting off until
you have verified the edge behavior and the operator access path. Rehearse
setup on a fresh volume and check persistence after redeploy before launch.
[Railway request headers](https://docs.railway.com/networking/public-networking/specs-and-limits)

### Optional Caddy reverse proxy

Copy `Caddyfile`, then replace:

- `{$LINELEDGER_PUBLIC_HOST:ledger.example.com}` with the production host;
- `203.0.113.0/24` and `2001:db8:ffff::/48` with the operator VPN egress ranges;
- `{$LINELEDGER_UPSTREAM:127.0.0.1:8090}` if PocketBase is not on loopback.

Enable **Trust X-Forwarded-For** on the Juniper Tally Dashboard only
when all requests reach PocketBase through an edge that replaces the forwarded
client address. Set `LINELEDGER_CADDY_LOG` to the approved log path and bind
PocketBase to loopback with `--http=127.0.0.1:8090` to enforce the Caddy
boundary. The example configures these controls.

- serves exactly one public host and enables strict SNI/host checking;
- returns `404` for `/_/*` and the named PocketBase superuser-only API surfaces
  from outside the operator network;
- overwrites `X-Forwarded-For` with the direct remote address so a client
  cannot spoof its operator position; PocketBase trusts only that header;
- sends HSTS and other security headers, removes PocketBase's wildcard CORS
  grants so the browser-facing API stays same-origin, and applies CSP to the
  SPA path only;
- deletes `Authorization`, `Proxy-Authorization`, `Cookie`, `Referer`, and
  API-key headers, and redacts query credentials/tokens from access logs;
- caps request bodies at 25 MB, with a 221 MB limit on QuickBooks import routes.

When configured, the native PocketBase `SuperuserIPs` allowlist applies to
every superuser-only API route, including collection
management routes that share the `/api/collections` prefix with staff/portal
auth. Caddy's path rule is defense in depth for the obvious operator surfaces.

If Caddy itself is behind another trusted load balancer, configure Caddy's
`trusted_proxies` for that balancer and make the balancer overwrite the client
address. Do not make PocketBase trust a header that an untrusted client can set.

Validate the example:

```sh
LINELEDGER_CADDY_LOG="$(mktemp "${TMPDIR:-/tmp}/lineledger-caddy.XXXXXX")" \
  caddy adapt --config deploy/pocketbase/Caddyfile --adapter caddyfile --validate
```

The repository test runs the same command when Caddy is installed and always
checks the required operator-boundary directives.

## Juniper Tally runtime options

### Staff password screening

Production mode enables the default Have I Been Pwned range check for new
staff passwords. The request sends a five-character SHA-1 prefix and asks for
padding. A provider error or a three-second timeout allows the password to
proceed through the rest of validation. Set `PWNED_PASSWORDS_URL` to use a
compatible provider, or set `PWNED_PASSWORDS_ENABLED=false` to turn screening
off. Local development and tests default to screening off.

### Stripe Connect

Set `STRIPE_CLIENT_ID`, `STRIPE_SECRET` and `STRIPE_WEBHOOK_SECRET` in the
PocketBase `serve` process environment. For Compose, inject them through a
private deployment override or the deployment secret manager. All three are
required to offer portal payments. Hosted Checkout uses the platform's secret
key server-side and uses the company's connected account for the charge.
`STRIPE_KEY` is for the Laravel Payment Element.

Register `https://<canonical-origin>/stripe/connect/callback` as the OAuth
redirect URI and `https://<canonical-origin>/stripe/webhook` as a **connected
accounts** webhook. Subscribe to `payment_intent.succeeded`,
`checkout.session.completed`, `checkout.session.async_payment_succeeded` and
`account.application.deauthorized`. Use the signing secret for that endpoint.
The platform key and Connect client ID must be in the same Stripe mode. The
public URL saved in the Juniper Tally Dashboard supplies the origin for OAuth
and customer return links.

Use the owner-only Online payments panel in company settings to connect or
reconnect. A USD customer with open USD invoices can then pay in the portal.
In test mode, compare the connected account's paid Checkout Session, succeeded
PaymentIntent, settlement fee, posted customer receipt and two ledger entries.
Use the existing maintenance worker and SMTP transport for receipts and owner
notices. Refunds recorded in the ledger also require issuing the refund from
the connected account's Stripe Dashboard.

### Maintenance and API reference

The service prunes expired edit leases on startup and at midnight UTC daily.
`EDIT_LOCKS_PRUNE_AFTER_DAYS` defaults to seven. To run the sweep manually,
use `ops edit-locks-prune` with the service's `--dir` and `--encryptionEnv`.

The public `/api/v1/openapi.json` endpoint serves the REST contract embedded
in the running build.

## Verify before launch

On the deployment host, verify:

- `/api/health` and `/api/lineledger/health/ready` return success after the
  production restart, and the Juniper Tally Dashboard shows **production**.
  Readiness checks the database and schema, so check mail and sign-in
  separately;
- if an allowlist is configured, native operator authentication and
  authenticated superuser requests from outside it return `403`;
- if the deployment hides the Dashboard path, verify that restriction;
- a superuser sign-in returns an MFA challenge and requires the OTP;
- the Dashboard's test sign-in code arrives and a staff admin can sign in with
  their password and emailed code;
- access logs contain no `Authorization`, cookie, SMTP credential, OTP ID, MFA
  ID, or file token.

Do not enable the first production company until work item 16's fresh-VM
install, restore, identity, and mail-recovery rehearsal passes.

## Remaining deployment verification

Record the clean-host build and install, the deployed HTTPS and operator-network
boundary, real SMTP delivery and recovery, protected-file checks, and
timed restore with managed keys and off-host backups. The local example and
the automated tests exercise the implementation. Production acceptance
requires evidence from the actual deployment environment.

See the [release checklist](../../docs/pocketbase-parity-checklist.md)
for the scheduler gate, first-company rehearsal and approvals.
