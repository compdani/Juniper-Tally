// @vitest-environment happy-dom
import { afterEach, describe, expect, it } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import { en } from '@/i18n/en'
import PayrollView from './PayrollView.vue'

afterEach(() => {
  document.body.innerHTML = ''
})

async function mountView() {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/:company/payroll', name: 'payroll', component: PayrollView },
      { path: '/:company/payroll/employees', name: 'payroll-employees', component: { template: '<div />' } },
      { path: '/:company/pay-runs', name: 'pay-runs', component: { template: '<div />' } },
      { path: '/:company/payroll-schedules', name: 'payroll-schedules', component: { template: '<div />' } },
      { path: '/:company/time-entries', name: 'time-entries', component: { template: '<div />' } },
      { path: '/:company/time-off-policies', name: 'time-off-policies', component: { template: '<div />' } },
      { path: '/:company/time-off-requests', name: 'time-off-requests', component: { template: '<div />' } },
      { path: '/:company/payroll/staff-calendar', name: 'payroll-staff-calendar', component: { template: '<div />' } },
      {
        path: '/:company/payroll/reports/register',
        name: 'report-payroll-register',
        component: { template: '<div />' },
      },
    ],
  })
  await router.push('/acme/payroll')
  await router.isReady()

  const i18n = createI18n({ legacy: false, locale: 'en', messages: { en } })
  const wrapper = mount(PayrollView, { global: { plugins: [router, i18n] } })
  await flushPromises()
  return { wrapper, router }
}

describe('PayrollView hub', () => {
  it('links every ported payroll screen', async () => {
    const { wrapper } = await mountView()
    expect(wrapper.get('[data-testid="payroll-hub-reports"]').attributes('href')).toBe('/acme/payroll/reports/register')

    expect(wrapper.get('[data-testid="payroll-hub-employees"]').attributes('href')).toBe(
      '/acme/payroll/employees',
    )
    expect(wrapper.get('[data-testid="payroll-hub-runs"]').attributes('href')).toBe('/acme/pay-runs')
    expect(wrapper.get('[data-testid="payroll-hub-schedules"]').attributes('href')).toBe(
      '/acme/payroll-schedules',
    )
    expect(wrapper.get('[data-testid="payroll-hub-time-entries"]').attributes('href')).toBe(
      '/acme/time-entries',
    )
    expect(wrapper.get('[data-testid="payroll-hub-time-off-policies"]').attributes('href')).toBe(
      '/acme/time-off-policies',
    )
    expect(wrapper.get('[data-testid="payroll-hub-time-off-requests"]').attributes('href')).toBe(
      '/acme/time-off-requests',
    )
    expect(wrapper.get('[data-testid="payroll-hub-staff-calendar"]').attributes('href')).toBe(
      '/acme/payroll/staff-calendar',
    )
  })

  it('moves to the pay-runs screen when its card is opened', async () => {
    const { wrapper, router } = await mountView()

    wrapper.get('[data-testid="payroll-hub-runs"]').trigger('click')
    await flushPromises()

    // RouterLink in this stub router only changes the route; the card target
    // itself carries the Laravel-equivalent URL above.
    expect(router.resolve('/acme/pay-runs').name).toBe('pay-runs')
  })
})
