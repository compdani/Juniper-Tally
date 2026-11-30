// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import { clearRememberedMe } from '@/auth/session'
import { en } from '@/i18n/en'
import { SettingsApiError, type LegalDocumentRow, type SecurityInfo, type SettingsApi } from '@/settings/api'
import LegalSettingsView from './LegalSettingsView.vue'
import SecuritySettingsView from './SecuritySettingsView.vue'

afterEach(() => {
  clearRememberedMe()
  vi.clearAllMocks()
})

function makeApi(overrides: Partial<SettingsApi> = {}): SettingsApi {
  return {
    getAppearance: vi.fn(),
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
    ...overrides,
  }
}

async function mountWithRouter(view: object, path: string, api: SettingsApi) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path, name: path === '/settings/legal' ? 'legal-settings' : 'security-settings', component: view as never },
      { path: '/two-factor-confirm', name: 'two-factor-reconfirm', component: { template: '<div />' } },
      { path: '/settings/security/authorized-apps', name: 'authorized-apps', component: { template: '<div />' } },
      { path: '/settings/profile', name: 'profile', component: { template: '<div />' } },
    ],
  })
  await router.push(path)
  await router.isReady()
  const wrapper = mount(view as never, {
    props: { api },
    global: {
      plugins: [router, createI18n({ legacy: false, locale: 'en', messages: { en } })],
      stubs: { AppShell: { template: '<main><slot /></main>' }, SettingsNav: { template: '<nav />' } },
    },
  } as never)
  await flushPromises()
  return { wrapper, router }
}

const documents: LegalDocumentRow[] = [
  { key: 'terms', title: 'Terms of Service', version: '2026-11-26', url: '/terms.html', requires_acceptance: true, accepted_at: '2026-11-28T12:00:00Z', accepted_version: '2026-11-26', stale: false },
  { key: 'privacy', title: 'Privacy Policy', version: '2026-11-26', url: '/privacy.html', requires_acceptance: true, accepted_at: '2026-11-28T12:00:00Z', accepted_version: '2026-11-26', stale: false },
]

describe('LegalSettingsView', () => {
  it('shows the accepted date for each required document', async () => {
    const { wrapper } = await mountWithRouter(LegalSettingsView, '/settings/legal', makeApi({ getLegal: vi.fn(async () => documents) }))
    expect(wrapper.get('[data-testid="legal-documents"]').text()).toContain('Terms of Service')
    expect(wrapper.get('[data-testid="legal-documents"]').text()).toContain('Privacy Policy')
    expect(wrapper.get('[data-testid="legal-documents"]').text()).toContain('You agreed on')
    expect(wrapper.get('[data-testid="legal-documents"]').text()).not.toContain('Not yet accepted')
  })
})

const security: SecurityInfo = {
  two_factor: { required: true, confirmed: true },
  password_policy: 'Use at least 12 characters.',
  email: 'owner@example.test',
}

describe('SecuritySettingsView', () => {
  it('routes to the step-up screen when the session is not confirmed', async () => {
    const { router } = await mountWithRouter(SecuritySettingsView, '/settings/security', makeApi({
      getSecurity: vi.fn(async () => {
        throw new SettingsApiError(403, 'Confirm your identity', 'recent_auth_required')
      }),
    }))
    expect(router.currentRoute.value.name).toBe('two-factor-reconfirm')
    expect(router.currentRoute.value.query.from).toBe('/settings/security')
  })

  it('changes the password and clears the fields', async () => {
    const changePassword = vi.fn(async () => 'a-new-token')
    const { wrapper } = await mountWithRouter(SecuritySettingsView, '/settings/security', makeApi({
      getSecurity: vi.fn(async () => security),
      changePassword,
    }))
    expect(wrapper.get('[data-testid="password-section"]').text()).toContain('Update password')
    await wrapper.get('[data-testid="current-password"]').setValue('CurrentPassword!1')
    await wrapper.get('[data-testid="new-password"]').setValue('NewPassword!123')
    await wrapper.get('[data-testid="confirm-password"]').setValue('NewPassword!123')
    await wrapper.get('[data-testid="password-form"]').trigger('submit')
    await flushPromises()
    expect(changePassword).toHaveBeenCalledWith('CurrentPassword!1', 'NewPassword!123', 'NewPassword!123')
    expect((wrapper.get('[data-testid="current-password"]').element as HTMLInputElement).value).toBe('')
    expect(wrapper.text()).toContain('Password updated.')
  })

  it('signs out other sessions with the password', async () => {
    globalThis.fetch = vi.fn(async () => Response.json({ token: 'next-token' })) as unknown as typeof fetch
    const { wrapper } = await mountWithRouter(SecuritySettingsView, '/settings/security', makeApi({
      getSecurity: vi.fn(async () => security),
    }))
    await wrapper.get('[data-testid="logout-others-password"]').setValue('CurrentPassword!1')
    await wrapper.get('[data-testid="logout-others-form"]').trigger('submit')
    await flushPromises()
    expect(globalThis.fetch).toHaveBeenCalledWith(expect.stringContaining('/api/lineledger/auth/logout-all'), expect.objectContaining({ method: 'POST' }))
  })
})
