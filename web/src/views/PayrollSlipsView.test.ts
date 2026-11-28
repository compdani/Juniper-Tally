// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import { en } from '@/i18n/en'
import {
  PayrollApiError,
  type PayrollApi,
  type PayrollSlipAmounts,
  type PayrollSlipReport,
} from '@/payroll/api'
import PayrollSlipsView from './PayrollSlipsView.vue'

afterEach(() => {
  vi.clearAllMocks()
})

const YEAR = new Date().getFullYear() - 1

function amounts(overrides: Partial<PayrollSlipAmounts> = {}): PayrollSlipAmounts {
  return {
    employment_cents: 5000000,
    indian_act_employment_cents: 0,
    cpp_cents: 180000,
    cpp2_cents: 0,
    qpp_cents: 0,
    qpp2_cents: 0,
    ei_cents: 80000,
    income_tax_cents: 900000,
    quebec_tax_cents: 0,
    insurable_cents: 5000000,
    pensionable_cents: 5000000,
    qpip_cents: 0,
    qpip_insurable_cents: 0,
    employer_cpp_cents: 180000,
    employer_cpp2_cents: 0,
    employer_qpp_cents: 0,
    employer_qpp2_cents: 0,
    employer_ei_cents: 112000,
    employer_qpip_cents: 0,
    qhsf_cents: 0,
    ...overrides,
  }
}

function report(kind: 't4' | 'rl1', overrides: Partial<PayrollSlipReport> = {}): PayrollSlipReport {
  return {
    type: kind,
    year: YEAR,
    slips: [
      {
        contact_id: 22,
        name: 'Ada Lovelace',
        province: kind === 'rl1' ? 'QC' : 'ON',
        ...amounts(kind === 'rl1' ? { qpp_cents: 175000, quebec_tax_cents: 700000 } : {}),
      },
      {
        contact_id: 23,
        name: 'Grace Hopper',
        province: kind === 'rl1' ? 'QC' : 'ON',
        ...amounts({ employment_cents: 2500000 }),
      },
    ],
    totals: amounts(),
    ...overrides,
  }
}

function makeFake() {
  let finalizedAt = ''
  const getPayrollSlips = vi.fn(async (_slug: string, kind: 't4' | 'rl1') =>
    report(kind, finalizedAt ? { finalized_at: finalizedAt } : {}),
  )
  const setPayrollSlipsFinalized = vi.fn(
    async (_slug: string, _kind: 't4' | 'rl1', _year: number, finalized: boolean) => {
      finalizedAt = finalized ? '2026-02-28 12:00:00.000Z' : ''
    },
  )
  const downloadPayrollSlipXml = vi.fn(async () => new Blob(['<xml />'], { type: 'application/xml' }))

  const api = {
    getPayrollSlips,
    setPayrollSlipsFinalized,
    downloadPayrollSlipXml,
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

  return { api, getPayrollSlips, setPayrollSlipsFinalized, downloadPayrollSlipXml }
}

async function mountView(fake: ReturnType<typeof makeFake>, path = '/acme/payroll/reports/t4') {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/:company/payroll', name: 'payroll', component: { template: '<div />' } },
      { path: '/:company/payroll/reports/t4', name: 'payroll-t4', component: PayrollSlipsView },
      { path: '/:company/payroll/reports/rl1', name: 'payroll-rl1', component: PayrollSlipsView },
    ],
  })
  await router.push(path)
  await router.isReady()

  const i18n = createI18n({ legacy: false, locale: 'en', messages: { en } })
  const wrapper = mount(PayrollSlipsView, {
    props: { api: fake.api },
    global: { plugins: [router, i18n] },
  })
  await flushPromises()
  await flushPromises()
  return { wrapper }
}

describe('PayrollSlipsView', () => {
  it('loads T4 slips with amounts and totals', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake)

    expect(fake.getPayrollSlips).toHaveBeenCalledWith('acme', 't4', YEAR)
    expect(wrapper.get('[data-testid="slip-draft-badge"]').text()).toBe('Draft')
    const row = wrapper.get('[data-testid="slip-row-22"]').text()
    expect(row).toContain('Ada Lovelace')
    expect(row).toContain('50,000.00')
    expect(row).toContain('1,800.00')
    expect(row).toContain('9,000.00')
    expect(wrapper.get('[data-testid="slip-totals"]').text()).toContain('50,000.00')
  })

  it('finalizes, unlocks and downloads the T4 XML', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake)

    await wrapper.get('[data-testid="finalize-slips"]').trigger('click')
    await flushPromises()
    await flushPromises()

    expect(fake.setPayrollSlipsFinalized).toHaveBeenCalledWith('acme', 't4', YEAR, true)
    expect(wrapper.get('[data-testid="slip-finalized-badge"]').text()).toBe('Finalized')
    expect(wrapper.find('[data-testid="slip-finalized-note"]').exists()).toBe(true)

    await wrapper.get('[data-testid="download-slips-xml"]').trigger('click')
    await flushPromises()
    await flushPromises()
    expect(fake.downloadPayrollSlipXml).toHaveBeenCalledWith('acme', 't4', YEAR)

    await wrapper.get('[data-testid="unlock-slips"]').trigger('click')
    await flushPromises()
    await flushPromises()
    expect(fake.setPayrollSlipsFinalized).toHaveBeenCalledWith('acme', 't4', YEAR, false)
    expect(wrapper.find('[data-testid="slip-draft-badge"]').exists()).toBe(true)
  })

  it('loads RL-1 slips and downloads the RL-1 XML', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake, '/acme/payroll/reports/rl1')

    expect(fake.getPayrollSlips).toHaveBeenCalledWith('acme', 'rl1', YEAR)
    expect(wrapper.text()).toContain('RL-1 slips')
    const row = wrapper.get('[data-testid="slip-row-22"]').text()
    expect(row).toContain('1,750.00')
    expect(row).toContain('7,000.00')

    await wrapper.get('[data-testid="download-slips-xml"]').trigger('click')
    await flushPromises()
    expect(fake.downloadPayrollSlipXml).toHaveBeenCalledWith('acme', 'rl1', YEAR)
    expect(wrapper.get('[data-testid="download-slips-xml"]').text()).toContain('RL-1')
  })

  it('shows an empty state and refuses finalize with no slips', async () => {
    const fake = makeFake()
    fake.getPayrollSlips.mockResolvedValueOnce(report('t4', { slips: [] }))
    const { wrapper } = await mountView(fake)

    expect(wrapper.find('[data-testid="slips-empty"]').exists()).toBe(true)
    expect(
      (wrapper.get('[data-testid="finalize-slips"]').element as HTMLButtonElement).disabled,
    ).toBe(true)
  })

  it('shows the server message when the year cannot be finalized', async () => {
    const fake = makeFake()
    fake.setPayrollSlipsFinalized.mockRejectedValueOnce(
      new PayrollApiError(409, 'payroll slips are already finalized'),
    )
    const { wrapper } = await mountView(fake)

    await wrapper.get('[data-testid="finalize-slips"]').trigger('click')
    await flushPromises()
    await flushPromises()

    expect(wrapper.get('[role="alert"]').text()).toContain('already finalized')
  })
})
