import { clientFor } from '@/auth/clients'
import { BankStatementImportApiError, type BankStatementLine } from './statementImportApi'

export interface BankStatementReviewLine extends BankStatementLine {
  import_status: string
  account_name: string
  account_code: string
  currency_code?: string
}

export interface BankStatementTransferPair {
  out_id: number
  in_id: number
  out_account_id: number
  in_account_id: number
  out_account_name: string
  in_account_name: string
  amount_cents: number
  txn_date: string
  days_apart: number
}

export interface BankingReviewApi {
  list(slug: string, filters?: { accountId?: number; showExcluded?: boolean }): Promise<BankStatementReviewLine[]>
  setExcluded(slug: string, lineId: number, excluded: boolean): Promise<void>
  transferPairs(slug: string): Promise<BankStatementTransferPair[]>
  recordTransfer(slug: string, outId: number, inId: number): Promise<void>
}

export function createBankingReviewApi(options: { fetchImpl?: typeof fetch; token?: () => string | null; baseUrl?: string } = {}): BankingReviewApi {
  const base = options.baseUrl ?? ''
  const token = options.token ?? (() => clientFor('staff').authStore.token)
  const fetchImpl = options.fetchImpl ?? ((...args: Parameters<typeof fetch>) => globalThis.fetch(...args))

  async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
    const headers = new Headers(init.headers)
    headers.set('Accept', 'application/json')
    const bearer = token()
    if (bearer) headers.set('Authorization', `Bearer ${bearer}`)
    if (init.body) headers.set('Content-Type', 'application/json')
    const response = await fetchImpl(`${base}${path}`, { ...init, headers })
    const payload = await response.json().catch(() => null)
    if (!response.ok) {
      throw new BankStatementImportApiError(
        response.status,
        (payload as { message?: string } | null)?.message ?? 'The review action failed.',
        payload,
      )
    }
    return payload as T
  }

  const root = (slug: string) => `/api/lineledger/companies/${encodeURIComponent(slug)}`

  return {
    async list(slug, filters = {}) {
      const query = new URLSearchParams()
      if (filters.accountId) query.set('account_id', String(filters.accountId))
      if (filters.showExcluded) query.set('show_excluded', '1')
      const suffix = query.toString()
      const result = await request<{ items: BankStatementReviewLine[] }>(
        `${root(slug)}/bank-statement-review${suffix ? `?${suffix}` : ''}`,
      )
      return result.items ?? []
    },
    async setExcluded(slug, lineId, excluded) {
      await request(`${root(slug)}/bank-statement-lines/${encodeURIComponent(String(lineId))}/actions/exclude`, {
        method: 'POST',
        body: JSON.stringify({ excluded }),
      })
    },
    async transferPairs(slug) {
      const result = await request<{ items: BankStatementTransferPair[] }>(
        `${root(slug)}/bank-statement-review/transfer-pairs`,
      )
      return result.items ?? []
    },
    async recordTransfer(slug, outId, inId) {
      await request(`${root(slug)}/bank-statement-review/transfer-pairs`, {
        method: 'POST',
        body: JSON.stringify({ out_id: outId, in_id: inId }),
      })
    },
  }
}

export const bankingReviewApi = createBankingReviewApi()
