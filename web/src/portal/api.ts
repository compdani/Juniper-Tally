import { clientFor } from '@/auth/clients'
import type { PortalAudience } from '@/auth/constants'

/**
 * Portal self-service API: a customer's invoices and an employee's pay stubs.
 *
 * Requests mirror internal/web/tax_portal.go. Amounts are exact integer cents
 * on the wire; the view formats them with formatCents for display.
 */

const API_PREFIX = '/api/lineledger/portal'

export interface PortalInvoice {
  id: number
  invoice_no: string
  invoice_date: string
  due_date: string
  status: string
  subtotal_cents: number
  tax_cents: number
  total_cents: number
  amount_paid_cents: number
  memo: string
}

export interface PortalInvoiceListResponse {
  items: PortalInvoice[]
}

export interface PortalPayStub {
  id: number
  pay_run_id: number
  pay_run_no: string
  period_start: string
  period_end: string
  pay_date: string
  province: string
  /** Decimal hours, e.g. "80" or "37.5". */
  hours: string
  regular_pay_cents: number
  vacation_pay_cents: number
  gross_cents: number
  cpp_cents: number
  ei_cents: number
  federal_tax_cents: number
  provincial_tax_cents: number
  net_pay_cents: number
}

export interface PortalPayStubListResponse {
  items: PortalPayStub[]
}

export interface PortalApi {
  listCustomerInvoices(slug: string): Promise<PortalInvoiceListResponse>
  listEmployeePayStubs(slug: string): Promise<PortalPayStubListResponse>
}

export interface PortalApiOptions {
  /** Injectable fetch for unit tests. Defaults to the global fetch. */
  fetchImpl?: typeof fetch
  /** Injectable portal token source. Defaults to the audience's PocketBase store. */
  token?: () => string | null
  /** Same-origin by default; tests may pass an absolute origin. */
  baseUrl?: string
}

export class PortalApiError extends Error {
  readonly status: number
  readonly payload: unknown

  constructor(status: number, message: string, payload: unknown = null) {
    super(message)
    this.name = 'PortalApiError'
    this.status = status
    this.payload = payload
  }
}

export function createPortalApi(
  audience: PortalAudience,
  options: PortalApiOptions = {},
): PortalApi {
  const baseURL = options.baseUrl ?? ''

  function portalToken(): string | null {
    if (options.token) {
      return options.token()
    }
    return clientFor(audience).authStore.token || null
  }

  async function request<T>(path: string): Promise<T> {
    const headers = new Headers()
    headers.set('Accept', 'application/json')
    const token = portalToken()
    if (token) {
      headers.set('Authorization', `Bearer ${token}`)
    }

    const fetchImpl = options.fetchImpl ?? globalThis.fetch.bind(globalThis)
    let response: Response
    try {
      response = await fetchImpl(`${baseURL}${path}`, { method: 'GET', headers })
    } catch {
      throw new PortalApiError(0, 'network')
    }

    const payload = await readPayload(response)
    if (!response.ok) {
      throw new PortalApiError(response.status, errorMessage(payload, response.status), payload)
    }
    return payload as T
  }

  function portalPath(kind: PortalAudience, slug: string, segment: string): string {
    return `${API_PREFIX}/${kind}/${encodeURIComponent(slug)}/${segment}`
  }

  return {
    listCustomerInvoices(slug) {
      return request<PortalInvoiceListResponse>(
        portalPath('customer', slug, 'invoices'),
      )
    },

    listEmployeePayStubs(slug) {
      return request<PortalPayStubListResponse>(
        portalPath('employee', slug, 'pay-stubs'),
      )
    },
  }
}

async function readPayload(response: Response): Promise<unknown> {
  const text = await response.text()
  if (!text) {
    return null
  }
  try {
    return JSON.parse(text) as unknown
  } catch {
    return text
  }
}

function errorMessage(payload: unknown, status: number): string {
  if (payload && typeof payload === 'object' && 'message' in payload) {
    const message = (payload as { message?: unknown }).message
    if (typeof message === 'string' && message.trim()) {
      return message
    }
  }
  if (typeof payload === 'string' && payload.trim()) {
    return payload
  }
  return `Portal request failed (${status}).`
}
