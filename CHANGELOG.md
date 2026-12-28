# Changelog

Juniper Tally has its own version numbers. They don't follow LineLedger's.
Changes taken from upstream are tracked in
[docs/upstream-backports.md](docs/upstream-backports.md).

## Unreleased

### Added

- Add a class from the class picker while entering a transaction, budget, time
  entry or employee profile. It needs access to Reference lists.
- REST API: read and set `class_id` on deposit and check lines, and look up
  classes with `GET /api/v1/classes`. A limited key needs the `classes:read`
  ability for the lookup.
- MCP: set a class on proposed deposits and checks, for the whole transaction or
  per split line, and list classes with `classes-tool`.
- MCP: set, change or remove the class on posted deposits and checks with
  `propose-set-class-tool`, without reposting them.

### Changed

- Restoring a backup lists the members who have an account here and gives access
  only to the ones you tick. On the command line, use `--member`.
- Online payments and invoice reminders ask for the balance after unused credit.
- An asset can't be sold or retired while a depreciation draft for it is waiting.
- The QuickBooks fixed-asset import refuses dates before 1900, unreadable useful
  lives, unknown depreciation accounts and depreciation above cost.

### Fixed

- The class, location and fund on a deposit line reach the journal, so reports
  filtered by them include deposits. To correct a deposit posted before this,
  open it for editing and save it again.
- Automatic depreciation counts in an asset's book value and in the gain or loss
  when it is sold or retired. Assets already retired keep their old entry, so
  check any that used automatic depreciation.
- Changing the amounts in a depreciation journal changes the asset's book value
  and later depreciation.
- Bank files with a separate DR/CR column import withdrawals as money out.
- A recurring invoice or bill that can't be created pauses and shows the reason.
  One that waits for an exchange rate says so and keeps trying every day.

## 0.1.0

First numbered version of the Go, PocketBase and Vue app. It is based on
LineLedger 1.4.4 and includes the US fixes and features chosen from LineLedger
1.4.5 to 1.6.0.

### Added

- Undo a bank statement import.
- Apply a bank deposit to customer invoices, from an import or For Review.
- Confirm or reject a possible match in For Review.
- Refund a sales receipt in one step.
- Email pay statements, by hand or when a pay run is posted.
- Delete a voided sales tax return and reuse its number.
- Reactivate a currency.
- `payroll:check-accounts` lists unrelated accounts payroll had posted to.

### Changed

- Payroll posts to its own marked accounts instead of looking them up by number.
- A whole-invoice discount lowers sales tax. Posted invoices keep their tax.
- Invoices and sales receipts can total $0.00.
- A vendor's default expense account fills empty lines on purchase documents.
- API keys stop working when their creator is removed or is no longer an owner or admin.
- API updates keep several optional fields that are left out.
- Changing a contact's email ends the old address's portal access.
- Payroll names, memos and net pay are hidden from people and API keys without payroll access.

### Fixed

- Rounding, stock cost, depreciation, fund, aging, tax return and multicurrency
  errors. The [backport list](docs/upstream-backports.md#done) has each one.

### Upgrading

Migrations `1795700006` to `1795700011` run on startup. Back up first.
