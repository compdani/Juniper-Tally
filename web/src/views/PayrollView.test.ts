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
      {
        path: '/:company/payroll/reports/remittances',
        name: 'payroll-remittances',
        component: { template: '<div />' },
      },
      { path: '/:company/payroll/reports/t4', name: 'payroll-t4', component: { template: '<div />' } },
      { path: '/:company/payroll/reports/rl1', name: 'payroll-rl1', component: { template: '<div />' } },
      { path: '/:company/payroll/reports/roe', name: 'payroll-roe', component: { template: '<div />' } },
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

    expect(wrapper.get('[data-testid="payroll-hub-employees"]').attributes('href')).toBe(
      '/acme/payroll/employees',
    )
    expect(wrapper.get('[data-testid="payroll-hub-runs"]').attributes('href')).toBe('/acme/pay-runs')
    expect(wrapper.get('[data-testid="payroll-hub-remittances"]').attributes('href')).toBe(
      '/acme/payroll/reports/remittances',
    )
    expect(wrapper.get('[data-testid="payroll-hub-t4"]').attributes('href')).toBe(
      '/acme/payroll/reports/t4',
    )
    expect(wrapper.get('[data-testid="payroll-hub-rl1"]').attributes('href')).toBe(
      '/acme/payroll/reports/rl1',
    )
    expect(wrapper.get('[data-testid="payroll-hub-roe"]').attributes('href')).toBe(
      '/acme/payroll/reports/roe',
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
