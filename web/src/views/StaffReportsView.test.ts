// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import { createStaffReportApi, type ReportCategory, type StaffReport, type StaffReportApi } from '@/reports/staff'
import { routes } from '@/router/routes'
import ReportCatalogView from './ReportCatalogView.vue'
import ReportViewer from './ReportViewer.vue'

const categories: ReportCategory[] = [{
  label: 'Company & Financial',
  reports: [
    { key: 'reports.trial-balance', label: 'Trial Balance', description: 'Review account balances.', path: '/reports/trial-balance', companyScoped: true, available: true, printable: true },
    { key: 'reports.open-purchase-orders', label: 'Open Purchase Orders', description: '', path: '/reports/open-purchase-orders', companyScoped: true, available: false, printable: false },
  ],
}]

const result: StaffReport = {
  key: 'reports.trial-balance',
  parameters: { as_of: '2025-03-31', page: 1, per_page: 1 },
  currency: 'USD',
  tables: [{
    key: 'trial_balance',
    columns: [{ key: 'name', label: 'Account', type: 'text' }, { key: 'debit_cents', label: 'Debit', type: 'cents' }],
    rows: [{
      values: { name: 'Checking', debit_cents: 12345 },
      drills: {
        name: { path: '/api/lineledger/companies/acme/reports/general-ledger', query: { account: ['9'], end: ['2025-03-31'] } },
        debit_cents: { path: '/api/lineledger/companies/other/reports/general-ledger' },
      },
    }],
    totals: { debit_cents: 12345, count: 2 },
  }],
}

function fakeApi(): StaffReportApi {
  return {
    catalog: vi.fn().mockResolvedValue({ categories }),
    definition: vi.fn().mockResolvedValue({ label: 'Trial Balance', parameters: ['as_of', 'per', 'page'], printable: true }),
    run: vi.fn().mockResolvedValue(result),
    statement: vi.fn().mockResolvedValue(result),
    export: vi.fn().mockResolvedValue({ blob: new Blob(['csv']), name: 'trial-balance.csv' }),
    print: vi.fn(),
    verifyAudit: vi.fn().mockResolvedValue({ company_id: 'c1', ok: true, checked_rows: 2, first_sequence: 1, last_sequence: 2, tip_hash: 'a'.repeat(64) }),
  }
}

async function routeTo(path: string) {
  const router = createRouter({ history: createMemoryHistory(), routes })
  await router.push(path)
  return router
}

afterEach(() => vi.restoreAllMocks())

describe('staff reports', () => {
  it('renders the live catalog, filters it, and only links available reports', async () => {
    const router = await routeTo('/acme/reports')
    const api = fakeApi()
    const favoritesApi = {
      list: vi.fn(async () => ({ items: [] })),
      create: vi.fn(async () => ({ id: 'f1', name: '', report_key: 'reports.trial-balance' })),
      remove: vi.fn(async () => undefined),
    }
    const wrapper = mount(ReportCatalogView, { props: { api, favoritesApi }, global: { plugins: [router], stubs: { AppShell: { template: '<main><slot /></main>' } } } })
    await flushPromises()
    expect(api.catalog).toHaveBeenCalledWith('acme', expect.any(AbortSignal))
    expect(favoritesApi.list).toHaveBeenCalledWith('acme', 'favorites')
    expect(wrapper.get('[data-testid="report-link-reports.trial-balance"]').attributes('href')).toBe('/acme/reports/trial-balance')
    expect(wrapper.text()).toContain('Open Purchase Orders')
    expect(wrapper.findAll('[data-testid^="report-link-"]')).toHaveLength(1)
    expect(wrapper.get('[data-testid="saved-reports-link"]').attributes('href')).toBe('/acme/reports/memorized')
    expect(wrapper.get('[data-testid="combined-report-groups-link"]').attributes('href')).toBe('/settings/report-groups')

    await wrapper.get('[data-testid="report-favorite-reports.trial-balance"]').trigger('click')
    await flushPromises()
    expect(favoritesApi.create).toHaveBeenCalledWith('acme', 'favorites', {
      report_key: 'reports.trial-balance',
      settings: {},
    })

    await wrapper.get('input[type="search"]').setValue('purchase')
    expect(wrapper.find('[data-testid^="report-link-"]').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('Trial Balance')
    wrapper.unmount()
  })

  it('runs URL filters, renders exact cents and tenant drill-through, and exports the active query', async () => {
    const router = await routeTo('/acme/reports/trial-balance?as_of=2025-03-31')
    const api = fakeApi()
    const wrapper = mount(ReportViewer, {
      props: { api, report: 'trial-balance' },
      global: { plugins: [router], stubs: { AppShell: { template: '<main><slot /></main>' } } },
    })
    await flushPromises()
    expect(api.run).toHaveBeenCalledWith('acme', 'reports.trial-balance', { as_of: '2025-03-31' }, expect.any(AbortSignal))
    expect(wrapper.get('table').text()).toContain('123.45')
    expect(wrapper.get('tbody a').attributes('href')).toBe('/acme/reports/general-ledger?account=9&end=2025-03-31')
    expect(wrapper.findAll('tbody a')).toHaveLength(1)
    expect(wrapper.findAll('a').some((a) => a.attributes('href') === '/acme/reports/print/reports.trial-balance?as_of=2025-03-31')).toBe(true)

    await wrapper.get('input[name="as_of"]').setValue('2025-02-28')
    await wrapper.get('input[name="per"]').setValue('20')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(api.run).toHaveBeenLastCalledWith('acme', 'reports.trial-balance', { as_of: '2025-02-28', per: '20' }, expect.any(AbortSignal))
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
    await wrapper.findAll('button').find((button) => button.text() === 'Export CSV')!.trigger('click')
    await flushPromises()
    expect(api.export).toHaveBeenCalledWith('acme', 'reports.trial-balance', { as_of: '2025-02-28', per: '20' }, 'csv', expect.any(AbortSignal))
    wrapper.unmount()
  })

  it('recognizes Laravel report detail, register, and print paths', async () => {
    const router = await routeTo('/acme/reports')
    for (const [path, name] of [
      ['/acme/reports/sales-by-rep/23', 'report-sales-rep-detail'],
      ['/acme/reports/contact-statement/9', 'report-contact-statement'],
      ['/acme/inventory/items/9/stock-history', 'report-stock-history'],
      ['/acme/payroll/reports/register', 'report-payroll-register'],
      ['/acme/reports/print/reports.income-statement', 'report-print'],
      ['/acme/reports/1099-summary', 'report-viewer'],
    ]) {
      expect(router.resolve(path).name).toBe(name)
    }
  })

  it('links the three statements to their sections editor', async () => {
    const router = await routeTo('/acme/reports/income-statement')
    const api = fakeApi()
    const wrapper = mount(ReportViewer, {
      props: { api, report: 'income-statement' },
      global: { plugins: [router], stubs: { AppShell: { template: '<main><slot /></main>' } } },
    })
    await flushPromises()
    expect(wrapper.get('[data-testid="report-sections-link"]').attributes('href')).toBe('/acme/reports/income-statement/sections')
    wrapper.unmount()
  })

  it('verifies the audit chain from the owner audit report', async () => {
    const router = await routeTo('/acme/reports/audit-log')
    const api = fakeApi()
    api.run = vi.fn().mockResolvedValue({
      ...result,
      key: 'reports.audit-log',
      tables: [{ key: 'accounting', columns: [{ key: 'sequence', label: '#', type: 'integer' }], rows: [{ values: { sequence: 1 } }] }],
    })
    const wrapper = mount(ReportViewer, {
      props: { api, report: 'audit-log' },
      global: { plugins: [router], stubs: { AppShell: { template: '<main><slot /></main>' } } },
    })
    await flushPromises()
    await wrapper.get('[data-testid="verify-chain"]').trigger('click')
    await flushPromises()
    expect(api.verifyAudit).toHaveBeenCalledWith('acme')
    expect(wrapper.get('[data-testid="audit-status"]').text()).toContain('Chain intact (2 rows)')
    wrapper.unmount()
  })

  it('requests authenticated export and inline PDF files with the active filters', async () => {
    const fetch = vi.fn<typeof globalThis.fetch>().mockImplementation(async () =>
      new Response('document', { headers: { 'Content-Disposition': 'inline; filename=report.pdf' } }),
    )
    const api = createStaffReportApi(fetch, () => 'token')
    const file = await api.print('acme', 'reports.income-statement', { start: '2025-01-01' })
    expect(file.name).toBe('report.pdf')
    expect(fetch.mock.calls[0]?.[0]).toBe('/api/lineledger/companies/acme/reports/print/reports.income-statement?start=2025-01-01')
    expect(new Headers(fetch.mock.calls[0]?.[1]?.headers).get('Authorization')).toBe('Bearer token')
    await api.export('acme', 'reports.trial-balance', { type: 'cumulative' }, 'xlsx')
    expect(fetch.mock.calls[1]?.[0]).toBe('/api/lineledger/companies/acme/reports/view/reports.trial-balance/export/xlsx?type=cumulative')
  })
})
