import { describe, expect, it } from 'vitest'
import {
  PAY_FREQUENCIES,
  PROVINCES,
  PayrollApiError,
  createPayrollApi,
  type PayRunResult,
  type PayrollApi,
} from './api'

interface CapturedCall {
  url: string
  method: string
  headers: Headers
  body: unknown
}

function installFetch(
  respond: (call: CapturedCall) => Response,
): { calls: CapturedCall[]; fetchImpl: typeof fetch } {
  const calls: CapturedCall[] = []
  const fetchImpl = (async (input: RequestInfo | URL, init?: RequestInit) => {
    const call: CapturedCall = {
      url: String(input),
      method: (init?.method ?? 'GET').toUpperCase(),
      headers: new Headers(init?.headers),
      body: init?.body,
    }
    calls.push(call)
    return respond(call)
  }) as typeof fetch
  return { calls, fetchImpl }
}

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'content-type': 'application/json' },
  })
}

function client(respond: (call: CapturedCall) => Response): {
  api: PayrollApi
  calls: CapturedCall[]
} {
  const { calls, fetchImpl } = installFetch(respond)
  const api = createPayrollApi({ fetchImpl, token: () => 'staff-token' })
  return { api, calls }
}

const BASE = '/api/lineledger/companies/acme'

function payRun(id: number, overrides: Partial<PayRunResult> = {}): PayRunResult {
  return {
    id,
    pay_run_no: `PR-${String(id).padStart(6, '0')}`,
    pay_frequency: 'biweekly',
    period_start: '2026-03-01',
    period_end: '2026-03-14',
    pay_date: '2026-03-20',
    status: 'draft',
    gross_cents: 400000,
    employee_deductions_cents: 80000,
    net_cents: 320000,
    employer_contributions_cents: 30000,
    updated: '2026-03-20 00:00:00.000Z',
    items: [],
    ...overrides,
  }
}

describe('payroll API client', () => {
  it('saves an employee profile with SIN and never exposes it in the result', async () => {
    const { api, calls } = client(() =>
      jsonResponse({
        id: 7,
        contact_id: 22,
        province: 'QC',
        pay_frequency: 'biweekly',
        pay_type: 'salary',
        rate_cents: 250000,
        federal_td1_cents: 0,
        provincial_td1_cents: 0,
        vacation_rate_bps: 400,
        cpp_exempt: false,
        ei_exempt: false,
        qpip_exempt: false,
        has_sin: true,
        active: true,
      }),
    )

    const result = await api.saveEmployeePayrollProfile('acme', {
      contact_id: 22,
      province: 'QC',
      pay_frequency: 'biweekly',
      pay_type: 'salary',
      rate_cents: 250000,
      federal_td1_cents: 0,
      provincial_td1_cents: 0,
      vacation_rate_bps: 400,
      cpp_exempt: false,
      ei_exempt: false,
      qpip_exempt: false,
      sin: '046 454 286',
      active: true,
    })

    expect(result.has_sin).toBe(true)
    expect(result).not.toHaveProperty('sin')
    expect(calls[0].url).toBe(`${BASE}/payroll/profiles`)
    expect(calls[0].method).toBe('POST')
    expect(calls[0].headers.get('authorization')).toBe('Bearer staff-token')
    expect(calls[0].headers.get('content-type')).toBe('application/json')
    expect(JSON.parse(String(calls[0].body))).toMatchObject({
      contact_id: 22,
      province: 'QC',
      sin: '046 454 286',
      vacation_rate_bps: 400,
    })
  })

  it('lists pay runs from the payroll collection', async () => {
    const { api, calls } = client(() =>
      jsonResponse({ items: [payRun(1), payRun(2, { status: 'posted' })] }),
    )

    const page = await api.listPayRuns('acme')

    expect(page.items.map((row) => row.id)).toEqual([1, 2])
    expect(calls[0].url).toBe(`${BASE}/payroll/pay-runs`)
    expect(calls[0].method).toBe('GET')
    expect(calls[0].headers.get('authorization')).toBe('Bearer staff-token')
  })

  it('creates and calculates a pay run with employee hours or regular pay', async () => {
    const { api, calls } = client(() => jsonResponse(payRun(11), 201))

    const result = await api.createPayRun('acme', {
      pay_frequency: 'biweekly',
      period_start: '2026-03-01',
      period_end: '2026-03-14',
      pay_date: '2026-03-20',
      items: [
        { contact_id: 22, hours: '80' },
        { contact_id: 23, regular_pay_cents: 200000 },
      ],
    })

    expect(result.id).toBe(11)
    expect(calls[0].url).toBe(`${BASE}/payroll/pay-runs`)
    expect(calls[0].method).toBe('POST')
    expect(JSON.parse(String(calls[0].body))).toEqual({
      pay_frequency: 'biweekly',
      period_start: '2026-03-01',
      period_end: '2026-03-14',
      pay_date: '2026-03-20',
      items: [
        { contact_id: 22, hours: '80' },
        { contact_id: 23, regular_pay_cents: 200000 },
      ],
    })
  })

  it('posts a pay run with wages, employer tax, liability, and clearing accounts', async () => {
    const { api, calls } = client(() => jsonResponse(payRun(11, { status: 'posted' })))

    const result = await api.postPayRun('acme', 11, {
      wages_expense_account_id: 40,
      employer_tax_expense_account_id: 41,
      cpp_payable_account_id: 50,
      ei_payable_account_id: 51,
      income_tax_payable_account_id: 52,
      net_pay_clearing_account_id: 10,
    })

    expect(result.status).toBe('posted')
    expect(calls[0].url).toBe(`${BASE}/payroll/pay-runs/11/actions/post`)
    expect(calls[0].method).toBe('POST')
    expect(JSON.parse(String(calls[0].body))).toEqual({
      wages_expense_account_id: 40,
      employer_tax_expense_account_id: 41,
      cpp_payable_account_id: 50,
      ei_payable_account_id: 51,
      income_tax_payable_account_id: 52,
      net_pay_clearing_account_id: 10,
    })
  })

  it('voids a pay run without a request body', async () => {
    const { api, calls } = client(() => jsonResponse(payRun(11, { status: 'voided' })))

    await api.voidPayRun('acme', 11)

    expect(calls[0].url).toBe(`${BASE}/payroll/pay-runs/11/actions/void`)
    expect(calls[0].method).toBe('POST')
    expect(calls[0].body).toBeUndefined()
    expect(calls[0].headers.get('content-type')).toBeNull()
  })
})

describe('tax API client', () => {
  it('lists and creates tax agencies', async () => {
    const { api, calls } = client((call) =>
      call.method === 'POST'
        ? jsonResponse(
            { id: 4, name: 'CRA', registration_number: '123', liability_account_id: 50, is_active: true },
            201,
          )
        : jsonResponse({
            items: [
              { id: 3, name: 'Revenu Québec', registration_number: '', liability_account_id: 51, is_active: true },
            ],
          }),
    )

    const page = await api.listTaxAgencies('acme')
    expect(page.items[0].name).toBe('Revenu Québec')
    expect(page.items[0].is_active).toBe(true)
    expect(calls[0].url).toBe(`${BASE}/tax-agencies`)
    expect(calls[0].method).toBe('GET')

    const created = await api.createTaxAgency('acme', {
      name: 'CRA',
      registration_number: '123',
      liability_account_id: 50,
      is_active: true,
    })
    expect(created.id).toBe(4)
    expect(calls[1].url).toBe(`${BASE}/tax-agencies`)
    expect(calls[1].method).toBe('POST')
    expect(JSON.parse(String(calls[1].body))).toEqual({
      name: 'CRA',
      registration_number: '123',
      liability_account_id: 50,
      is_active: true,
    })
  })

  it('lists and creates tax codes with recoverability', async () => {
    const { api, calls } = client((call) =>
      call.method === 'POST'
        ? jsonResponse(
            {
              id: 9,
              tax_agency_id: 3,
              code: 'GST',
              name: 'GST',
              rate: '5.0000',
              is_recoverable: true,
              is_active: true,
            },
            201,
          )
        : jsonResponse({
            items: [
              {
                id: 8,
                tax_agency_id: 3,
                code: 'QST',
                name: 'QST',
                rate: '9.975',
                is_recoverable: true,
                is_active: true,
              },
            ],
          }),
    )

    const page = await api.listTaxCodes('acme')
    expect(page.items[0].rate).toBe('9.975')
    expect(page.items[0].is_active).toBe(true)
    expect(calls[0].url).toBe(`${BASE}/tax-codes`)

    await api.createTaxCode('acme', {
      tax_agency_id: 3,
      code: 'GST',
      name: 'GST',
      rate: '5.0000',
      is_recoverable: true,
      is_active: true,
    })
    expect(calls[1].url).toBe(`${BASE}/tax-codes`)
    expect(JSON.parse(String(calls[1].body))).toEqual({
      tax_agency_id: 3,
      code: 'GST',
      name: 'GST',
      rate: '5.0000',
      is_recoverable: true,
      is_active: true,
    })
  })

  it('lists, prepares, files, and voids tax returns', async () => {
    const taxReturn = {
      id: 15,
      tax_agency_id: 3,
      period_start: '2026-01-01',
      period_end: '2026-03-31',
      status: 'prepared',
      sales_tax_cents: 150000,
      input_tax_cents: 40000,
      adjustments_cents: 0,
      net_tax_cents: 110000,
      notes: '',
      journal_entry_id: 0,
      filed_at: '',
    }
    const { api, calls } = client((call) => {
      if (call.url.includes('/actions/file')) {
        return jsonResponse({ ...taxReturn, status: 'filed', filed_at: '2026-04-15 12:00:00.000Z' })
      }
      if (call.url.includes('/actions/void')) {
        return jsonResponse({ ...taxReturn, status: 'voided' })
      }
      if (call.method === 'POST') {
        return jsonResponse(taxReturn, 201)
      }
      return jsonResponse({ items: [taxReturn] })
    })

    const page = await api.listTaxReturns('acme')
    expect(page.items[0].net_tax_cents).toBe(110000)
    expect(calls[0].url).toBe(`${BASE}/tax-returns`)

    const created = await api.createTaxReturn('acme', {
      tax_agency_id: 3,
      period_start: '2026-01-01',
      period_end: '2026-03-31',
      adjustments_cents: 0,
      notes: 'Q1',
    })
    expect(created.id).toBe(15)
    expect(calls[1].url).toBe(`${BASE}/tax-returns`)
    expect(calls[1].method).toBe('POST')
    expect(JSON.parse(String(calls[1].body))).toEqual({
      tax_agency_id: 3,
      period_start: '2026-01-01',
      period_end: '2026-03-31',
      adjustments_cents: 0,
      notes: 'Q1',
    })

    const filed = await api.fileTaxReturn('acme', 15, { settlement_account_id: 50 })
    expect(filed.status).toBe('filed')
    expect(calls[2].url).toBe(`${BASE}/tax-returns/15/actions/file`)
    expect(JSON.parse(String(calls[2].body))).toEqual({ settlement_account_id: 50 })

    const voided = await api.voidTaxReturn('acme', 15)
    expect(voided.status).toBe('voided')
    expect(calls[3].url).toBe(`${BASE}/tax-returns/15/actions/void`)
    expect(calls[3].body).toBeUndefined()
  })

  it('loads the CCA schedule for a tax year', async () => {
    const report = {
      tax_year: 2026,
      rows: [
        {
          class: '8',
          label: 'Furniture',
          rate: 0.2,
          opening_cents: 100000,
          additions_cents: 50000,
          cca_cents: 25000,
          closing_cents: 125000,
        },
      ],
      total_cca_cents: 25000,
    }
    const { api, calls } = client(() => jsonResponse(report))

    const result = await api.getCCASchedule('acme', 2026)

    expect(result.rows[0].cca_cents).toBe(25000)
    expect(result.rows[0].rate).toBe(0.2)
    expect(result.total_cca_cents).toBe(25000)
    const url = new URL(calls[0].url, 'http://line.test')
    expect(url.pathname).toBe(`${BASE}/reports/cca`)
    expect(url.searchParams.get('tax_year')).toBe('2026')
    expect(calls[0].method).toBe('GET')
  })

  it('loads payroll profiles, remittances and year-end slips', async () => {
    const { api, calls } = client((call) =>
      call.url.includes('.xml')
        ? new Response(new Blob(['<xml />'], { type: 'application/xml' }), { status: 200 })
        : jsonResponse({ items: [] }),
    )

    await api.listEmployeeProfiles('acme')
    expect(calls[0].url).toBe(`${BASE}/payroll/profiles`)

    await api.getEmployeeProfile('acme', 22)
    expect(calls[1].url).toBe(`${BASE}/payroll/profiles/22`)

    await api.listPayrollRecurringItems('acme', 22)
    expect(calls[2].url).toBe(`${BASE}/payroll/profiles/22/recurring-items`)

    await api.listPayrollRemittances('acme')
    expect(calls[3].url).toBe(`${BASE}/payroll/remittances`)

    await api.getPayrollRemittancePreview('acme', 'revenu-quebec', '2026-03-01', '2026-03-31')
    const previewUrl = new URL(calls[4].url, 'http://line.test')
    expect(previewUrl.pathname).toBe(`${BASE}/payroll/reports/revenu-quebec`)
    expect(previewUrl.searchParams.get('period_start')).toBe('2026-03-01')
    expect(previewUrl.searchParams.get('period_end')).toBe('2026-03-31')

    await api.getPayrollSlips('acme', 't4', 2025)
    const slipsUrl = new URL(calls[5].url, 'http://line.test')
    expect(slipsUrl.pathname).toBe(`${BASE}/payroll/reports/t4`)
    expect(slipsUrl.searchParams.get('year')).toBe('2025')

    await api.setPayrollSlipsFinalized('acme', 'rl1', 2025, true)
    const finalizeUrl = new URL(calls[6].url, 'http://line.test')
    expect(finalizeUrl.pathname).toBe(`${BASE}/payroll/reports/rl1/actions/finalize`)
    expect(finalizeUrl.searchParams.get('year')).toBe('2025')
    expect(calls[6].method).toBe('POST')

    const blob = await api.downloadPayrollSlipXml('acme', 't4', 2025)
    expect(blob).toBeInstanceOf(Blob)
    const xmlUrl = new URL(calls[7].url, 'http://line.test')
    expect(xmlUrl.pathname).toBe(`${BASE}/payroll/reports/t4.xml`)
    expect(calls[7].headers.get('authorization')).toBe('Bearer staff-token')
  })

  it('records and reverses a remittance with its bank account', async () => {
    const { api, calls } = client(() =>
      jsonResponse({ id: 9, status: 'paid', total_cents: 35000 }, 201),
    )

    await api.createPayrollRemittance('acme', {
      agency: 'cra',
      period_start: '2026-03-01',
      period_end: '2026-03-31',
      due_date: '2026-04-15',
      payment_date: '2026-04-14',
      bank_account_id: 10,
      reference: 'CRA-2',
    })
    expect(calls[0].url).toBe(`${BASE}/payroll/remittances`)
    expect(JSON.parse(String(calls[0].body))).toMatchObject({
      agency: 'cra',
      bank_account_id: 10,
      reference: 'CRA-2',
    })

    await api.voidPayrollRemittance('acme', 9)
    expect(calls[1].url).toBe(`${BASE}/payroll/remittances/9/actions/void`)
    expect(calls[1].method).toBe('POST')
  })

  it('surfaces server validation messages and network failures', async () => {
    const conflict = client(() => jsonResponse({ message: 'The pay run was already posted.' }, 409))
    const error = await conflict.api
      .postPayRun('acme', 11, {
        wages_expense_account_id: 40,
        employer_tax_expense_account_id: 41,
        net_pay_clearing_account_id: 10,
      })
      .catch((err: unknown) => err)
    expect(error).toBeInstanceOf(PayrollApiError)
    expect((error as PayrollApiError).status).toBe(409)
    expect((error as PayrollApiError).message).toBe('The pay run was already posted.')

    const offline = createPayrollApi({
      token: () => 'staff-token',
      fetchImpl: (async () => {
        throw new Error('offline')
      }) as typeof fetch,
    })
    const networkError = await offline.listPayRuns('acme').catch((err: unknown) => err)
    expect(networkError).toBeInstanceOf(PayrollApiError)
    expect((networkError as PayrollApiError).status).toBe(0)
  })
})

describe('payroll and tax constants', () => {
  it('offers every supported pay frequency', () => {
    expect(PAY_FREQUENCIES).toEqual(['weekly', 'biweekly', 'semi_monthly', 'monthly'])
  })

  it('includes every province and territory with Quebec', () => {
    expect(PROVINCES).toHaveLength(13)
    expect(PROVINCES).toContain('AB')
    expect(PROVINCES).toContain('QC')
    expect(PROVINCES).toContain('YT')
  })
})
