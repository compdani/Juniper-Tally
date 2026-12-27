# PocketBase behavior tests

These tests pin the PocketBase behavior the app relies on, so a PocketBase
upgrade that changes it fails here first. The package holds only tests. Each one
runs against a temporary data directory with made-up records.

```sh
go test ./internal/pbproof -count=1
go test ./internal/pbproof -run '^$' -bench BenchmarkTenantScopedLedgerScan -benchtime=20x
```

| File | Covers |
|---|---|
| `harness_test.go` | Test app, collections, captured mail and sign-in helpers |
| `auth_test.go` | Password plus code sign-in, portal codes, verification, reset, retry limits |
| `access_test.go` | Tenant rules, expand, protected files, revocation, write locks |
| `transaction_test.go` | Rollback, concurrent writers, duplicate posting keys |
| `scan_test.go` | Indexed ledger scan and its benchmark |
| `limits_test.go` | Page size, filter length and field limits |

## What to know when writing code

- **Finishing a two-step sign-in is not atomic in PocketBase.** Two requests at the
  same moment can both succeed with one code, so the app adds its own single-use
  guard. `TestStaffConcurrentMFACompletion` logs this.
- **A verification link works more than once** until it expires.
- **A correct emailed code marks the mailbox verified even when sign-in is refused.**
  Verified means the person controls the mailbox, not that they have access.
- **Deactivating a user doesn't cancel their tokens.** Every rule and route has to
  check `active` itself.
- **Match a multi-relation with `.id`**, as in `company.members.id ?= @request.auth.id`.
- **Inside `RunInTransaction`, use only the transaction app.** Writing through the
  parent app blocks forever.
- **Number fields are floats.** Set `Max` to 2^53-1 or lower, or large values can round
  before they are checked.
- **Tokens carry no issue time.** Work it out from the expiry and the token lifetime.
- **The scheduler can race on shutdown.** The app uses its own managed clock, and the
  [release checklist](../../docs/release-checklist.md) tests a clean stop.
