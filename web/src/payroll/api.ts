import { clientFor } from '@/auth/clients'

/**
 * Payroll and tax API: employee payroll profiles, pay runs, tax agencies and
 * codes, sales-tax returns, and the CCA (capital cost allowance) schedule.
 *
 * Payroll requests mirror internal/web/payroll.go; tax requests mirror
 * internal/web/tax_portal.go. Amounts are exact integer cents on the wire and
 * in this module; display formatting never performs floating point accounting.
 */

const API_PREFIX = '/api/lineledger/companies'

function companyBase(slug: string): string {
  return `${API_PREFIX}/${encodeURIComponent(slug)}`
}

export type PayFrequency = 'weekly' | 'biweekly' | 'semi_monthly' | 'monthly'

export type PayType = 'salary' | 'hourly'

export type PayRunStatus = 'draft' | 'posted' | 'voided' | (string & {})

export type TaxReturnStatus = 'prepared' | 'filed' | 'voided' | (string & {})

export const PAY_FREQUENCIES: PayFrequency[] = [
  'weekly',
  'biweekly',
  'semi_monthly',
  'monthly',
]

/** Canadian provinces and territories accepted by the payroll engine. */
export const PROVINCES = [
  'AB',
  'BC',
  'MB',
  'NB',
  'NL',
  'NS',
  'NT',
  'NU',
  'ON',
  'PE',
  'QC',
  'SK',
  'YT',
] as const

export type ProvinceCode = (typeof PROVINCES)[number]

export interface EmployeePayrollProfileWritePayload {
  contact_id: number
  province: string
  pay_frequency: PayFrequency
  pay_type: PayType
  rate_cents: number
  federal_td1_cents: number
  provincial_td1_cents: number
  vacation_rate_bps: number
  cpp_exempt: boolean
  ei_exempt: boolean
  qpip_exempt: boolean
  /** Plaintext SIN for the write only; the API never returns it. */
  sin?: string
  active: boolean
}

/** Employee profile projection; the raw or encrypted SIN is never returned. */
export interface EmployeePayrollProfileResult {
  id: number
  contact_id: number
  province: string
  pay_frequency: PayFrequency | (string & {})
  pay_type: PayType | (string & {})
  rate_cents: number
  federal_td1_cents: number
  provincial_td1_cents: number
  vacation_rate_bps: number
  cpp_exempt: boolean
  ei_exempt: boolean
  qpip_exempt: boolean
  has_sin: boolean
  active: boolean
}

export interface PayRunLineInput {
  contact_id: number
  /** Decimal hours, e.g. "80" or "37.5". */
  hours?: string
  regular_pay_cents?: number
}

export interface PayRunWritePayload {
  pay_run_no?: string
  pay_frequency: PayFrequency
  period_start: string
  period_end: string
  pay_date: string
  items: PayRunLineInput[]
}

export interface PayRunItemResult {
  id: number
  contact_id: number
  province: string
  hours: string
  regular_pay_cents: number
  vacation_pay_cents: number
  gross_cents: number
  cpp_cents: number
  cpp2_cents: number
  qpp_cents: number
  qpp2_cents: number
  ei_cents: number
  qpip_cents: number
  federal_tax_cents: number
  provincial_tax_cents: number
  quebec_tax_cents: number
  net_pay_cents: number
  employer_cpp_cents: number
  employer_cpp2_cents: number
  employer_qpp_cents: number
  employer_qpp2_cents: number
  employer_ei_cents: number
  employer_qpip_cents: number
}

export interface PayRunSummary {
  id: number
  pay_run_no: string
  pay_frequency: PayFrequency | (string & {})
  period_start: string
  period_end: string
  pay_date: string
  status: PayRunStatus
  gross_cents: number
  employee_deductions_cents: number
  net_cents: number
  employer_contributions_cents: number
  updated: string
}

export interface PayRunResult extends PayRunSummary {
  journal_entry_id?: number
  items: PayRunItemResult[]
}

export interface PayRunListResponse {
  items: PayRunSummary[]
}

export interface PayRunPostingAccounts {
  wages_expense_account_id: number
  employer_tax_expense_account_id: number
  cpp_payable_account_id?: number
  qpp_payable_account_id?: number
  ei_payable_account_id?: number
  qpip_payable_account_id?: number
  income_tax_payable_account_id?: number
  quebec_tax_payable_account_id?: number
  net_pay_clearing_account_id: number
}

export interface TaxAgencyResult {
  id: number
  name: string
  registration_number: string
  liability_account_id: number
  is_active: boolean
}

export interface TaxAgencyListResponse {
  items: TaxAgencyResult[]
}

export interface TaxAgencyWritePayload {
  name: string
  registration_number: string
  liability_account_id: number
  is_active: boolean
}

export interface TaxCodeResult {
  id: number
  tax_agency_id: number
  code: string
  name: string
  /** Non-negative decimal string, e.g. "5.0000" or "13". */
  rate: string
  is_recoverable: boolean
  is_active: boolean
}

export interface TaxCodeListResponse {
  items: TaxCodeResult[]
}

export interface TaxCodeWritePayload {
  tax_agency_id: number
  code: string
  name: string
  /** Non-negative decimal string, e.g. "5.0000" or "13". */
  rate: string
  is_recoverable: boolean
  is_active: boolean
}

export interface TaxReturnSummary {
  id: number
  tax_agency_id: number
  period_start: string
  period_end: string
  status: TaxReturnStatus
  sales_tax_cents: number
  input_tax_cents: number
  adjustments_cents: number
  net_tax_cents: number
  notes: string
  journal_entry_id?: number
  filed_at: string
}

export interface TaxReturnListResponse {
  items: TaxReturnSummary[]
}

export interface TaxReturnWritePayload {
  tax_agency_id: number
  period_start: string
  period_end: string
  adjustments_cents?: number
  notes?: string
}

export interface TaxReturnFilePayload {
  settlement_account_id: number
}

export interface CCAScheduleRow {
  class: string | number
  label: string
  rate: number
  opening_cents: number
  additions_cents: number
  cca_cents: number
  closing_cents: number
}

export interface CCAScheduleReport {
  tax_year: number
  rows: CCAScheduleRow[]
  total_cca_cents: number
}

export interface PayrollApi {
  saveEmployeePayrollProfile(
    slug: string,
    payload: EmployeePayrollProfileWritePayload,
  ): Promise<EmployeePayrollProfileResult>
  listPayRuns(slug: string): Promise<PayRunListResponse>
  createPayRun(slug: string, payload: PayRunWritePayload): Promise<PayRunResult>
  postPayRun(slug: string, id: number, accounts: PayRunPostingAccounts): Promise<PayRunResult>
  voidPayRun(slug: string, id: number): Promise<PayRunResult>
  listTaxAgencies(slug: string): Promise<TaxAgencyListResponse>
  createTaxAgency(slug: string, payload: TaxAgencyWritePayload): Promise<TaxAgencyResult>
  listTaxCodes(slug: string): Promise<TaxCodeListResponse>
  createTaxCode(slug: string, payload: TaxCodeWritePayload): Promise<TaxCodeResult>
  listTaxReturns(slug: string): Promise<TaxReturnListResponse>
  createTaxReturn(slug: string, payload: TaxReturnWritePayload): Promise<TaxReturnSummary>
  fileTaxReturn(
    slug: string,
    id: number,
    payload: TaxReturnFilePayload,
  ): Promise<TaxReturnSummary>
  voidTaxReturn(slug: string, id: number): Promise<TaxReturnSummary>
  getCCASchedule(slug: string, taxYear: number): Promise<CCAScheduleReport>
}

export interface PayrollApiOptions {
  /** Injectable fetch for unit tests. Defaults to the global fetch. */
  fetchImpl?: typeof fetch
  /** Injectable staff token source. Defaults to the staff PocketBase store. */
  token?: () => string | null
  /** Same-origin by default; tests may pass an absolute origin. */
  baseUrl?: string
}

export class PayrollApiError extends Error {
  readonly status: number
  readonly payload: unknown

  constructor(status: number, message: string, payload: unknown = null) {
    super(message)
    this.name = 'PayrollApiError'
    this.status = status
    this.payload = payload
  }
}

export function createPayrollApi(options: PayrollApiOptions = {}): PayrollApi {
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
      throw new PayrollApiError(0, 'network')
    }

    const payload = await readPayload(response)
    if (!response.ok) {
      throw new PayrollApiError(response.status, errorMessage(payload, response.status), payload)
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

  return {
    saveEmployeePayrollProfile(slug, payload) {
      return json<EmployeePayrollProfileResult>(
        `${companyBase(slug)}/payroll/profiles`,
        'POST',
        payload,
      )
    },

    listPayRuns(slug) {
      return request<PayRunListResponse>(documentPath(slug, 'payroll/pay-runs'))
    },

    createPayRun(slug, payload) {
      return json<PayRunResult>(documentPath(slug, 'payroll/pay-runs'), 'POST', payload)
    },

    postPayRun(slug, id, accounts) {
      return json<PayRunResult>(
        `${documentPath(slug, 'payroll/pay-runs', id)}/actions/post`,
        'POST',
        accounts,
      )
    },

    voidPayRun(slug, id) {
      return json<PayRunResult>(
        `${documentPath(slug, 'payroll/pay-runs', id)}/actions/void`,
        'POST',
      )
    },

    listTaxAgencies(slug) {
      return request<TaxAgencyListResponse>(documentPath(slug, 'tax-agencies'))
    },

    createTaxAgency(slug, payload) {
      return json<TaxAgencyResult>(documentPath(slug, 'tax-agencies'), 'POST', payload)
    },

    listTaxCodes(slug) {
      return request<TaxCodeListResponse>(documentPath(slug, 'tax-codes'))
    },

    createTaxCode(slug, payload) {
      return json<TaxCodeResult>(documentPath(slug, 'tax-codes'), 'POST', payload)
    },

    listTaxReturns(slug) {
      return request<TaxReturnListResponse>(documentPath(slug, 'tax-returns'))
    },

    createTaxReturn(slug, payload) {
      return json<TaxReturnSummary>(documentPath(slug, 'tax-returns'), 'POST', payload)
    },

    fileTaxReturn(slug, id, payload) {
      return json<TaxReturnSummary>(
        `${documentPath(slug, 'tax-returns', id)}/actions/file`,
        'POST',
        payload,
      )
    },

    voidTaxReturn(slug, id) {
      return json<TaxReturnSummary>(
        `${documentPath(slug, 'tax-returns', id)}/actions/void`,
        'POST',
      )
    },

    getCCASchedule(slug, taxYear) {
      const query = new URLSearchParams({ tax_year: String(taxYear) })
      return request<CCAScheduleReport>(
        `${companyBase(slug)}/reports/cca?${query.toString()}`,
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
  return `Payroll request failed (${status}).`
}

/** Default client bound to the same-origin staff session. */
export const payrollApi: PayrollApi = createPayrollApi()
