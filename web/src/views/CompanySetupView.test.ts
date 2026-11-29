// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import { clearRememberedMe, rememberMe } from '@/auth/session'
import {
  CompanyApiError,
  type CompanyApi,
  type CompanySetupOptions,
  type CreatedCompany,
} from '@/companies/api'
import { en } from '@/i18n/en'
import CompanySetupView from './CompanySetupView.vue'

afterEach(() => {
  clearRememberedMe()
  vi.clearAllMocks()
})

const options: CompanySetupOptions = {
  country: 'US',
  country_label: 'United States',
  regions: [
    { code: 'CA', name: 'California' },
    { code: 'WA', name: 'Washington' },
  ],
  currencies: [
    { code: 'USD', name: 'US Dollar', label: 'USD — US Dollar' },
    { code: 'EUR', name: 'Euro', label: 'EUR — Euro' },
  ],
  fiscal_year_start_months: [
    { value: '1', label: 'January' },
    { value: '7', label: 'July' },
  ],
  timezones: [
    { label: 'Pacific Time (US)', value: 'America/Los_Angeles' },
    { label: 'Eastern Time (US & Canada)', value: 'America/New_York' },
  ],
  region_timezones: { WA: 'America/Los_Angeles', CA: 'America/Los_Angeles' },
  accounting_bases: [
    { value: 'accrual', label: 'Accrual basis' },
    { value: 'cash', label: 'Cash basis' },
  ],
  organization_types: [
    {
      value: 'sole_proprietorship',
      label: 'Sole proprietorship',
      description: 'An unincorporated business with one owner.',
      help: '',
    },
    {
      value: 'non_profit',
      label: 'Non-profit',
      description: 'A not-for-profit organization.',
      help: '',
    },
  ],
  modules: [
    { key: 'features_estimates', label: 'Estimates', description: 'Estimates.', default: false },
    { key: 'features_budgets', label: 'Budgets', description: 'Budgets.', default: false },
  ],
  defaults: {
    country: 'US',
    currency_code: 'USD',
    fiscal_year_start_month: 1,
    accounting_basis: 'accrual',
    timezone: 'America/New_York',
    organization_type: 'sole_proprietorship',
    contribution_method: 'deferral',
    features: { features_estimates: false, features_budgets: false },
  },
}

const created: CreatedCompany = {
  id: 'co-1',
  name: 'Cedar Ridge Trading',
  slug: 'cedar-ridge-trading',
  country: 'US',
  region: 'WA',
  currency_code: 'USD',
  fiscal_year_start_month: 1,
  timezone: 'America/Los_Angeles',
  accounting_basis: 'accrual',
  setup_completed_at: '2026-11-28T00:00:00Z',
  updated: '2026-11-28 00:00:00.000Z',
  capabilities: { form_1099: true, vendor_1099_tracking: true },
  next: '/cedar-ridge-trading/dashboard',
}

function staff(companies: Array<{ id: string; slug: string; name: string; role: string }>) {
  rememberMe({
    id: 'user-1',
    email: 'owner@example.test',
    name: 'Owner',
    locale: 'en',
    audience: 'staff',
    companies,
  })
}

function makeApi(overrides: Partial<CompanyApi> = {}) {
  const setupOptions = vi.fn(async () => options)
  const createCompany = vi.fn(async () => created)
  return {
    setupOptions,
    createCompany,
    getSettings: vi.fn(),
    updateSettings: vi.fn(),
    api: { setupOptions, createCompany, getSettings: vi.fn(), updateSettings: vi.fn(), ...overrides } as CompanyApi,
  }
}

async function mountView(api: CompanyApi, path = '/welcome') {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/welcome', name: 'welcome', component: CompanySetupView },
      { path: '/companies/new', name: 'companies-new', component: CompanySetupView },
      { path: '/companies', name: 'companies', component: { template: '<div />' } },
      { path: '/:company/dashboard', name: 'staff-home', component: { template: '<div />' } },
      { path: '/:company/import-from-quickbooks', name: 'quickbooks-import', component: { template: '<div />' } },
    ],
  })
  await router.push(path)
  await router.isReady()
  const i18n = createI18n({ legacy: false, locale: 'en', messages: { en } })
  const wrapper = mount(CompanySetupView, {
    props: { api },
    global: { plugins: [router, i18n] },
  })
  await flushPromises()
  return { wrapper, router }
}

describe('CompanySetupView', () => {
  it('creates a fresh US company from the welcome wizard', async () => {
    staff([])
    const fake = makeApi()
    const { wrapper, router } = await mountView(fake.api)

    expect(fake.setupOptions).toHaveBeenCalled()
    expect(wrapper.get('[data-testid="setup-step-one"]')).toBeTruthy()

    await wrapper.get('[data-testid="company-name"]').setValue('Cedar Ridge Trading')
    await wrapper.get('[data-testid="company-region"]').setValue('WA')
    await flushPromises()
    expect((wrapper.get('[data-testid="company-timezone"]').element as HTMLSelectElement).value).toBe(
      'America/Los_Angeles',
    )
    await wrapper.get('[data-testid="setup-next"]').trigger('click')
    expect(wrapper.get('[data-testid="setup-step-two"]')).toBeTruthy()

    await wrapper.get('[data-testid="setup-next"]').trigger('click')
    expect(wrapper.get('[data-testid="setup-step-three"]')).toBeTruthy()

    await wrapper.get('[data-testid="start-date"]').setValue('2026-01-01')
    await wrapper.get('[data-testid="setup-next"]').trigger('click')
    expect(wrapper.get('[data-testid="setup-step-four"]').text()).toContain('Washington')

    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(fake.createCompany).toHaveBeenCalledWith({
      name: 'Cedar Ridge Trading',
      region: 'WA',
      currency_code: 'USD',
      fiscal_year_start_month: 1,
      timezone: 'America/Los_Angeles',
      accounting_basis: 'accrual',
      start_mode: 'fresh',
      start_date: '2026-01-01',
      organization_type: 'sole_proprietorship',
      features_estimates: false,
      features_budgets: false,
    })
    expect(router.currentRoute.value.fullPath).toBe('/cedar-ridge-trading/dashboard')
  })

  it('offers the QuickBooks import branch and routes into the wizard', async () => {
    staff([{ id: 'c1', slug: 'acme', name: 'Acme', role: 'owner' }])
    const fake = makeApi()
    fake.createCompany.mockResolvedValue({
      ...created,
      next: '/import-ready-co/import-from-quickbooks?mode=full_history',
    })
    const { wrapper, router } = await mountView(fake.api, '/companies/new')

    await wrapper.get('[data-testid="company-name"]').setValue('Import Ready Co')
    await wrapper.get('[data-testid="company-region"]').setValue('CA')
    await wrapper.get('[data-testid="setup-next"]').trigger('click')
    await wrapper.get('[data-testid="setup-next"]').trigger('click')
    await wrapper.get('[data-testid="start-mode-import"]').setValue(true)
    await wrapper.get('[data-testid="import-mode-history"]').setValue(true)
    await wrapper.get('[data-testid="setup-next"]').trigger('click')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(fake.createCompany).toHaveBeenCalledWith(
      expect.objectContaining({
        name: 'Import Ready Co',
        start_mode: 'import',
        import_mode: 'full_history',
      }),
    )
    expect(router.currentRoute.value.fullPath).toBe(
      '/import-ready-co/import-from-quickbooks?mode=full_history',
    )
  })

  it('collects the organization type, contribution method and module choices', async () => {
    staff([])
    const fake = makeApi()
    const { wrapper } = await mountView(fake.api)

    await wrapper.get('[data-testid="company-name"]').setValue('Cedar Community')
    await wrapper.get('[data-testid="company-region"]').setValue('WA')
    await wrapper.get('[data-testid="setup-next"]').trigger('click')
    await wrapper.get('[data-testid="wizard-organization-type"]').setValue('non_profit')
    await wrapper.get('[data-testid="wizard-contribution-method"]').setValue('restricted_fund')
    await wrapper.get('[data-testid="wizard-features-estimates"]').setValue(true)
    await wrapper.get('[data-testid="setup-next"]').trigger('click')
    await wrapper.get('[data-testid="setup-next"]').trigger('click')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(fake.createCompany).toHaveBeenCalledWith(
      expect.objectContaining({
        organization_type: 'non_profit',
        contribution_method: 'restricted_fund',
        features_estimates: true,
        features_budgets: false,
      }),
    )
  })

  it('requires a name and state before continuing', async () => {    staff([])
    const fake = makeApi()
    const { wrapper } = await mountView(fake.api)

    await wrapper.get('[data-testid="setup-next"]').trigger('click')
    expect(wrapper.get('[data-testid="setup-step-one"]').text()).toContain('Enter an organization name')

    await wrapper.get('[data-testid="company-name"]').setValue('Acme')
    await wrapper.get('[data-testid="setup-next"]').trigger('click')
    expect(wrapper.get('[data-testid="setup-step-one"]').text()).toContain('Select a state')
  })

  it('shows server field errors from a reserved name', async () => {
    staff([])
    const fake = makeApi({
      createCompany: vi.fn(async () => {
        throw new CompanyApiError(422, 'The given data was invalid.', {}, {
          name: ['This company name is reserved and cannot be used.'],
        })
      }),
    })
    const { wrapper } = await mountView(fake.api)

    await wrapper.get('[data-testid="company-name"]').setValue('Settings')
    await wrapper.get('[data-testid="company-region"]').setValue('WA')
    await wrapper.get('[data-testid="setup-next"]').trigger('click')
    await wrapper.get('[data-testid="setup-next"]').trigger('click')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(wrapper.get('[data-testid="setup-step-one"]').text()).toContain(
      'This company name is reserved and cannot be used.',
    )
  })

  it('redirects /welcome to the picker once the user belongs to a company', async () => {
    staff([{ id: 'c1', slug: 'acme', name: 'Acme', role: 'owner' }])
    const fake = makeApi()
    const { router } = await mountView(fake.api)
    expect(router.currentRoute.value.fullPath).toBe('/companies')
  })
})
