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

Replace `{company}` with the company slug. The unified endpoint exposes all 21 read tools, six reference resources, and four prompts, and automatically includes up to ten proposal tools and one confirmation tool when writes are enabled on both the server (`MCP_WRITE_ENABLED=true`) and company settings and granted to the credential. The legacy `/mcp/business` and `/mcp/business-actions` endpoints remain available if you want strictly read-only or write-only connectors. For an API-key connection, issue a company key through the [staff API](api-v1.md#api-keys-on-pocketbase) and configure the client's `Authorization: Bearer` header. Grant only the abilities the client needs.

For Claude, add a custom connector using the company-scoped OAuth URL. Sign in to Juniper Tally when prompted and review the client, company, callback domain and requested access before approving. Approving asks for your password unless you confirmed it in this session within the last three hours. Other clients can use the same URL if they support Streamable HTTP, resource indicators, public client registration and authorization code with S256 PKCE. The resource indicator is the full company-scoped MCP URL, including its origin. Each OAuth connection is bound to one company and one server.

The authorization server publishes discovery at `/.well-known/oauth-authorization-server`. Resource metadata is at `/.well-known/oauth-protected-resource` followed by the MCP path. Public clients register at `/oauth/register` with `token_endpoint_auth_method=none`. The default redirect origins are `https://claude.ai` and `https://claude.com`, plus HTTP loopback callbacks (`http://127.0.0.1`, `http://[::1]`, and `http://localhost` on any port other than the server's own local origin) for native/CLI MCP clients. To use another hosted connector, set `MCP_REDIRECT_DOMAINS` to a comma-separated list of trusted origins. The server matches registered redirect URIs strictly during authorization (allowing RFC 8252 dynamic ports for IP-literal loopback callbacks) and requires an exact match during code exchange. Host remote callbacks on an origin separate from Juniper Tally so the application's ordinary website logs cannot record the authorization code.

Access tokens expire after 15 minutes. Refresh tokens rotate on each exchange and expire after 30 days if unused. Reusing a rotated refresh token invalidates its grant. Staff can revoke an app from **Profile → Manage authorized apps** or clients can use `/oauth/revoke`. Existing Passport credentials must be reauthorized with the Go connector.

Business Actions requires both `MCP_WRITE_ENABLED=true` at the server and **AI assistant writes** in the owner's company settings. The assistant must show the proposal preview and obtain explicit approval before confirming. Proposals expire after 24 hours. Repeating a successful confirmation with the same credential returns the stored result.

Complete an authorization, refresh, and revocation cycle with each supported connector in staging before enabling it in production.

## Banking proposals

Use `date` (YYYY-MM-DD), a positive `amount` or `amount_cents` in home currency, and an optional `memo`. Use an exact, unique name or code from the company’s existing active accounts. For a numeric API ID, use the field ending in `_id` instead. Transfers require two distinct transfer-eligible accounts. Confirmation posts by default. Set `post` to false to save a draft.

| Tool | Fields | API key ability |
| --- | --- | --- |
| `propose-deposit-tool` | `bank_account`, `source_account` | `deposits:write` |
| `propose-check-tool` | `bank_account`, `expense_account`, `payee`, `check_number` | `cheques:write` |
| `propose-transfer-tool` | `from_account`, `to_account` | `transfers:write` |
| `propose-card-payment-tool` | `bank_account`, `card_account` | `transfers:write` |

A card payment records a transfer from a bank account to a credit card account. These tools record transactions in the books. They do not send money or print checks.

## Manual journal changes

Use the numeric `entry_id` or the exact `entry_no` shown by the transactions report. Both tools require `journal-entries:write`.

- `propose-delete-journal-entry-tool` permanently deletes a draft or voids a posted journal with a reversal dated the same day as the original.
- `propose-convert-journal-entry-tool` also requires the destination document's write permission. Set `target_type` to `deposit`, `check`, `transfer`, or `card_payment`. Supply a payee and check number for checks. Conversion preserves the date, header memo, accounts, amount and draft or posted status. It supports two-line home-currency journals without contacts, tax codes or dimensions. The original is deleted or voided and the replacement is created in one transaction.

Review the original and proposed effects before calling `confirm-proposal-tool`. A changed journal requires a fresh proposal. Source-linked, reversed, voided, cleared and reconciled journals cannot be changed through these tools.
