// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import { type AccountSummary } from '@/accounting/api'
import { BankingApiError, type BankingApi, type DepositDetail, type DepositWritePayload, type LeaseCredentials } from '@/banking/api'
import type { ContactRecord } from '@/contacts/api'
import type { EditLocksApi } from '@/editlock/api'
import { en } from '@/i18n/en'
import DepositsView from './DepositsView.vue'

afterEach(() => {
  vi.clearAllMocks()
  vi.restoreAllMocks()
})

function account(id: number, code: string, name: string, type = 'asset', subtype = 'bank'): AccountSummary {
  return {
    id,
    parent_id: 0,
    code,
    name,
    type,
    subtype,
    normal_balance: type === 'asset' || type === 'expense' ? 'debit' : 'credit',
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

function deposit(overrides: Partial<DepositDetail> = {}): DepositDetail {
  return {
    id: 3,
    record_id: 'rec_deposit_3',
    deposit_no: 'DEP-000003',
    deposit_date: '2026-05-05',
    bank_account_id: 1,
    bank_account_name: '1000 - Chequing',
    amount_cents: 12500,
    status: 'draft',
    memo: 'May bank run',
    updated: '2026-05-05 00:00:00.000Z',
    lines: [
      {
        id: 31,
        sales_receipt_id: 21,
        sales_receipt_no: 'SR-000021',
        description: 'Sales receipt SR-000021',
        amount_cents: 12500,
      },
    ],
    ...overrides,
  }
}

function fakeLocks(): EditLocksApi {
  return {
    acquire: vi.fn(async () => ({ acquired: true, token: 'tok', version: '9', noun: 'deposit' })),
    heartbeat: vi.fn(async () => ({ status: 'held', version: '9' })),
    release: vi.fn(async () => undefined),
  }
}

function makeFake(detail = deposit()) {
  const listDeposits = vi.fn(async () => ({
    items: [
      { ...detail, id: 3, status: 'draft' },
      { ...detail, id: 4, record_id: 'rec_deposit_4', deposit_no: 'DEP-000004', status: 'posted', amount_cents: 9000 },
    ],
  }))
  const getDeposit = vi.fn(async (_slug: string, id: number) => ({ ...detail, id }))
  const createDeposit = vi.fn(async (_slug: string, payload: DepositWritePayload) => ({
    ...detail,
    id: 99,
    deposit_no: payload.deposit_no ?? 'DEP-000099',
    amount_cents: 12500,
  }))
  const updateDeposit = vi.fn(async (_slug: string, id: number, _payload: DepositWritePayload, _lease?: LeaseCredentials) => ({
    ...detail,
    id,
  }))
  const runDepositAction = vi.fn(async (_slug: string, id: number, action: string) => ({
    ...detail,
    id,
    status: action === 'post' ? 'posted' : 'voided',
  }))
  const listDepositReceipts = vi.fn(async () => ({
    today: '2026-05-04',
    company_currency_code: 'USD',
    items: [
      {
        id: 21,
        source: 'sales',
        receipt_no: 'SR-000021',
        reference: '',
        included: false,
        receipt_date: '2026-05-04',
        contact_name: 'Acme Corp',
        payment_method: 'Cash',
        amount_cents: 12500,
      },
      {
        id: 22,
        source: 'customer',
        receipt_no: 'REC-000022',
        receipt_date: '2026-05-04',
        contact_name: 'Acme Corp',
        payment_method: 'Check',
        amount_cents: 50000,
        reference: 'CHK-6',
        included: false,
      },
      {
        id: 23,
        source: 'customer',
        receipt_no: 'REC-000023',
        receipt_date: '2026-05-04',
        contact_name: 'Acme Corp',
        payment_method: 'Visa',
        amount_cents: -500,
        reference: 'REFUND-1',
        included: false,
      },
    ],
  }))
  const api = {
    listDeposits,
    getDeposit,
    createDeposit,
    updateDeposit,
    deleteDeposit: vi.fn(async () => undefined),
    runDepositAction,
    listDepositReceipts,
    listCheques: vi.fn(),
    getCheque: vi.fn(),
    createCheque: vi.fn(),
    updateCheque: vi.fn(),
    deleteCheque: vi.fn(),
    runChequeAction: vi.fn(),
  } as unknown as BankingApi
  const accounts = {
    listAllAccounts: vi.fn(async () => [
      account(1, '1000', 'Chequing', 'asset', 'bank'),
      account(4, '1200', 'Undeposited Funds', 'asset', 'undeposited_funds'),
      account(7, '6000', 'Utilities', 'expense', 'expense'),
    ]),
  }
  const contacts = {
    listContacts: vi.fn(async () => ({ items: [contact(4, 'Acme Corp')], next_after: null })),
  }
  const lists = {
    get: vi.fn(async (_slug: string, kind: string) => ({ kind: kind as never, items: [] })),
  }
  return { api, accounts, contacts, lists, listDeposits, getDeposit, createDeposit, updateDeposit, runDepositAction, listDepositReceipts }
}

async function mountView(fake: ReturnType<typeof makeFake>, path = '/acme/deposits', locks?: EditLocksApi) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/:company/deposits', name: 'deposits', component: DepositsView },
      { path: '/:company/deposits/create', name: 'deposits-create', component: DepositsView },
      { path: '/:company/deposits/:id', name: 'deposits-show', component: DepositsView },
      { path: '/:company/deposits/:id/edit', name: 'deposits-edit', component: DepositsView },
      { path: '/:company/banking', name: 'banking', component: { template: '<div />' } },
      { path: '/:company/dashboard', name: 'staff-home', component: { template: '<div />' } },
    ],
  })
  await router.push(path)
  await router.isReady()
  const i18n = createI18n({ legacy: false, locale: 'en', messages: { en } })
  const wrapper = mount(DepositsView, {
    props: {
      api: fake.api,
      accounts: fake.accounts,
      contacts: fake.contacts as never,
      lists: fake.lists as never,
      ...(locks ? { locks } : {}),
    },
    global: { plugins: [router, i18n] },
  })
  await flushPromises()
  await flushPromises()
  await flushPromises()
  return { wrapper, router }
}

describe('DepositsView', () => {
  it('lists deposits with bank, amount, and status', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake)

    const table = wrapper.get('[data-testid="deposit-table"]').text()
    expect(table).toContain('DEP-000003')
    expect(table).toContain('1000 - Chequing')
    expect(table).toContain('125.00')
    expect(wrapper.get('[data-testid="deposit-status-3"]').text()).toBe('Draft')
    expect(wrapper.get('[data-testid="deposit-status-4"]').text()).toBe('Posted')
  })

  it('creates a deposit from selected undeposited receipts', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake, '/acme/deposits/create')

    await wrapper.get('[data-testid="deposit-receipt-21"] input[type="checkbox"]').setValue(true)
    await flushPromises()
    expect(wrapper.get('[data-testid="deposit-total"]').text()).toBe('125.00')

    await wrapper.get('[data-testid="deposit-form"]').trigger('submit')
    await flushPromises()
    await flushPromises()

    expect(fake.createDeposit).toHaveBeenCalledWith('acme', {
      bank_account_id: 1,
      deposit_date: '2026-05-04',
      memo: '',
      lines: [{ sales_receipt_id: 21 }],
    })
  })

  it('sends a selected customer receipt through the deposit form', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake, '/acme/deposits/create')
    const row = wrapper.get('[data-testid="deposit-receipt-22"]')
    expect(row.text()).toContain('CHK-6')
    await row.get('input').setValue(true)
    await wrapper.get('[data-testid="deposit-form"]').trigger('submit')
    await flushPromises()
    expect(fake.createDeposit).toHaveBeenCalledWith('acme', expect.objectContaining({ lines: [{ customer_receipt_id: 22 }] }))
  })

  it('allows a refund receipt to make the deposit total negative like Laravel', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake, '/acme/deposits/create')
    const row = wrapper.get('[data-testid="deposit-receipt-23"]')
    expect(row.text()).toContain('REFUND-1')
    await row.get('input').setValue(true)
    await wrapper.get('[data-testid="deposit-form"]').trigger('submit')
    await flushPromises()
    expect(fake.createDeposit).toHaveBeenCalledWith('acme', expect.objectContaining({
      deposit_date: '2026-05-04',
      lines: [{ customer_receipt_id: 23 }],
    }))
  })

  it('duplicates only manual lines, with a fresh date and number', async () => {
    const fake = makeFake(deposit({
      status: 'posted',
      lines: [
        { id: 31, customer_receipt_id: 22, description: 'Receipt', amount_cents: 50000 },
        { id: 32, account_id: 7, description: 'Other income', amount_cents: 500 },
      ],
    }))
    const { wrapper, router } = await mountView(fake, '/acme/deposits/3')
    const duplicate = wrapper.get('[data-testid="deposit-duplicate"]')
    await router.push(duplicate.attributes('href')!)
    await flushPromises()
    expect((wrapper.get('[data-testid="deposit-number"]').element as HTMLInputElement).value).toBe('')
    await wrapper.get('[data-testid="deposit-form"]').trigger('submit')
    await flushPromises()
    expect(fake.createDeposit).toHaveBeenCalledWith('acme', {
      bank_account_id: 1,
      deposit_date: '2026-05-04',
      memo: 'May bank run',
      lines: [{ account_id: 7, description: 'Other income', amount_cents: 500 }],
    })
  })

  it('edits with a lease and sends the lease headers', async () => {
    const fake = makeFake(deposit({
      lines: [
        {
          id: 31,
          sales_receipt_id: 21,
          sales_receipt_no: 'SR-000021',
          description: 'Sales receipt SR-000021',
          amount_cents: 12500,
        },
        {
          id: 32,
          account_id: 7,
          description: 'Bank fee',
          amount_cents: -500,
        },
      ],
      amount_cents: 12000,
    }))
    const locks = fakeLocks()
    const { wrapper } = await mountView(fake, '/acme/deposits/3/edit', locks)
    await flushPromises()

    expect(locks.acquire).toHaveBeenCalledWith('acme', 'deposits', 'rec_deposit_3', false)
    await wrapper.get('[data-testid="deposit-form"]').trigger('submit')
    await flushPromises()
    await flushPromises()

    expect(fake.updateDeposit).toHaveBeenCalledTimes(1)
    const [, id, payload, lease] = fake.updateDeposit.mock.calls[0]
    expect(id).toBe(3)
    expect(payload.lines).toEqual([
      { sales_receipt_id: 21 },
      { account_id: 7, description: 'Bank fee', amount_cents: -500 },
    ])
    expect(lease).toEqual({ token: 'tok', version: '9' })
  })

  it('voids a posted deposit from the show page under a lease', async () => {
    const fake = makeFake(deposit({ status: 'posted', amount_cents: 12500 }))
    const locks = fakeLocks()
    vi.stubGlobal('confirm', vi.fn(() => true))
    const { wrapper } = await mountView(fake, '/acme/deposits/3', locks)
    await flushPromises()

    await wrapper.get('[data-testid="deposit-void"]').trigger('click')
    await flushPromises()
    await flushPromises()

    expect(fake.runDepositAction).toHaveBeenCalledWith('acme', 3, 'void', { token: 'tok', version: '9' })
    expect(wrapper.get('[data-testid="deposit-show-status"]').text()).toBe('Voided')
  })

  it('shows server validation errors on a rejected save', async () => {
    const fake = makeFake()
    fake.updateDeposit.mockRejectedValueOnce(
      new BankingApiError(422, 'The deposit no has already been taken.', {
        message: 'The given data was invalid.',
        errors: { deposit_no: ['The deposit no has already been taken.'] },
      }),
    )
    const locks = fakeLocks()
    const { wrapper } = await mountView(fake, '/acme/deposits/3/edit', locks)
    await flushPromises()

    await wrapper.get('[data-testid="deposit-form"]').trigger('submit')
    await flushPromises()
    await flushPromises()

    expect(wrapper.get('[role="alert"]').text()).toContain('The deposit no has already been taken.')
  })
})
