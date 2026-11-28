// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import { todayDateString, type AccountSummary } from '@/accounting/api'
import type { ContactRecord } from '@/contacts/api'
import type { DocumentsApi, InvoiceSummary } from '@/documents/api'
import type { EditLocksApi } from '@/editlock/api'
import { en } from '@/i18n/en'
import type { PortalStaffApi } from '@/portal/staffApi'
import InvoicesView from './InvoicesView.vue'

afterEach(() => {
  vi.clearAllMocks()
})

function account(id: number, code: string, name: string, subtype = 'bank'): AccountSummary {
  return {
    id,
    parent_id: 0,
    code,
    name,
    type: subtype === 'income' ? 'income' : 'asset',
    subtype,
    normal_balance: 'debit',
    description: '',
    active: true,
    system: false,
    balance_cents: 0,
    updated: '2026-01-01 00:00:00.000Z',
  }
}

function contact(id: number, name: string): ContactRecord {
  return {
    id,
    display_name: name,
    company_name: '',
    first_name: '',
    last_name: '',
    email: '',
    phone: '',
    tax_number: '',
    is_customer: true,
    is_vendor: false,
    is_employee: false,
    billing_line1: '',
    billing_line2: '',
    billing_city: '',
    billing_region: '',
    billing_postal_code: '',
    billing_country: '',
    shipping_line1: '',
    shipping_line2: '',
    shipping_city: '',
    shipping_region: '',
    shipping_postal_code: '',
    shipping_country: '',
    notes: '',
    active: true,
    created: '2026-01-01 00:00:00.000Z',
    updated: '2026-01-01 00:00:00.000Z',
  }
}

function invoice(overrides: Partial<InvoiceSummary> = {}): InvoiceSummary {
  return {
    id: 1,
    contact_id: 9,
    invoice_no: 'INV-000001',
    invoice_date: '2026-02-01',
    due_date: '2026-02-28',
    status: 'draft',
    subtotal_cents: 100000,
    tax_cents: 13000,
    total_cents: 113000,
    amount_paid_cents: 0,
    memo: '',
    updated: '2026-02-01 00:00:00.000Z',
    ...overrides,
  }
}

const DRAFT = invoice({ id: 1, invoice_no: 'INV-000001', status: 'draft' })
const POSTED = invoice({
  id: 2,
  invoice_no: 'INV-000002',
  status: 'posted',
  amount_paid_cents: 0,
})
const VOIDED = invoice({ id: 3, invoice_no: 'INV-000003', status: 'voided' })

function makeFake(invoices: InvoiceSummary[] = [DRAFT, POSTED, VOIDED]) {
  const listInvoices = vi.fn(async () => ({ items: invoices }))
  const createInvoice = vi.fn(async (_slug: string, payload: { invoice_no?: string }) => ({
    ...invoice({ id: 99, invoice_no: payload.invoice_no ?? 'INV-000099' }),
    contact_id: 9,
    lines: [],
  }))
  const runInvoiceAction = vi.fn(async (_slug: string, id: number, action: string) => ({
    ...invoice({ id, status: action === 'post' ? 'posted' : 'voided' }),
    contact_id: 9,
    lines: [],
  }))
  const createCustomerReceipt = vi.fn(async () => ({
    id: 12,
    contact_id: 9,
    receipt_no: 'REC-000012',
    receipt_date: todayDateString(),
    deposit_to_account_id: 1,
    reference: '',
    amount_cents: 113000,
    memo: '',
    status: 'draft',
    applications: [{ invoice_id: 2, amount_cents: 113000 }],
    updated: '2026-02-01 00:00:00.000Z',
  }))
  const runCustomerReceiptAction = vi.fn(async () => ({
    id: 12,
    contact_id: 9,
    receipt_no: 'REC-000012',
    receipt_date: todayDateString(),
    deposit_to_account_id: 1,
    reference: '',
    amount_cents: 113000,
    memo: '',
    status: 'posted',
    applications: [{ invoice_id: 2, amount_cents: 113000 }],
    updated: '2026-02-01 00:00:00.000Z',
  }))
  const contacts = {
    listContacts: vi.fn(async () => ({
      items: [contact(9, 'Acme Customer'), contact(10, 'Beta Customer')],
      next_after: null,
    })),
  }
  const accounts = {
    listAllAccounts: vi.fn(async () => [account(1, '1000', 'Chequing'), account(3, '4000', 'Revenue', 'income')]),
  }
  const api = {
    listInvoices,
    createInvoice,
    runInvoiceAction,
    createCustomerReceipt,
    runCustomerReceiptAction,
    listBills: vi.fn(async () => ({ items: [] })),
    createBill: vi.fn(),
    runBillAction: vi.fn(),
    createBillPayment: vi.fn(),
    runBillPaymentAction: vi.fn(),
    getAgingReport: vi.fn(),
  } as unknown as DocumentsApi
  return {
    api,
    contacts,
    accounts,
    listInvoices,
    createInvoice,
    runInvoiceAction,
    createCustomerReceipt,
    runCustomerReceiptAction,
  }
}

async function mountView(fake: ReturnType<typeof makeFake>, portalEmail?: PortalStaffApi) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/:company/sales/invoices', name: 'sales-invoices', component: InvoicesView },
      { path: '/:company/dashboard', name: 'staff-home', component: { template: '<div />' } },
    ],
  })
  await router.push('/acme/sales/invoices')
  await router.isReady()

  const i18n = createI18n({ legacy: false, locale: 'en', messages: { en } })
  const wrapper = mount(InvoicesView, {
    props: { api: fake.api, contacts: fake.contacts, accounts: fake.accounts, portalEmail },
    global: { plugins: [router, i18n] },
  })
  await flushPromises()
  await flushPromises()
  return { wrapper }
}

describe('InvoicesView', () => {
  it('lists invoices with statuses, exact totals, paid, and balance due', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake)

    expect(fake.listInvoices).toHaveBeenCalledWith('acme')
    const table = wrapper.get('[data-testid="invoice-table"]').text()
    expect(table).toContain('INV-000001')
    expect(table).toContain('INV-000002')
    expect(table).toContain('1,130.00')
    expect(wrapper.get('[data-testid="invoice-status-1"]').text()).toBe('Draft')
    expect(wrapper.get('[data-testid="invoice-status-2"]').text()).toBe('Posted')
    expect(wrapper.get('[data-testid="invoice-status-3"]').text()).toBe('Voided')
    expect(wrapper.find('[data-testid="post-invoice-1"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="receive-invoice-2"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="void-invoice-2"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="post-invoice-2"]').exists()).toBe(false)
  })

  it('posts a draft invoice and reloads the list', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake)

    await wrapper.get('[data-testid="post-invoice-1"]').trigger('click')
    await flushPromises()

    expect(fake.runInvoiceAction).toHaveBeenCalledWith('acme', 1, 'post')
    expect(fake.listInvoices).toHaveBeenCalledTimes(2)
    expect(wrapper.get('[role="status"]').text()).toContain('INV-000001')
  })

  it('records and posts a customer receipt applied to the chosen invoice', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake)

    await wrapper.get('[data-testid="receive-invoice-2"]').trigger('click')
    await flushPromises()

    const amount = wrapper.get('[data-testid="receipt-amount"]').element as HTMLInputElement
    expect(amount.value).toBe('1130.00')
    const customer = wrapper.get('[data-testid="receipt-contact"]').element as HTMLSelectElement
    expect(customer.value).toBe('9')
    const deposit = wrapper.get('[data-testid="receipt-account"]').element as HTMLSelectElement
    expect(deposit.value).toBe('1')

    await wrapper.get('[data-testid="receipt-form"]').trigger('submit')
    await flushPromises()
    await flushPromises()

    expect(fake.createCustomerReceipt).toHaveBeenCalledWith('acme', {
      contact_id: 9,
      receipt_date: todayDateString(),
      deposit_to_account_id: 1,
      amount_cents: 113000,
      applications: [{ invoice_id: 2, amount_cents: 113000 }],
    })
    expect(fake.runCustomerReceiptAction).toHaveBeenCalledWith('acme', 12, 'post')
    expect(fake.listInvoices).toHaveBeenCalledTimes(2)
    expect(wrapper.find('[data-testid="receipt-form"]').exists()).toBe(false)
  })

  it('previews and submits per-line discount and markup percentages', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake)

    await wrapper.get('[data-testid="new-invoice"]').trigger('click')
    await wrapper.get('[data-testid="invoice-customer"]').setValue('9')
    await wrapper.get('[data-testid="invoice-line-account"]').setValue('3')
    await wrapper.get('[data-testid="invoice-line-description"]').setValue('Adjusted')
    await wrapper.get('[data-testid="invoice-line-quantity"]').setValue('1')
    await wrapper.get('[data-testid="invoice-line-unit-price"]').setValue('100.00')
    await wrapper.get('[data-testid="invoice-line-markup-pct"]').setValue('5')
    await wrapper.get('[data-testid="invoice-line-discount-pct"]').setValue('10')
    await flushPromises()

    // 100.00 + 5% = 105.00, less 10% = 94.50.
    expect(wrapper.get('[data-testid="invoice-subtotal"]').text()).toBe('94.50')
    expect(wrapper.get('[data-testid="invoice-total"]').text()).toBe('94.50')

    await wrapper.get('[data-testid="invoice-form"]').trigger('submit')
    await flushPromises()
    await flushPromises()

    expect(fake.createInvoice).toHaveBeenCalledWith('acme', {
      contact_id: 9,
      invoice_date: todayDateString(),
      due_date: todayDateString(),
      memo: '',
      lines: [
        {
          account_id: 3,
          description: 'Adjusted',
          quantity: '1',
          unit_price_cents: 10000,
          line_tax_cents: 0,
          line_discount_pct: '10',
          line_markup_pct: '5',
        },
      ],
    })
  })

  it('creates a draft invoice with exact integer-cent line totals', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake)

    await wrapper.get('[data-testid="new-invoice"]').trigger('click')
    await wrapper.get('[data-testid="invoice-customer"]').setValue('9')
    await wrapper.get('[data-testid="invoice-line-account"]').setValue('3')
    await wrapper.get('[data-testid="invoice-line-description"]').setValue('Consulting')
    await wrapper.get('[data-testid="invoice-line-quantity"]').setValue('2.5')
    await wrapper.get('[data-testid="invoice-line-unit-price"]').setValue('100.00')
    await wrapper.get('[data-testid="invoice-line-tax"]').setValue('13.00')
    await flushPromises()

    expect(wrapper.get('[data-testid="invoice-subtotal"]').text()).toBe('250.00')
    expect(wrapper.get('[data-testid="invoice-tax"]').text()).toBe('13.00')
    expect(wrapper.get('[data-testid="invoice-total"]').text()).toBe('263.00')

    await wrapper.get('[data-testid="invoice-form"]').trigger('submit')
    await flushPromises()
    await flushPromises()

    expect(fake.createInvoice).toHaveBeenCalledWith('acme', {
      contact_id: 9,
      invoice_date: todayDateString(),
      due_date: todayDateString(),
      memo: '',
      lines: [
        {
          account_id: 3,
          description: 'Consulting',
          quantity: '2.5',
          unit_price_cents: 10000,
          line_tax_cents: 1300,
        },
      ],
    })
    expect(fake.listInvoices).toHaveBeenCalledTimes(2)
    expect(wrapper.find('[data-testid="invoice-form"]').exists()).toBe(false)
  })

  it('creates a draft invoice with a negative discount line', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake)

    await wrapper.get('[data-testid="new-invoice"]').trigger('click')
    await wrapper.get('[data-testid="invoice-customer"]').setValue('9')
    await wrapper.get('[data-testid="invoice-line-account"]').setValue('3')
    await wrapper.get('[data-testid="invoice-line-description"]').setValue('Consulting')
    await wrapper.get('[data-testid="invoice-line-quantity"]').setValue('1')
    await wrapper.get('[data-testid="invoice-line-unit-price"]').setValue('100.00')
    await wrapper.get('[data-testid="invoice-line-tax"]').setValue('0')
    await wrapper.get('[data-testid="add-invoice-line"]').trigger('click')
    await flushPromises()

    const accounts = wrapper.findAll('[data-testid="invoice-line-account"]')
    const descriptions = wrapper.findAll('[data-testid="invoice-line-description"]')
    const quantities = wrapper.findAll('[data-testid="invoice-line-quantity"]')
    const prices = wrapper.findAll('[data-testid="invoice-line-unit-price"]')
    const taxes = wrapper.findAll('[data-testid="invoice-line-tax"]')
    await accounts[1].setValue('3')
    await descriptions[1].setValue('Member discount')
    await quantities[1].setValue('1')
    await prices[1].setValue('-15.00')
    await taxes[1].setValue('0')
    await flushPromises()

    expect(wrapper.get('[data-testid="invoice-subtotal"]').text()).toBe('85.00')
    expect(wrapper.get('[data-testid="invoice-total"]').text()).toBe('85.00')

    await wrapper.get('[data-testid="invoice-form"]').trigger('submit')
    await flushPromises()
    await flushPromises()

    expect(fake.createInvoice).toHaveBeenCalledWith('acme', {
      contact_id: 9,
      invoice_date: todayDateString(),
      due_date: todayDateString(),
      memo: '',
      lines: [
        {
          account_id: 3,
          description: 'Consulting',
          quantity: '1',
          unit_price_cents: 10000,
          line_tax_cents: 0,
        },
        {
          account_id: 3,
          description: 'Member discount',
          quantity: '1',
          unit_price_cents: -1500,
          line_tax_cents: 0,
        },
      ],
    })
  })

  it('requires a server confirmation before voiding an invoice', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake)

    await wrapper.get('[data-testid="void-invoice-2"]').trigger('click')
    expect(wrapper.get('[data-testid="invoice-void-confirm"]').text()).toContain('INV-000002')
    expect(fake.runInvoiceAction).not.toHaveBeenCalled()

    await wrapper.get('[data-testid="invoice-void-yes"]').trigger('click')
    await flushPromises()

    expect(fake.runInvoiceAction).toHaveBeenCalledWith('acme', 2, 'void')
    expect(fake.listInvoices).toHaveBeenCalledTimes(2)
  })
})

  it('emails a posted invoice with an optional message and CC', async () => {
    const fake = makeFake()
    const sendInvoice = vi.fn(async () => ({ sent: true }))
    const portalEmail = {
      status: vi.fn(),
      invite: vi.fn(),
      revoke: vi.fn(),
      sendInvoice,
      sendStatement: vi.fn(),
    } as unknown as PortalStaffApi
    const { wrapper } = await mountView(fake, portalEmail)

    await wrapper.get('[data-testid="email-invoice-2"]').trigger('click')
    await wrapper.get('[data-testid="invoice-email-to"]').setValue('buyer@client.test')
    await wrapper.get('[data-testid="invoice-email-cc"]').setValue('cc@client.test')
    await wrapper.get('[data-testid="invoice-email-message"]').setValue('Thanks for your business.')
    await wrapper.get('[data-testid="invoice-email-form"]').trigger('submit')
    await flushPromises()

    expect(sendInvoice).toHaveBeenCalledWith('acme', 2, {
      to: 'buyer@client.test',
      cc: 'cc@client.test',
      message: 'Thanks for your business.',
    })
    expect(wrapper.text()).toContain('Invoice email sent.')
  })

describe('InvoicesView edit lease', () => {
  async function mountWithLocks(fake: ReturnType<typeof makeFake>, locks: EditLocksApi) {
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [{ path: '/:company/sales/invoices', name: 'sales-invoices', component: InvoicesView }],
    })
    await router.push('/acme/sales/invoices')
    await router.isReady()
    const i18n = createI18n({ legacy: false, locale: 'en', messages: { en } })
    const wrapper = mount(InvoicesView, {
      props: { api: fake.api, contacts: fake.contacts, accounts: fake.accounts, locks },
      global: { plugins: [router, i18n] },
    })
    await flushPromises()
    await flushPromises()
    return wrapper
  }

  function fakeLocks(acquired: boolean) {
    return {
      acquire: vi.fn(async () =>
        acquired
          ? { acquired: true, enabled: true, token: 'lease', version: '1', noun: 'invoice' }
          : { acquired: false, enabled: true, noun: 'invoice', message: 'This invoice is being edited by someone else.' },
      ),
      heartbeat: vi.fn(async () => ({ status: 'held', version: '1' })),
      release: vi.fn(async () => undefined),
    }
  }

  it('holds the invoice lease while posting', async () => {
    const fake = makeFake([{ ...DRAFT, record_id: 'rec-inv-1' }])
    const locks = fakeLocks(true)
    const wrapper = await mountWithLocks(fake, locks as unknown as EditLocksApi)

    await wrapper.get('[data-testid="post-invoice-1"]').trigger('click')
    await flushPromises()

    expect(locks.acquire).toHaveBeenCalledWith('acme', 'invoices', 'rec-inv-1', false)
    expect(fake.runInvoiceAction).toHaveBeenCalledWith('acme', 1, 'post')
    expect(locks.release).toHaveBeenCalled()
  })

  it('does not post while someone else holds the invoice', async () => {
    const fake = makeFake([{ ...DRAFT, record_id: 'rec-inv-1' }])
    const locks = fakeLocks(false)
    const wrapper = await mountWithLocks(fake, locks as unknown as EditLocksApi)

    await wrapper.get('[data-testid="post-invoice-1"]').trigger('click')
    await flushPromises()

    expect(fake.runInvoiceAction).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('being edited')
  })
})
