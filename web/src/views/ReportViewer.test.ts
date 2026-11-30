// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { expect, it, vi } from 'vitest'
import { staffReportApi, type StaffReportApi } from '@/reports/staff'
import ReportViewer from './ReportViewer.vue'

it('keeps a selected class and applies a different picker choice on the dotted report route', async () => {
  const api: StaffReportApi = {
    ...staffReportApi,
    definition: vi.fn(async () => ({
      label: 'Income Statement', parameters: ['class'], printable: false,
      filter_options: { class: [{ id: 8210, label: 'Downtown' }, { id: 8211, label: 'North' }] },
    })),
    run: vi.fn(async () => ({ key: 'reports.income-statement', currency: 'USD', parameters: {}, tables: [] })),
  }
  const blank = { template: '<div />' }
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/:company/reports', component: blank },
      { path: '/:company/reports/:report', component: blank },
    ],
  })
  await router.push('/acme/reports/reports.income-statement?class=8210')
  const wrapper = mount(ReportViewer, {
    props: { api },
    global: { plugins: [router], stubs: { AppShell: { template: '<main><slot /></main>' } } },
  })
  await flushPromises()

  const field = wrapper.get<HTMLSelectElement>('select[name="class"]')
  expect(field.element.value).toBe('8210')
  expect(field.findAll('option').map(option => option.text())).toEqual(['Default', 'Downtown', 'North'])
  expect(api.run).toHaveBeenLastCalledWith('acme', 'reports.income-statement', { class: '8210' }, expect.any(AbortSignal))

  await field.setValue('8211')
  await wrapper.get('form').trigger('submit')
  await flushPromises()
  expect(field.element.value).toBe('8211')
  expect(api.run).toHaveBeenLastCalledWith('acme', 'reports.income-statement', { class: '8211' }, expect.any(AbortSignal))
  expect(api.definition).toHaveBeenCalledTimes(1)
  wrapper.unmount()
})

async function showReport(key: string, parameters: Record<string, string>, path = '') {
  const api: StaffReportApi = {
    ...staffReportApi,
    definition: vi.fn(async () => ({ label: 'Report', parameters: ['contact'], printable: false, filter_options: { contact: [{ id: 1, label: 'Acme' }] } })),
    run: vi.fn(async () => ({
      key, currency: 'USD', parameters,
      tables: [{
        key: 't',
        columns: [{ key: 'amount', label: 'Amount', type: 'cents' as const }, { key: 'status', label: 'Status', type: 'text' as const }, { key: 'change_pct', label: '%', type: 'text' as const }],
        rows: [
          { values: { amount: -123456789, status: 'voided', change_pct: 12.34 } },
          { values: { amount: -30, status: 'voided', change_pct: 5 } },
          { values: { amount: 150, status: 'posted', change_pct: 0 } },
        ],
      }],
    })),
  }
  const blank = { template: '<div />' }
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:company/reports', component: blank }, { path: '/:company/reports/:report', component: blank }] })
  await router.push(`/acme/reports/${key}${path}`)
  const wrapper = mount(ReportViewer, { props: { api }, global: { plugins: [router], stubs: { AppShell: { template: '<main><slot /></main>' } } } })
  await flushPromises()
  const cells = wrapper.findAll('tbody tr').map(row => row.findAll('td').map(cell => cell.text()))
  return { wrapper, cells }
}

it('shows money, status and percentages as the report asks', async () => {
  for (const [units, neg, want] of [
    ['cents', 'minus', ['-1,234,567.89', '-0.30', '1.50']],
    ['cents', 'paren', ['(1,234,567.89)', '(0.30)', '1.50']],
    ['whole', 'paren', ['(1,234,568)', '0', '2']],
    ['thousands', 'minus', ['-1,235', '0', '0']],
  ] as const) {
    const { wrapper, cells } = await showReport('reports.income-statement', { units, neg })
    expect(cells.map(row => row[0]), `${units} ${neg}`).toEqual([...want])
    expect(cells[0].slice(1)).toEqual(['Void', '12.3%'])
    expect(wrapper.findAll('td.text-red-600')).toHaveLength(0)
    wrapper.unmount()
  }
})

it('colors only negative amounts red and puts the currency on the payroll register', async () => {
  const red = await showReport('reports.income-statement', { neg: 'red' })
  expect(red.wrapper.findAll('td.text-red-600').map(cell => cell.text())).toEqual(['-1,234,567.89', '-0.30'])
  red.wrapper.unmount()
  const payroll = await showReport('payroll.reports.register', {})
  expect(payroll.cells[2][0]).toBe('$1.50')
  payroll.wrapper.unmount()
})

it('names the contact filter after the report and keeps a choice that is no longer offered', async () => {
  for (const [key, label] of [['reports.ar-aging', 'Customer'], ['reports.ap-aging', 'Vendor'], ['reports.transactions', 'Contact']]) {
    const { wrapper } = await showReport(key, {}, '?contact=99')
    const field = wrapper.get<HTMLSelectElement>('select[name="contact"]')
    expect(wrapper.get('form').text(), key).toContain(label)
    expect(field.element.value).toBe('99')
    expect(field.findAll('option').map(option => option.text())).toContain('Current selection')
    wrapper.unmount()
  }
})
