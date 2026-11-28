import { clientFor } from '@/auth/clients'

/**
 * Sales & AR (invoices, customer receipts) and Purchasing & AP (bills, bill
 * payments) document API plus the AR/AP aging report.
 *
 * Every request uses the active staff PocketBase bearer token and mirrors the
 * routes registered in internal/web/subledger_docs.go. Amounts are exact
 * integer cents on the wire and in this module; display formatting never
 * performs floating point accounting.
 */

const API_PREFIX = '/api/lineledger/companies'

function companyBase(slug: string): string {
  return `${API_PREFIX}/${encodeURIComponent(slug)}`
}

export type DocumentStatus = 'draft' | 'posted' | 'partial' | 'paid' | 'voided' | (string & {})

export type DocumentAction = 'post' | 'void'

export type BillType = 'vendor' | 'employee_reimbursement'

export type AgingKind = 'receivable' | 'payable'

export interface InvoiceSummary {
  id: number
  /** Native record id used for the staff edit lease. */
  record_id?: string
  /** Present on write results and when the list projection includes it. */
  contact_id?: number
  invoice_no: string
  invoice_date: string
  due_date: string
  status: DocumentStatus
  subtotal_cents: number
  tax_cents: number
  total_cents: number
  amount_paid_cents: number
  memo: string
  updated: string
}

export interface DocumentLineInput {
  account_id: number
  description: string
  quantity: string
  unit_price_cents: number
  line_tax_cents: number
  item_id?: number
  tax_code_id?: number
  secondary_tax_code_id?: number
}

export interface DocumentLineResult {
  id: number
  account_id: number
  description: string
  quantity: string
  unit_price_cents: number
  line_subtotal_cents: number
  line_tax_cents: number
  line_total_cents: number
  line_order: number
}

export interface InvoiceWritePayload {
  contact_id: number
  invoice_no?: string
  invoice_date: string
  due_date?: string
  memo?: string
  lines: DocumentLineInput[]
}

export interface InvoiceResult extends InvoiceSummary {
  contact_id: number
  journal_entry_id?: number
  lines: DocumentLineResult[]
}

export interface InvoiceListResponse {
  items: InvoiceSummary[]
}

export interface CreditMemoSummary {
  id: number
  /** Native record id used for the staff edit lease. */
  record_id?: string
  contact_id?: number
  credit_memo_no: string
  credit_memo_date: string
  status: DocumentStatus
  subtotal_cents: number
  tax_cents: number
  total_cents: number
  memo: string
  updated: string
}

export interface CreditMemoWritePayload {
  contact_id: number
  credit_memo_no?: string
  credit_memo_date: string
  memo?: string
  lines: DocumentLineInput[]
}

export interface CreditMemoResult extends CreditMemoSummary {
  contact_id: number
  journal_entry_id?: number
  lines: DocumentLineResult[]
}

export interface CreditMemoListResponse {
  items: CreditMemoSummary[]
}

export interface ReceiptApplicationInput {
  invoice_id: number
  amount_cents: number
}

export interface CustomerReceiptWritePayload {
  contact_id: number
  receipt_date: string
  deposit_to_account_id: number
  reference?: string
  amount_cents: number
  memo?: string
  applications: ReceiptApplicationInput[]
}

export interface CustomerReceiptResult {
  id: number
  contact_id: number
  receipt_no: string
  receipt_date: string
  deposit_to_account_id: number
  reference: string
  amount_cents: number
  memo: string
  status: DocumentStatus
  journal_entry_id?: number
  applications: ReceiptApplicationInput[]
  updated: string
}

export interface BillSummary {
  id: number
  /** Native record id used for the staff edit lease. */
  record_id?: string
  /** Present on write results and when the list projection includes it. */
  contact_id?: number
  bill_type: BillType | (string & {})
  bill_no: string
  vendor_reference: string
  bill_date: string
  due_date: string
  status: DocumentStatus
  subtotal_cents: number
  tax_cents: number
  total_cents: number
  amount_paid_cents: number
  currency_code?: string
  memo: string
  updated: string
}

export interface BillWritePayload {
  contact_id: number
  bill_type?: BillType
  bill_no?: string
  vendor_reference?: string
  bill_date: string
  due_date?: string
  memo?: string
  lines: DocumentLineInput[]
}

export interface BillResult extends BillSummary {
  contact_id: number
  journal_entry_id?: number
  lines: DocumentLineResult[]
}

export interface BillListResponse {
  items: BillSummary[]
  home_currency_code?: string
}

export interface BillPaymentApplicationInput {
  bill_id: number
  amount_cents: number
}

export interface BillPaymentWritePayload {
  contact_id: number
  payment_date: string
  paid_from_account_id: number
  reference?: string
  amount_cents: number
  currency_code?: string
  memo?: string
  applications: BillPaymentApplicationInput[]
}

export interface BillPaymentResult {
  id: number
  contact_id: number
  payment_type: string
  payment_no: string
  payment_date: string
  paid_from_account_id: number
  reference: string
  amount_cents: number
  memo: string
  status: DocumentStatus
  journal_entry_id?: number
  applications: BillPaymentApplicationInput[]
  updated: string
}

export interface AgingRow {
  contact_id: number
  name: string
  current_cents: number
  b1_30_cents: number
  b31_60_cents: number
  b61_90_cents: number
  b90_plus_cents: number
  total_cents: number
}

export interface AgingTotals {
  current: number
  b1_30: number
  b31_60: number
  b61_90: number
  b90_plus: number
  total: number
}

export interface AgingReport {
  as_of: string
  kind: AgingKind
  rows: AgingRow[]
  totals: AgingTotals
}

export interface DocumentsApi {
  listInvoices(slug: string): Promise<InvoiceListResponse>
  createInvoice(slug: string, payload: InvoiceWritePayload): Promise<InvoiceResult>
  runInvoiceAction(slug: string, id: number, action: DocumentAction): Promise<InvoiceResult>
  listCreditMemos(slug: string): Promise<CreditMemoListResponse>
  createCreditMemo(slug: string, payload: CreditMemoWritePayload): Promise<CreditMemoResult>
  runCreditMemoAction(slug: string, id: number, action: DocumentAction): Promise<CreditMemoResult>
  createCustomerReceipt(
    slug: string,
    payload: CustomerReceiptWritePayload,
  ): Promise<CustomerReceiptResult>
  runCustomerReceiptAction(
    slug: string,
    id: number,
    action: DocumentAction,
  ): Promise<CustomerReceiptResult>
  listBills(slug: string): Promise<BillListResponse>
  createBill(slug: string, payload: BillWritePayload): Promise<BillResult>
  runBillAction(slug: string, id: number, action: DocumentAction): Promise<BillResult>
  createBillPayment(slug: string, payload: BillPaymentWritePayload): Promise<BillPaymentResult>
  runBillPaymentAction(
    slug: string,
    id: number,
    action: DocumentAction,
  ): Promise<BillPaymentResult>
  getAgingReport(slug: string, asOf: string, kind: AgingKind): Promise<AgingReport>
}

export interface DocumentsApiOptions {
  /** Injectable fetch for unit tests. Defaults to the global fetch. */
  fetchImpl?: typeof fetch
  /** Injectable staff token source. Defaults to the staff PocketBase store. */
  token?: () => string | null
  /** Same-origin by default; tests may pass an absolute origin. */
  baseUrl?: string
}

export class DocumentsApiError extends Error {
  readonly status: number
  readonly payload: unknown

  constructor(status: number, message: string, payload: unknown = null) {
    super(message)
    this.name = 'DocumentsApiError'
    this.status = status
    this.payload = payload
  }
}

const QUANTITY_INPUT = /^[+-]?(?:\d+(?:\.\d{0,4})?|\.\d{1,4})$/

/**
 * Parses a quantity string into units scaled by 10,000 (the server keeps up to
 * four decimal places). Returns null for anything else.
 */
export function parseQuantityToScaledUnits(raw: string): number | null {
  const trimmed = raw.trim()
  if (!QUANTITY_INPUT.test(trimmed)) {
    return null
  }
  const negative = trimmed.startsWith('-')
  const body = trimmed.replace(/^[+-]/, '')
  const [wholePart, fractionPart = ''] = body.split('.')
  const whole = wholePart === '' ? '0' : wholePart
  if (whole.replace(/^0+/, '').length > 9) {
    return null
  }
  const fraction = `${fractionPart}0000`.slice(0, 4)
  let value = BigInt(whole) * 10000n + BigInt(fraction)
  if (negative) {
    value = -value
  }
  if (value > BigInt(Number.MAX_SAFE_INTEGER) || value < BigInt(Number.MIN_SAFE_INTEGER)) {
    return null
  }
  return Number(value)
}

/**
 * Exact line subtotal in cents for `unitPriceCents × quantity`, truncated
 * toward zero like Laravel's TaxCalculator::line (intdiv) and the server's
 * document line multiplication.
 */
export function lineSubtotalCents(unitPriceCents: number, quantity: string): number | null {
  if (!Number.isSafeInteger(unitPriceCents)) {
    return null
  }
  const scaled = parseQuantityToScaledUnits(quantity)
  if (scaled === null) {
    return null
  }
  const numerator = BigInt(unitPriceCents) * BigInt(scaled)
  const denominator = 10000n
  const negative = numerator < 0n
  const absolute = negative ? -numerator : numerator
  const quotient = absolute / denominator
  const result = negative ? -quotient : quotient
  if (result > BigInt(Number.MAX_SAFE_INTEGER) || result < BigInt(Number.MIN_SAFE_INTEGER)) {
    return null
  }
  return Number(result)
}

export function createDocumentsApi(options: DocumentsApiOptions = {}): DocumentsApi {
  const baseURL = options.baseUrl ?? ''

  function staffToken(): string | null {
    if (options.token) {
      return options.token()
    }
    return clientFor('staff').authStore.token || null
  }

  async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
    const headers = new Headers(init.headers)
    headers.set('Accept', 'application/json')
    const token = staffToken()
    if (token) {
      headers.set('Authorization', `Bearer ${token}`)
    }

    let body = init.body
    if (body !== undefined && body !== null && !(body instanceof FormData)) {
      headers.set('Content-Type', 'application/json')
      body = JSON.stringify(body)
    }

    const fetchImpl = options.fetchImpl ?? globalThis.fetch.bind(globalThis)
    let response: Response
    try {
      response = await fetchImpl(`${baseURL}${path}`, { ...init, headers, body })
    } catch {
      throw new DocumentsApiError(0, 'network')
    }

    const payload = await readPayload(response)
    if (!response.ok) {
      throw new DocumentsApiError(response.status, errorMessage(payload, response.status), payload)
    }
    return payload as T
  }

  function json<T>(path: string, method: string, body?: unknown): Promise<T> {
    return request<T>(path, {
      method,
      ...(body === undefined ? {} : { body: body as BodyInit }),
    })
  }

  function documentPath(slug: string, segment: string, id?: number): string {
    const base = `${companyBase(slug)}/${segment}`
    return id === undefined ? base : `${base}/${encodeURIComponent(String(id))}`
  }

  function actionPath(slug: string, segment: string, id: number, action: DocumentAction): string {
    return `${documentPath(slug, segment, id)}/actions/${action}`
  }

  return {
    listInvoices(slug) {
      return request<InvoiceListResponse>(documentPath(slug, 'invoices'))
    },

    createInvoice(slug, payload) {
      return json<InvoiceResult>(documentPath(slug, 'invoices'), 'POST', payload)
    },

    runInvoiceAction(slug, id, action) {
      return json<InvoiceResult>(actionPath(slug, 'invoices', id, action), 'POST')
    },

    listCreditMemos(slug) {
      return request<CreditMemoListResponse>(documentPath(slug, 'credit-memos'))
    },

    createCreditMemo(slug, payload) {
      return json<CreditMemoResult>(documentPath(slug, 'credit-memos'), 'POST', payload)
    },

    runCreditMemoAction(slug, id, action) {
      return json<CreditMemoResult>(actionPath(slug, 'credit-memos', id, action), 'POST')
    },

    createCustomerReceipt(slug, payload) {
      return json<CustomerReceiptResult>(
        documentPath(slug, 'customer-receipts'),
        'POST',
        payload,
      )
    },

    runCustomerReceiptAction(slug, id, action) {
      return json<CustomerReceiptResult>(
        actionPath(slug, 'customer-receipts', id, action),
        'POST',
      )
    },

    listBills(slug) {
      return request<BillListResponse>(documentPath(slug, 'bills'))
    },

    createBill(slug, payload) {
      return json<BillResult>(documentPath(slug, 'bills'), 'POST', payload)
    },

    runBillAction(slug, id, action) {
      return json<BillResult>(actionPath(slug, 'bills', id, action), 'POST')
    },

    createBillPayment(slug, payload) {
      return json<BillPaymentResult>(documentPath(slug, 'bill-payments'), 'POST', payload)
    },

    runBillPaymentAction(slug, id, action) {
      return json<BillPaymentResult>(actionPath(slug, 'bill-payments', id, action), 'POST')
    },

    getAgingReport(slug, asOf, kind) {
      const query = new URLSearchParams({ kind, as_of: asOf })
      return request<AgingReport>(`${companyBase(slug)}/reports/aging?${query.toString()}`)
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
  return `Documents request failed (${status}).`
}

/** Default client bound to the same-origin staff session. */
export const documentsApi: DocumentsApi = createDocumentsApi()
