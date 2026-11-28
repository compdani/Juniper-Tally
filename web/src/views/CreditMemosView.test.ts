// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import { todayDateString, type AccountSummary } from '@/accounting/api'
import type { ContactRecord } from '@/contacts/api'
import { CREDIT_MEMO_TOTAL_ERROR } from '@/documents/creditMemoLines'
import type { CreditMemoSummary, DocumentsApi } from '@/documents/api'
import { en } from '@/i18n/en'
import CreditMemosView from './CreditMemosView.vue'

afterEach(() => {
  vi.clearAllMocks()
})

function account(id: number, code: string, name: string): AccountSummary {
  return {
    id,
    parent_id: 0,
    code,
    name,
    type: 'income',
    subtype: 'income',
    normal_balance: 'credit',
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

function memo(overrides: Partial<CreditMemoSummary> = {}): CreditMemoSummary {
  return {
    id: 1,
    contact_id: 9,
    credit_memo_no: 'CM-000001',
    credit_memo_date: '2026-05-20',
    status: 'draft',
    subtotal_cents: 86016,
    tax_cents: 0,
    total_cents: 86016,
    memo: '',
    updated: '2026-05-20 00:00:00.000Z',
    ...overrides,
  }
}

function makeFake() {
  const listCreditMemos = vi.fn(async () => ({ items: [memo()] }))
  const createCreditMemo = vi.fn(async () => memo({ id: 8, credit_memo_no: 'CM-000008', status: 'draft' }))
  const runCreditMemoAction = vi.fn(async () => memo({ id: 8, credit_memo_no: 'CM-000008', status: 'posted' }))
  const api = {
    listCreditMemos,
    createCreditMemo,
    runCreditMemoAction,
  } as unknown as DocumentsApi
  const contacts = {
    listContacts: vi.fn(async () => ({ items: [contact(9, 'Acme')], next_after: null })),
  }
  const accounts = {
    listAllAccounts: vi.fn(async () => [
      account(4000, '4000', 'Premium'),
      account(4100, '4100', 'Standard'),
      account(2200, '2200', 'GST'),
      account(4900, '4900', 'Card fees'),
    ]),
  }
  return { api, contacts, accounts, listCreditMemos, createCreditMemo, runCreditMemoAction }
}

async function mountView(fake: ReturnType<typeof makeFake>) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/:company/sales/credit-memos', name: 'sales-credit-memos', component: CreditMemosView },
      { path: '/:company/dashboard', name: 'staff-home', component: { template: '<div />' } },
    ],
  })
  await router.push('/acme/sales/credit-memos')
  await router.isReady()
  const i18n = createI18n({ legacy: false, locale: 'en', messages: { en } })
  const wrapper = mount(CreditMemosView, {
    props: { api: fake.api, contacts: fake.contacts, accounts: fake.accounts },
    global: { plugins: [router, i18n] },
  })
  await flushPromises()
  await flushPromises()
  return { wrapper }
}

async function fillLine(
  wrapper: Awaited<ReturnType<typeof mountView>>['wrapper'],
  index: number,
  values: { account: string; description: string; quantity: string; price: string; tax?: string },
) {
  const lines = wrapper.findAll('[data-testid="credit-memo-line"]')
  const line = lines[index]
  await line.get('[data-testid="credit-memo-line-account"]').setValue(values.account)
  await line.get('[data-testid="credit-memo-line-description"]').setValue(values.description)
  await line.get('[data-testid="credit-memo-line-quantity"]').setValue(values.quantity)
  await line.get('[data-testid="credit-memo-line-unit-price"]').setValue(values.price)
  if (values.tax !== undefined) {
    await line.get('[data-testid="credit-memo-line-tax"]').setValue(values.tax)
  }
}

describe('CreditMemosView', () => {
  it('posts a credit memo with a negative quantity at its net total', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake)
    await wrapper.get('[data-testid="new-credit-memo"]').trigger('click')
    await wrapper.get('[data-testid="credit-memo-customer"]').setValue('9')

    const rows = [
      ['4000', 'Premium service', '1', '995.00'],
      ['4100', 'Standard service', '-1', '195.00'],
      ['2200', 'GST', '1', '40.00'],
      ['4900', 'Card processing fee', '1', '20.16'],
    ] as const
    for (let i = 0; i < rows.length; i += 1) {
      if (i > 0) {
        await wrapper.get('[data-testid="add-credit-memo-line"]').trigger('click')
      }
      const [accountId, description, quantity, price] = rows[i]
      await fillLine(wrapper, i, { account: accountId, description, quantity, price, tax: '' })
    }
    await flushPromises()

    expect(wrapper.get('[data-testid="credit-memo-subtotal"]').text()).toBe('860.16')
    expect(wrapper.get('[data-testid="credit-memo-tax"]').text()).toBe('0.00')
    expect(wrapper.get('[data-testid="credit-memo-total"]').text()).toBe('860.16')

    await wrapper.get('[data-testid="post-credit-memo"]').trigger('click')
    await flushPromises()
    await flushPromises()

    expect(fake.createCreditMemo).toHaveBeenCalledWith('acme', {
      contact_id: 9,
      credit_memo_date: todayDateString(),
      memo: '',
      lines: [
        { account_id: 4000, description: 'Premium service', quantity: '1', unit_price_cents: 99500, line_tax_cents: 0 },
        { account_id: 4100, description: 'Standard service', quantity: '-1', unit_price_cents: 19500, line_tax_cents: 0 },
        { account_id: 2200, description: 'GST', quantity: '1', unit_price_cents: 4000, line_tax_cents: 0 },
        { account_id: 4900, description: 'Card processing fee', quantity: '1', unit_price_cents: 2016, line_tax_cents: 0 },
      ],
    })
    expect(fake.runCreditMemoAction).toHaveBeenCalledWith('acme', 8, 'post')
  })

  it('refuses to save a credit memo whose lines net to zero', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake)
    await wrapper.get('[data-testid="new-credit-memo"]').trigger('click')
    await wrapper.get('[data-testid="credit-memo-customer"]').setValue('9')
    await fillLine(wrapper, 0, { account: '4000', description: 'Plus', quantity: '1', price: '100.00', tax: '' })
    await wrapper.get('[data-testid="add-credit-memo-line"]').trigger('click')
    await fillLine(wrapper, 1, { account: '4000', description: 'Minus', quantity: '-2', price: '50.00', tax: '' })

    await wrapper.get('[data-testid="credit-memo-form"]').trigger('submit')
    await flushPromises()

    expect(wrapper.text()).toContain(CREDIT_MEMO_TOTAL_ERROR)
    expect(fake.createCreditMemo).not.toHaveBeenCalled()
  })

  it('refuses to post a credit memo whose tax-inclusive total is below zero', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake)
    await wrapper.get('[data-testid="new-credit-memo"]').trigger('click')
    await wrapper.get('[data-testid="credit-memo-customer"]').setValue('9')
    await fillLine(wrapper, 0, { account: '4000', description: 'Plus', quantity: '1', price: '100.00', tax: '' })
    await wrapper.get('[data-testid="add-credit-memo-line"]').trigger('click')
    await fillLine(wrapper, 1, { account: '4000', description: 'Minus', quantity: '-1', price: '95.00', tax: '-11.40' })
    await flushPromises()

    expect(wrapper.get('[data-testid="credit-memo-total"]').text()).toBe('-6.40')
    await wrapper.get('[data-testid="post-credit-memo"]').trigger('click')
    await flushPromises()

    expect(wrapper.text()).toContain(CREDIT_MEMO_TOTAL_ERROR)
    expect(fake.createCreditMemo).not.toHaveBeenCalled()
    expect(fake.runCreditMemoAction).not.toHaveBeenCalled()
  })
})
