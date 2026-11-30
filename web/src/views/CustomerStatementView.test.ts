// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import { en } from '@/i18n/en'
import DocumentPrintButton from '@/components/DocumentPrintButton.vue'
import type { StaffReportApi } from '@/reports/staff'
import CustomerStatementView from './CustomerStatementView.vue'

afterEach(() => {
  vi.clearAllMocks()
})

function makeFake() {
  const statement = vi.fn(async () => ({
    key: 'reports.contact-statement',
    currency: 'USD',
    parameters: { start: '2025-01-01', end: '2026-01-01' },
    tables: [
      {
        key: 'statement',
        columns: [
          { key: 'date', label: 'Date', type: 'date' as const },
          { key: 'doc_no', label: 'Document', type: 'text' as const },
          { key: 'running', label: 'Running Balance', type: 'cents' as const },
        ],
        rows: [
          { values: { date: '2026-02-01', type: 'Invoice', doc_no: 'INV-1', running: 12500 } },
        ],
        totals: { opening: 0, closing: 12500 },
      },
    ],
  }))
  return { statement } as unknown as StaffReportApi
}

async function mountView(api: StaffReportApi) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/:company/customers/:id/statement', name: 'customer-statement-page', component: CustomerStatementView }],
  })
  await router.push('/acme/customers/9/statement')
  await router.isReady()
  const i18n = createI18n({ legacy: false, locale: 'en', messages: { en } })
  const wrapper = mount(CustomerStatementView, {
    props: { api },
    global: { plugins: [router, i18n] },
  })
  await flushPromises()
  await flushPromises()
  return wrapper
}

describe('CustomerStatementView', () => {
  it('loads the account activity statement and provides PDF paths to the authenticated document control', async () => {
    const fake = makeFake()
    const wrapper = await mountView(fake)
    expect(fake.statement).toHaveBeenCalledWith('acme', 9, expect.objectContaining({ type: 'open-invoices', range: 'all' }), expect.any(AbortSignal))
    await wrapper.get('[data-testid="statement-type"]').setValue('activity')
    await flushPromises()
    expect(fake.statement).toHaveBeenCalledWith('acme', 9, expect.objectContaining({ type: 'activity', range: 'this_fiscal_year_to_date' }), expect.any(AbortSignal))
    expect(wrapper.text()).toContain('INV-1')
    expect(wrapper.text()).toContain('2/1/2026')
    expect(wrapper.text()).toContain('125.00')
    const [view, download] = wrapper.findAllComponents(DocumentPrintButton)
    expect(view!.props('company')).toBe('acme')
    expect(view!.props('path')).toContain('customers/9/statement/print?')
    expect(download!.props('path')).toContain('customers/9/statement/download?')
    expect(download!.props('download')).toBe(true)
  })

  it('emails the statement through the staff endpoint', async () => {
    const fetch = vi.fn(async (_url: RequestInfo | URL, _request?: RequestInit) => new Response(JSON.stringify({ sent: true }), { status: 200 }))
    vi.stubGlobal('fetch', fetch)
    const wrapper = await mountView(makeFake())
    await wrapper.get('[data-testid="statement-columns-button"]').trigger('click')
    await wrapper.get('[data-testid="statement-column-memo"]').setValue(false)
    await wrapper.get('[data-testid="statement-column-po"]').setValue(true)
    await wrapper.get('[data-testid="statement-start"]').setValue('2025-06-01')
    await flushPromises()
    await wrapper.get('[data-testid="statement-columns-button"]').trigger('click')
    await wrapper.get('[data-testid="statement-email-open"]').trigger('click')
    const email = wrapper.get('[data-testid="statement-email"]')
    await email.get('input[type="email"]').setValue('billing@example.test')
    await email.get('[data-testid="statement-cc-self"]').setValue(true)
    await email.trigger('submit')
    await flushPromises()
    expect(fetch).toHaveBeenCalledWith(
      '/api/lineledger/companies/acme/customers/9/statement/email',
      expect.objectContaining({ method: 'POST', body: expect.any(String) }),
    )
    const [, request] = vi.mocked(globalThis.fetch).mock.calls.find(([url]) => String(url).endsWith('/statement/email'))!
    expect(JSON.parse(String(request?.body))).toMatchObject({
      range: 'custom', type: 'open', start: '2025-06-01', end: '2026-01-01',
      cols: 'due_date,original,po', cc_self: true,
    })
    expect(wrapper.text()).toContain('Statement emailed.')
    vi.unstubAllGlobals()
  })

  it('changes the on-screen table when the column picker changes', async () => {
    const wrapper = await mountView(makeFake())
    const header = (key: string) => wrapper.find(`[data-testid="statement-column-header-${key}"]`)

    expect(header('memo').exists()).toBe(true)
    expect(header('po').exists()).toBe(false)

    await wrapper.get('[data-testid="statement-columns-button"]').trigger('click')
    await wrapper.get('[data-testid="statement-column-memo"]').setValue(false)
    await wrapper.get('[data-testid="statement-column-po"]').setValue(true)
    await flushPromises()

    expect(header('memo').exists()).toBe(false)
    expect(header('po').exists()).toBe(true)
    expect(header('po').text()).toBe('P.O. #')
    const print = wrapper.getComponent(DocumentPrintButton)
    expect(print.props('path')).toContain('cols=')
    expect(print.props('path')).toContain('po')
    expect(print.props('path')).not.toContain('memo')
  })
})
