# PocketBase migration: remaining work to parity

**As of 2026-11-27**. This is the to-do list for finishing the Laravel → PocketBase migration and reaching release parity. It is derived from the [migration plan](pocketbase-migration-plan.md), the [release evidence](../migration/release-evidence.md), the [parity manifest](../migration/parity-manifest.yaml), the [QuickBooks parity manifest](../migration/quickbooks-parity.yaml) and the [review](../migration/review-to-date.md). When an item closes, record proof in the release evidence and flip the matching manifest rows. Then tick the item here.

**Out of scope:** Canada, Québec, the UK and French. See branch `pocketbase-ca-uk`.

Parity is reached when `python3 migration/check_parity_manifest.py --release` passes. Every release-blocking row must be `verified`, with a passing test link and an available fixture, and every approval in [Release gates](#18-release-gates-and-sign-offs) must be recorded.

## Where things stand

| Area | State |
|---|---|
| Parity manifest | Staff screens, services, jobs and APIs have test links. Release fixtures and sign-offs remain open. |
| Reference fixtures | 2 of 18 fixture families available (QuickBooks opening balance and full history). |
| QuickBooks importer | 64 of 65 parity cases verified. The real first-company rehearsal is still open. |
| REST v1 | Invoices, credit memos, receipts, sales orders, bills, bill payments, transfers, stock adjustments, tax returns and tax return payments are mounted. |
| MCP | 0 of 42 rows started. |
| Scheduled jobs and commands | 3 of 51 started (edit-lock pruning, integrity schedule). |
| Exports (PDF/XLSX/CSV/XML/ZIP) | 0 of 39 started. |
| Vue staff screens | 57 route records exist, against roughly 360 Laravel web routes. |
| Sign-offs | Product, security, first-company reconciliation and restore rehearsal are all pending. |

---

## 0. Bookkeeping (do first and keep current)

- [ ] Link server tests beside the Vue tests for the `web.*` manifest rows that cite only a mocked-API Vue test, and return a row to `in_progress` when it has none.
- [x] Run `govulncheck ./cmd/lineledger` in CI (the `vulnerabilities` job of `migration-parity.yml`). Not yet run on GitHub.
- [x] Show and edit the invoice `customer_message` (added by migration 1795700400 for MCP proposals) on the invoice screen and PDF, together with `ship_date`, `ship_via`, `fob` and `tracking_no`. An edit that omits the message preserves it, so a message set through MCP is not erased.
- [x] Review each MCP read tool's query for company scope and soft deletes. `internal/web/postingtest/neighbour_test.go` copies a company's books into a second company and requires identical MCP and report answers; `foreign_records_test.go` gives an empty company another company's ids. `list-invoices` labels foreign amounts as home currency, as Laravel does.
- [x] Company settings expose every remaining module switch of `companies.edit` (employees, inventory, fixed assets, estimates, sales orders, purchase orders, recurring invoices and bills, classes, locations, budgets), and the setup wizard asks for the organization type, contribution method and Laravel's twelve module choices. Existing companies are backfilled with every switch on so nothing they could use disappears; new API companies use the migration defaults. Navigation, reports, settings lists and the optional class/location/employee form fields follow the switches, while server routes and stored tags stay intact (Laravel only hides UI).
- [x] Invoice settings screen (`web.settings.invoices`) at the Laravel URL with the Settings-section read gate, owner/admin save gate and company edit lease. Every screen field is editable, `show_template` is stored and honoured, the email sender and default message feed the send dialog and `internal/salesmail`, payment instructions reach the portal, and the default sales account must be a live same-company income account. Saves merge `companies.settings.invoice_settings` without dropping other keys and are serialized under concurrent writes.
- [x] The airy invoice layout is a spacing variant, not a port of Laravel's separate design, and automated invoice email is plain text with the PDF.
- [x] After a contact merge, the merged contact's portal link is deliberately not moved, because it is lasting access for the old address. The survivor is enrolled on its next send.
- [x] Hide the reimbursement Pay button from members without Vendors; the server already refuses.
- [x] Investigate two intermittent test failures seen once each under full-suite load (2026-11-28): a customer portal OTP test returning 403, and an `internal/auth` concurrency test. Both pass on rerun; find the timing dependency instead of retrying.
- [x] Bring the parity manifest up to date. Mark rows already backed by tests as `in_progress` or `implemented` with `tests.link`. The gaps known at that pass included the Vue invoices, bills, payroll, inventory, assets, tax, contacts and QuickBooks wizard routes, plus the staff APIs in `internal/web/*.go`; later tiers closed most of them and each row now carries its own status.
- [x] Refresh the "Implementation status" table in the migration plan. Rows 30–39 and 50–56 don't reflect Phase 3–4 progress.
- [x] Add a CI job that reports the manifest status counts per run, so progress is visible.

## 1. Platform and identity (Phase 1 gate, items 10–16)

- [x] Embed the Vue build in the production binary instead of serving it with `--webDir` (item 10).
- [x] Wire initial site-admin provisioning, invitation commands and portal enrollment to the contact schema (item 11).
- [x] Add a logout-all endpoint and require recent auth for privileged commands (item 12).
- [ ] Optional Turnstile. (Compromised-password screening of staff and portal passwords is done.)
- [ ] Add native reference projections, per-company jurisdiction rules and protected-file routes (item 13).
- [ ] Add API-key, integration and worker authenticators for the remaining services (item 13).
- [x] Company creation and setup: `/welcome` and `/companies/new` create a US company through `POST /api/lineledger/companies`, seed the Laravel US chart, payment methods, payment terms and sales tax atomically, make the creator owner, and route a QuickBooks onboarding company into the import wizard. A user with no company lands on `/welcome`, and a member is sent back to the picker.
- [x] Setup wizard remaining steps: the US eight-step wizard asks for industry with Laravel's recommended-module preset, offers the standard, copy-from-a-membership and minimal chart choices with a live locked-system-account preview, and collects the sales-tax toggle and tax number. Copying authorises the source through live memberships only, never exposes a company the actor cannot open, and creation rebuilds the selection inside one transaction (`web.companies.setup`, `web.welcome.create-company`).
- [x] Organizations list, switch and owner delete: `/settings/companies` lists live memberships, `/companies/{company}/switch` remembers `users.current_company` and records `company_switched`, and the settings danger zone soft-deletes after an exact-name check. Memberships, invitations and API credentials survive, and the caller moves to the alphabetically first remaining company (`web.companies.index`, `web.companies.switch`, `web.companies.edit`).
- [x] The whole company settings page is behind the two-factor step-up (`2fa.confirm`): settings read/write and delete, members, invitations and branding all recheck a fresh confirmation after live membership and role. A non-member still gets the uniform 404. The Vue page preserves unsaved input in session storage, sends the person to `/two-factor-confirm`, and returns them to the same tab; the confirmation window's expiry is tested. The emailed step-up is never accepted where Laravel requires a password (`TestTwoFactorCodeIsNotAPassword`).
- [x] Escape on a changed form asks before leaving. (Signed-in devices can be listed and revoked.)
- [x] Personal settings: browser-local theme, calculator mode and Escape preference (`web.appearance.edit`), per-user/per-company sidebar hiding (`web.navigation.edit`), legal acceptance history (`web.legal.edit`), and the step-up-gated security page with password change and other-session revocation (`web.security.edit`, `web.two-factor.reconfirm`, `web.two-factor.reconfirm.store`).
- [x] CSV import templates for the chart, items, item categories and all ten QuickBooks steps, with Laravel's exact headers and US-only example rows (`web.accounts.template`, `web.lists.template`, `web.migration.template`, `export.import-template-csv`).
- [x] Personal settings shell: appearance/theme (calculator mode and Escape are stored; the Vue calculator/Escape handlers are not built), per-user sidebar, legal history, the step-up-gated security page (password change and sign-out-others), the organizations list and switch. API-key management UI, passkey enrolment and TOTP enable/disable are not offered under the native email-MFA auth decision; individual session revocation is likewise unavailable with stateless native tokens. Public registration and invitation acceptance are delivered.
- [ ] Approve the legal document links and versions (item 14).
- [ ] Verify the operator proxy and network allowlist, managed encryption keys and protected attachment delivery (item 15).
- [x] Mitigate the PocketBase v0.42.3 `tools/cron` shutdown race in the Go executable (review F-09).
- [ ] **Platform gate:** obtain an upstream fix for F-09, upgrade, and verify (items 02, 16).

## 2. Ledger kernel and cross-cutting rules (items 20–26)

- [ ] Finish the remaining domain fields and relations in the schema map, and use the shared sequence allocator for all document numbers (items 20–21).
- [x] Keep generated `REV-` numbers within the 40-character entry-number limit, including a timestamp and collision suffix.
- [x] Port the advisory fiscal-period warnings and the period-override flow (item 23).
- [x] Add staff draft deletion with revision checks and require a same-company customer or vendor on manual control-account lines.
- [ ] Finish source-linked edit parity.
- [x] Add operator export and verification of off-database audit-chain checkpoints and checks for reversal links and residual foreign units.
- [x] Detect cross-contact or cross-company payment applications and inconsistent durable work leases.
- [ ] Add audited retention and purge, QuickBooks import events, payment cache checks, stock integrity checks and bank reconciliation checks (item 24).
- [x] Regional seeding: US company creation seeds the full `AmericanDefaults` chart, the minimal posting core for QuickBooks imports, payment terms, payment methods, the State Department of Revenue agency and the TAX/EX codes, with a Laravel-captured golden comparing every row (`company-defaults-us.json`).
- [x] Reference data: account merge and retirement, account settings beyond the initial fields (including the default tax code in the Vue form), and the payment-term and payment-method read projections (item 25).
- [x] Enforce staff leases for deposit and cheque post and void, fixed-asset depreciation and disposal, and journal-template writes.
- [ ] Add Vue leases to remaining editors, including journal templates, and enforce the rest of the staff write routes (`feature.edit-locks`).
- [x] Reporting dimensions (classes, locations, funds) on all documents and journal lines. Classes, locations and funds are staff reference lists with Vue tabs; invoice, credit-memo, receipt, estimate, sales-order, bill, vendor-credit, purchase-order, expense, cheque, deposit and journal lines store the optional relations, and the invoice/credit-memo/receipt/bill/vendor-credit/expense/cheque posters copy class and location (fund on manual journal entries) onto the GL. The report engine already filters posted journal lines by class, location and fund.
- [x] Attachments on every document type (`web.attachments.*`, `export.attachment-download`).

## 3. Master data and workspace (items 30–31)

- [x] Company settings screen for regional, fiscal, accounting-basis and lock-date settings, owner-only with a staff edit lease (`web.companies.edit`).
- [x] Company settings Members, Invitations and Branding tabs: live member roles and custom sections, last-owner and self-modification guards, audit events and immediate session revocation, invitation create/resend/revoke with expiry and mail, protected workspace and document logo uploads plus brand colors, and public registration/invitation acceptance screens (`web.companies.edit`, `web.invitations.accept`; `feature.roles-sections`, `feature.companies-onboarding`). The 14 reference lists were already delivered.
- [x] Settings lists: create/edit/deactivate for payment terms, payment methods, tax agencies, tax codes and asset categories, with staff edit leases and redirects from Laravel's per-list URLs. Tax code catalog prefill and automatic payable-account setup remain in progress. Item categories stay create-only until the inventory schema gains parent and active fields.
- [x] Journal entry templates: list, create, edit, delete, and create-a-draft through the existing journal service.
- [x] Contacts: add the currency picker to the staff form, plus role changes and the merge UI (`feature.contacts-master-data`).
- [x] Dashboard widgets, section-aware global search and shell navigation (`web.dashboard.*`, `web.navigation.*`; `internal/web/workspace.go`, `web/src/views/StaffHomeView.vue`, `web/src/components/AppShell.vue`). The dashboard renders cash/bank balances, AR and AP totals with overdue counts, month- and fiscal-year-to-date profit, recent activity, shortcuts and the QuickBooks resume banner, each gated by live section access. Search covers contacts, document numbers, accounts and items, capped at five per group with soft-deleted and cross-company rows excluded. The navigation hides sections the member cannot open, in Laravel's group order.
- [x] Insights card and history (`web.insights.*`).
- [x] Recurring journal staff CRUD, journal-template snapshots, and scheduled draft generation.
- [x] Recurring journal screens (`web.recurring-journal.*`): list, create (including copy from a journal-entry template), edit, show, pause/resume and delete.
- [x] Account history/register.
- [x] Manual opening-balance workspace (`web.opening-balances.*`, 7 routes). The owner can set the as-of date, edit trial balance targets and opening receivables, payables, checks and deposits, preview CSVs, and finalize or reopen the workspace. Bank reconciliation receives the posted opening lines.
- [x] Site-admin tenant lifecycle, restrictions, mail and support (`web.admin.*`, `web.support.*`; `feature.admin-support-operations`).
- [x] Budgets (`web.budgets.*`): list, create, edit and delete with class/location scope, prior-year-actuals and copy seeding, duplicate, and the staff edit lease (`web/src/views/BudgetsView.vue`).

## 4. Inventory (item 32)

- [x] Item types, packages/components, product account defaults and the staff tax-default editor.
- [ ] Decide whether to keep Laravel's duplicate-SKU behavior.
- [x] FIFO and weighted-average stock layers, stock adjustments with void, valuation/history queries and stock-to-ledger comparison.
- [x] Post tracked item and bundle sales against component stock and cost layers.
- [x] REST v1 `stock-adjustments` (6 operations).

## 5. Sales and AR (item 33)

Staff APIs exist for invoices, credit memos and customer receipts, with Vue invoices and credit-memo screens. Credit-memo lines accept a quantity from -1,000,000 to 1,000,000 (the staff form allows 0; the API refuses 0). A memo whose pre-tax subtotal, or tax-inclusive total, is zero or less is refused before it is saved. A negative-quantity line posts as a credit to its account.

- [x] Estimates and conversion (`web.estimates.*`): list/create/edit/show screens at the Laravel paths, discounted lines with primary and secondary sales tax, accept/reject/expiry, soft delete, a staff edit lease, and conversion into a draft invoice or open sales order through the existing document services.
- [x] Sales order screens with fulfilment and cancellation (`web.sales-orders.*`): list/create/edit/show at the Laravel paths, item and account lines with quantity, price, discount, primary and secondary tax, class/location, terms and sales rep; partial-quantity fulfilment into a draft invoice through the existing service, cancel, delete draft, print, and a staff edit lease on the editor and all actions.
- [x] Sales receipt list, create, show, and edit screens, staff posting and void, and draft soft deletion.
- [x] Sales receipt print and PDF (`web.sales-receipts.print`, `export.document-sales-receipt-pdf`).
- [x] Full invoice, credit-memo and receipt screens, including application, refunds, partial and overpayment, and credit reallocation (`web.invoices.*`, `web.credit-memos.*`, `web.receipts.*`).
- [x] Scheduled reminder tier selection, consent recheck, and durable SMTP dispatch.
- [x] Invoice templates and form styles (`web.invoice-templates.*`, `web.lists.form-styles`): settings CRUD with the staff edit lease, per-invoice style selection, template application when creating an invoice, and PDF layout, logo, accent and footer overrides.
- [x] Invoice reminder worklist and configurable statement-column screens (`web.reminders.*`).
- [x] Scheduled invoice and bill generation with unique occurrences and invoice posting modes.
- [x] Staff CRUD for recurring invoice and bill schedules, with tenant validation and draft-only bills.
- [x] Recurring invoice and bill staff screens (`web.recurring.*`): list, create, edit, show, pause/resume and delete.
- [x] Manual recurring generation ("Generate now") for journal, invoice and bill schedules with the scheduled job's occurrence uniqueness and posting modes, plus generated-entry/document lists and status-only pause/resume.
- [x] Invoice and statement email with the customer opt-in rule, To/CC/BCC, Reply-To from invoice settings, Laravel's subject and message templates, the portal link and the PDF attachment. Recurring post-and-email now uses the same sender and records a durable delivery receipt; a refused or failed send is not marked delivered. Card payment links remain out of scope.
- [x] Foreign invoice and credit-memo rate locks, receipt and refund FX, void reversal and home-currency AR aging.
- [x] REST v1 `invoices` (including `customer_po`, `sales_rep_id`, `terms_id`, and edit leases), `credit-memos`, `receipts` and `sales-orders` (29 operations, including invoice and credit-memo refunds). Posted invoices, credit memos, and receipts can be edited and reposted in place. Receipt refunds record `refunded_cents`, card refunds, and cheque refunds. Sales orders store items, tax codes, and terms, and fulfillment invoices use the company time zone. Invoice and credit-memo lines store items and primary and secondary tax codes, and posting credits each agency's payable account. `form_style_id` accepts a company form style and the invoice PDF honours its layout, logo, accent and footer. Tracked items and bundle components post inventory and cost of goods sold. Credit memos return tracked items.
- [x] Per-line discounts (and invoice markups) on invoices, credit memos, sales orders, sales receipts and bills, matching `TaxCalculator::line`: gross truncates toward zero, markup and discount round half away from zero, the discount clamps to the base, and tax is charged on the discounted subtotal. The stored subtotal and posting/repost/void legs use the net amount; a discounted estimate converts instead of being refused. The staff forms expose the percentage inputs and previews; REST v1 keeps Laravel's request shape, which does not carry these fields.
- [x] Accept negative unit prices on invoice lines (discount lines) when the pre-tax subtotal stays positive, like Laravel's `lines.*.unit_price_cents` (min −999,999,999,999) and InvoiceLineRules. Invoices, bills and sales orders share the same signed Go line validator: a negative line stores a negative subtotal and tax, and invoice/bill posting flips the income or expense leg and both tax legs. REST v1 invoices accept the negative bound and refuse a net credit with `422` on `lines`; REST v1 bills and sales orders keep Laravel's `min:0` request rule while their save actions accept dated discounts from the staff screen.
- [x] Soft-delete draft documents (`deleted_at`) instead of removing the row, and filter `deleted_at` in every reader of those collections. Invoice, credit-memo, receipt, bill, bill-payment, sales-order and transfer drafts keep their numbers; staff lists, REST v1, aging, applications, fulfillment, leases, integrity and QuickBooks reconstruction ignore them.

## 6. Purchasing and AP (item 34)

Bills, foreign bills, bill payments with realized FX, and expenses are done.

- [x] Port InvoiceReconciler and BillReconciler: `reconciled_cents` on invoices and bills, closing document balances the ledger already settled outside payments (write-off journals, vendor credits and credit memos netted in the GL) without posting, never below the contact's GL balance, and `releaseExcessReconciliation` when a credit memo, vendor credit or cheque is voided.
- [x] Purchase orders and receipt-to-bill conversion, and vendor credits (`web.purchase-orders.*`, `web.vendor-credits.*`).
- [x] Employee reimbursements (`web.reimbursements.*`): list, create, detail, edit/repost, pay, void, delete draft and print under the Employees section. Lines post to Employee Reimbursements Payable; an employee contact's currency still flows through the shared bill-currency path, as in Laravel, although the reimbursement form has no currency controls.
- [x] Per-line bill tax codes and agency attribution, including recoverable foreign input tax. Uncoded foreign bill tax stays outside returns.
- [x] Foreign unapplied amounts and third-currency funding in AR and AP posting services and REST v1.
- [ ] Third-currency funding inputs in staff forms.
- [x] Payment-method links on bill payments and receipts in the write forms.
- [ ] Recurring bills, vendor activity, and payment/cheque output (`export.document-bill-payment-cheque-pdf`).
- [x] REST v1 `bills` and `bill-payments` (12 operations). List, show, create, update, post, and delete are mounted, including foreign-currency bills, posted repost, item lines, and `terms_id`. Coded bill lines carry recoverable amounts to the filing agency.

## 7. Banking and currency (item 35)

Reconciliation, statement import (CSV/XLS/XLSX/OFX/QFX/QBO/PDF), rules, match/commit, record-as-journal, bill payment from a statement line, and pay-now expenses are done.

- [x] Account register and transfers (`web.transfers.*`; REST v1 `transfers`). REST v1 list/show/create/draft update/post/delete are mounted for home-currency and foreign bank transfers. The staff screen lists, creates, edits, posts, and voids them, and the account register shows a running balance, date and source filters, and a link to the source document. Cross-currency posting locks both rates and recognizes the home-currency difference. There is no separate transfer show page.
- [x] Remaining statement formats: legacy BIFF8 XLS and PDF via poppler. Password-protected Excel workbooks are refused like Laravel's OpenSpout reader, which has no password option, so no password is accepted, stored, or logged.
- [x] Raw statement file storage in the protected `bank_statement_imports.file` field, downloadable only through the tenant-authorized `/original` route for remapping and audits.
- [x] Payable and transfer suggestions, split, undo, and staged posting.
- [x] Reconciliation attachments, exports and saved account preferences.
- [x] Cheque and deposit staff screens (`web.cheques.*`, `web.deposits.*`): list/create/edit/show at the Laravel paths, cheque lines with account, description, amount, tax codes and class/location, deposit lines from the Undeposited Funds sales-receipt picker plus manual account lines with class/location, post, void, delete draft, cheque print, and a staff edit lease on the editor and all actions.
- [x] Cheques: print at the pre-printed stock coordinates of Laravel's `config/cheque.php`. (Void date, links, tax overrides and calibration are done.)
- [ ] Bills and reimbursements: tax codes and manual tax overrides in the form, kept on the line.
- [ ] Rate provider sync and rate health (`job.*.rates.fetch`, `job.*.rates.health`) and the staff rate-management UI.
- [x] Period-end unrealized FX revaluation and next-day reversal through the staff command.
- [x] Revaluation history and workflow UI.
- [ ] FX support in the remaining document posters.

## 8. Assets, budgets and nonprofit (item 36)

- [x] Vue asset editing with edit leases, plus disposal UI, depreciation drafts and the scheduled job (`job.*.depreciation.generate`).
- [x] Budget vs. actuals, including the budget's class/location scope when the report does not choose one (`internal/reporting/budget.go`).
- [x] Funds and restricted accounting, grants and recognition, donations, member dues and membership reports (`web.donations.*`, `web.grants.*`, `web.members.*`, `web.lists.membership-levels`; `feature.nonprofit-membership-fundraising`). Donations post to the deposit account and credit donation revenue, deferred restricted liability or fund-tagged revenue; voids reverse on the company's current date. Grants post awards, recognize deferred revenue and reverse on void. Membership levels, members, dues invoices through the existing invoice service, auto-renew schedules and the scheduled generation path are server-tested; five reports are compared with a Laravel golden. Official donation receipts stay retired.

## 9. Payroll and employee portal (item 37)

- [x] Staff payroll screens: pay-run list, create and calculated preview with post/void, and employee profiles with recurring items and encrypted tax IDs (`web.payroll.*`, `web.pay-runs.*`).
- [x] Payroll schedules, time-entry integration, time-off policies and requests (`web.payroll-schedules.*`, `web.time-*`): pay schedules and their next open period, staff time entries with billable customer/rate/class/location and approval, approved-time pulls into a pay run with weekly overtime split and a pay-once claim plus void release, time-off policies with caps/carryover/default assignment, the two-level request decision with generated per-day entries, balance projection and staff calendar. Approved billable time bills onto one Draft invoice per customer through Laravel's item/rate/account/tax/description defaults with a conditional one-time stamp; the edit panel shows the newest 20 company-scoped audit rows; manager approval and final decisions enqueue deduped payroll/employee mail through `ll_outbox` with send-time recipient checks; employee profiles store the designated approver and explicit policy assignments; the generic payroll settings screen saves the weekly overtime threshold used by the pull. Remaining: the employee-portal submission notice and the pay-stub/cheque PDFs.
- [x] Scheduled and manual calendar-cycle time-off accrual and carryover (`job.*.payroll.accrue-time-off`).
- [x] Staff profile and recurring item saves, manual earnings, year-to-date balances and recurring deduction limits, pay-run posting and voiding, policy accruals and settlements, and payroll cheque accounting.
- [x] Payroll cheque and pay stub PDFs (`export.document-payroll-cheque-pdf`, `export.document-pay-stub-pdf`). The pay-stub preview and portal PDF are done; the payroll-cheque print route remains.
- [x] Employee portal: record permission matrix and self-service (`web.employee-portal.*`, `export.employee-portal-pay-stub-pdf`). The employee signs in with native email OTP (five requests per mailbox and client address per fifteen minutes, plus PocketBase's native per-IP auth limit), sees only their own year-to-date, balances and posted/paid pay statements, downloads an own-statement PDF, edits only the mailing address, logs pending time in a calendar or list with history, and requests/withdraws time off with the designated-approver notice through `ll_outbox`. Staff can send the Payroll-section portal invite and preview the same pay-stub PDF. Every request rechecks the live contact, active payroll profile, active company and Payroll section. Differences: no portal password, no TD1/W-4 claim fields (the US port has no such columns), the company lock date blocks a portal time entry (Laravel does not check it), and logout rotates the portal token to end the server session.
- [x] Employee portal optional password, as in Laravel (owner decision 2026-11-28).
- [x] Payroll posting account backfill.
- [x] Keep employee tax IDs encrypted at rest and out of logs.
- [x] Time: bill approved time onto an invoice, the per-entry history panel, time-off request notifications, the designated approver, per-employee policy assignment, and the payroll settings screen (weekly overtime threshold).
- [x] The payroll pages follow the company payroll switch (`features_payroll`).
- [x] Invoice lines keep a service date, and time billed onto an invoice carries the date worked.
- [x] Deleting a draft invoice or voiding one releases the time billed on it, unlike Laravel (owner decision 2026-11-28).
- [ ] US payroll (federal/state withholding, FICA, W-2) — after parity.
- [ ] After parity: make the company accounting basis (`settings.accounting_basis`, set in company setup and settings; Laravel has no such setting) the default cash/accrual basis for reports, still overridable per report.

## 10. Tax and statutory (item 38)

- [x] REST v1 `tax-returns` and `tax-return-payments` lifecycle, including prepared and filed snapshots, adjustments, exclusions, overlap checks, locks, remittance and refund accounting, and reversal.
- [x] Align the staff sales tax return workflow and verify the REST lifecycle against the Laravel oracle.
- [x] Allow the staff tax-code editor five decimal places to match storage.
- [x] US vendor 1099 tracking, payment totals and threshold boundaries.

## 11. Reports, documents and inbox (item 39)

Trial balance, aging and accrual financial statements are available. Staff Profit and Loss and Balance Sheet APIs support prior-period and prior-year comparisons.

- [x] Staff Report Center catalog and shared report parameters, table output, and drill-through.
- [x] Staff General Ledger, Transactions, cash and accrual Income Statement, Cash Flow, Cash on Hand, AR/AP aging and open documents, Inventory Stock Status, and Sales Tax report APIs with Laravel golden comparisons. The same oracle verifies Inventory Valuation, stock movement and the generic Payroll Register.
- [x] Staff Sales by Rep and its account/document drill-through. The Laravel oracle also covers the available document types in customer, item, and vendor reports.
- [x] Staff Budget Overview, Budget vs. Actual and monthly comparison, with budget setup through the staff API and Laravel golden comparisons.
- [x] Staff contact statements, Vendor Activity, Unattributed AR, directory lists and Profit Insights with Laravel golden comparisons.
- [x] Staff saved reports, favourites, management package execution and combined statements with live access checks.
- [x] CSV and XLSX downloads for staff reports available through the report engine, including saved and combined reports.
- [x] Complete the report catalog with membership and fundraising reports: donations by donor and fund, grants summary, membership roster and dues revenue by level, each with a Laravel golden comparison and the company feature gate enforced server-side.
- [x] Open purchase orders report and vendor credit activity in purchase reports.
- [x] Include pay-now sales in Sales by Customer, Sales by Customer (Detail), and Sales by Item.
- [x] Generic Vue report catalog and viewer at the Laravel report paths, with URL filters, drill-through and CSV/XLSX exports.
- [x] Laravel golden comparisons for nonprofit statement presentation, forecast detail and the audit log.
- [x] Inline PDF printing for available reports in the Laravel print registry (`web.reports.print`).
- [x] Saved report, report group and report email schedule screens (`web.reports.memorized`, `web.report-groups.index`, `web.report-groups.edit`): memorized-report list/create/edit/delete with favourites and group membership, saved group create/delete, schedule create/edit/delete with send history, and combined report group list/create/edit/delete with company membership.
- [x] Complete management package screens and the remaining specialized report controls (`web.reports.management`, `web.reports.*`).
- [x] Download management packages as PDF and memorized groups as ZIP (`export.management-package-pdf`, `export.memorized-group-zip`).
- [x] Scheduled report email for saved reports and groups, with live owner access, CSV/XLSX attachments and durable send history (`job.*.reports.send-scheduled`).
- [x] Staff PDFs for invoices, credit memos, estimates, sales orders, sales receipts, customer receipts, bills, reimbursements, bill payments, bill-payment checks, purchase orders, vendor credits, and checks (`export.document-*`).
- [x] Customer statement print and downloads for open invoices and activity (`export.statement-customer-*-pdf`).
- [ ] Export coverage for pending reports and the remaining PDF types (`export.report-*`, payroll and portal documents).
- [x] Document folders, the inbox with OCR, review and promotion, and inbound email (`web.documents.*`, `web.inbox*`, `web.inbound-email.*`; `job.queued.process-inbox-item`).
- [x] Inbox category suggestions: normalized descriptions and merchant keys, as in Laravel.
- [x] Proof downloads and verification pages (`export.proof-evidence-zip`, `web.verification.*`, `job.command.proof.generate`).

## 12. Portals, public pages and completion (item 40)

- [x] Customer portal: invoices, statements and PDFs (`web.portal.*` 9, `export.statement-portal-pdf`, `export.document-portal-invoice-pdf`). Pay now is available for eligible USD balances when `payments_enabled` is true.
- [ ] 36 public docs and manual pages, the welcome and home pages, and the CSP report endpoint (`web.docs.*`, `web.welcome`, `web.csp-report`).
- [x] Public docs render tables, figures and callouts from the Blade source. An authenticated `/` sends a single-company member to that dashboard and a multi-company member to the picker; Laravel's session current-company choice is not in `/me` yet, so the home row stays `in_progress`. `/welcome` still waits on company setup.
- [ ] Bilingual notification copy and support tickets.
- [x] Three legacy redirects (`redirects.*`).
- [x] Every first-party route has a replacement, a redirect or an approved retirement.

## 13. API, MCP, jobs and integrations (Phase 4, items 50–56)

- [ ] **REST v1:** finish the remaining 33 operations listed in sections 4–10. Then run the black-box response comparison against Laravel and replace the shared section gate with a gate per API-key ability (`fixtures.api-v1`).
- [x] **MCP:** both servers on API-key and OAuth transports (Fosite with PKCE), 20 read tools, 5 propose/confirm write tools, 7 resources and 4 prompts. Writes need both operator and company opt-in (`mcp.*`; `fixtures.mcp`; `package.passport-oauth`, `package.passport-device`, `package.mcp-transport-paths`).
- [x] **Durable jobs and outbox framework:** lock `ll_jobs`, `ll_job_runs`, `ll_outbox` and `ll_ingress_events` and add dedupe, fenced leases, attempts, delivery receipts and missed-window catch-up.
- [ ] Finish porting the 13 schedules and 10 queued jobs (`job.*`; `fixtures.jobs`). Durable FX fetch and health, security and failed-job scans, and depreciation draft generation are running.
- [x] Operator email alerts for failed jobs and the security monitor.
- [x] **Stripe Connect:** owner onboarding and disconnect, signed webhooks with durable receipts, USD portal Checkout and ledger posting (`web.settings.stripe.*`, `web.stripe.*`, `web.portal.pay`).
- [x] The setup wizard asks for industry, presets Laravel's recommended modules, offers the standard/copy/minimal chart and review, and collects the sales-tax choice.
- [ ] **Mail:** PocketBase MailClient for all product email, with original English subjects and links. Inbound email webhook.
- [x] **Tenant bundle commands and screens:** owner backup and download, verified staff restore from the picker and setup wizard, fenced export and restore jobs, and the daily expiration job. Downloads recheck the company, permissions, and both expiry dates. See the tenant bundle section in [release evidence](../migration/release-evidence.md).
- [x] **Tenant restore coverage:** signed PocketBase bundles round-trip a company that uses every feature, and it can continue working after the restore. Restore refuses Laravel ZIPs before import.
- [ ] **Operator CLI:** audit verify, controlled repairs and backfills, storage check, app upgrade, and manual job replay (28 `job.command.*` rows; `export.tenant-backup-zip`, `export.tenant-restore`; `fixtures.tenant-bundle`).
- [ ] Contract and retry drills: duplicate and out-of-order provider events, killing workers mid-claim, and ambiguous SMTP results (item 56).

## 14. QuickBooks onboarding (Phase 5, items 60–67)

- [ ] Wire company creation into the wizard ("Start fresh" or "Import from QuickBooks").
- [ ] Finish the remaining comparison cases and the production-scale and interrupted-retry fixture (`fixtures.large-qb-import`).

## 15. Reference fixtures still to build (item 01)

Each family must be marked `available` before the release check passes:

- [ ] `public-smoke`, `identity`, `role-matrix`
- [ ] `mixed-currency-us`, `us-payroll`
- [x] `us-1099`
- [ ] `restricted-funds-cross-company`, `portal-customer`
- [ ] `large-qb-import`, `tenant-bundle`
- [x] `reports-golden` for the staff reports covered by the oracle.
- [ ] `api-v1`, `mcp`, `jobs`, `files-inbox`

## 16. Package and framework retirements

Each needs a native replacement test or an approved retirement:

- [ ] `package.fortify-auth`: native PocketBase auth (mostly done; record the proof).
- [x] `package.passkeys`: the owner moved it to after parity and setup (2026-11-29).
- [ ] `package.livewire-flux`: retired once every screen is in Vue.
- [x] `package.passport-oauth`. (`package.passport-device` retired by the owner, 2026-11-29.)
- [ ] `package.mcp-transport-paths` and `package.redirects-health`.

## 17. Deployment and operations (Phase 6, items 70–73)

- [ ] Future feature, after parity and setup: passkeys for staff sign-in. API keys and AI app approval keep asking for the password.
- [ ] Squash the PocketBase migrations once PHP parity is reached: either one baseline migration or one per topic (identity, ledger, sales, purchasing, banking, payroll, and so on). Do it before the first production install. Production starts from an empty volume, so nothing deployed depends on the intermediate steps; after launch, squashing would break existing installs. Fold the ordered lists in `migrations/migrations_test.go` into the new baseline, and re-run the fresh-install, round-trip and schema-map checks.
- [ ] Reproducible multi-arch (amd64 and arm64) images with pinned print, parse and font tools, plus a `next` channel.
- [ ] Run the Docker Engine Compose runtime on a VM with resource limits, disk monitoring and graceful worker drain.
- [ ] Hourly backups to a separate bucket: keep 48 hourly and 30 daily. Run a timed restore on a new VM (recovery point ≤ 1 h, recovery time ≤ 4 h).
- [ ] 30-minute load test at twice the expected peak, including an import, a scheduler tick and a backup. Require zero lost or duplicate writes, p95 ≤ 2 s for commands and ≤ 10 s for reports.
- [ ] Independent acceptance from accounting, security (tenant matrix), integrations, support and operations.
- [x] Runbooks: onboarding, credential recovery, rate and mail health, backup and restore, cheque printing, tenant export, provider reconnection and PocketBase upgrades. See [operator-runbooks.md](operator-runbooks.md); unfinished items are marked TODO.

## After parity: rehearsals and live checks

Decided 2026-11-28: every rehearsal and live check waits until the parity check is finished.

- [ ] Send real email through SMTP and run full browser journeys for sign-in, recovery, OTP, invitations and both portals (items 12, 15).
- [ ] Run the clean-VM install as the Phase 1 readiness gate (item 16).
- [ ] Rehearse Stripe Connect in test mode (confirm the pinned API version, when the fee becomes available, and that a late event after deauthorization can still be read) and reconcile a hosted Checkout, its PaymentIntent, fee and recorded receipt (`fixtures.portal-customer`).
- [ ] Browser-test both wizard modes: templates, resume, partial success and full history.
- [ ] Rehearse once end to end on the real exports with the exact release image (`reconciliation.first_company_rehearsal`). Record elapsed time, peak disk and reconciliation.
- [ ] Rehearse a live MCP client over OAuth.
- [ ] First GitHub run of the CI shards and the vulnerability job (needs a push).
- [ ] Click through every ported screen in a browser.

## 18. Release gates and sign-offs

| Gate | Threshold | Owner |
|---|---|---|
| QuickBooks compatibility | Both modes and every parity row pass against the Laravel reference | Engineering |
| Accounting reconciliation | Zero unexplained cent, quantity or aging differences for the first company | Owner and accounting |
| Tenant isolation | Zero cross-tenant reads or writes across collections, queries, files and commands | Security |
| Recovery point and time | ≤ 1 h data loss, ≤ 4 h to restore | Operations |
| First-company posting pause | ≤ 2 h from final QuickBooks export to open for posting | Operations and owner |
| Product approval of staff, portal and recovery flows | Recorded | Product |
| Security approval of email MFA, recovery and operator controls | Recorded | Security |
| `check_parity_manifest.py --release` | Passes | Engineering |

## 19. Launch and legacy retirement (Phases 7–8)

- [ ] Launch the first company (items 80–85): fresh instance, final QuickBooks export at the posting boundary, import and sign-off, activation, then post-activation checks.
- [ ] Close stabilization after the first month-end close and first bank reconciliation (item 90).
- [ ] Remove PHP images, Laravel queue and schedule roles, the Livewire build, Fortify/Passport and the MySQL config. Keep selected oracles as fixtures (item 91).
- [ ] Close the scope register. Run a final fresh install and an upgrade from a restored first-release snapshot (item 92).

---

## Suggested order

1. **Bookkeeping (section 0).** It makes the true gap measurable.
2. **Platform blockers.** Fix the cron race, embed assets, and run the SMTP and browser journeys. These gate everything else and don't depend on domain work.
3. **Close out what's partial**, in this order: AR to parity with AP (including FX), edit leases in Vue, attachments and dimensions, then transfers. Finishing these turns many `in_progress` rows into `verified`.
4. **Large untouched domains.** Reports and exports come first, because nearly every other domain and the reconciliation sign-off depend on them. Then payroll, tax and statutory, nonprofit, and the portals.
5. **Phase 4 surfaces.** Finish REST v1 alongside each domain, then build the jobs and outbox, followed by MCP and Stripe.
6. **Fixtures alongside each domain**, not at the end. The release check needs all 16 remaining families.
7. **Rehearsal, operations hardening and sign-offs**, then launch and retirement.
