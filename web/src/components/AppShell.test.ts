// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import { createAudienceClients, resetClients, useClients } from '@/auth/clients'
import { MemoryStorage } from '@/auth/session-store'
import { authRecord, tokenWithExp } from '@/auth/testing'
import { en } from '@/i18n/en'
import type { Navigation, SearchResponse, WorkspaceApi } from '@/workspace/api'
import type { Appearance, SettingsApi } from '@/settings/api'
import AppShell from './AppShell.vue'

afterEach(() => {
  vi.useRealTimers()
  vi.clearAllMocks()
  resetClients()
})

const NAV: Navigation = {
  groups: [
    {
      key: 'banking',
      label: 'Banking',
      items: [{ key: 'banking.register', label: 'Bank register', path: '/acme/banking/register' }],
    },
    {
      key: 'customers',
      label: 'Sales',
      items: [
        { key: 'sales.invoices', label: 'Invoices', path: '/acme/sales/invoices' },
        { key: 'sales.reminders', label: 'Payment reminders', path: '/acme/reminders' },
      ],
    },
  ],
}

const SEARCH: SearchResponse = {
  query: 'needle',
  groups: [
    {
      key: 'invoices',
      label: 'Invoices',
      results: [
        { type: 'invoice', label: 'NEEDLE-1', secondary: 'Acme', meta: 'posted', amount_cents: 120000, path: '/acme/sales/invoices' },
      ],
    },
  ],
}

function makeFake(nav: Navigation = NAV) {
  const navigation = vi.fn(async () => nav)
  const search = vi.fn(async () => SEARCH)
  const api = {
    dashboard: vi.fn(),
    updateOnboarding: vi.fn(),
    dismissImportBanner: vi.fn(),
    navigation,
    search,
  } as unknown as WorkspaceApi
  return { api, navigation, search }
}

function shellSettings(appearance: Appearance = { calculator_mode: 'standard', escape_goes_back: true }): SettingsApi {
  return {
    getAppearance: vi.fn(async () => appearance),
    saveAppearance: vi.fn(),
    getNavigation: vi.fn(),
    saveNavigation: vi.fn(),
    getLegal: vi.fn(async () => []),
    getSecurity: vi.fn(),
    changePassword: vi.fn(),
    listSessions: vi.fn(async () => []),
    revokeSession: vi.fn(),
    getProfile: vi.fn(),
    saveProfile: vi.fn(),
    deleteProfile: vi.fn(),
    twoFactorStatus: vi.fn(),
    confirmTwoFactor: vi.fn(),
  } as unknown as SettingsApi
}

async function mountShell(fake: ReturnType<typeof makeFake>, appearance?: Appearance) {
  const clients = createAudienceClients('http://127.0.0.1:8090', new MemoryStorage())
  clients.staff.authStore.save(tokenWithExp(60), authRecord())
  useClients(clients)
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/:company/dashboard', name: 'staff-home', component: { template: '<div />' } },
      { path: '/:company/reminders', name: 'reminders', component: { template: '<div />' } },
      { path: '/:company/sales/invoices', name: 'sales-invoices', component: { template: '<div />' } },
      { path: '/:company/banking/register', name: 'banking-register', component: { template: '<div />' } },
    ],
  })
  await router.push('/acme/dashboard')
  await router.isReady()
  const i18n = createI18n({ legacy: false, locale: 'en', messages: { en } })
  const wrapper = mount(AppShell, {
    props: { workspaceApi: fake.api, settings: shellSettings(appearance) },
    global: { plugins: [router, i18n] },
    slots: { default: '<p>Body</p>' },
  })
  await flushPromises()
  return { wrapper, router }
}

describe('AppShell navigation and search', () => {
  it('renders only the navigation groups returned for the member', async () => {
    const fake = makeFake()
    const { wrapper } = await mountShell(fake)

    expect(fake.navigation).toHaveBeenCalledWith('acme')
    const nav = wrapper.get('[data-testid="workspace-navigation"]').text()
    expect(nav).toContain('Banking')
    expect(nav).toContain('Bank register')
    expect(nav).toContain('Payment reminders')
    expect(nav).not.toContain('Purchases')
  })

  it('hides the navigation when no groups are accessible', async () => {
    const fake = makeFake({ groups: [] })
    const { wrapper } = await mountShell(fake)

    expect(wrapper.find('[data-testid="workspace-navigation"]').exists()).toBe(false)
  })

  it('searches after a short debounce and renders grouped links', async () => {
    vi.useFakeTimers()
    const fake = makeFake()
    const { wrapper } = await mountShell(fake)

    await wrapper.get('[data-testid="global-search-input"]').setValue('needle')
    vi.advanceTimersByTime(300)
    await flushPromises()

    expect(fake.search).toHaveBeenCalledWith('acme', 'needle')
    const results = wrapper.get('[data-testid="global-search-results"]').text()
    expect(results).toContain('Invoices')
    expect(results).toContain('NEEDLE-1')
    expect(results).toContain('Acme')
    expect(wrapper.get('[data-testid="global-search-result"]').attributes('href')).toBe('/acme/sales/invoices')
  })

  it('does not search for fewer than two characters', async () => {
    vi.useFakeTimers()
    const fake = makeFake()
    const { wrapper } = await mountShell(fake)

    await wrapper.get('[data-testid="global-search-input"]').setValue('n')
    vi.advanceTimersByTime(300)
    await flushPromises()
    expect(fake.search).not.toHaveBeenCalled()
  })
  it('opens the sidebar calculator and honours the adding-machine total', async () => {
    const fake = makeFake()
    const { wrapper } = await mountShell(fake, { calculator_mode: 'adding_machine', escape_goes_back: true })
    await flushPromises()
    expect(wrapper.find('[data-testid="calculator-dialog"]').exists()).toBe(false)
    await wrapper.get('[data-testid="calculator-trigger"]').trigger('click')
    expect(wrapper.get('[data-testid="calculator-dialog"]').text()).toContain('Calculator')
    expect(wrapper.find('[data-testid="calculator-total"]').exists()).toBe(true)
  })

  it('Escape asks before leaving a changed form', async () => {
    const fake = makeFake()
    const { router, wrapper } = await mountShell(fake, { calculator_mode: 'standard', escape_goes_back: true })
    await flushPromises()
    await router.push('/acme/reminders')
    await flushPromises()
    const form = document.createElement('form')
    const input = document.createElement('input')
    form.appendChild(input)
    document.body.appendChild(form)
    document.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true }))
    input.dispatchEvent(new Event('input', { bubbles: true }))
    const previousConfirm = window.confirm
    const confirm = vi.fn(() => false)
    window.confirm = confirm
    const back = vi.spyOn(router, 'back')
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    await new Promise((resolve) => setTimeout(resolve, 25))
    expect(confirm).toHaveBeenCalledWith(
      "Leave this page? Changes you haven't saved will be lost.",
    )
    expect(back).not.toHaveBeenCalled()
    form.remove()
    window.confirm = previousConfirm
    wrapper.unmount()
  })

  it('Escape goes back when the preference is on', async () => {
    const fake = makeFake()
    const { router } = await mountShell(fake, { calculator_mode: 'standard', escape_goes_back: true })
    await flushPromises()
    await router.push('/acme/reminders')
    await flushPromises()
    const back = vi.spyOn(router, 'back')
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    await new Promise((resolve) => setTimeout(resolve, 25))
    expect(back).toHaveBeenCalled()
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/acme/dashboard')
  })

})
