// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import type { AccountSummary } from '@/accounting/api'
import type { ContactRecord } from '@/contacts/api'
import { en } from '@/i18n/en'
import {
  PayrollApiError,
  type EmployeePayrollProfileResult,
  type PayRunResult,
  type PayRunSummary,
  type PayrollApi,
} from '@/payroll/api'
import PayrollView from './PayrollView.vue'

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
  account(40, '5000', 'Wages expense', 'expense', 'expense'),
  account(41, '5010', 'Employer taxes', 'expense', 'expense'),
  account(50, '2100', 'CPP payable', 'liability', 'liability'),
  account(51, '2110', 'EI payable', 'liability', 'liability'),
  account(52, '2120', 'Income tax payable', 'liability', 'liability'),
]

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

function profile(overrides: Partial<EmployeePayrollProfileResult> = {}): EmployeePayrollProfileResult {
  return {
    id: 7,
    contact_id: 22,
    province: 'QC',
    pay_frequency: 'monthly',
    pay_type: 'hourly',
    rate_cents: 3250,
    federal_td1_cents: 1500000,
    provincial_td1_cents: 0,
    vacation_rate_bps: 600,
    cpp_exempt: false,
    ei_exempt: false,
    qpip_exempt: false,
    has_sin: true,
    active: true,
    ...overrides,
  }
}

function makeFake() {
  let runs: PayRunSummary[] = [
    payRun(1),
    payRun(2, { status: 'posted' }),
    payRun(3, { status: 'voided' }),
  ]
  const listPayRuns = vi.fn(async () => ({ items: runs }))
  const createPayRun = vi.fn(async () =>
    payRun(9, { pay_run_no: 'PR-000009', net_cents: 123456 }),
  )
  const postPayRun = vi.fn(async (_slug: string, id: number) =>
    payRun(id, { status: 'posted' }),
  )
  const voidPayRun = vi.fn(async (_slug: string, id: number) =>
    payRun(id, { status: 'voided' }),
  )
  const saveEmployeePayrollProfile = vi.fn(async () => profile())

  const api = {
    saveEmployeePayrollProfile,
    listPayRuns,
    createPayRun,
    postPayRun,
    voidPayRun,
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

  const accounts = {
    listAllAccounts: vi.fn(async () => ACCOUNTS),
  }

  const contacts = {
    listContacts: vi.fn(async () => ({
      items: [contact(22, 'Ada Lovelace'), contact(23, 'Grace Hopper')],
      next_after: null,
    })),
  }

  return {
    api,
    accounts,
    contacts,
    listPayRuns,
    createPayRun,
    postPayRun,
    voidPayRun,
    saveEmployeePayrollProfile,
    setRuns(next: PayRunSummary[]) {
      runs = next
    },
  }
}

async function mountView(fake: ReturnType<typeof makeFake>) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/:company/payroll', name: 'payroll', component: PayrollView },
      { path: '/:company/dashboard', name: 'staff-home', component: { template: '<div />' } },
    ],
  })
  await router.push('/acme/payroll')
  await router.isReady()

  const i18n = createI18n({ legacy: false, locale: 'en', messages: { en } })
  const wrapper = mount(PayrollView, {
    props: { api: fake.api, accounts: fake.accounts, contacts: fake.contacts },
    global: { plugins: [router, i18n] },
  })
  await flushPromises()
  await flushPromises()
  return { wrapper }
}

describe('PayrollView', () => {
  it('lists pay runs with status, gross, deductions, net, and employer totals', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake)

    expect(fake.listPayRuns).toHaveBeenCalledWith('acme')
    expect(fake.contacts.listContacts).toHaveBeenCalledWith('acme', {
      role: 'employee',
      limit: 200,
    })

    const table = wrapper.get('[data-testid="pay-run-table"]').text()
    expect(table).toContain('PR-000001')
    expect(table).toContain('Biweekly')
    expect(table).toContain('2026-03-01 – 2026-03-14')
    expect(wrapper.get('[data-testid="run-status-1"]').text()).toBe('Draft')
    expect(wrapper.get('[data-testid="run-status-2"]').text()).toBe('Posted')
    expect(wrapper.get('[data-testid="run-status-3"]').text()).toBe('Voided')
    expect(wrapper.get('[data-testid="run-gross-1"]').text()).toBe('4,000.00')
    expect(wrapper.get('[data-testid="run-deductions-1"]').text()).toBe('800.00')
    expect(wrapper.get('[data-testid="run-net-1"]').text()).toBe('3,200.00')
    expect(wrapper.get('[data-testid="run-employer-1"]').text()).toBe('300.00')

    expect(wrapper.find('[data-testid="post-run-1"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="post-run-2"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="void-run-3"]').exists()).toBe(false)
  })

  it('creates and calculates a pay run with frequency, dates, and employee items', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake)

    await wrapper.get('[data-testid="new-pay-run"]').trigger('click')
    await wrapper.get('[data-testid="run-frequency"]').setValue('monthly')
    await wrapper.get('[data-testid="run-period-start"]').setValue('2026-04-01')
    await wrapper.get('[data-testid="run-period-end"]').setValue('2026-04-30')
    await wrapper.get('[data-testid="run-pay-date"]').setValue('2026-05-05')
    await wrapper.get('[data-testid="line-employee-0"]').setValue('22')
    await wrapper.get('[data-testid="line-hours-0"]').setValue('80')

    await wrapper.get('[data-testid="add-run-line"]').trigger('click')
    await wrapper.get('[data-testid="line-employee-1"]').setValue('23')
    await wrapper.get('[data-testid="line-pay-1"]').setValue('2000.00')
    await flushPromises()

    await wrapper.get('[data-testid="pay-run-form"]').trigger('submit')
    await flushPromises()
    await flushPromises()

    expect(fake.createPayRun).toHaveBeenCalledWith('acme', {
      pay_frequency: 'monthly',
      period_start: '2026-04-01',
      period_end: '2026-04-30',
      pay_date: '2026-05-05',
      items: [
        { contact_id: 22, hours: '80' },
        { contact_id: 23, regular_pay_cents: 200000 },
      ],
    })
    expect(wrapper.find('[data-testid="pay-run-form"]').exists()).toBe(false)
    expect(wrapper.get('[role="status"]').text()).toContain('PR-000009')
    expect(wrapper.get('[role="status"]').text()).toContain('1,234.56')
    expect(fake.listPayRuns).toHaveBeenCalledTimes(2)
  })

  it('requires an employee on every pay run line', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake)

    await wrapper.get('[data-testid="new-pay-run"]').trigger('click')
    await wrapper.get('[data-testid="run-period-start"]').setValue('2026-04-01')
    await wrapper.get('[data-testid="run-period-end"]').setValue('2026-04-30')
    await wrapper.get('[data-testid="pay-run-form"]').trigger('submit')
    await flushPromises()

    expect(fake.createPayRun).not.toHaveBeenCalled()
    expect(wrapper.get('[role="alert"]').text()).toContain('Line 1')
  })

  it('posts a draft pay run with account mapping and voids a posted run', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake)

    await wrapper.get('[data-testid="post-run-1"]').trigger('click')
    await wrapper.get('[data-testid="post-wages"]').setValue('40')
    await wrapper.get('[data-testid="post-employer-tax"]').setValue('41')
    await wrapper.get('[data-testid="post-cpp"]').setValue('50')
    await wrapper.get('[data-testid="post-income-tax"]').setValue('52')
    await wrapper.get('[data-testid="post-clearing"]').setValue('10')
    await wrapper.get('[data-testid="post-run-form"]').trigger('submit')
    await flushPromises()
    await flushPromises()

    expect(fake.postPayRun).toHaveBeenCalledWith('acme', 1, {
      wages_expense_account_id: 40,
      employer_tax_expense_account_id: 41,
      cpp_payable_account_id: 50,
      income_tax_payable_account_id: 52,
      net_pay_clearing_account_id: 10,
    })
    expect(wrapper.find('[data-testid="post-run-form"]').exists()).toBe(false)
    expect(wrapper.get('[role="status"]').text()).toContain('PR-000001')

    await wrapper.get('[data-testid="void-run-2"]').trigger('click')
    await flushPromises()
    await flushPromises()

    expect(fake.voidPayRun).toHaveBeenCalledWith('acme', 2)
    expect(wrapper.get('[role="status"]').text()).toContain('PR-000002')
  })

  it('saves an employee profile with QC, vacation rate, and a one-time SIN', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake)

    await wrapper.get('[data-testid="tab-profiles"]').trigger('click')
    await wrapper.get('[data-testid="profile-employee"]').setValue('22')
    await wrapper.get('[data-testid="profile-province"]').setValue('QC')
    await wrapper.get('[data-testid="profile-frequency"]').setValue('monthly')
    await wrapper.get('[data-testid="profile-pay-type"]').setValue('hourly')
    await wrapper.get('[data-testid="profile-rate"]').setValue('32.50')
    await wrapper.get('[data-testid="profile-federal-td1"]').setValue('15000')
    await wrapper.get('[data-testid="profile-vacation"]').setValue('6')
    await wrapper.get('[data-testid="profile-sin"]').setValue('046 454 286')
    await flushPromises()

    await wrapper.get('[data-testid="profile-form"]').trigger('submit')
    await flushPromises()
    await flushPromises()

    expect(fake.saveEmployeePayrollProfile).toHaveBeenCalledWith('acme', {
      contact_id: 22,
      province: 'QC',
      pay_frequency: 'monthly',
      pay_type: 'hourly',
      rate_cents: 3250,
      federal_td1_cents: 1500000,
      provincial_td1_cents: 0,
      vacation_rate_bps: 600,
      cpp_exempt: false,
      ei_exempt: false,
      qpip_exempt: false,
      sin: '046 454 286',
      active: true,
    })

    expect(wrapper.get('[data-testid="profile-row-7"]').text()).toContain('Ada Lovelace')
    expect(wrapper.get('[data-testid="profile-row-7"]').text()).toContain('QC')
    expect(wrapper.get('[data-testid="profile-row-7"]').text()).toContain('32.50')
    expect(wrapper.get('[data-testid="profile-row-7"]').text()).toContain('6.00%')
    expect(wrapper.get('[data-testid="profile-has-sin-7"]').text()).toBe('Yes')
    expect((wrapper.get('[data-testid="profile-sin"]').element as HTMLInputElement).value).toBe('')
    expect(wrapper.text()).not.toContain('046 454 286')
  })

  it('shows the server message when a pay run action conflicts', async () => {
    const fake = makeFake()
    fake.postPayRun.mockRejectedValueOnce(
      new PayrollApiError(409, 'The pay run was already posted.'),
    )
    const { wrapper } = await mountView(fake)

    await wrapper.get('[data-testid="post-run-1"]').trigger('click')
    await wrapper.get('[data-testid="post-run-form"]').trigger('submit')
    await flushPromises()
    await flushPromises()

    expect(wrapper.get('[role="alert"]').text()).toContain('The pay run was already posted.')
    expect(wrapper.find('[data-testid="post-run-form"]').exists()).toBe(true)
  })
})
