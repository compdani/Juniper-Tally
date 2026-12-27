// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { Component } from 'vue'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import { createAudienceClients, resetClients, useClients } from '@/auth/clients'
import { requestStaffPasswordReset } from '@/auth/lifecycle'
import { clearRememberedMe } from '@/auth/session'
import { MemoryStorage } from '@/auth/session-store'
import { completeStaffSignIn, startStaffSignIn } from '@/auth/staff'
import { backups } from '@/backups/api'
import { en } from '@/i18n/en'
import CompanyRestoreView from './CompanyRestoreView.vue'
import ForgotPasswordView from './ForgotPasswordView.vue'
import StaffLoginView from './StaffLoginView.vue'

vi.mock('@/auth/staff', () => ({ startStaffSignIn: vi.fn(), completeStaffSignIn: vi.fn(), resendStaffOtp: vi.fn() }))
vi.mock('@/auth/lifecycle', () => ({ requestStaffPasswordReset: vi.fn(), requestStaffVerification: vi.fn() }))

afterEach(() => {
  vi.restoreAllMocks()
  clearRememberedMe()
  resetClients()
})

async function open(component: Component) {
  useClients(createAudienceClients('http://127.0.0.1:8090', new MemoryStorage()))
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:all(.*)*', component: { template: '<div />' } }, { path: '/:company/dashboard', name: 'staff-home', component: { template: '<div />' } }] })
  await router.push('/login')
  const replace = vi.spyOn(router, 'replace').mockResolvedValue(undefined)
  const wrapper = mount(component, { global: { plugins: [router, createI18n({ legacy: false, locale: 'en', messages: { en } })], stubs: { TurnstileWidget: { template: '<i />', methods: { reset() {} } } } } })
  await flushPromises()
  return { wrapper, replace }
}

describe('staff sign-in', () => {
  it('sends the password, then the emailed code, and opens the app', async () => {
    const challenge = { mfaId: 'mfa', otpId: 'otp', email: 'ada@example.test', expiresAt: Date.now() + 60_000 }
    vi.mocked(startStaffSignIn).mockResolvedValueOnce({ ok: true, challenge } as never)
    vi.mocked(completeStaffSignIn).mockResolvedValueOnce({
      ok: true, me: { id: 'u', email: 'ada@example.test', name: 'Ada', locale: 'en', audience: 'staff', companies: [{ id: 'c', slug: 'acme', name: 'Acme', role: 'owner' }] },
    } as never)
    const { wrapper, replace } = await open(StaffLoginView)
    await wrapper.get('input[type="email"]').setValue('ada@example.test')
    await wrapper.get('input[type="password"]').setValue('secret words')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(startStaffSignIn).toHaveBeenCalledWith(expect.anything(), 'ada@example.test', 'secret words', expect.any(Number), expect.any(String))
    expect(wrapper.find('input[type="password"]').exists()).toBe(false)

    await wrapper.get('form input').setValue('12345678')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(completeStaffSignIn).toHaveBeenCalledWith(expect.anything(), challenge, '12345678')
    expect(replace).toHaveBeenCalledOnce()
    wrapper.unmount()
  })
})

it('asks for a password reset link', async () => {
  vi.mocked(requestStaffPasswordReset).mockResolvedValueOnce({ ok: true } as never)
  const { wrapper } = await open(ForgotPasswordView)
  await wrapper.get('#reset-email').setValue('ada@example.test')
  await wrapper.get('form').trigger('submit')
  await flushPromises()
  expect(requestStaffPasswordReset).toHaveBeenCalledWith(expect.anything(), 'ada@example.test', expect.any(String))
  expect(wrapper.text()).toContain(en.resetSent)
})

it('uploads the chosen backup for checking', async () => {
  vi.spyOn(backups, 'restores').mockResolvedValue([])
  const stage = vi.spyOn(backups, 'stage').mockResolvedValue(undefined as never)
  const { wrapper } = await open(CompanyRestoreView)
  const file = new File(['zip'], 'backup.zip')
  const input = wrapper.get('input[type="file"]')
  Object.defineProperty(input.element, 'files', { value: [file] })
  await input.trigger('change')
  await wrapper.get('form').trigger('submit')
  await flushPromises()
  expect(stage).toHaveBeenCalledExactlyOnceWith(file)
})

it('restores access only for the people ticked', async () => {
  vi.spyOn(backups, 'restores').mockResolvedValue([{
    id: 'r1', state: 'preview', created: '2026-01-01',
    preview: { name: 'Cedar', referenced_users: 3, matched_users: 2, schema_version: 1, members: [
      { id: 'u1', name: 'Ada', email: 'ada@example.test', role: 'admin', removed: false },
      { id: 'u2', name: 'Bo', email: 'bo@example.test', role: 'accountant', removed: true },
    ] },
  }])
  const confirm = vi.spyOn(backups, 'confirm').mockResolvedValue(undefined as never)
  const { wrapper } = await open(CompanyRestoreView)
  await flushPromises()
  const people = wrapper.get('[data-testid="restore-members"]')
  expect(people.text()).toContain('Removed since this backup')
  const boxes = people.findAll('input')
  expect(boxes.map((box) => (box.element as HTMLInputElement).checked)).toEqual([false, false])
  await boxes[0]!.setValue(true)
  await wrapper.findAll('button').find((button) => button.text() === 'Restore as a new company')!.trigger('click')
  await flushPromises()
  expect(confirm).toHaveBeenCalledExactlyOnceWith('r1', ['u1'])
})
