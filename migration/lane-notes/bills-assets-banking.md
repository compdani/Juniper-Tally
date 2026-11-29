# Bills, payments, assets, banking, transfers and sales tax — lane notes

Compared the Laravel Livewire pages, controllers, actions and posters with the Go service/HTTP routes and Vue screens. Money stays in integer cents; posting goes through the existing ledger services, edit leases and company dates. No schema changes.

## Manifest rows

- web.bills.index — compared `pages/bills/index` with `BillsView`; list, search, status, open filtering and print links already matched. Added the Laravel `/bills/create` and `/bills/{id}/edit` SPA paths; Go HTTP proof in `internal/web/postingtest/subledger_docs_test.go`. Marked implemented.
- web.bills.show — compared bill detail, line table, totals, post/pay/void/print with the Laravel show page; the route now renders the detail and the Vue test covers the pay flow. Marked implemented.
- web.bills.create — compared vendor, number, reference, dates, memo, per-line account/quantity/price/tax/discount and validation; create now served at the Laravel create path. Marked implemented.
- web.bills.edit — added edit mode to `BillsView` (populate existing lines, leased `PUT /bills/{id}`) and the Laravel edit path; `BillsView.test.ts` proves the update. Marked implemented.
- web.bill-payments.index — built `BillPaymentsView` plus staff `GET /bill-payments` (search, status, payee, paid-from, amount). Marked implemented.
- web.bill-payments.create — added payment form (vendor/employee, payee, number, date, paid-from, method, reference, memo, open-bill apply table) and create-and-post in one transaction (`post: true`), matching Laravel's `BillPaymentPoster` create-then-post. Marked implemented.
- web.bill-payments.edit — added edit mode, leased update/repost and cheque reference validation; route serves the Laravel edit path. Marked implemented.
- web.bill-payments.show — added payment detail with applications, print and cheque print, edit and void. Marked implemented.
- web.bill-payments.batch — added the batch screen and `POST /bill-payments/batch`: one payment per supplier, posted in one transaction. Marked implemented.
- web.assets.create — added asset create/detail screens and asset-category options; form now carries Laravel's description, serial, location, category, auto-depreciation, status, disposal date/notes, notes and active flag. Marked implemented.
- web.assets.edit — added the leased `PUT /assets/{id}`, edit screen and Laravel edit path; accumulated depreciation is never rewritten. Marked implemented.
- web.assets.show — added the asset detail screen with cost, accumulated depreciation, NBV, status, depreciation and disposal actions and the Laravel show path. Marked implemented.
- web.assets.index — compared and kept the register list, per-asset actions and depreciation drafts; added a depreciation-drafts panel and linked entries. Marked implemented.
- web.transfers.index — compared list, filters and actions; added show/addressing and kept the list. Marked implemented.
- web.transfers.create — added the form's missing `transfer_no` input, cross-currency destination amount and Save draft / Post split; posting now goes through the leased action. Marked implemented.
- web.transfers.edit — edit now sends the edit lease; posted transfers remain uneditable. Marked implemented.
- web.transfers.show — added `GET /transfers/{id}` and a detail panel; the Laravel note that the list row and editor are the show surface still applies. Marked implemented.
- web.banking.register — compared register filters (account, from, to, source), running balance and source drill links with `BankingView`; existing Go and Vue tests cover it. Marked implemented.
- web.banking.review — added a For Review queue (`/banking/review`) backed by committed-import lines, with add-to-books, exclude/restore, create-rule and suggested inter-account transfer pairing (`internal/ledger/bank_statement_review.go`). Laravel's split dialog, bulk categorize/pay-bills pickers and rule-covered badges are not ported; row remains in_progress.
- web.tax-returns.index — compared list and agency/code tabs; kept both and added links to the workflow. Marked implemented.
- web.tax-returns.create — added the filing form with agency, number, period, reference, notes, live preview lines, include/exclude checkboxes, adjustments, difference acceptance and save-draft/file. Marked implemented.
- web.tax-returns.edit — edit mode reuses the same form and the leased `PUT /tax-returns/{id}`. Marked implemented.
- web.tax-returns.show — added filed/draft detail with figures, included lines, adjustments, post/void and payments. Marked implemented.
- web.tax-returns.payments.create — added the payment form and nested `POST /tax-returns/{id}/payments`; fields cover date, direction, bank, net, interest, penalty, reference and notes. Marked implemented.
- web.tax-returns.payments.show — added payment detail with post/void. Marked implemented.
- web.customers.statement — added a staff statement screen at `/customers/{id}/statement`: open-invoice/activity switch, date range, report preview, print/download links and email through the existing statement exporter. Difference: the on-screen preview is the account-activity table; the open-invoice preview is produced by the existing PDF/email builder, not duplicated in the screen. Marked implemented.
- web.payroll-cheques.print — added `GET /payroll-cheques/{id}/print` through the single PDF renderer and a print button on the pay-run screen. Marked implemented.
- export.document-payroll-cheque-pdf — the payroll cheque PDF now renders from `internal/reporting` with the cheque-number, payee and bank-account rules of Laravel's `PrintPayrollChequeController`. Marked implemented.
- job.command.depreciation.generate — the schedule and queued path already existed; added the missing `depreciation:generate` CLI command with optional `--company`. Marked implemented.
- job.schedule.depreciation.generate — already registered by `internal/maintenance` at 02:30 UTC; compared and confirmed drafts stay idempotent per asset-month and are never posted twice. Marked implemented.
- job.queued.generate-depreciation-for-company — already a durable jobs fan-out/handler in `internal/maintenance/depreciation.go`; the ledger idempotency tests cover it. Marked implemented.
- job.queued.process-bank-statement-import — left planned: parsing still runs synchronously in the upload request and there is no durable `ProcessBankStatementImport` job or retry row.
- feature.banking / feature.fixed-assets / feature.purchases-ap / feature.tax-statutory — remain in_progress; the pages above are ported but the checklist bullets below are still open.

## Checklist sections 6, 7, 8 and 10

- Third-currency funding inputs in staff forms: not added. The REST/services already accept funding amount/currency, and the Laravel staff forms do not expose those fields, so the Go forms match Laravel; this checklist item remains open.
- Recurring bills and vendor activity: already ported (recurring document routes and `reports.vendor-activity`); no change.
- Payment/cheque output: bill-payment print and cheque print were already mounted; payroll cheque print added.
- Payable suggestions: open-bill matching/suggestion endpoints already existed. Transfer suggestions, split and undo: transfer pairing added; split dialog and its tax-coded expense/deposit path are not ported, so the bullet remains open. Staged posting (staged imports post only at commit) already existed.
- Reconciliation attachments: already supported through the generic attachment API and `AttachmentsPanel` (`document_type=bank_reconciliation`). Reconciliation CSV/XLSX/PDF exports and a saved account preference are not ported; bullet remains open.
- Cheque gaps: cheque staff screens and voiding already existed. Source-linked cheque creation links, sales-receipt links, manual tax overrides and stock calibration are not ported; bullet remains open.
- Asset editing/disposal UI: both added; depreciation drafts are listed and the scheduled job is registered.
- Sales-tax workflow: added live preview, exclusions, adjustments, difference acceptance, filing and void with reason. Differences from Laravel: adjustment accounts are not filtered/labelled the way Laravel's combo excludes the payable account; a saved draft cannot reconstruct previously excluded lines (the preview shows included lines only); tax payments expose the full API fields but the form only surfaces the common amount/interest/penalty fields.
- US 1099 and vendor 1099 boundaries were already ported; no change.

## Authentication

- No auth weakening and no manifest/access changes. New routes reuse the existing sections: bill payments Vendors, assets/register/tax Accounting, review Banking, payroll cheque Payroll, statement Customers. Every new route is tenant-scoped by company slug/ID and appears in the cross-company isolation loop in `TestBillPaymentAssetAndTaxPageRoutes`.

## New fields or tables

- None in PocketBase. `TaxFiling.RecordID` is a JSON projection field only (the native edit-lease id), so `internal/backup` classification is unchanged.

## Mutation checks (copy outside the worktree)

- Broke the review exclude status write (`ignored` -> `unmatched`) in a copy: `TestBillPaymentAssetAndTaxPageRoutes` failed with `excluded line missing`.
- Broke the bill-payment create-and-post branch (`post && false`) in a copy: the same test failed because the payment stayed `draft` and the endpoint returned 201 instead of 200.
