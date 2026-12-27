# Upstream backports

Juniper Tally started from LineLedger 1.4.4 and was rewritten in Go, PocketBase
and Vue. Upstream changes can't be cherry-picked, so each one is reimplemented
here. This file tracks what was taken, what is left and what is skipped.

| | |
|---|---|
| Juniper Tally version | 0.1.0 |
| Upstream base | 1.4.4 |
| Upstream reviewed through | [1.6.0](https://github.com/lineledger/lineledger/releases/tag/v1.6.0), the newest release on 2026-12-27 |
| Done | 39 items |
| Open | 25 items, plus 2 known gaps |

**US only.** Canadian and Québec payroll, taxes, forms and charity rules, UK VAT,
and French fixes are out of scope.

## Keeping this up to date

1. When upstream releases, read its notes from the version after "reviewed
   through" and check each change against the Go code.
2. Add what applies under Open with the next free number, starting at **67**.
   Numbers are never reused (42 and 48 were not used). List what doesn't apply
   under Skipped.
3. Update "reviewed through", even when nothing applied.
4. When an item ships, move its row to Done with the commit and anything that
   behaves differently from upstream. Add it to the [changelog](../CHANGELOG.md).

Size: **S** = one or two functions, **M** = several files, **L** = migration plus UI.
"From" is the upstream release with the matching change.

## Open

### Known gaps

| # | Gap |
|---|---|
| G1 | Book value uses the amount a depreciation draft was generated with. Changing the amount in the draft before posting it isn't picked up. |
| G2 | A recurring invoice or bill that needs a missing exchange rate is retried daily, and nothing on the schedule says so. Other refusals pause it with the reason. |

### Strong fit for a US business

| # | From | Feature | What it needs | Size |
|---|---|---|---|---|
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

## Checked, no change needed

- One failing recurring schedule doesn't stop the others, and missed dates are caught up.
- The invited-person sign-up flow (1.5.5).
- Restored backups (1.5.0): every column of the full test company was compared with its restored copy. Only identifiers, the web address, the added owner and system actor names in the audit log differ.
- 1099 totals come from the payments themselves, so the fixed bugs didn't change them. Read, not tested.

Not checked: QuickBooks import parsing beyond fixed-asset dates.

## Done

| # | From | Change | Commit | Where it differs or stops |
|---|---|---|---|---|
| 1 | 1.6.0 | Quantity x price rounds to the cent | `6dfd2da3` | Saved lines keep their amounts until the document is saved again. |
| 2 | 1.6.0 | Whole-invoice discount lowers sales tax | `6dfd2da3` | Posted invoices that already had a discount keep their tax (`invoices.tax_after_discount`). Drafts switch when saved. |
| 3 | 1.5.8, 1.6.0 | Vendor credits reverse non-recoverable tax to the expense | `6dfd2da3` |  |
| 4 | 1.6.0 | A deposited customer payment can't be voided or changed | `6dfd2da3` |  |
| 5 | 1.6.0 | Paid invoices and bills can't move contact or drop below payments | `6dfd2da3` | Moving a document, or cutting its total, also gives back credit that automatic reconciliation had used on it. |
| 6 | 1.6.0 | Identical transactions on one statement are both kept | `6dfd2da3` | A bank transaction id repeated in one file is still a duplicate. Files committed before the fix are still recognized, so a repeat they skipped is not brought back. |
| 7 | 1.6.0 | Editing an invoice or bill keeps its order link | `6dfd2da3` | The API doesn't send line ids, so its lines are matched by item, account and description. Editing an invoice above the ordered quantity is not refused. |
| 8 | Found during review | Fixed-dollar line discounts prorate on partial invoices | `6dfd2da3` | Purchase orders ignored line discounts on bills entirely. They now carry them, shared by quantity. |
| 9 | 1.6.0 | Reconciliation adjustments reverse in the statement's month | `cb995604` | If the books are now locked for the statement's month, the correction is refused. It used to post today instead. |
| 10 | 1.6.0 | Filed tax periods protected from journals and vendor credit edits | `998eb648` | Any journal line on a tax agency's payable account counts, with or without a tax code, because the return counts it too. |
| 11 | 1.6.0 | Close settled balance: dates, currencies, release | `998eb648` | Closed amounts are also given back when a manual journal or customer refund uses up the credit. |
| 12 | 1.6.0 | Depreciation after changing cost, salvage value or life | `998eb648` | Applies to generated drafts and to months posted from the asset page. Posted drafts count in the book value and in the gain or loss. An asset can't be sold or retired while a draft for it is waiting. Not fixed for assets retired before this change. |
| 13 | 1.6.0 | Funds carried onto every posting | `998eb648` | Covers every document that has a fund, not only sales receipts and expenses. |
| 14 | 1.6.0 | $0.00 sales allowed | `cb995604` | Covers invoices and sales receipts, not credit memos. A free invoice shows as paid. It gets a journal entry only when there is a discount or stock cost to record. A sale already in the ledger can't be edited down to nothing; it has to be voided. |
| 15 | 1.6.0 | Bill stock cost keeps the line total | `998eb648` | Stock already received keeps its saved unit cost. Its last unit out takes whatever value is left. |
| 16 | 1.6.0 | Posted bills stay editable after stock is sold | `998eb648` | Lines that didn't change keep their stock as it was. Cutting a bill below what has already been sold is still refused. |
| 17 | 1.6.0 | Guards on untracking or moving stock items | `cb995604` |  |
| 18 | 1.6.0 | Sales reports count invoice discounts and exchange rates | `998eb648` | Applies to purchase reports too. Foreign documents count at the rate they posted at. |
| 19 | 1.6.0 | Past-date aging ignores later voids | `998eb648` | A document or payment voided later still counts on the earlier date. |
| 20 | 1.6.0 | Portal total nets credits, one total per currency | `998eb648` | The portal shows one total per currency, less unused credit. Online payment charges the balance after unused credit, then closes the rest with that credit. Reminders ask for the same net balance and skip invoices the credit covers. |
| 21 | 1.6.0 | Bank file dates, signs and debit/credit columns | `998eb648` | An import with dates like 01/05/2026 throughout now asks for the date order, with the detected columns filled in. Saving a profile avoids the question next time. A separate DR/CR marker column beside an unsigned amount is read too, and can be chosen by hand. |
| 22 | 1.6.0 | API updates keep omitted fields | `cb995604` | Only the REST API was affected. `customer_po` on invoices, and `reference` and `payment_method_id` on receipts, are kept too. A credit memo's customer message, which the API can't send, was erased by every API edit and is now kept. Bills and other documents still clear what is left out. |
| 23 | 1.6.0 | Contact and document currency guard, drained foreign accounts clear | `998eb648` | The guard applies to contacts with a foreign currency; contacts without one can still be billed in any. Leftover value on an emptied foreign account goes to Exchange Gain/Loss for good, but receivables and payables wait until no documents are open in that currency. |
| 24 | 1.5.0, 1.5.8, 1.5.10 | Payroll hidden from people and keys without payroll access | `6dfd2da3` | API keys never see payroll names or memos. Contact statements and balances, and paychecks imported from QuickBooks, are not masked. |
| 25 | 1.5.0, 1.6.0 | Restoring a backup asks who gets access | Not committed yet | The preview names each member with an account here and marks people removed since. Nobody but the importer gets access unless ticked, or named with `--member` on the command line. Password prompts already allowed 5 tries a minute. |
| 26 | 1.6.0 | Refund a sales receipt in one step | `e47e85d8` | The refund posts a credit memo and its refund together, dated and paid from the account you pick. |
| 28 | 1.6.0 | Email pay statements | `e47e85d8` | Off by default, and does nothing until the server has outgoing mail. Statements can also be sent or resent from a posted run. The PDF isn't password protected. |
| 29 | 1.6.0 | Delete a voided tax return | `e47e85d8` | Works for voided returns, as it already did for drafts. A deleted return is hidden but its journal entries stay, and its number can be used again. |
| 38 | 1.5.9 | Payroll posts to its own marked accounts | `6dfd2da3` | `payroll:check-accounts [company]` lists unrelated accounts payroll already posted to. It only reports. |
| 39 | 1.5.7 | Confirm match / Not a match in For Review | `6dfd2da3` |  |
| 40 | 1.5.0 | Removed members' API keys stop working | `6dfd2da3` |  |
| 41 | 1.5.0, 1.5.10 | Changing a contact's email ends the old address's portal access | `6dfd2da3` | Only the customer portal was affected. The employee portal already checked the mailbox. |
| 43 | 1.5.6 | Customer email comes from the configured sender | `cb995604` | There is no separate no-reply setting. To send from `no-reply@`, make that the sender address. |
| 44 | 1.5.1 | Reactivate a currency | `cb995604` |  |
| 45 | 1.5.5 | Date fields limited to 1900-9999 | `cb995604` |  |
| 46 | 1.5.4 | Voided journals no longer inflate tax return totals | `cb995604` |  |
| 47 | 1.5.8 | Vendor's default expense account fills lines | `cb995604` | Also covers vendor credits. It fills only lines without an account, when the vendor is chosen. |
| 52 | 1.5.6 | Undo a statement import | `e47e85d8` | An expense that began as an inbox receipt is kept and goes back to being unmatched. Everything else the import created is voided. |
| 53 | 1.5.7 | Apply a bank deposit to customer invoices | `e47e85d8` | The invoice amounts must add up to the whole deposit. Overpayments still go through Receive payment. |

Also fixed along the way: global search never returned journal entries (`cb995604`).

## Already fine here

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

## Skipped

- Canadian and Québec payroll, tax forms, HST/QST and charity receipts; UK VAT Flat Rate Scheme.
- French text and money formats.
- Laravel, Symfony, Livewire, Docker and MySQL updates. The Go and npm dependencies need their own security check.
- Hosting-only features: per-country sites, storage quotas, read-only organizations, required two-factor per feature, 30-day organization purge.
- "Contract signed with" field (1.5.5): low value.
