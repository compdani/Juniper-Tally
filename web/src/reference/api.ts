import { clientFor } from '@/auth/clients'

/**
 * Staff reference lists.
 *
 * GET  /api/lineledger/companies/{slug}/reference-lists/{kind}
 * POST /api/lineledger/companies/{slug}/reference-lists/{kind}
 * PUT  /api/lineledger/companies/{slug}/reference-lists/{kind}/{id}
 *
 * Reads project the company's rows; writes delegate to the REST v1 adapters so
 * the settings editor and machine clients share one validation surface.
 */

const API_PREFIX = '/api/lineledger/companies'

export type ReferenceListKind =
  | 'payment-terms'
  | 'payment-methods'
  | 'tax-agencies'
  | 'tax-codes'
  | 'classifications'
  | 'locations'
  | 'funds'
  | 'item-categories'
  | 'asset-categories'
  | 'items'
  | 'tax-authorities'

export interface PaymentTermRow {
  id: number
  record_id: string
  name: string
  days: number
  is_active: boolean
}

export interface PaymentMethodRow {
  id: number
  record_id: string
  name: string
  is_cheque: boolean
  is_card: boolean
  is_active: boolean
}

export interface TaxAgencyRow {
  id: number
  record_id: string
  name: string
  registration_number: string
  payable_account_id: number
  is_active: boolean
}

export interface TaxCodeRow {
  id: number
  record_id: string
  code: string
  name: string
  rate: string
  agency_id: number
  applies_to: string
  is_recoverable: boolean
  is_active: boolean
}

export interface ItemCategoryRow {
  id: number
  record_id: string
  name: string
  parent_id: number
  parent_name: string
  is_active: boolean
}

export interface ClassificationRow {
  id: number
  record_id: string
  name: string
  is_active: boolean
}

export interface LocationRow {
  id: number
  record_id: string
  name: string
  is_active: boolean
}

export type FundType = 'general' | 'restricted' | 'endowment'

export interface FundRow {
  id: number
  record_id: string
  name: string
  fund_type: FundType
  is_default: boolean
  is_active: boolean
}

export interface AssetCategoryRow {
  id: number
  record_id: string
  name: string
  description: string
  default_asset_account_id: number
  default_accumulated_depreciation_account_id: number
  default_depreciation_expense_account_id: number
  default_useful_life_months: number
  is_active: boolean
}

export interface TaxAuthorityRow {
  key: string
  name: string
  account_name: string
}

export interface ItemRow {
  id: number
  record_id: string
  sku: string
  name: string
  is_active: boolean
}

export interface ReferenceListResponse<T> {
  kind: ReferenceListKind
  items: T[]
}

export interface ReferenceListWriteHeaders {
  token?: string
  version?: string
}

/** POST/PUT body. Each kind uses the field names of its REST v1 adapter. */
export type ReferenceListPayload = Record<string, unknown>

export interface ReferenceListsApi {
  get<T>(slug: string, kind: ReferenceListKind): Promise<ReferenceListResponse<T>>
  create(slug: string, kind: ReferenceListKind, payload: ReferenceListPayload): Promise<unknown>
  update(
    slug: string,
    kind: ReferenceListKind,
    id: number,
    payload: ReferenceListPayload,
    headers?: ReferenceListWriteHeaders,
  ): Promise<unknown>
  remove(slug: string, kind: ReferenceListKind, id: number, headers?: ReferenceListWriteHeaders): Promise<unknown>
}

export interface ReferenceListsApiOptions {
  fetchImpl?: typeof fetch
  token?: () => string | null
  baseUrl?: string
}

export class ReferenceListsApiError extends Error {
  readonly status: number
  readonly payload: unknown

  constructor(status: number, message: string, payload: unknown = null) {
    super(message)
    this.name = 'ReferenceListsApiError'
    this.status = status
    this.payload = payload
  }
}

export function createReferenceListsApi(options: ReferenceListsApiOptions = {}): ReferenceListsApi {
  const baseURL = options.baseUrl ?? ''

  async function request<T>(
    path: string,
    init: { method?: string; payload?: ReferenceListPayload; lock?: ReferenceListWriteHeaders } = {},
  ): Promise<T> {
    const headers = new Headers({ Accept: 'application/json' })
    const token = options.token ? options.token() : clientFor('staff').authStore.token || null
    if (token) {
      headers.set('Authorization', `Bearer ${token}`)
    }
    if (init.payload !== undefined) {
      headers.set('Content-Type', 'application/json')
    }
    if (init.lock?.token) {
      headers.set('X-Edit-Lock-Token', init.lock.token)
    }
    if (init.lock?.version) {
      headers.set('X-Edit-Lock-Version', init.lock.version)
    }
    const fetchImpl = options.fetchImpl ?? globalThis.fetch.bind(globalThis)
    const response = await fetchImpl(`${baseURL}${path}`, {
      method: init.method ?? 'GET',
      headers,
      ...(init.payload !== undefined ? { body: JSON.stringify(init.payload) } : {}),
    })
    const text = await response.text()
    let payload: unknown = null
    if (text) {
      try {
        payload = JSON.parse(text) as unknown
      } catch {
        payload = text
      }
    }
    if (!response.ok) {
      const row = payload && typeof payload === 'object' ? (payload as Record<string, unknown>) : {}
      throw new ReferenceListsApiError(
        response.status,
        typeof row.message === 'string' ? row.message : `Reference list request failed (${response.status}).`,
        payload,
      )
    }
    return payload as T
  }

  return {
    get<T>(slug: string, kind: ReferenceListKind) {
      return request<ReferenceListResponse<T>>(
        `${API_PREFIX}/${encodeURIComponent(slug)}/reference-lists/${kind}`,
      )
    },
    create(slug, kind, payload) {
      return request(`${API_PREFIX}/${encodeURIComponent(slug)}/reference-lists/${kind}`, {
        method: 'POST',
        payload,
      })
    },
    update(slug, kind, id, payload, lock) {
      return request(`${API_PREFIX}/${encodeURIComponent(slug)}/reference-lists/${kind}/${id}`, {
        method: 'PUT',
        payload,
        lock,
      })
    },
    remove(slug, kind, id, lock) {
      return request(`${API_PREFIX}/${encodeURIComponent(slug)}/reference-lists/${kind}/${id}`, {
        method: 'DELETE',
        lock,
      })
    },
  }
}

export const referenceListsApi = createReferenceListsApi()
