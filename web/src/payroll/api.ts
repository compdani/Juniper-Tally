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
  accrue_vacation?: boolean
  income_tax_exempt?: boolean
  federal_claim_zero?: boolean
  provincial_claim_zero?: boolean
  annual_tax_deductions_cents?: number
  additional_tax_cents?: number
  date_of_birth?: string
  cpt30_election_date?: string
  workers_comp_exempt?: boolean
  workers_comp_rate_bp?: number | null
  hire_date?: string
  employee_id?: string
  job_title?: string
  document_locale?: string
  dental_benefits_code?: number
  default_hours_per_period?: number
  indian_act_exempt?: boolean
  banked_overtime_enabled?: boolean
  banked_overtime_agreement_date?: string
  banked_overtime_multiplier_bp?: number | null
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

/** Read projection of one employee profile. The SIN itself is never present. */
export interface EmployeePayrollProfileDetail extends EmployeePayrollProfileResult {
  accrue_vacation: boolean
  income_tax_exempt: boolean
  federal_claim_zero: boolean
  provincial_claim_zero: boolean
  workers_comp_exempt: boolean
  workers_comp_rate_bp?: number | null
  annual_tax_deductions_cents: number
  additional_tax_cents: number
  date_of_birth?: string
  hire_date: string
  cpt30_election_date?: string
  employee_id: string
  job_title: string
  document_locale: string
  dental_benefits_code: number
  default_hours_per_period: number
  indian_act_exempt: boolean
  banked_overtime_enabled: boolean
  banked_overtime_agreement_date: string
  banked_overtime_multiplier_bp?: number | null
}

export interface PayrollProfileListResponse {
  items: EmployeePayrollProfileDetail[]
}

export type PayrollRecurringKind = 'earning' | 'deduction' | 'contribution' | 'accrual'

export interface PayrollRecurringItem {
  kind: PayrollRecurringKind
  code: string
  name: string
  type?: string
  calc_type?: 'fixed' | 'percent_of_gross' | (string & {})
  calc_basis?: string
  amount_cents: number
  percent_bp: number
  annual_maximum_cents?: number | null
  cpp_qpp?: boolean | null
  ei_insurable_earnings?: boolean | null
  qpip?: boolean | null
  taxable_federal?: boolean | null
  taxable_provincial?: boolean | null
  pre_tax_federal?: boolean | null
  pre_tax_provincial?: boolean | null
  tax_as_bonus?: boolean | null
  add_to_net_pay_only?: boolean | null
  add_to_bases_only: boolean
  subtract_from_salary: boolean
  expense_account_id?: number
  liability_account_id?: number
  t4_box?: string
  active: boolean
}

export interface PayrollRecurringItemListResponse {
  items: PayrollRecurringItem[]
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

export interface PayrollChequeSummary {
  id: number
  cheque_no: string
  cheque_date: string
  status: string
  payee_name: string
  amount_cents: number
}

export interface PayrollChequeListResponse {
  items: PayrollChequeSummary[]
}

export type RemittanceAgency = 'cra' | 'revenu_quebec' | 'workers_comp'

export interface PayrollRemittanceSummaryRow {
  id: number
  agency: RemittanceAgency | (string & {})
  frequency: string
  period_start: string
  period_end: string
  due_date: string
  payment_date: string
  status: string
  total_cents: number
  breakdown?: Record<string, number>
  reference: string
  notes: string
}

export interface PayrollRemittanceListResponse {
  items: PayrollRemittanceSummaryRow[]
}

export interface PayrollRemittanceWritePayload {
  agency: RemittanceAgency
  period_start: string
  period_end: string
  due_date: string
  payment_date: string
  bank_account_id: number
  reference?: string
  notes?: string
}

export interface PayrollRemittanceResult extends PayrollRemittanceWritePayload {
  id: number
  status: string
  frequency: string
  total_cents: number
  breakdown: Record<string, number>
  journal_entry_id?: number
}

/** Breakdown returned by the PD7A, Revenu Québec and workers' compensation previews. */
export interface PayrollRemittancePreview {
  [key: string]: number
}

export interface PayrollSlipAmounts {
  employment_cents: number
  indian_act_employment_cents: number
  cpp_cents: number
  cpp2_cents: number
  qpp_cents: number
  qpp2_cents: number
  ei_cents: number
  income_tax_cents: number
  quebec_tax_cents: number
  insurable_cents: number
  pensionable_cents: number
  qpip_cents: number
  qpip_insurable_cents: number
  employer_cpp_cents: number
  employer_cpp2_cents: number
  employer_qpp_cents: number
  employer_qpp2_cents: number
  employer_ei_cents: number
  employer_qpip_cents: number
  qhsf_cents: number
}

export interface PayrollSlipRow extends PayrollSlipAmounts {
  contact_id: number
  name: string
  province: string
  other?: Record<string, number>
}

export interface PayrollSlipReport {
  type: 't4' | 'rl1' | (string & {})
  year: number
  finalized_at?: string
  wsdrf_applicable?: boolean
  slips: PayrollSlipRow[]
  totals: PayrollSlipAmounts
}

export interface PayrollROEPeriod {
  period_end: string
  insurable_hours: number
  insurable_earnings_cents: number
}

export interface PayrollROEReport {
  employee: string
  first_day: string
  last_day: string
  final_period_end: string
  pay_period_type: string
  reason: string
  total_insurable_hours: number
  total_insurable_earnings_cents: number
  block_15b_periods: number
  periods: PayrollROEPeriod[]
}

export interface PayrollApi {
  saveEmployeePayrollProfile(
    slug: string,
    payload: EmployeePayrollProfileWritePayload,
  ): Promise<EmployeePayrollProfileResult>
  listEmployeeProfiles(slug: string): Promise<PayrollProfileListResponse>
  getEmployeeProfile(slug: string, contactId: number): Promise<EmployeePayrollProfileDetail>
  listPayrollRecurringItems(
    slug: string,
    contactId: number,
  ): Promise<PayrollRecurringItemListResponse>
  savePayrollRecurringItems(
    slug: string,
    contactId: number,
    items: PayrollRecurringItem[],
  ): Promise<void>
  listPayRuns(slug: string): Promise<PayRunListResponse>
  getPayRun(slug: string, id: number): Promise<PayRunResult>
  createPayRun(slug: string, payload: PayRunWritePayload): Promise<PayRunResult>
  recalculatePayRun(slug: string, id: number, payload: PayRunWritePayload): Promise<PayRunResult>
  postPayRun(slug: string, id: number, accounts: PayRunPostingAccounts): Promise<PayRunResult>
  voidPayRun(slug: string, id: number): Promise<PayRunResult>
  listPayrollCheques(slug: string): Promise<PayrollChequeListResponse>
  voidPayrollCheque(slug: string, id: number): Promise<void>
  listPayrollRemittances(slug: string): Promise<PayrollRemittanceListResponse>
  createPayrollRemittance(
    slug: string,
    payload: PayrollRemittanceWritePayload,
  ): Promise<PayrollRemittanceResult>
  voidPayrollRemittance(slug: string, id: number): Promise<void>
  getPayrollRemittancePreview(
    slug: string,
    report: 'pd7a' | 'revenu-quebec' | 'workers-comp',
    periodStart: string,
    periodEnd: string,
  ): Promise<PayrollRemittancePreview>
  getPayrollSlips(slug: string, kind: 't4' | 'rl1', year: number): Promise<PayrollSlipReport>
  setPayrollSlipsFinalized(
    slug: string,
    kind: 't4' | 'rl1',
    year: number,
    finalized: boolean,
  ): Promise<void>
  downloadPayrollSlipXml(slug: string, kind: 't4' | 'rl1', year: number): Promise<Blob>
  getPayrollROE(
    slug: string,
    contactId: number,
    lastDay: string,
    reason: string,
  ): Promise<PayrollROEReport>
  downloadPayrollROEXml(
    slug: string,
    contactId: number,
    lastDay: string,
    reason: string,
  ): Promise<Blob>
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

  async function requestBlob(path: string): Promise<Blob> {
    const headers = new Headers({ Accept: 'application/xml' })
    const token = staffToken()
    if (token) {
      headers.set('Authorization', `Bearer ${token}`)
    }
    const fetchImpl = options.fetchImpl ?? globalThis.fetch.bind(globalThis)
    let response: Response
    try {
      response = await fetchImpl(`${baseURL}${path}`, { headers })
    } catch {
      throw new PayrollApiError(0, 'network')
    }
    if (!response.ok) {
      const payload = await readPayload(response)
      throw new PayrollApiError(response.status, errorMessage(payload, response.status), payload)
    }
    return response.blob()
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

    listEmployeeProfiles(slug) {
      return request<PayrollProfileListResponse>(`${companyBase(slug)}/payroll/profiles`)
    },

    getEmployeeProfile(slug, contactId) {
      return request<EmployeePayrollProfileDetail>(
        `${companyBase(slug)}/payroll/profiles/${encodeURIComponent(String(contactId))}`,
      )
    },

    listPayrollRecurringItems(slug, contactId) {
      return request<PayrollRecurringItemListResponse>(
        `${companyBase(slug)}/payroll/profiles/${encodeURIComponent(String(contactId))}/recurring-items`,
      )
    },

    async savePayrollRecurringItems(slug, contactId, items) {
      await json<unknown>(
        `${companyBase(slug)}/payroll/profiles/${encodeURIComponent(String(contactId))}/recurring-items`,
        'PUT',
        { items },
      )
    },

    listPayRuns(slug) {
      return request<PayRunListResponse>(documentPath(slug, 'payroll/pay-runs'))
    },

    getPayRun(slug, id) {
      return request<PayRunResult>(documentPath(slug, 'payroll/pay-runs', id))
    },

    createPayRun(slug, payload) {
      return json<PayRunResult>(documentPath(slug, 'payroll/pay-runs'), 'POST', payload)
    },

    recalculatePayRun(slug, id, payload) {
      return json<PayRunResult>(
        `${documentPath(slug, 'payroll/pay-runs', id)}/actions/recalculate`,
        'POST',
        payload,
      )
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

    listPayrollCheques(slug) {
      return request<PayrollChequeListResponse>(`${companyBase(slug)}/payroll/cheques`)
    },

    async voidPayrollCheque(slug, id) {
      await json<unknown>(
        `${companyBase(slug)}/payroll/cheques/${encodeURIComponent(String(id))}/actions/void`,
        'POST',
      )
    },

    listPayrollRemittances(slug) {
      return request<PayrollRemittanceListResponse>(`${companyBase(slug)}/payroll/remittances`)
    },

    createPayrollRemittance(slug, payload) {
      return json<PayrollRemittanceResult>(
        `${companyBase(slug)}/payroll/remittances`,
        'POST',
        payload,
      )
    },

    async voidPayrollRemittance(slug, id) {
      await json<unknown>(
        `${companyBase(slug)}/payroll/remittances/${encodeURIComponent(String(id))}/actions/void`,
        'POST',
      )
    },

    getPayrollRemittancePreview(slug, report, periodStart, periodEnd) {
      const query = new URLSearchParams({ period_start: periodStart, period_end: periodEnd })
      return request<PayrollRemittancePreview>(
        `${companyBase(slug)}/payroll/reports/${report}?${query.toString()}`,
      )
    },

    getPayrollSlips(slug, kind, year) {
      const query = new URLSearchParams({ year: String(year) })
      return request<PayrollSlipReport>(
        `${companyBase(slug)}/payroll/reports/${kind}?${query.toString()}`,
      )
    },

    async setPayrollSlipsFinalized(slug, kind, year, finalized) {
      const query = new URLSearchParams({ year: String(year) })
      await json<unknown>(
        `${companyBase(slug)}/payroll/reports/${kind}/actions/${finalized ? 'finalize' : 'unlock'}?${query.toString()}`,
        'POST',
      )
    },

    downloadPayrollSlipXml(slug, kind, year) {
      const query = new URLSearchParams({ year: String(year) })
      return requestBlob(
        `${companyBase(slug)}/payroll/reports/${kind}.xml?${query.toString()}`,
      )
    },

    getPayrollROE(slug, contactId, lastDay, reason) {
      const query = new URLSearchParams({
        contact_id: String(contactId),
        last_day: lastDay,
        reason,
      })
      return request<PayrollROEReport>(
        `${companyBase(slug)}/payroll/reports/roe?${query.toString()}`,
      )
    },

    downloadPayrollROEXml(slug, contactId, lastDay, reason) {
      const query = new URLSearchParams({
        contact_id: String(contactId),
        last_day: lastDay,
        reason,
      })
      return requestBlob(
        `${companyBase(slug)}/payroll/reports/roe.xml?${query.toString()}`,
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
