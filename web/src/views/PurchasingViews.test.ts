// @vitest-environment happy-dom
import { describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import PurchaseOrdersView from '@/views/PurchaseOrdersView.vue'
import VendorCreditsView from '@/views/VendorCreditsView.vue'
import type { AccountSummary } from '@/accounting/api'
import type { ContactRecord } from '@/contacts/api'
import type { DocumentsApi, PurchaseOrderResult, VendorCreditResult } from '@/documents/api'
import { en } from '@/i18n/en'
import type { ReferenceListsApi } from '@/reference/api'

function account(id: number, code: string, name: string, type = 'expense'): AccountSummary {
  return {
    id,
    parent_id: 0,
    code,
    name,
    type,
    subtype: type === 'expense' ? 'expense' : 'bank',
    normal_balance: type === 'expense' ? 'debit' : 'debit',
    description: '',
    active: true,
    system: false,
    balance_cents: 0,
    updated: '2026-01-01 00:00:00.000Z',
  }
}

function vendor(id: number, name: string): ContactRecord {
  return {
    id,
    display_name: name,
    company_name: '',
    first_name: '',
    last_name: '',
    email: '',
    phone: '',
    tax_number: '',
    is_customer: false,
    is_vendor: true,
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
    currency_code: '',
    created: '2026-01-01 00:00:00.000Z',
    updated: '2026-01-01 00:00:00.000Z',
  }
}

const order: PurchaseOrderResult = {
  id: 7,
  contact_id: 4,
  po_no: 'PO-000007',
  po_date: '2026-01-05',
  expected_date: '',
  status: 'partial',
  subtotal_cents: 100000,
  tax_cents: 0,
  total_cents: 100000,
  memo: '',
  vendor_message: '',
  ship_to: '',
  lines: [
    {
      id: 11,
      account_id: 5,
      description: 'Widget',
      quantity: '10.0000',
      unit_price_cents: 10000,
      line_subtotal_cents: 100000,
      line_tax_cents: 0,
      secondary_tax_cents: 0,
      line_total_cents: 100000,
      line_order: 0,
      qty_billed: '4.0000',
      qty_backordered: '6.0000',
    },
  ],
  updated: '2026-01-05 00:00:00.000Z',
}

const credit: VendorCreditResult = {
  id: 9,
  contact_id: 4,
  vendor_credit_no: 'VC-000009',
  vendor_credit_date: '2026-01-12',
  status: 'draft',
  subtotal_cents: 10000,
  tax_cents: 0,
  total_cents: 10000,
  memo: '',
  vendor_message: '',
  lines: [
    {
      id: 21,
      account_id: 5,
      description: 'Return',
      quantity: '2.0000',
      unit_price_cents: 5000,
      line_subtotal_cents: 10000,
      line_tax_cents: 0,
      secondary_tax_cents: 0,
      line_total_cents: 10000,
      line_order: 0,
    },
  ],
  updated: '2026-01-12 00:00:00.000Z',
}

function makeFake() {
  const listPurchaseOrders = vi.fn(async () => ({ items: [order] }))
  const getPurchaseOrder = vi.fn(async () => order)
  const createPurchaseOrder = vi.fn(async () => order)
  const updatePurchaseOrder = vi.fn(async () => order)
  const receivePurchaseOrder = vi.fn(async () => ({
    id: 30,
    bill_no: 'BILL-000030',
    status: 'draft',
    lines: [],
  }))
  const runPurchaseOrderAction = vi.fn(async () => ({ ...order, status: 'cancelled' }))
  const deletePurchaseOrder = vi.fn(async () => undefined)
  const listVendorCredits = vi.fn(async () => ({ items: [credit] }))
  const getVendorCredit = vi.fn(async () => credit)
  const createVendorCredit = vi.fn(async () => credit)
  const updateVendorCredit = vi.fn(async () => credit)
  const runVendorCreditAction = vi.fn(async (_slug: string, _id: number, action: string) => ({
    ...credit,
    status: action === 'post' ? 'posted' : 'void',
  }))
  const deleteVendorCredit = vi.fn(async () => undefined)
  const api = {
    listPurchaseOrders,
    getPurchaseOrder,
    createPurchaseOrder,
    updatePurchaseOrder,
    receivePurchaseOrder,
    runPurchaseOrderAction,
    deletePurchaseOrder,
    listVendorCredits,
    getVendorCredit,
    createVendorCredit,
    updateVendorCredit,
    runVendorCreditAction,
    deleteVendorCredit,
  } as unknown as DocumentsApi
  return {
    api,
    listPurchaseOrders,
    receivePurchaseOrder,
    listVendorCredits,
    runVendorCreditAction,
    contacts: {
      listContacts: vi.fn(async () => ({ items: [vendor(4, 'Acme Supply')], next_after: null })),
    },
    accounts: {
      listAllAccounts: vi.fn(async () => [account(5, '5000', 'Supplies')]),
    },
    references: {
      get: vi.fn(async () => ({ kind: 'tax-codes', items: [] })),
    } as unknown as Pick<ReferenceListsApi, 'get'>,
  }
}

async function mountPurchase(fake: ReturnType<typeof makeFake>, path: string) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/:company/purchase-orders', name: 'purchase-orders', component: PurchaseOrdersView },
      { path: '/:company/purchase-orders/create', name: 'purchase-orders-create', component: PurchaseOrdersView },
      { path: '/:company/purchase-orders/:id', name: 'purchase-orders-show', component: PurchaseOrdersView },
      { path: '/:company/purchase-orders/:id/edit', name: 'purchase-orders-edit', component: PurchaseOrdersView },
      { path: '/:company/purchases/bills', name: 'purchases-bills', component: { template: '<div />' } },
    ],
  })
  await router.push(path)
  await router.isReady()
  const wrapper = mount(PurchaseOrdersView, {
    props: {
      api: fake.api,
      contacts: fake.contacts,
      accounts: fake.accounts,
      references: fake.references,
    },
    global: {
      plugins: [router, createI18n({ legacy: false, locale: 'en', messages: { en } })],
    },
  })
  await flushPromises()
  await flushPromises()
  return { wrapper, router }
}

async function mountCredit(fake: ReturnType<typeof makeFake>, path: string) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/:company/vendor-credits', name: 'vendor-credits', component: VendorCreditsView },
      { path: '/:company/vendor-credits/create', name: 'vendor-credits-create', component: VendorCreditsView },
      { path: '/:company/vendor-credits/:id', name: 'vendor-credits-show', component: VendorCreditsView },
      { path: '/:company/vendor-credits/:id/edit', name: 'vendor-credits-edit', component: VendorCreditsView },
    ],
  })
  await router.push(path)
  await router.isReady()
  const wrapper = mount(VendorCreditsView, {
    props: {
      api: fake.api,
      contacts: fake.contacts,
      accounts: fake.accounts,
      references: fake.references,
    },
    global: {
      plugins: [router, createI18n({ legacy: false, locale: 'en', messages: { en } })],
    },
  })
  await flushPromises()
  await flushPromises()
  return { wrapper, router }
}

describe('PurchaseOrdersView', () => {
  it('lists purchase orders with their status and total', async () => {
    const fake = makeFake()
    const { wrapper } = await mountPurchase(fake, '/acme/purchase-orders')
    expect(fake.listPurchaseOrders).toHaveBeenCalledWith('acme', undefined, {
      q: undefined,
      page: 1,
      per_page: 25,
    })
    const row = wrapper.get('[data-testid="purchase-order-row"]').text()
    expect(row).toContain('PO-000007')
    expect(row).toContain('Acme Supply')
    expect(row).toContain('partial')
    expect(row).toContain('1,000.00')
  })

  it('shows the received, billed, and backordered quantities and creates a draft bill', async () => {
    const fake = makeFake()
    const { wrapper, router } = await mountPurchase(fake, '/acme/purchase-orders/7')
    expect(wrapper.get('[data-testid="purchase-order-detail"]').text()).toContain('4.0000')
    await wrapper.get('[data-testid="receive-purchase-order"]').trigger('click')
    await wrapper.get('[data-testid="confirm-receive"]').trigger('click')
    await flushPromises()
    expect(fake.receivePurchaseOrder).toHaveBeenCalledWith('acme', 7, [{ line_id: 11, quantity: '6' }])
    expect(router.currentRoute.value.name).toBe('purchases-bills')
  })
})

describe('VendorCreditsView', () => {
  it('lists vendor credits and posts a draft', async () => {
    const fake = makeFake()
    const { wrapper } = await mountCredit(fake, '/acme/vendor-credits')
    const row = wrapper.get('[data-testid="vendor-credit-row"]').text()
    expect(row).toContain('VC-000009')
    expect(row).toContain('100.00')

    const show = await mountCredit(fake, '/acme/vendor-credits/9')
    await show.wrapper.get('[data-testid="post-vendor-credit"]').trigger('click')
    await flushPromises()
    expect(fake.runVendorCreditAction).toHaveBeenCalledWith('acme', 9, 'post')
    expect(show.wrapper.get('[data-testid="vendor-credit-status"]').text()).toContain('Posted')
  })
})
