import { clientFor } from '@/auth/clients'
import type { PortalAudience } from '@/auth/constants'

/**
 * Portal self-service API: a customer's invoices, statement and PDFs, and an
 * employee's pay stubs.
 *
 * Requests mirror internal/web/portal.go and internal/web/tax_portal.go. Amounts
 * are exact integer cents on the wire; views format them with formatCents.
 */

const API_PREFIX = '/api/lineledger/portal'

export interface PortalCompany {
  name: string
  slug: string
  currency_code: string
}

export interface PortalCustomer {
  id: number
  name: string
  email: string
}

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
  reconciled_cents: number
  balance_cents: number
  currency_code: string
  open: boolean
  memo: string
}

export interface PortalInvoiceLine {
  description: string
  quantity: string
  unit_price_cents: number
  line_subtotal_cents: number
  line_tax_cents: number
  line_total_cents: number
}

export interface PortalInvoiceDetail extends PortalInvoice {
  customer_po: string
  lines: PortalInvoiceLine[]
  payment_instructions: string
  payments_enabled: boolean
}

export interface PortalInvoiceListResponse {
  customer: PortalCustomer
  company: PortalCompany
  items: PortalInvoice[]
  total_due_cents: number
  payable_cents?: number
  payment_instructions?: string
  payments_enabled: boolean
}

export interface PortalStatementLine {
  date: string
  type: string
  doc_no: string
  memo: string
  debit_cents: number
  credit_cents: number
  running_cents: number
}

export interface PortalStatement {
  customer: PortalCustomer
  company: PortalCompany
  start: string
  end: string
  opening_cents: number
  period_debit_cents: number
  period_credit_cents: number
  closing_cents: number
  lines: PortalStatementLine[]
}

export interface PortalPayStub {
  id: number
  pay_run_id: number
  pay_run_no: string
  period_start: string
  period_end: string
  pay_date: string
  /** Decimal hours, e.g. "80" or "37.5". */
  hours: string
  regular_pay_cents: number
  vacation_pay_cents: number
  gross_cents: number
  tax_withheld_cents: number
  employee_deductions_cents: number
  net_pay_cents: number
}

export interface PortalPayStubListResponse {
  items: PortalPayStub[]
}

export interface PortalApi {
  listCustomerInvoices(slug: string): Promise<PortalInvoiceListResponse>
  getCustomerInvoice(slug: string, id: number | string): Promise<PortalInvoiceDetail>
  getCustomerStatement(slug: string, start?: string, end?: string): Promise<PortalStatement>
  customerInvoicePDF(slug: string, id: number | string): Promise<Blob>
  customerStatementPDF(slug: string, start: string, end: string): Promise<Blob>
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

  function headers(accept: string): Headers {
    const values = new Headers()
    values.set('Accept', accept)
    const token = portalToken()
    if (token) {
      values.set('Authorization', `Bearer ${token}`)
    }
    return values
  }

  function portalPath(kind: PortalAudience, slug: string, segment: string): string {
    return `${API_PREFIX}/${kind}/${encodeURIComponent(slug)}/${segment}`
  }

  async function request<T>(path: string): Promise<T> {
    const fetchImpl = options.fetchImpl ?? globalThis.fetch.bind(globalThis)
    let response: Response
    try {
      response = await fetchImpl(`${baseURL}${path}`, { method: 'GET', headers: headers('application/json') })
    } catch {
      throw new PortalApiError(0, 'network')
    }

    const payload = await readPayload(response)
    if (!response.ok) {
      throw new PortalApiError(response.status, errorMessage(payload, response.status), payload)
    }
    return payload as T
  }

  async function requestBlob(path: string): Promise<Blob> {
    const fetchImpl = options.fetchImpl ?? globalThis.fetch.bind(globalThis)
    let response: Response
    try {
      response = await fetchImpl(`${baseURL}${path}`, { method: 'GET', headers: headers('application/pdf') })
    } catch {
      throw new PortalApiError(0, 'network')
    }
    if (!response.ok) {
      const payload = await readPayload(response)
      throw new PortalApiError(response.status, errorMessage(payload, response.status), payload)
    }
    return response.blob()
  }

  return {
    listCustomerInvoices(slug) {
      return request<PortalInvoiceListResponse>(portalPath('customer', slug, 'invoices'))
    },

    getCustomerInvoice(slug, id) {
      return request<PortalInvoiceDetail>(portalPath('customer', slug, `invoices/${encodeURIComponent(String(id))}`))
    },

    getCustomerStatement(slug, start, end) {
      const params = new URLSearchParams()
      if (start) params.set('start', start)
      if (end) params.set('end', end)
      const query = params.toString()
      return request<PortalStatement>(portalPath('customer', slug, `statement${query ? `?${query}` : ''}`))
    },

    customerInvoicePDF(slug, id) {
      return requestBlob(portalPath('customer', slug, `invoices/${encodeURIComponent(String(id))}/pdf`))
    },

    customerStatementPDF(slug, start, end) {
      const params = new URLSearchParams({ start, end })
      return requestBlob(portalPath('customer', slug, `statement/pdf?${params.toString()}`))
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
