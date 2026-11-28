// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import { clearRememberedMe, rememberMe } from '@/auth/session'
import {
  CompanyApiError,
  type CompanyApi,
  type CompanySettings,
  type CompanySetupOptions,
  type SaveLease,
  type UpdateCompanySettingsPayload,
} from '@/companies/api'
import type { EditLease, EditLocksApi } from '@/editlock/api'
import { en } from '@/i18n/en'
import CompanySettingsView from './CompanySettingsView.vue'

afterEach(() => {
  clearRememberedMe()
  vi.clearAllMocks()
})

const options: CompanySetupOptions = {
  country: 'US',
  country_label: 'United States',
  regions: [
    { code: 'CA', name: 'California' },
    { code: 'OR', name: 'Oregon' },
    { code: 'WA', name: 'Washington' },
  ],
  currencies: [{ code: 'USD', name: 'US Dollar', label: 'USD — US Dollar' }],
  fiscal_year_start_months: [
    { value: '1', label: 'January' },
    { value: '7', label: 'July' },
  ],
  timezones: [
    { label: 'Pacific Time (US)', value: 'America/Los_Angeles' },
    { label: 'Eastern Time (US & Canada)', value: 'America/New_York' },
  ],
  region_timezones: { WA: 'America/Los_Angeles', CA: 'America/Los_Angeles', OR: 'America/Los_Angeles' },
  accounting_bases: [
    { value: 'accrual', label: 'Accrual basis' },
    { value: 'cash', label: 'Cash basis' },
  ],
  defaults: {
    country: 'US',
    currency_code: 'USD',
    fiscal_year_start_month: 1,
    accounting_basis: 'accrual',
    timezone: 'America/New_York',
  },
}

function settings(overrides: Partial<CompanySettings> = {}): CompanySettings {
  return {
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
    lock_date: '',
    warn_date: '',
    ...overrides,
  }
}

function makeApi(initial: CompanySettings = settings()) {
  let current = initial
  const getSettings = vi.fn(async () => current)
  const updateSettings = vi.fn(async (_slug: string, payload: UpdateCompanySettingsPayload, _lease?: SaveLease) => {
    current = settings({
      ...current,
      name: payload.name ?? current.name,
      slug: payload.name === 'Cedar Ridge Holdings' ? 'cedar-ridge-holdings' : current.slug,
      region: payload.region ?? current.region,
      fiscal_year_start_month: payload.fiscal_year_start_month ?? current.fiscal_year_start_month,
      accounting_basis: payload.accounting_basis ?? current.accounting_basis,
      lock_date: payload.lock_date ?? current.lock_date,
      warn_date: payload.warn_date ?? current.warn_date,
      updated: '2026-11-28 01:00:00.000Z',
    })
    return current
  })
  return {
    getSettings,
    updateSettings,
    api: {
      setupOptions: vi.fn(async () => options),
      createCompany: vi.fn(),
      getSettings,
      updateSettings,
    } as CompanyApi,
  }
}

function makeLocks(lease: EditLease = { acquired: true, token: 'lease-token', version: 'lease-version' }) {
  const acquire = vi.fn(async () => lease)
  const heartbeat = vi.fn(async () => ({ status: 'held' }))
  const release = vi.fn(async () => undefined)
  return {
    acquire,
    heartbeat,
    release,
    locks: { acquire, heartbeat, release } as EditLocksApi,
  }
}

async function mountView(api: CompanyApi, locks: EditLocksApi, path = '/acme/settings/company') {
  rememberMe({
    id: 'user-1',
    email: 'owner@example.test',
    name: 'Owner',
    locale: 'en',
    audience: 'staff',
    companies: [{ id: 'co-1', slug: 'acme', name: 'Cedar Ridge Trading', role: 'owner' }],
  })
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/:company/settings/company', name: 'settings-company', component: CompanySettingsView },
      { path: '/:company/dashboard', name: 'staff-home', component: { template: '<div />' } },
    ],
  })
  await router.push(path)
  await router.isReady()
  const i18n = createI18n({ legacy: false, locale: 'en', messages: { en } })
  const wrapper = mount(CompanySettingsView, {
    props: { api, locks },
    global: { plugins: [router, i18n] },
  })
  await flushPromises()
  return { wrapper, router }
}

describe('CompanySettingsView', () => {
  it('loads, takes the company lease, and saves with the expected version', async () => {
    const fake = makeApi()
    const lockFake = makeLocks()
    const { wrapper, router } = await mountView(fake.api, lockFake.locks)

    expect(fake.getSettings).toHaveBeenCalledWith('acme')
    expect(lockFake.acquire).toHaveBeenCalledWith('acme', 'companies', 'co-1', false)
    expect((wrapper.get('[data-testid="settings-name"]').element as HTMLInputElement).value).toBe(
      'Cedar Ridge Trading',
    )

    await wrapper.get('[data-testid="settings-name"]').setValue('Cedar Ridge Holdings')
    await wrapper.get('[data-testid="settings-region"]').setValue('OR')
    await wrapper.get('[data-testid="settings-basis"]').setValue('cash')
    await wrapper.get('[data-testid="settings-lock-date"]').setValue('2026-01-31')
    await wrapper.get('[data-testid="company-settings-form"]').trigger('submit')
    await flushPromises()

    expect(fake.updateSettings).toHaveBeenCalledWith(
      'acme',
      expect.objectContaining({
        name: 'Cedar Ridge Holdings',
        region: 'OR',
        accounting_basis: 'cash',
        lock_date: '2026-01-31',
        warn_date: '',
        expected_updated: '2026-11-28 00:00:00.000Z',
      }),
      { token: 'lease-token', version: 'lease-version' },
    )
    expect(wrapper.text()).toContain('Company settings saved.')
    expect(router.currentRoute.value.path).toBe('/cedar-ridge-holdings/settings/company')
    expect((wrapper.get('[data-testid="settings-name"]').element as HTMLInputElement).value).toBe(
      'Cedar Ridge Holdings',
    )
  })

  it('blocks the form and offers a takeover while another member holds the lease', async () => {
    const fake = makeApi()
    const lockFake = makeLocks({
      acquired: false,
      holder_name: 'Ada',
      message: 'Ada is editing this company. Try again when they are done.',
    })
    const { wrapper } = await mountView(fake.api, lockFake.locks)

    expect(wrapper.get('[data-testid="settings-locked"]').text()).toContain('Ada is editing this company')
    expect((wrapper.get('[data-testid="settings-save"]').element as HTMLButtonElement).disabled).toBe(true)

    await wrapper.get('[data-testid="settings-takeover"]').trigger('click')
    await flushPromises()
    expect(lockFake.acquire).toHaveBeenLastCalledWith('acme', 'companies', 'co-1', true)
  })

  it('reloads on a stale settings conflict', async () => {
    const fake = makeApi()
    const conflict = new CompanyApiError(409, 'The company changed since you opened it. Reload before saving.')
    fake.updateSettings.mockRejectedValueOnce(conflict)
    const { wrapper } = await mountView(fake.api, makeLocks().locks)

    await wrapper.get('[data-testid="settings-name"]').setValue('Stale Name')
    await wrapper.get('[data-testid="company-settings-form"]').trigger('submit')
    await flushPromises()

    expect(fake.getSettings).toHaveBeenCalledTimes(2)
    expect(wrapper.text()).toContain('The company changed since you opened it.')
  })

  it('shows field errors from the server', async () => {
    const fake = makeApi()
    fake.updateSettings.mockRejectedValueOnce(
      new CompanyApiError(422, 'The given data was invalid.', {}, {
        warn_date: ['The warning date must be on or after the lock date.'],
      }),
    )
    const { wrapper } = await mountView(fake.api, makeLocks().locks)

    await wrapper.get('[data-testid="company-settings-form"]').trigger('submit')
    await flushPromises()

    expect(wrapper.text()).toContain('The warning date must be on or after the lock date.')
  })
})
