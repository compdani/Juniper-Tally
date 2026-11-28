// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import type { AccountSummary } from '@/accounting/api'
import { en } from '@/i18n/en'
import {
  PayrollApiError,
  type CCAScheduleReport,
  type PayrollApi,
  type TaxAgencyResult,
  type TaxCodeResult,
  type TaxReturnSummary,
} from '@/payroll/api'
import TaxReturnsView from './TaxReturnsView.vue'

afterEach(() => {
  vi.clearAllMocks()
})

function account(
  id: number,
  code: string,
  name: string,
  type: string,
  subtype: string,
): AccountSummary {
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
  account(50, '2100', 'GST payable', 'liability', 'liability'),
  account(51, '2110', 'QST payable', 'liability', 'liability'),
]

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

function agency(id: number, name: string): TaxAgencyResult {
  return {
    id,
    name,
    registration_number: '',
    liability_account_id: 50,
    is_active: true,
  }
}

function ccaReport(overrides: Partial<CCAScheduleReport> = {}): CCAScheduleReport {
  return {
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
    ...overrides,
  }
}

function makeFake() {
  let agencies: TaxAgencyResult[] = [
    agency(3, 'Revenu Québec'),
    agency(4, 'Canada Revenue Agency'),
  ]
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

  const listTaxReturns = vi.fn(async () => ({ items: returns }))
  const createTaxReturn = vi.fn(
    async (_slug: string, payload: { tax_agency_id: number; notes?: string }) =>
      taxReturn(17, { tax_agency_id: payload.tax_agency_id, notes: payload.notes ?? '' }),
  )
  const fileTaxReturn = vi.fn(async (_slug: string, id: number) =>
    taxReturn(id, { status: 'filed', filed_at: '2026-04-15 12:00:00.000Z' }),
  )
  const voidTaxReturn = vi.fn(async (_slug: string, id: number) =>
    taxReturn(id, { status: 'voided' }),
  )
  const listTaxAgencies = vi.fn(async () => ({ items: agencies }))
  const createTaxAgency = vi.fn(async (_slug: string, payload: { name: string }) => {
    const created = agency(5, payload.name)
    agencies = [...agencies, created]
    return created
  })
  const listTaxCodes = vi.fn(async () => ({ items: codes }))
  const createTaxCode = vi.fn(
    async (_slug: string, payload: { tax_agency_id: number; code: string; name: string; rate: string }) => {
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
    },
  )
  const getCCASchedule = vi.fn(async () => ccaReport())

  const api = {
    saveEmployeePayrollProfile: vi.fn(),
    listPayRuns: vi.fn(),
    createPayRun: vi.fn(),
    postPayRun: vi.fn(),
    voidPayRun: vi.fn(),
    listTaxAgencies,
    createTaxAgency,
    listTaxCodes,
    createTaxCode,
    listTaxReturns,
    createTaxReturn,
    fileTaxReturn,
    voidTaxReturn,
    getCCASchedule,
  } as unknown as PayrollApi

  const accounts = {
    listAllAccounts: vi.fn(async () => ACCOUNTS),
  }

  return {
    api,
    accounts,
    listTaxReturns,
    createTaxReturn,
    fileTaxReturn,
    voidTaxReturn,
    listTaxAgencies,
    createTaxAgency,
    listTaxCodes,
    createTaxCode,
    getCCASchedule,
  }
}

async function mountView(fake: ReturnType<typeof makeFake>) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/:company/tax', name: 'tax-returns', component: TaxReturnsView },
      { path: '/:company/dashboard', name: 'staff-home', component: { template: '<div />' } },
    ],
  })
  await router.push('/acme/tax')
  await router.isReady()

  const i18n = createI18n({ legacy: false, locale: 'en', messages: { en } })
  const wrapper = mount(TaxReturnsView, {
    props: { api: fake.api, accounts: fake.accounts },
    global: { plugins: [router, i18n] },
  })
  await flushPromises()
  await flushPromises()
  return { wrapper }
}

describe('TaxReturnsView', () => {
  it('lists tax returns with status, sales tax, input tax, and net tax', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake)

    expect(fake.listTaxReturns).toHaveBeenCalledWith('acme')
    expect(fake.listTaxAgencies).toHaveBeenCalledWith('acme')
    expect(fake.listTaxCodes).toHaveBeenCalledWith('acme')

    const table = wrapper.get('[data-testid="tax-return-table"]').text()
    expect(table).toContain('Revenu Québec')
    expect(table).toContain('2026-01-01 – 2026-03-31')
    expect(wrapper.get('[data-testid="return-status-15"]').text()).toBe('Prepared')
    expect(wrapper.get('[data-testid="return-status-16"]').text()).toBe('Filed')
    expect(wrapper.get('[data-testid="return-sales-15"]').text()).toBe('1,500.00')
    expect(wrapper.get('[data-testid="return-input-15"]').text()).toBe('400.00')
    expect(wrapper.get('[data-testid="return-net-15"]').text()).toBe('1,100.00')
    expect(wrapper.find('[data-testid="file-return-15"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="file-return-16"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="void-return-15"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="void-return-16"]').exists()).toBe(true)
  })

  it('prepares a tax return with a period, adjustments, and notes', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake)

    await wrapper.get('[data-testid="new-tax-return"]').trigger('click')
    expect(wrapper.get('[data-testid="return-agency"]').text()).toContain('Revenu Québec')
    await wrapper.get('[data-testid="return-agency"]').setValue('4')
    await wrapper.get('[data-testid="return-period-start"]').setValue('2026-04-01')
    await wrapper.get('[data-testid="return-period-end"]').setValue('2026-06-30')
    await wrapper.get('[data-testid="return-adjustments"]').setValue('12.50')
    await wrapper.get('[data-testid="return-notes"]').setValue('Q2')
    await flushPromises()

    await wrapper.get('[data-testid="tax-return-form"]').trigger('submit')
    await flushPromises()
    await flushPromises()

    expect(fake.createTaxReturn).toHaveBeenCalledWith('acme', {
      tax_agency_id: 4,
      period_start: '2026-04-01',
      period_end: '2026-06-30',
      adjustments_cents: 1250,
      notes: 'Q2',
    })
    expect(wrapper.find('[data-testid="tax-return-form"]').exists()).toBe(false)
    expect(wrapper.get('[role="status"]').text()).toContain('Canada Revenue Agency')
    expect(fake.listTaxReturns).toHaveBeenCalledTimes(2)
  })

  it('rejects a return without a valid period', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake)

    await wrapper.get('[data-testid="new-tax-return"]').trigger('click')
    await wrapper.get('[data-testid="tax-return-form"]').trigger('submit')
    await flushPromises()

    expect(fake.createTaxReturn).not.toHaveBeenCalled()
    expect(wrapper.get('[role="alert"]').text()).toContain('Choose a valid period.')
  })

  it('files a prepared return with a settlement account and voids a filed return', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake)

    await wrapper.get('[data-testid="file-return-15"]').trigger('click')
    expect(wrapper.get('[data-testid="file-settlement"]').text()).toContain('1000 — Chequing')
    await wrapper.get('[data-testid="file-settlement"]').setValue('51')
    await wrapper.get('[data-testid="file-return-form"]').trigger('submit')
    await flushPromises()
    await flushPromises()

    expect(fake.fileTaxReturn).toHaveBeenCalledWith('acme', 15, {
      settlement_account_id: 51,
    })
    expect(wrapper.find('[data-testid="file-return-form"]').exists()).toBe(false)
    expect(wrapper.get('[role="status"]').text()).toContain('filed')

    await wrapper.get('[data-testid="void-return-16"]').trigger('click')
    await flushPromises()
    await flushPromises()

    expect(fake.voidTaxReturn).toHaveBeenCalledWith('acme', 16)
    expect(wrapper.get('[role="status"]').text()).toContain('voided')
  })

  it('posts a server conflict message when filing fails', async () => {
    const fake = makeFake()
    fake.fileTaxReturn.mockRejectedValueOnce(
      new PayrollApiError(409, 'The tax return was already filed.'),
    )
    const { wrapper } = await mountView(fake)

    await wrapper.get('[data-testid="file-return-15"]').trigger('click')
    await wrapper.get('[data-testid="file-return-form"]').trigger('submit')
    await flushPromises()
    await flushPromises()

    expect(wrapper.get('[role="alert"]').text()).toContain('The tax return was already filed.')
    expect(wrapper.find('[data-testid="file-return-form"]').exists()).toBe(true)
  })

  it('creates a tax agency and a recoverable tax code', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake)

    await wrapper.get('[data-testid="tab-agencies"]').trigger('click')

    expect(wrapper.get('[data-testid="agency-table"]').text()).toContain('Revenu Québec')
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
    expect(wrapper.get('[role="status"]').text()).toContain('Canada Revenue Agency')

    await wrapper.get('[data-testid="code-agency"]').setValue('3')
    await wrapper.get('[data-testid="code-code"]').setValue('QST')
    await wrapper.get('[data-testid="code-name"]').setValue('Quebec sales tax')
    await wrapper.get('[data-testid="code-rate"]').setValue(' 9.97555 ')
    await wrapper.get('[data-testid="tax-code-form"]').trigger('submit')
    await flushPromises()
    await flushPromises()

    expect(fake.createTaxCode).toHaveBeenCalledWith('acme', {
      tax_agency_id: 3,
      code: 'QST',
      name: 'Quebec sales tax',
      rate: '9.97555',
      is_recoverable: true,
      is_active: true,
    })
    expect(wrapper.get('[role="status"]').text()).toContain('QST')
    expect(wrapper.get('[data-testid="tax-code-table"]').text()).toContain('9.97555%')
  })

  it('rejects a tax code rate that is not a decimal percentage', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake)

    await wrapper.get('[data-testid="tab-agencies"]').trigger('click')
    await wrapper.get('[data-testid="code-agency"]').setValue('3')
    await wrapper.get('[data-testid="code-code"]').setValue('QST')
    await wrapper.get('[data-testid="code-name"]').setValue('Quebec sales tax')
    await wrapper.get('[data-testid="code-rate"]').setValue('9.975555')
    await wrapper.get('[data-testid="tax-code-form"]').trigger('submit')
    await flushPromises()

    expect(fake.createTaxCode).not.toHaveBeenCalled()
    expect(wrapper.get('[role="alert"]').text()).toContain('rate of zero or more')
  })

  it('loads the CCA schedule for a tax year with class rates and totals', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake)

    await wrapper.get('[data-testid="tab-cca"]').trigger('click')
    await wrapper.get('[data-testid="cca-year"]').setValue('2025')
    await wrapper.get('[data-testid="cca-form"]').trigger('submit')
    await flushPromises()
    await flushPromises()

    expect(fake.getCCASchedule).toHaveBeenCalledWith('acme', 2025)
    const row = wrapper.get('[data-testid="cca-row-8"]').text()
    expect(row).toContain('Furniture')
    expect(row).toContain('20%')
    expect(row).toContain('1,000.00')
    expect(row).toContain('500.00')
    expect(row).toContain('250.00')
    expect(row).toContain('1,250.00')
    expect(wrapper.get('[data-testid="cca-claim-8"]').text()).toBe('250.00')
    expect(wrapper.get('[data-testid="cca-total"]').text()).toBe('250.00')
  })

  it('rejects an invalid CCA tax year', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake)

    await wrapper.get('[data-testid="tab-cca"]').trigger('click')
    await wrapper.get('[data-testid="cca-year"]').setValue('12')
    await wrapper.get('[data-testid="cca-form"]').trigger('submit')
    await flushPromises()

    expect(fake.getCCASchedule).not.toHaveBeenCalled()
    expect(wrapper.get('[role="alert"]').text()).toContain('valid tax year')
  })
})
