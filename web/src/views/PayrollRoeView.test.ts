// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import type { ContactRecord } from '@/contacts/api'
import { en } from '@/i18n/en'
import {
  PayrollApiError,
  type PayrollApi,
  type PayrollROEReport,
} from '@/payroll/api'
import PayrollRoeView from './PayrollRoeView.vue'

afterEach(() => {
  vi.clearAllMocks()
})

function contact(id: number, displayName: string): ContactRecord {
  return {
    id,
    display_name: displayName,
    company_name: '',
    first_name: '',
    last_name: '',
    email: '',
    phone: '',
    tax_number: '',
    is_customer: false,
    is_vendor: false,
    is_employee: true,
    billing_line1: '',
    billing_line2: '',
    billing_city: '',
    billing_region: '',
    billing_postal_code: '',
    billing_country: 'CA',
    shipping_line1: '',
    shipping_line2: '',
    shipping_city: '',
    shipping_region: '',
    shipping_postal_code: '',
    shipping_country: 'CA',
    notes: '',
    active: true,
    created: '2026-01-01 00:00:00.000Z',
    updated: '2026-01-01 00:00:00.000Z',
  }
}

function roe(overrides: Partial<PayrollROEReport> = {}): PayrollROEReport {
  return {
    employee: 'Ada Lovelace',
    first_day: '2024-01-15',
    last_day: '2026-03-14',
    final_period_end: '2026-03-14',
    pay_period_type: 'biweekly',
    reason: 'A',
    total_insurable_hours: 160,
    total_insurable_earnings_cents: 640000,
    block_15b_periods: 2,
    periods: [
      {
        period_end: '2026-03-14',
        insurable_hours: 80,
        insurable_earnings_cents: 320000,
      },
      {
        period_end: '2026-02-28',
        insurable_hours: 80,
        insurable_earnings_cents: 320000,
      },
    ],
    ...overrides,
  }
}

function makeFake() {
  const getPayrollROE = vi.fn(async () => roe())
  const downloadPayrollROEXml = vi.fn(
    async () => new Blob(['<xml />'], { type: 'application/xml' }),
  )

  const api = {
    getPayrollROE,
    downloadPayrollROEXml,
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
    listPayrollRemittances: vi.fn(),
    createPayrollRemittance: vi.fn(),
    voidPayrollRemittance: vi.fn(),
    getPayrollRemittancePreview: vi.fn(),
    getPayrollSlips: vi.fn(),
    setPayrollSlipsFinalized: vi.fn(),
    downloadPayrollSlipXml: vi.fn(),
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

  const contacts = {
    listContacts: vi.fn(async () => ({
      items: [contact(22, 'Ada Lovelace'), contact(23, 'Grace Hopper')],
      next_after: null,
    })),
  }

  return { api, contacts, getPayrollROE, downloadPayrollROEXml }
}

async function mountView(fake: ReturnType<typeof makeFake>) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/:company/payroll', name: 'payroll', component: { template: '<div />' } },
      { path: '/:company/payroll/reports/roe', name: 'payroll-roe', component: PayrollRoeView },
    ],
  })
  await router.push('/acme/payroll/reports/roe')
  await router.isReady()

  const i18n = createI18n({ legacy: false, locale: 'en', messages: { en } })
  const wrapper = mount(PayrollRoeView, {
    props: { api: fake.api, contacts: fake.contacts },
    global: { plugins: [router, i18n] },
  })
  await flushPromises()
  await flushPromises()
  return { wrapper }
}

describe('PayrollRoeView', () => {
  it('builds an ROE with insurable hours, earnings and periods', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake)

    expect(fake.contacts.listContacts).toHaveBeenCalledWith('acme', {
      role: 'employee',
      limit: 200,
    })
    await wrapper.get('[data-testid="roe-last-day"]').setValue('2026-03-14')
    await wrapper.get('[data-testid="roe-reason"]').setValue('A')
    await wrapper.get('[data-testid="preview-roe"]').trigger('click')
    await flushPromises()
    await flushPromises()

    expect(fake.getPayrollROE).toHaveBeenCalledWith('acme', 22, '2026-03-14', 'A')
    expect(wrapper.get('[data-testid="roe-hours"]').text()).toBe('160.00')
    expect(wrapper.get('[data-testid="roe-earnings"]').text()).toBe('6,400.00')
    expect(wrapper.get('[data-testid="roe-period-table"]').text()).toContain('2026-03-14')
    expect(wrapper.get('[data-testid="roe-period-0"]').text()).toContain('3,200.00')
  })

  it('downloads the ROE Web XML once a report is built', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake)

    await wrapper.get('[data-testid="roe-last-day"]').setValue('2026-03-14')
    await wrapper.get('[data-testid="preview-roe"]').trigger('click')
    await flushPromises()
    await flushPromises()

    await wrapper.get('[data-testid="download-roe-xml"]').trigger('click')
    await flushPromises()
    await flushPromises()

    expect(fake.downloadPayrollROEXml).toHaveBeenCalledWith('acme', 22, '2026-03-14', 'A')
    expect(wrapper.get('[role="status"]').text()).toContain('downloaded')
  })

  it('shows the server message when ROE Web refuses the export', async () => {
    const fake = makeFake()
    fake.downloadPayrollROEXml.mockRejectedValueOnce(
      new PayrollApiError(
        422,
        "set the employee's hire date before exporting the Record of Employment",
      ),
    )
    const { wrapper } = await mountView(fake)

    await wrapper.get('[data-testid="roe-last-day"]').setValue('2026-03-14')
    await wrapper.get('[data-testid="preview-roe"]').trigger('click')
    await flushPromises()
    await flushPromises()
    await wrapper.get('[data-testid="download-roe-xml"]').trigger('click')
    await flushPromises()
    await flushPromises()

    expect(wrapper.get('[role="alert"]').text()).toContain("hire date")
  })
})
