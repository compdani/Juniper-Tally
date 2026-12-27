# Upstream backport review: 1.4.5 to 1.6.0

Reviewed 2026-12-27 against `main` at `7e5ea3bd`.

Upstream: <https://github.com/lineledger/lineledger/releases/tag/v1.6.0>

## Scope and method

- This app is a Go/PocketBase/Vue rewrite based on upstream 1.4.4 (Laravel), so nothing can be cherry-picked. Every item has to be reimplemented.
- **US only.** Canadian and Québec payroll, taxes, forms and charity rules, UK VAT, and French fixes are out of scope.
- Bugs marked "found here" were found by reading the Go code. Items not listed under "Done" have not been reproduced with a test yet.
- Item numbers are stable, so use them to pick work. 42 and 48 are unused.
- Size: **S** = one or two functions, **M** = several files, **L** = migration plus UI.
- "From" is the upstream release with the matching change.

## Done

Implemented 2026-12-27 with tests: **38, 39, 40, 41, 24 and 1-8** (committed in `6dfd2da3`), then **9, 14, 17, 22 and 43-47** (committed in `cb995604`), then **10-13, 15, 16, 18-21 and 23** (committed in `998eb648`), then features **26, 28, 29, 52 and 53** (not yet committed). The tables below keep the original findings. Where the result differs:

- **38:** `payroll:check-accounts [company]` lists unrelated accounts payroll already posted to. It only reports.
- **41:** Only the customer portal was affected. The employee portal already checked the mailbox.
- **24:** API keys never see payroll names or memos. Contact statements and balances, and paychecks imported from QuickBooks, are not masked.
- **1:** Saved lines keep their amounts until the document is saved again.
- **2:** Posted invoices that already had a discount keep their tax (`invoices.tax_after_discount`). Drafts switch when saved.
- **5:** Moving a document, or cutting its total, also gives back credit that automatic reconciliation had used on it.
- **6:** A bank transaction id repeated in one file is still a duplicate. Files committed before the fix are still recognized, so a repeat they skipped is not brought back.
- **7:** The API doesn't send line ids, so its lines are matched by item, account and description. Editing an invoice above the ordered quantity is not refused.
- **8:** Purchase orders ignored line discounts on bills entirely. They now carry them, shared by quantity.
- **9:** If the books are now locked for the statement's month, the correction is refused. It used to post today instead.
- **10:** Any journal line on a tax agency's payable account counts, with or without a tax code, because the return counts it too.
- **11:** Closed amounts are also given back when a manual journal or customer refund uses up the credit.
- **12:** Applies to generated drafts and to months posted from the asset page. Selling or retiring an asset still ignores drafts that aren't posted yet.
- **13:** Covers every document that has a fund, not only sales receipts and expenses.
- **14:** Covers invoices and sales receipts, not credit memos. A free invoice shows as paid. It gets a journal entry only when there is a discount or stock cost to record. A sale already in the ledger can't be edited down to nothing; it has to be voided.
- **15:** Stock already received keeps its saved unit cost. Its last unit out takes whatever value is left.
- **16:** Lines that didn't change keep their stock as it was. Cutting a bill below what has already been sold is still refused.
- **18:** Applies to purchase reports too. Foreign documents count at the rate they posted at.
- **19:** A document or payment voided later still counts on the earlier date.
- **20:** The portal shows one total per currency, less unused credit. Online payment still charges open invoices in full, and the page says so.
- **21:** An import with dates like 01/05/2026 throughout now asks for the date order, with the detected columns filled in. Saving a profile avoids the question next time. A separate DR/CR marker column beside an unsigned amount is still not read.
- **23:** The guard applies to contacts with a foreign currency; contacts without one can still be billed in any. Leftover value on an emptied foreign account goes to Exchange Gain/Loss for good, but receivables and payables wait until no documents are open in that currency.
- **22:** Only the REST API was affected. `customer_po` on invoices, and `reference` and `payment_method_id` on receipts, are kept too. A credit memo's customer message, which the API can't send, was erased by every API edit and is now kept. Bills and other documents still clear what is left out.
- **43:** There is no separate no-reply setting. To send from `no-reply@`, make that the sender address.
- **47:** Also covers vendor credits. It fills only lines without an account, when the vendor is chosen.
- **Extra:** Global search never returned journal entries. It does now.
- **26:** The refund posts a credit memo and its refund together, dated and paid from the account you pick.
- **28:** Off by default, and does nothing until the server has outgoing mail. Statements can also be sent or resent from a posted run. The PDF isn't password protected.
- **29:** Works for voided returns, as it already did for drafts. A deleted return is hidden but its journal entries stay, and its number can be used again.
- **52:** An expense that began as an inbox receipt is kept and goes back to being unmatched. Everything else the import created is voided.
- **53:** The invoice amounts must add up to the whole deposit. Overpayments still go through Receive payment.

## Suggested order

1. **Wrong postings and access:** done.
2. **Small fixes:** done.
3. **Remaining bugs:** done.
4. **Features:** 52, 53, 26, 28 and 29 done, then whichever others are wanted.

## A. Bugs found here

### Fix first

| # | From | Problem | Code change | Size |
|---|---|---|---|---|
| 38 | 1.5.9 | Payroll looks up its accounts by number, and several setup charts use those numbers for something else. With the construction chart, wages post to 6200 "Tools & Small Equipment" and employer tax to 6210 "Vehicle & Fuel". The freelancer chart has 6200 "Contract Labour & Outsourcing", real estate has 6210 "Vehicle & Travel", and two charts have 2420 "Tips Payable". The pay run screen always sends no wage or clearing account, so the number lookup is used. | Mark payroll's own accounts and resolve by that mark, creating one under a free number when the usual one is taken (`payroll_accounts.go`, `payrollAccountInTx` in `payroll_ytd.go`). Add a check that lists unrelated accounts already posted to. Applies to the generic US payroll; no Canadian rules involved. | M, migration |
| 39 | 1.5.7 | In For Review, a line with a possible match can still be added as a new entry, which counts the money twice. There is no Confirm match or Not a match action. | Refuse to record a `suggested` line until it is resolved (`bank_statement_record.go`); add both actions to `banking_review.go` and `BankingReviewView.vue`; cover split, bulk categorize and transfer pairing. | M |
| 1 | 1.6.0 | Quantity x price drops fractions of a cent (2.5 x 33.33 gives 83.32, not 83.33). | Round to nearest in `sales_line_tax.go` and `bill_taxes.go`; match the Vue previews; leave saved lines alone. | S |
| 2 | 1.6.0 | A discount on the whole invoice doesn't lower its sales tax. | Spread the discount over the lines before tax in `sales_ar.go`; flag old invoices so they keep their totals. | M, migration |
| 3 | 1.5.8, 1.6.0 | Vendor credits post non-recoverable sales tax to the tax agency instead of reducing the expense. | Reuse `billLineTaxLegs` in `vendor_credits.go`. | S |
| 4 | 1.6.0 | A customer payment already on a deposit can be voided or changed. | Add the deposit check to receipt save and void in `sales_ar.go`. | S |
| 5 | 1.6.0 | A paid invoice or bill can be moved to another contact, and a paid bill can be cut below its payments. | Add guards in `sales_ar.go`, `purchasing_ap.go`, `document_refund.go`. | S |
| 6 | 1.6.0 | Of two identical transactions on one bank statement, the second is marked a duplicate and can't be recorded. | Count occurrences in `bank_statement_import.go` and at commit; keep earlier imports recognizable. | M |
| 7 | 1.6.0 | Editing an invoice or bill drops its link to the sales or purchase order, so the order can be billed twice. | Carry line links through a save. | M |
| 8 | Found during review | A fixed-dollar line discount is applied in full on every partial invoice from a sales order. | Prorate it in `sales_orders.go`; check `purchase_orders.go` too. | S |

### Books and periods

| # | From | Problem | Code change | Size |
|---|---|---|---|---|
| 9 | 1.6.0 | Correcting or undoing a reconciliation's service charge or interest reverses it today, not in the statement's month. | Use the entry's own date in `bank_reconciliation.go`. | S |
| 10 | 1.6.0 | Manual journals can change a filed sales tax period, and a vendor credit edit can slip past the check. | Add the filed-period check to journal paths; check old lines before deleting them. | M |
| 11 | 1.6.0 | "Close settled balance" can include future-dated documents, mixes currencies, and isn't undone when a credit is reduced. | Fix filtering and release logic in `document_reconciliation.go`. | M |
| 12 | 1.6.0 | Depreciation is wrong after changing an asset's cost, salvage value or life midway. | Spread the remaining value over the remaining life in `depreciation_drafts.go`. | S |
| 13 | 1.6.0 | Funds are dropped when sales receipts and expenses post. | Carry the fund onto journal lines. | S-M |
| 14 | 1.6.0 | A $0.00 sale is refused. | Allow zero-total invoices and receipts. | S |
| 46 | 1.5.4 | Voiding a manual journal that touched a tax payable account inflates both tax collected and tax paid on the return. The net is right. | Classify the reversal by its original entry in `tax_filing.go` (`classify`); check the Sales Tax report. | S |

### Inventory

| # | From | Problem | Code change | Size |
|---|---|---|---|---|
| 15 | 1.6.0 | Bill stock cost is rounded per unit (3 for $10 is valued at $9.99). | Keep the line total as the layer value. | M |
| 16 | 1.6.0 | A posted bill can't be edited, even its memo, once any of its stock is sold; a memo edit on a sale can change its cost. | Skip stock reposting when quantity, item and cost are unchanged. | M |
| 17 | 1.6.0 | An item in stock can be untracked or moved to another inventory account. | Add a guard in `inventory.go`. | S |

### Reports, portal, imports and forms

| # | From | Problem | Code change | Size |
|---|---|---|---|---|
| 18 | 1.6.0 | Sales reports ignore whole-invoice discounts and add foreign amounts at face value. | Fix `internal/reporting/sales.go`. | M |
| 19 | 1.6.0 | Past-date aging is wrong after later voids or closed balances. | Date those events in `aging.go`. | M |
| 20 | 1.6.0 | The customer portal's Total due ignores credits and mixes currencies. | Net credits; total per currency. | S-M |
| 21 | 1.6.0 | Bank files: ambiguous dates, some date styles, `45.00DR`, Debit/Credit columns, and sign detection on newest-first files. | Parser fixes in `internal/bankstatement`, plus a prompt when dates are ambiguous. | M |
| 22 | 1.6.0 | An API or service update that omits sales rep, memo or form style clears them. | Preserve omitted fields in `sales_ar.go`. | S |
| 23 | 1.6.0 | Multicurrency only: contact and document currency can differ, and drained foreign accounts never clear. | Add a guard; fix `revaluation.go`. | M |
| 43 | 1.5.6 | Customer emails go out from a made-up `no-reply@` on your domain. Many SMTP logins own one mailbox and refuse that. | Send from the configured address in `salesmail.go`; make `no-reply` an opt-in setting. | S |
| 44 | 1.5.1 | A deactivated currency can't be turned back on from the screen, although the server supports it. | Add Reactivate to `CurrencySettingsView.vue`. | S |
| 45 | 1.5.5 | Date fields have no upper limit, so a browser can accept a six-digit year. | Shared 1900-9999 limits on the date inputs. | S |
| 47 | 1.5.8 | A vendor's default expense account is used for bank imports but doesn't fill in on bills, expenses, checks or purchase orders. | Fill empty lines when the vendor is picked. | S-M |

## B. Security and privacy

| # | From | Problem | Code change | Size |
|---|---|---|---|---|
| 40 | 1.5.0 | A removed member's API keys keep working. Keys are revoked only when the whole account is disabled, and a key isn't limited to what its creator may still do. | Revoke on removal in `internal/auth/membership.go`; check the creator's current membership and sections on each request. | S-M |
| 41 | 1.5.0, 1.5.10 | Changing a contact's email doesn't end the old address's portal access. | Revoke the portal link when the email changes or contacts are merged. | S |
| 24 | 1.5.0, 1.5.8, 1.5.10 | Payroll check entries carry the employee's name and net pay, and the journal list, the journal API and Vendor Activity have no payroll permission check. | One shared rule that shows "Payroll" and the total to people without payroll access. Apply it to journals, general ledger, API, Vendor Activity and bank reconciliation. | M |
| 25 | 1.5.0, 1.6.0 | Not verified: limits on password prompts, and what a restored backup is allowed to change or whom it adds. | Check first, then fix what is missing. | S-M |

## C. Features

### Strong fit for a US business

| # | From | Feature | What it needs | Size |
|---|---|---|---|---|
| 52 | 1.5.6 | **Undo a statement import**, removing what it added | Service that checks periods and reconciliations, then reverses; button on the import list | M-L |
| 53 | 1.5.7 | **Apply a bank deposit to customer invoices** from import or For Review, as bills already work | Invoice suggestions and allocations beside the bill ones; receipt posting | M-L, migration |
| 26 | 1.6.0 | **Refund a sales receipt** in one step | Credit memo and refund service, button, guards | M-L |
| 28 | 1.6.0 | **Email pay statements** | Mail job, pay run buttons, setting | M, migration |
| 29 | 1.6.0 | **Delete a voided tax return** | Extend `DeleteTaxFiling`; keep the audit trail | S-M |
| 54 | 1.5.7 | **Email estimates**, with online accept or reject | Mail, signed public page, answer record, notification | L, migration |
| 51 | 1.5.0 | **Deadlines calendar** with US suggestions: 941, 940, W-2, 1099-NEC, 1040-ES, 1120, 1120-S, 1065, 990, state sales tax | Schedules, calendar page, reminders | L, migration |
| 55 | 1.5.6 | **Search by amount, date and line text**, and more document types | Extend `global_search.go`; it now matches text only and skips expenses, sales receipts, estimates and orders | M |
| 57 | 1.5.6 | **Depreciation already recorded** before an asset was added | Asset field, schedule change, import column | S-M, migration |
| 56 | 1.5.6 | **Business use %** for mixed personal and business costs | Account and line percentage, posting, forms | M-L, migration |

### Larger projects

| # | From | Feature | What it needs | Size |
|---|---|---|---|---|
| 49 | 1.5.0 | **Delete posted or voided transactions**, with a Voided/Deleted Transactions report | Per-document blockers, audit copies, report. Most staff deletes here are draft-only. | L |
| 50 | 1.5.0 | **Roles by activity** (view, create, modify, delete, print, see balances) | Replaces today's section-based access throughout | L, migration |
| 27 | 1.6.0 | **Subtotal, Discount and Payment items**, as in QuickBooks Desktop | Item types, posting, forms, PDFs | L, migration |
| 36 | 1.6.0 | **Single sign-on** with your own provider | OIDC settings and account linking | L |

### Smaller improvements

| # | From | Feature | Size |
|---|---|---|---|
| 30 | 1.6.0 | Several organization email addresses for copies | S-M, migration |
| 31 | 1.6.0 | Customer account number, searchable | S-M |
| 37 | 1.6.0 | About page with version and update check | S |
| 58 | 1.5.4 | Exchange rate box on invoices, bills and payments (multicurrency only) | M |
| 59 | 1.5.7 | Journal filters by date, account and type, plus CSV/Excel download | M |
| 60 | 1.5.5-1.5.8 | Invoice email options: PDF only, logo, default message per customer | M, migration |
| 61 | 1.5.0 | Prove a backup restores with a rolled-back trial restore | M |
| 62 | 1.5.4 | One switch to turn AI off for an organization | S |
| 63 | 1.5.5, 1.5.8 | Second default tax on contacts and accounts; items already have one | S-M, migration |
| 64 | 1.5.5 | Invoice numbers with a fixed suffix, such as the year | S |
| 65 | 1.5.5 | View, restore or delete dismissed Inbox items | S |
| 66 | 1.5.6 | Ask how a credit card CSV signs its charges; today it is only a checkbox | S |

### API, when an integration needs it

| # | From | Feature | Size |
|---|---|---|---|
| 32 | 1.6.0 | Sales receipts, reports and `/me` | M-L |
| 33 | 1.6.0 | Safe retries everywhere, conditional writes, sync filters | L |
| 34 | 1.6.0 | Webhooks, batch requests, metadata | L, migration |
| 35 | 1.6.0 | Online store support: tax as charged, card payouts (needs 32) | L |

## D. Already fine here

- Separate customer and employee portal sign-ins; drafts hidden in the portal.
- AI proposals can be confirmed only by whoever made them, and only once.
- Tax on a code with no agency is refused rather than posted to income.
- A filed return protects both tax codes on a line.
- Foreign credit memo refunds and foreign receipts on deposits use home-currency values.
- A void's reversing entry keeps its document source, so document reversals can't be edited or voided as manual journals.
- The API refuses to delete list records that are in use.
- Audit log dates use the organization's timezone.
- The only owner of an organization can't delete their account.
- PDFs print on US Letter.
- Finalizing opening balances can't move the closing date backward.
- Recurring journals already have a fund picker.

## E. Skipped

- Canadian and Québec payroll, tax forms, HST/QST and charity receipts; UK VAT Flat Rate Scheme.
- French text and money formats.
- Laravel, Symfony, Livewire, Docker and MySQL updates. The Go and npm dependencies need their own security check.
- Hosting-only features: per-country sites, storage quotas, read-only organizations, required two-factor per feature, 30-day organization purge.
- "Contract signed with" field (1.5.5): low value.

## F. Not verified

- Items under 25.
- Recurring schedules and reminders: one failure stopping others, catch-up behavior, credits netted from reminders. The code read so far looks sound.
- Fixed-asset CSV date checks (1.5.5) and other QuickBooks import parsing.
- The invited-person sign-up flow (1.5.5).
- Exactness of restored backups (1.5.0).
- How the bugs above affect 1099 totals.
