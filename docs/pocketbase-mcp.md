# Connect an MCP client to Juniper Tally

Set **Public URL** under **Settings → Extensions → Juniper Tally** in the
PocketBase Dashboard to the HTTPS origin clients use. Use the same origin
when building connector URLs and preserve the public Host at the reverse proxy.
[Dashboard setup](../deploy/pocketbase/README.md#2-configure-juniper-tally-in-the-dashboard)

MCP uses its own company-scoped OAuth flow.

| Server | API-key URL | OAuth URL |
| --- | --- | --- |
| Unified (recommended) | `/mcp` | `/mcp/{company}` |
| Business Q&A (read-only) | `/mcp/business` | `/mcp/business/{company}` |
| Business Actions (writes only) | `/mcp/business-actions` | `/mcp/business-actions/{company}` |

Replace `{company}` with the company slug. The unified endpoint exposes all 22 read tools, seven reference resources, and four prompts, and automatically includes up to fourteen proposal tools and one confirmation tool when writes are enabled on both the server (`MCP_WRITE_ENABLED=true`) and company settings and granted to the credential. The legacy `/mcp/business` and `/mcp/business-actions` endpoints remain available if you want strictly read-only or write-only connectors. For an API-key connection, issue a company key through the [staff API](api-v1.md#api-keys-on-pocketbase) and configure the client's `Authorization: Bearer` header. Grant only the abilities the client needs.

For Claude, add a custom connector using the company-scoped OAuth URL. Sign in to Juniper Tally when prompted and review the client, company, callback domain and requested access before approving. Approving asks for your password unless you confirmed it in this session within the last three hours. Other clients can use the same URL if they support Streamable HTTP, resource indicators, public client registration and authorization code with S256 PKCE. The resource indicator is the full company-scoped MCP URL, including its origin. Each OAuth connection is bound to one company and one server.

The authorization server publishes discovery at `/.well-known/oauth-authorization-server`. Resource metadata is at `/.well-known/oauth-protected-resource` followed by the MCP path. Public clients register at `/oauth/register` with `token_endpoint_auth_method=none`. The default redirect origins are `https://claude.ai` and `https://claude.com`, plus HTTP loopback callbacks (`http://127.0.0.1`, `http://[::1]`, and `http://localhost` on any port other than the server's own local origin) for native/CLI MCP clients. To use another hosted connector, set `MCP_REDIRECT_DOMAINS` to a comma-separated list of trusted origins. The server matches registered redirect URIs strictly during authorization (allowing RFC 8252 dynamic ports for IP-literal loopback callbacks) and requires an exact match during code exchange. Host remote callbacks on an origin separate from Juniper Tally so the application's ordinary website logs cannot record the authorization code.

Access tokens expire after 15 minutes. Refresh tokens rotate on each exchange and expire after 30 days if unused. Reusing a rotated refresh token invalidates its grant. Staff can revoke an app from **Profile → Manage authorized apps** or clients can use `/oauth/revoke`. Existing Passport credentials must be reauthorized with the Go connector.

Business Actions requires both `MCP_WRITE_ENABLED=true` at the server and **AI assistant writes** in the owner's company settings. The assistant must show the proposal preview and obtain explicit approval before confirming. Proposals expire after 24 hours. Repeating a successful confirmation with the same credential returns the stored result.

Complete an authorization, refresh, and revocation cycle with each supported connector in staging before enabling it in production.

## Banking proposals

Use `date` (YYYY-MM-DD), either a positive home-currency amount (`amount` or `amount_cents`) or split lines, and an optional `memo`. Use an exact, unique name or code from the company’s existing active accounts. For a numeric API ID, use the field ending in `_id` instead. Transfers require two distinct transfer-eligible accounts. Confirmation posts by default. Set `post` to false to save a draft.

| Tool | Fields | API key ability |
| --- | --- | --- |
| `propose-deposit-tool` | `bank_account`, `source_account` or `lines` | `deposits:write` |
| `propose-check-tool` | `bank_account`, `payee`, `check_number`, `expense_account` or `lines` | `cheques:write` |
| `propose-transfer-tool` | `from_account`, `to_account` | `transfers:write` |
| `propose-card-payment-tool` | `bank_account`, `card_account` or `lines` | `transfers:write` |

Each split takes 1–200 lines. Each line needs an `account` or `account_id`, an `amount` or `amount_cents`, and optionally a `description`. The bank amount is the sum of the lines. If supplied, the top-level amount must match that sum.

- A deposit credits positive lines and debits negative lines for fees. The net must be positive. Split gross revenue across as many source accounts as needed within the line limit.
- A check debits positive lines and credits negative lines. The bank pays the positive net total in one check. For example, 195.00 and 18.10 less 100.00 and 79.94 result in a 33.16 check.
- A card payment creates one transfer per positive credit card line from the selected bank. All transfers commit together.

Deposits and checks can carry a class for reporting. Set `class` to its exact name, or `class_id` to its API ID, at the top level or on a split line. A top-level class applies to every split line that has none of its own. The class must be active. Use `classes-tool` to list classes. Add new ones in the web app. For existing transactions, see [Change classes](#change-classes-on-posted-deposits-and-checks).

For example, this `propose-deposit-tool` request debits 101 by $96.50 and 611 by $3.50 and credits 421 by $100.

```json
{
  "date": "2026-01-06",
  "bank_account": "101",
  "memo": "Stripe payout",
  "lines": [
    {"account": "421", "amount_cents": 10000, "description": "Subscriptions"},
    {"account": "611", "amount_cents": -350, "description": "Stripe fee"}
  ]
}
```

These tools record transactions in the books. They do not send money or print checks.

## Edit posted transaction memos

Use `propose-edit-memo-tool` to change text in place. Identify a transaction by its exact journal `entry_no` or one public ID from the table. The credential needs the write permission for each transaction in the proposal.

| Transaction | Public ID | Permission | Editable text |
| --- | --- | --- | --- |
| Deposit | `deposit_id` | `deposits:write` | Direct account line descriptions and their journal memos |
| Check | `check_id` | `cheques:write` | Direct account line descriptions and their journal memos, including credits |
| Transfer | `transfer_id` | `transfers:write` | Shared transfer memo and both bank lines, or an individual journal line |
| Manual journal | `entry_id` | `journal-entries:write` | Journal header or individual journal lines |

For a shared transfer memo or manual journal header, supply `memo` instead of `lines`. For example, `{"transfer_id":42,"memo":"Fund January payroll"}` refreshes both bank line labels. Selecting one transfer account in `lines` changes only that side’s journal memo.

For example, a payout with a subscription and a processing fee could use this proposal.

```json
{
  "entry_no": "JE-007506",
  "lines": [
    {"account": "421", "memo": "January subscription receipts via Stripe"},
    {"account": "611", "memo": "Stripe processing fees on January subscriptions"}
  ]
}
```

Select each line by exact `account` code or name, numeric `account_id`, or `line_number` starting at 1. Check and deposit numbering follows detail order and excludes the bank line. Use line numbers for repeated accounts. Receipt links and ambiguous journal matches are excluded.

For mixed batches, omit the top-level selector and include `entry_no` on every row in `lines`. Omit the line selector on a row to edit a shared transfer memo or manual journal header. A proposal accepts up to 200 edits, subject to preview size. Review the old and new text before confirming. A stale edit, locked period, completed reconciliation or failed write blocks the entire batch. Cleared checks, transfers and manual journals are also blocked.

Posting a banking transaction automatically links its journal to the source document. This link prevents direct journal deletion or conversion. Clearing and reconciliation are separate events. Memo edits preserve the link, posting date, amounts and record IDs.

## Change classes on posted deposits and checks

Use `propose-set-class-tool` to set, change or remove the class of a posted deposit or check in place. The source line and its journal line change together. Amounts, dates, links and balances stay the same. It needs `deposits:write` or `cheques:write`, matching each transaction.

Identify one transaction by `deposit_id`, `check_id` or its journal `entry_no`. Give `class` (exact name), `class_id`, or `clear_class: true` to remove it. This tags a whole deposit.

```json
{"deposit_id": 42, "class": "West"}
```

To change some of the lines, add `lines` and select each one by `account`, `account_id` or `line_number`, as for memo edits. A line can have its own class. For batches, omit the top-level selector and give `entry_no` on each row.

```json
{
  "class": "West",
  "lines": [
    {"entry_no": "JE-007506"},
    {"entry_no": "JE-007507", "account": "421"}
  ]
}
```

Receipt lines can't have a class and are left as they are. Drafts are not supported. Like memo edits, a stale edit, locked period, completed reconciliation or failed write blocks the entire batch, and cleared checks are blocked.

## Check corrections

Use `cheques:write` and identify one check by `check_id`, a unique `check_number`, or its linked journal’s `entry_no`. Review the payee, bank, date, amount and current number before confirming.

- `propose-renumber-check-tool` takes the full `new_check_number`, including any prefix. It updates the check in place and preserves the journal, balances and payment details. The number must be available on that bank account.
- `propose-void-check-tool` reverses a posted check on the company’s current date. A number correction alone does not require voiding.

Both tools reject cleared and reconciled checks. Use the originating transaction for checks managed by another document. A check’s linked journal cannot be deleted directly.

## Manual journal changes

Use the numeric `entry_id` or the exact `entry_no` shown by the transactions report. Both tools require `journal-entries:write`.

- `propose-delete-journal-entry-tool` permanently deletes a draft or voids a posted journal with a reversal dated the same day as the original.
- `propose-convert-journal-entry-tool` also requires the destination document's write permission. Set `target_type` to `deposit`, `check`, `transfer`, or `card_payment`. Supply a payee and check number for checks. Conversion preserves the date, header memo, accounts, amount and draft or posted status. Deposits, checks and card payments support one bank line and up to 200 split lines. Transfers require two lines. Conversion supports home-currency journals without contacts, tax codes or dimensions. The original is deleted or voided and the replacement is created in one transaction.

Review the original and proposed effects before calling `confirm-proposal-tool`. A changed journal requires a fresh proposal. Source-linked, reversed, voided, cleared and reconciled journals cannot be changed through these tools.
