# Import from QuickBooks

During company setup, choose **Import from QuickBooks** and select a mode.
For an existing company, open the import from company settings. Use the
dashboard banner to resume an unfinished import. Download templates from the
wizard for the files it requests.

## Opening balances

Use a conversion date to start posting in Juniper Tally while retaining
QuickBooks as the reference for earlier activity. Import the chart of accounts
and map the control accounts. Import customers, vendors, items, open invoices
and bills, inventory, and fixed assets as applicable. Import the remaining
trial balance through the wizard. Use the dedicated steps for subsidiary
balances so the trial balance import does not duplicate them. Reconcile the
trial balance and AR and AP aging before finalizing and locking the conversion
date. Ending an unfinished opening-balances run keeps committed steps.

## Full transaction history

Import the chart and relevant contact lists, then replay the supported
QuickBooks Journal CSV or native IIF exports. You can upload multiple files
for a replay. Document reconstruction is optional and applies to supported
transaction types. Review warnings and any reconstructed receipt or payment
applications against the original source. If loading open invoices or bills
in a separate step, exclude the same transactions from replay to avoid double
posting. Review the AR and AP comparison and lock date before finishing.
Abandoning an unfinished full-history run rolls back the replayed transactions
and reconstructed documents from that run.

## Rehearse and reconcile

Use a protected copy of the actual exports and an isolated installation
running the intended release image. Compare the same dates, currencies and
reporting basis. Reconcile the trial balance, journal activity, control
accounts, open items, bank balances, inventory and fixed assets where
applicable. Explain any rounding variance or reconstructed applications.
Record the last QuickBooks posting date, first Juniper Tally posting date,
source files, discrepancies and resolution before opening normal posting.
[Release checklist](release-checklist.md)
