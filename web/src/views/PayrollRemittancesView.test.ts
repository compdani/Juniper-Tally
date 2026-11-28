// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import type { AccountSummary } from '@/accounting/api'
import { en } from '@/i18n/en'
import {
  PayrollApiError,
  type PayrollApi,
  type PayrollRemittanceSummaryRow,
} from '@/payroll/api'
import PayrollRemittancesView from './PayrollRemittancesView.vue'

afterEach(() => {
  vi.clearAllMocks()
})

function account(id: number, code: string, name: string): AccountSummary {
  return {
    id,
    parent_id: 0,
    code,
    name,
    type: 'asset',
    subtype: 'bank',
    normal_balance: 'debit',
    description: '',
    active: true,
    system: false,
    balance_cents: 0,
    updated: '2026-01-01 00:00:00.000Z',
  }
}

function remittance(
  overrides: Partial<PayrollRemittanceSummaryRow> = {},
): PayrollRemittanceSummaryRow {
  return {
    id: 3,
    agency: 'cra',
    frequency: 'monthly',
    period_start: '2026-02-01',
    period_end: '2026-02-28',
    due_date: '2026-03-15',
    payment_date: '2026-03-14',
    status: 'paid',
    total_cents: 123456,
    breakdown: { remittance_due_cents: 123456 },
    reference: 'CRA-1',
    notes: '',
    ...overrides,
  }
}

function makeFake() {
  let items: PayrollRemittanceSummaryRow[] = [
    remittance(),
    remittance({ id: 4, agency: 'revenu_quebec', status: 'voided', total_cents: 5000 }),
  ]
  const listPayrollRemittances = vi.fn(async () => ({ items }))
  const getPayrollRemittancePreview = vi.fn(async () => ({
    total_cpp_cents: 10000,
    total_ei_cents: 5000,
    tax_cents: 20000,
    remittance_due_cents: 35000,
  }))
  const createPayrollRemittance = vi.fn(async () => ({
    id: 9,
    agency: 'cra' as const,
    period_start: '2026-03-01',
    period_end: '2026-03-31',
    due_date: '2026-04-15',
    payment_date: '2026-04-14',
    bank_account_id: 10,
    reference: 'CRA-2',
    notes: '',
    status: 'paid',
    frequency: 'monthly',
    total_cents: 35000,
    breakdown: { remittance_due_cents: 35000 },
  }))
  const voidPayrollRemittance = vi.fn(async () => {
    items = items.map((item) => (item.id === 3 ? { ...item, status: 'voided' } : item))
  })

  const api = {
    listPayrollRemittances,
    getPayrollRemittancePreview,
    createPayrollRemittance,
    voidPayrollRemittance,
    saveEmployeePayrollProfile: vi.fn(),
    listEmployeeProfiles: vi.fn(),
    getEmployeeProfile: vi.fn(),
    listPayrollRecurringItems: vi.fn(),
    savePayrollRecurringItems: vi.fn(),
    listPayRuns: vi.fn(),
    getPayRun: vi.fn(),
    createPayRun: vi.fn(),
    recalculatePayRun: vi.fn(),
    postPayRun: vi.fn(),
    voidPayRun: vi.fn(),
    listPayrollCheques: vi.fn(),
    voidPayrollCheque: vi.fn(),
    getPayrollSlips: vi.fn(),
    setPayrollSlipsFinalized: vi.fn(),
    downloadPayrollSlipXml: vi.fn(),
    getPayrollROE: vi.fn(),
    downloadPayrollROEXml: vi.fn(),
    listTaxAgencies: vi.fn(),
    createTaxAgency: vi.fn(),
    listTaxCodes: vi.fn(),
    createTaxCode: vi.fn(),
    listTaxReturns: vi.fn(),
    createTaxReturn: vi.fn(),
    fileTaxReturn: vi.fn(),
    voidTaxReturn: vi.fn(),
    getCCASchedule: vi.fn(),
  } as unknown as PayrollApi

  const accounts = { listAllAccounts: vi.fn(async () => [account(10, '1000', 'Chequing')]) }
  return {
    api,
    accounts,
    listPayrollRemittances,
    getPayrollRemittancePreview,
    createPayrollRemittance,
    voidPayrollRemittance,
  }
}

async function mountView(
  fake: ReturnType<typeof makeFake>,
  path = '/acme/payroll/reports/remittances',
) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/:company/payroll', name: 'payroll', component: { template: '<div />' } },
      {
        path: '/:company/payroll/reports/remittances',
        name: 'payroll-remittances',
        component: PayrollRemittancesView,
      },
    ],
  })
  await router.push(path)
  await router.isReady()

  const i18n = createI18n({ legacy: false, locale: 'en', messages: { en } })
  const wrapper = mount(PayrollRemittancesView, {
    props: { api: fake.api, accounts: fake.accounts },
    global: { plugins: [router, i18n] },
  })
  await flushPromises()
  await flushPromises()
  return { wrapper }
}

describe('PayrollRemittancesView', () => {
  it('lists CRA and Revenu Québec remittances with agency and status', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake)

    expect(fake.listPayrollRemittances).toHaveBeenCalledWith('acme')
    const cra = wrapper.get('[data-testid="remittance-row-3"]').text()
    expect(cra).toContain('CRA (PD7A)')
    expect(cra).toContain('2026-02-01 – 2026-02-28')
    expect(cra).toContain('1,234.56')
    expect(cra).toContain('Paid')
    expect(cra).toContain('CRA-1')

    const rq = wrapper.get('[data-testid="remittance-row-4"]').text()
    expect(rq).toContain('Revenu Québec')
    expect(rq).toContain('Reversed')
    expect(wrapper.find('[data-testid="void-remittance-4"]').exists()).toBe(false)
  })

  it('opens the form with the agency from a legacy report URL', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(
      fake,
      '/acme/payroll/reports/remittances?agency=workers_comp',
    )

    expect(wrapper.find('[data-testid="remittance-form"]').exists()).toBe(true)
    expect(
      (wrapper.get('[data-testid="remittance-agency"]').element as HTMLSelectElement).value,
    ).toBe('workers_comp')
  })

  it('previews and records a remittance for the selected agency', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake)

    await wrapper.get('[data-testid="record-remittance"]').trigger('click')
    await wrapper.get('[data-testid="remittance-agency"]').setValue('revenu_quebec')
    await wrapper.get('[data-testid="remittance-period-start"]').setValue('2026-03-01')
    await wrapper.get('[data-testid="remittance-period-end"]').setValue('2026-03-31')
    await wrapper.get('[data-testid="remittance-due"]').setValue('2026-04-15')
    await wrapper.get('[data-testid="remittance-payment"]').setValue('2026-04-14')
    await wrapper.get('[data-testid="remittance-bank"]').setValue('10')
    await wrapper.get('[data-testid="remittance-reference"]').setValue('CRA-2')

    await wrapper.get('[data-testid="preview-remittance"]').trigger('click')
    await flushPromises()
    await flushPromises()
    expect(fake.getPayrollRemittancePreview).toHaveBeenCalledWith(
      'acme',
      'revenu-quebec',
      '2026-03-01',
      '2026-03-31',
    )
    expect(wrapper.get('[data-testid="remittance-preview-due"]').text()).toContain('350.00')

    await wrapper.get('[data-testid="remittance-form"]').trigger('submit')
    await flushPromises()
    await flushPromises()

    expect(fake.createPayrollRemittance).toHaveBeenCalledWith('acme', {
      agency: 'revenu_quebec',
      period_start: '2026-03-01',
      period_end: '2026-03-31',
      due_date: '2026-04-15',
      payment_date: '2026-04-14',
      bank_account_id: 10,
      reference: 'CRA-2',
    })
    expect(wrapper.get('[role="status"]').text()).toContain('350.00')
    expect(fake.listPayrollRemittances).toHaveBeenCalledTimes(2)
  })

  it('reverses a paid remittance', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake)

    await wrapper.get('[data-testid="void-remittance-3"]').trigger('click')
    await flushPromises()
    await flushPromises()

    expect(fake.voidPayrollRemittance).toHaveBeenCalledWith('acme', 3)
    expect(wrapper.get('[role="status"]').text()).toContain('reversed')
  })

  it('shows the server message when a period was already remitted', async () => {
    const fake = makeFake()
    fake.createPayrollRemittance.mockRejectedValueOnce(
      new PayrollApiError(409, 'This payroll period has already been remitted.'),
    )
    const { wrapper } = await mountView(fake)

    await wrapper.get('[data-testid="record-remittance"]').trigger('click')
    await wrapper.get('[data-testid="remittance-period-start"]').setValue('2026-03-01')
    await wrapper.get('[data-testid="remittance-period-end"]').setValue('2026-03-31')
    await wrapper.get('[data-testid="remittance-form"]').trigger('submit')
    await flushPromises()
    await flushPromises()

    expect(wrapper.get('[role="alert"]').text()).toContain('already been remitted')
    expect(wrapper.find('[data-testid="remittance-form"]').exists()).toBe(true)
  })
})
