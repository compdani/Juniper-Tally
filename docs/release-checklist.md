# Juniper Tally release checklist

Record the commit, image digest, environment, and verification results for each
release candidate. The current version is **0.1.0**.

- [ ] Set the version in `internal/project`, then in the files its test names
      (`go test ./internal/project`). Add the release to the
      [changelog](../CHANGELOG.md).
- [ ] Check upstream for new releases and update the
      [backport tracker](upstream-backports.md).

- [ ] Run the Go and Vue tests, Go vet, and the Vue production build.
      [CI workflow](../.github/workflows/tests.yml)
- [ ] Build the release image and exercise a fresh installation. After the checks
      pass, tag the commit `v` plus the version. The tag publishes the image. Verify
      canonical HTTPS, operator access, the settings and payroll keys, mail
      delivery, staff sign-in and recovery, and protected downloads.
      [Deployment guide](../deploy/pocketbase/README.md)
- [ ] Exercise a production-shaped scheduler start, tick, and clean shutdown.
      Check worker recovery and replay before enabling provider integrations.
- [ ] Restore the data directory, external files, and keys on an isolated host.
      Check readiness, ledger integrity, audit hashes, protected files, and a
      separately restored company bundle. Measure against a one-hour recovery
      point and a four-hour recovery time.
      [Backup and restore runbook](operator-runbooks.md#4-full-instance-backup-and-restore)
- [ ] Rehearse the first-company import using actual QuickBooks exports and
      the chosen conversion mode. Reconcile the books to zero unexplained
      differences and prove a posting pause of two hours or less. Record
      accounting reconciliation and operator sign-off before opening posting.
      [QuickBooks import guide](quickbooks-import.md)

The plans and test evidence from the move off Laravel are kept only in the
[pre-cleanup Git snapshot](https://github.com/compdani/Juniper-Tally/tree/fb64db80e135e407b330c422f318d79602a1fe46/migration).
