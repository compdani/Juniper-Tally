// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import type { AccountSummary } from '@/accounting/api'
import { en } from '@/i18n/en'
import type {
  PayrollApi,
  TaxAgencyResult,
  TaxCodeResult,
  TaxFiling,
  TaxPayment,
  TaxReturnDetail,
  TaxReturnOptions,
  TaxReturnSummary,
} from '@/payroll/api'
import TaxReturnsView from './TaxReturnsView.vue'

afterEach(() => {
  vi.clearAllMocks()
})

function account(id: number, code: string, name: string, type: string, subtype: string): AccountSummary {
  return {
    id,
    parent_id: 0,
    code,
    name,
    type,
    subtype,
    normal_balance: type === 'asset' || type === 'expense' ? 'debit' : 'credit',
    description: '',
    active: true,
    system: false,
    balance_cents: 0,
    updated: '2026-01-01 00:00:00.000Z',
  }
}

const ACCOUNTS = [
  account(10, '1000', 'Chequing', 'asset', 'bank'),
  account(50, '2100', 'GST payable', 'liability', 'tax_payable'),
]

function agency(id: number, name: string): TaxAgencyResult {
  return { id, name, registration_number: '', liability_account_id: 50, is_active: true }
}

function taxReturn(id: number, overrides: Partial<TaxReturnSummary> = {}): TaxReturnSummary {
  return {
    id,
    tax_agency_id: 3,
    period_start: '2026-01-01',
    period_end: '2026-03-31',
    status: 'prepared',
    sales_tax_cents: 150000,
    input_tax_cents: 40000,
    adjustments_cents: 0,
    net_tax_cents: 110000,
    notes: '',
    filed_at: '',
    ...overrides,
  }
}

function filing(id: number, overrides: Partial<TaxFiling> = {}): TaxFiling {
  return {
    id,
    record_id: `rec-tr-${id}`,
    tax_return_no: `TR-00000${id}`,
    tax_agency_id: 3,
    period_start: '2026-01-01',
    period_end: '2026-03-31',
    status: 'draft',
    collected_cents: 150000,
    paid_cents: 40000,
    other_adjustments_cents: 0,
    net_cents: 110000,
    reconciliation: { difference_cents: 0 },
    lines: [
      {
        journal_line_id: 71,
        journal_entry_id: 31,
        entry_no: 'JE-000031',
        entry_date: '2026-02-01',
        source_type: 'invoice',
        doc_label: 'INV-1',
        bucket: 'collected',
        amount_cents: 150000,
        is_reversal: false,
      },
    ],
    adjustments: [],
    ...overrides,
  }
}

function detail(overrides: Partial<TaxFiling> = {}): TaxReturnDetail {
  const record = filing(15, overrides)
  return { return: record, agency_name: 'City Revenue', payments: [] }
}

function makeFake() {
  let agencies: TaxAgencyResult[] = [agency(3, 'City Revenue'), agency(4, 'State Revenue')]
  let codes: TaxCodeResult[] = [
    {
      id: 8,
      tax_agency_id: 3,
      code: 'GST',
      name: 'Goods and services tax',
      rate: '5.0000',
      is_recoverable: true,
      is_active: true,
    },
  ]
  const returns = [taxReturn(15), taxReturn(16, { status: 'filed', filed_at: '2026-04-15' })]
  const options: TaxReturnOptions = {
    agencies: agencies.map((row) => ({
      id: row.id,
      name: row.name,
      payable_account_id: row.liability_account_id,
    })),
    accounts: ACCOUNTS.map((row) => ({
      id: row.id,
      code: row.code,
      name: row.name,
      type: row.type,
      subtype: row.subtype,
    })),
    bank_accounts: [{ id: 10, code: '1000', name: 'Chequing', label: '1000 — Chequing' }],
    payment_methods: [],
    next_return_no: 'TR-000017',
  }

  const listTaxReturns = vi.fn(async () => ({ items: returns }))
  const listTaxAgencies = vi.fn(async () => ({ items: agencies }))
  const listTaxCodes = vi.fn(async () => ({ items: codes }))
  const taxReturnOptions = vi.fn(async () => options)
  const getTaxReturn = vi.fn(async (_slug: string, id: number) =>
    detail({ id, status: id === 16 ? 'filed' : 'draft' }),
  )
  const previewTaxReturn = vi.fn(async () => filing(0))
  const saveTaxReturn = vi.fn(async (_slug: string, id: number, payload: { notes?: string }) =>
    filing(id, { notes: payload.notes ?? '' }),
  )
  const createTaxReturn = vi.fn(async () => taxReturn(17, { status: 'prepared' }))
  const postTaxReturn = vi.fn(async (_slug: string, id: number) => filing(id, { status: 'filed' }))
  const cancelTaxReturn = vi.fn(async (_slug: string, id: number) => filing(id, { status: 'void' }))
  const createTaxAgency = vi.fn(async (_slug: string, payload: { name: string }) => {
    const created = agency(5, payload.name)
    agencies = [...agencies, created]
    return created
  })
  const createTaxCode = vi.fn(async (_slug: string, payload: { code: string; name: string; rate: string; tax_agency_id: number }) => {
    const created: TaxCodeResult = {
      id: 9,
      tax_agency_id: payload.tax_agency_id,
      code: payload.code,
      name: payload.name,
      rate: payload.rate,
      is_recoverable: true,
      is_active: true,
    }
    codes = [...codes, created]
    return created
  })
  const payments: TaxPayment[] = []
  const createTaxPayment = vi.fn(async (_slug: string, returnId: number, payload: Record<string, unknown>) => {
    const created: TaxPayment = {
      id: 91,
      tax_return_id: returnId,
      payment_no: 'TRP-000091',
      payment_date: String(payload.payment_date),
      direction: 'outgoing',
      status: 'draft',
      bank_account_id: Number(payload.bank_account_id),
      net_amount_cents: Number(payload.net_amount_cents),
      interest_cents: 0,
      penalty_cents: 0,
      commission_cents: 0,
      total_cents: Number(payload.net_amount_cents),
    }
    payments.push(created)
    return created
  })
  const getTaxPayment = vi.fn(async () => payments[0])
  const postTaxPayment = vi.fn(async () => ({ ...payments[0], status: 'posted' }))
  const deleteTaxPayment = vi.fn(async () => undefined)

  const api = {
    listTaxReturns,
    listTaxAgencies,
    listTaxCodes,
    taxReturnOptions,
    getTaxReturn,
    previewTaxReturn,
    saveTaxReturn,
    createTaxReturn,
    postTaxReturn,
    cancelTaxReturn,
    createTaxAgency,
    createTaxCode,
    createTaxPayment,
    getTaxPayment,
    postTaxPayment,
    deleteTaxPayment,
  } as unknown as PayrollApi
  const accounts = { listAllAccounts: vi.fn(async () => ACCOUNTS) }
  return {
    api,
    accounts,
    listTaxReturns,
    listTaxAgencies,
    getTaxReturn,
    taxReturnOptions,
    previewTaxReturn,
    saveTaxReturn,
    createTaxReturn,
    postTaxReturn,
    cancelTaxReturn,
    createTaxAgency,
    createTaxCode,
    createTaxPayment,
  }
}

async function mountView(fake: ReturnType<typeof makeFake>, path = '/acme/tax') {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/:company/tax', name: 'tax-returns', component: TaxReturnsView },
      { path: '/:company/tax-returns/create', name: 'tax-returns-create', component: TaxReturnsView },
      { path: '/:company/tax-returns/:id', name: 'tax-returns-show', component: TaxReturnsView },
      { path: '/:company/tax-returns/:id/edit', name: 'tax-returns-edit', component: TaxReturnsView },
      { path: '/:company/tax-returns/:id/payments/create', name: 'tax-returns-payment-create', component: TaxReturnsView },
      { path: '/:company/tax-returns/:id/payments/:payment', name: 'tax-returns-payment-show', component: TaxReturnsView },
      { path: '/:company/dashboard', name: 'staff-home', component: { template: '<div />' } },
    ],
  })
  await router.push(path)
  await router.isReady()

  const i18n = createI18n({ legacy: false, locale: 'en', messages: { en } })
  const wrapper = mount(TaxReturnsView, {
    props: {
      api: fake.api,
      accounts: fake.accounts,
      locks: {
        acquire: vi.fn(async () => ({ acquired: true, enabled: true, token: 'lease', version: '1', noun: 'tax return' })),
        heartbeat: vi.fn(async () => ({ status: 'held', version: '1' })),
        release: vi.fn(async () => undefined),
      } as never,
    },
    global: { plugins: [router, i18n] },
  })
  await flushPromises()
  await flushPromises()
  return { wrapper, router }
}

describe('TaxReturnsView', () => {
  it('lists tax returns with agency, period and net owing', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake)
    expect(fake.listTaxReturns).toHaveBeenCalledWith('acme', {
      q: undefined,
      status: undefined,
      page: 1,
      per_page: 25,
    })
    const table = wrapper.get('[data-testid="tax-return-table"]').text()
    expect(table).toContain('City Revenue')
    expect(table).toContain('2026-01-01')
    expect(table).toContain('1,100.00')
    expect(table).toContain('Prepared')
    expect(table).toContain('Filed')
  })

  it('previews live figures, saves a draft, and navigates to the filed view', async () => {
    const fake = makeFake()
    const { wrapper, router } = await mountView(fake, '/acme/tax-returns/create')

    expect(fake.taxReturnOptions).toHaveBeenCalledWith('acme')
    await wrapper.get('[data-testid="tax-return-no"]').setValue('TR-000017')
    await wrapper.get('[data-testid="tax-agency"]').setValue('3')
    await wrapper.get('[data-testid="tax-period-start"]').setValue('2026-01-01')
    await wrapper.get('[data-testid="tax-period-end"]').setValue('2026-03-31')
    await flushPromises()

    await wrapper.get('[data-testid="tax-return-form"]').trigger('submit')
    await flushPromises()
    await flushPromises()

    expect(fake.previewTaxReturn).toHaveBeenCalledWith(
      'acme',
      expect.objectContaining({
        tax_agency_id: 3,
        period_start: '2026-01-01',
        period_end: '2026-03-31',
      }),
    )
    expect(fake.createTaxReturn).toHaveBeenCalledWith('acme', {
      tax_agency_id: 3,
      tax_return_no: 'TR-000017',
      period_start: '2026-01-01',
      period_end: '2026-03-31',
      filing_reference: '',
      notes: '',
      excluded_journal_line_ids: [],
      adjustments: [],
    })
    expect(router.currentRoute.value.name).toBe('tax-returns-show')
  })

  it('files a draft and voids a filed return with a reason', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake, '/acme/tax-returns/15')
    await flushPromises()

    expect(wrapper.get('[data-testid="tax-return-detail"]').text()).toContain('TR-0000015')
    await wrapper.get('[data-testid="file-tax-return"]').trigger('click')
    await flushPromises()
    await flushPromises()
    expect(fake.saveTaxReturn).toHaveBeenCalled()
    expect(fake.postTaxReturn).toHaveBeenCalledWith('acme', 15, null, { token: 'lease', version: '1' })

    const second = await mountView(fake, '/acme/tax-returns/16')
    await flushPromises()
    await second.wrapper.get('[data-testid="tax-void-reason"]').setValue('Wrong period')
    await second.wrapper.get('[data-testid="void-tax-return"]').trigger('click')
    await flushPromises()
    await flushPromises()
    expect(fake.cancelTaxReturn).toHaveBeenCalledWith('acme', 16, 'Wrong period', { token: 'lease', version: '1' })
  })

  it('creates an agency and a recoverable tax code', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake)
    await wrapper.get('[data-testid="tab-agencies"]').trigger('click')
    await flushPromises()

    await wrapper.get('[data-testid="agency-name"]').setValue('Canada Revenue Agency')
    await wrapper.get('[data-testid="agency-registration"]').setValue('123456789RT0001')
    await wrapper.get('[data-testid="agency-liability"]').setValue('50')
    await wrapper.get('[data-testid="agency-form"]').trigger('submit')
    await flushPromises()
    await flushPromises()

    expect(fake.createTaxAgency).toHaveBeenCalledWith('acme', {
      name: 'Canada Revenue Agency',
      registration_number: '123456789RT0001',
      liability_account_id: 50,
      is_active: true,
    })

    await wrapper.get('[data-testid="code-agency"]').setValue('3')
    await wrapper.get('[data-testid="code-code"]').setValue('QST')
    await wrapper.get('[data-testid="code-name"]').setValue('State sales tax')
    await wrapper.get('[data-testid="code-rate"]').setValue('9.97555')
    await wrapper.get('[data-testid="tax-code-form"]').trigger('submit')
    await flushPromises()
    await flushPromises()

    expect(fake.createTaxCode).toHaveBeenCalledWith('acme', {
      tax_agency_id: 3,
      code: 'QST',
      name: 'State sales tax',
      rate: '9.97555',
      is_recoverable: true,
      is_active: true,
    })
    expect(wrapper.get('[data-testid="tax-code-table"]').text()).toContain('9.97555%')
  })

  it('records a payment against a filed return', async () => {
    const fake = makeFake()
    const { wrapper, router } = await mountView(fake, '/acme/tax-returns/16/payments/create')
    await flushPromises()

    await wrapper.get('input[type="date"]').setValue('2026-04-20')
    const amount = wrapper.findAll('input[inputmode="decimal"]')[0]
    await amount.setValue('1100.00')
    await wrapper.get('[data-testid="tax-payment-form"] form').trigger('submit')
    await flushPromises()
    await flushPromises()

    expect(fake.createTaxPayment).toHaveBeenCalledWith(
      'acme',
      16,
      expect.objectContaining({ net_amount_cents: 110000, bank_account_id: 10 }),
    )
    expect(router.currentRoute.value.name).toBe('tax-returns-payment-show')
  })
})
