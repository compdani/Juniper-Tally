// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import { createAudienceClients, resetClients, useClients } from '@/auth/clients'
import type { PortalAudience } from '@/auth/constants'
import { clearRememberedMe } from '@/auth/session'
import { MemoryStorage } from '@/auth/session-store'
import { installFetch, tokenWithExp } from '@/auth/testing'
import { en } from '@/i18n/en'
import type { PortalApi, PortalPayStub } from '@/portal/api'
import PortalView from './PortalView.vue'

const PAY_STUB: PortalPayStub = {
  id: 12,
  pay_run_id: 7,
  pay_run_no: 'PR-000007',
  period_start: '2026-03-01',
  period_end: '2026-03-14',
  pay_date: '2026-03-20',
  hours: '80',
  regular_pay_cents: 320000,
  vacation_pay_cents: 12800,
  gross_cents: 332800,
  tax_withheld_cents: 0,
  employee_deductions_cents: 102500,
  net_pay_cents: 230300,
}

function makeFake(options: { payStubs?: PortalPayStub[] | Error } = {}) {
  const listEmployeePayStubs = vi.fn(async () => {
    if (options.payStubs instanceof Error) {
      throw options.payStubs
    }
    return { items: options.payStubs ?? [PAY_STUB] }
  })
  const api = {
    listCustomerInvoices: vi.fn(),
    getCustomerInvoice: vi.fn(),
    getCustomerStatement: vi.fn(),
    customerInvoicePDF: vi.fn(),
    customerStatementPDF: vi.fn(),
    listEmployeePayStubs,
  } as unknown as PortalApi
  return { api, listEmployeePayStubs }
}

let meAudience: PortalAudience = 'employee'
let fetchMock: ReturnType<typeof installFetch>

beforeEach(() => {
  window.sessionStorage.clear()
  clearRememberedMe()
  resetClients()
  const clients = createAudienceClients('http://127.0.0.1:8090', new MemoryStorage())
  useClients(clients)
  clients.customer.authStore.save(tokenWithExp(3600))
  clients.employee.authStore.save(tokenWithExp(3600))
  fetchMock = installFetch((call) => {
    if (call.url.endsWith('/api/lineledger/me')) {
      return {
        status: 200,
        json: {
          id: 'user-1',
          email: `${meAudience}@example.test`,
          name: meAudience === 'customer' ? 'Pat' : 'Ada',
          locale: 'en',
          audience: meAudience,
          companies: [
            { id: 'c1', slug: 'acme', name: 'Acme', role: meAudience },
          ],
        },
      }
    }
    return { status: 500, json: { message: `unexpected ${call.url}` } }
  })
})

afterEach(() => {
  fetchMock.restore()
  resetClients()
  clearRememberedMe()
  window.sessionStorage.clear()
  vi.clearAllMocks()
})

async function mountEmployeePortal(api: PortalApi) {
  meAudience = 'employee'
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/my-pay/:company', name: 'employee-home', component: PortalView, props: { audience: 'employee', login: false } },
      { path: '/:company/dashboard', name: 'staff-home', component: { template: '<div />' } },
    ],
  })
  await router.push('/my-pay/acme')
  await router.isReady()

  const i18n = createI18n({ legacy: false, locale: 'en', messages: { en } })
  const wrapper = mount(PortalView, {
    props: { audience: 'employee', login: false, api },
    global: { plugins: [router, i18n] },
  })
  await flushPromises()
  await flushPromises()
  await flushPromises()
  return wrapper
}

describe('employee portal self-service', () => {
  it('renders employee pay stubs with hours and net pay', async () => {
    const fake = makeFake()
    const wrapper = await mountEmployeePortal(fake.api)

    expect(fake.listEmployeePayStubs).toHaveBeenCalledWith('acme')
    const row = wrapper.get('[data-testid="portal-pay-stub-row-12"]').text()
    expect(row).toContain('PR-000007')
    expect(row).toContain('2026-03-01 – 2026-03-14')
    expect(row).toContain('2026-03-20')
    expect(row).toContain('80')
    expect(row).toContain('3,200.00')
    expect(row).toContain('128.00')
    expect(row).toContain('3,328.00')
    expect(row).toContain('1,025.00')
    expect(row).toContain('2,303.00')
    expect(wrapper.find('[data-testid="portal-pay-stubs-empty"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="portal-pay-stubs-error"]').exists()).toBe(false)
  })

  it('shows an empty pay stubs state for an employee without posted pay', async () => {
    const fake = makeFake({ payStubs: [] })
    const wrapper = await mountEmployeePortal(fake.api)

    expect(wrapper.find('[data-testid="portal-pay-stubs-table"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="portal-pay-stubs-empty"]').text()).toBe(
      'No pay stubs to show yet.',
    )
  })

  it('keeps the employee home usable when pay stubs fail to load', async () => {
    const fake = makeFake({ payStubs: new Error('offline') })
    const wrapper = await mountEmployeePortal(fake.api)

    expect(wrapper.get('[data-testid="portal-pay-stubs-error"]').text()).toBe(
      'Could not load this information. The rest of the page still works.',
    )
    expect(wrapper.find('[data-testid="portal-pay-stubs-table"]').exists()).toBe(false)
    expect(wrapper.text()).toContain('Acme')
    expect(wrapper.text()).toContain('You are signed in to Acme.')
  })

  it('signs out and returns to the portal sign-in screen', async () => {
    const fake = makeFake()
    const wrapper = await mountEmployeePortal(fake.api)

    const signOut = wrapper.findAll('button').find((button) => button.text() === 'Sign out')
    expect(signOut).toBeTruthy()
    await signOut?.trigger('click')
    await flushPromises()

    expect(wrapper.find('input[type="email"]').exists()).toBe(true)
    expect(wrapper.text()).toContain('Enter the email on file')
  })
})
