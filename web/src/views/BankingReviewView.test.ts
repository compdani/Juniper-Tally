// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import type { AccountSummary } from '@/accounting/api'
import { en } from '@/i18n/en'
import type { BankingReviewApi, BankStatementReviewLine } from '@/banking/reviewApi'
import type { BankRulesApi } from '@/banking/bankRulesApi'
import type { BankStatementImportApi } from '@/banking/statementImportApi'
import BankingReviewView from './BankingReviewView.vue'

afterEach(() => {
  vi.clearAllMocks()
})

function account(id: number, code: string, name: string, type = 'asset', subtype = 'bank'): AccountSummary {
  return {
    id,
    parent_id: 0,
    code,
    name,
    type,
    subtype,
    normal_balance: 'debit',
    description: '',
    active: true,
    system: false,
    balance_cents: 0,
    updated: '2026-01-01 00:00:00.000Z',
  }
}

function line(overrides: Partial<BankStatementReviewLine> = {}): BankStatementReviewLine {
  return {
    id: 51,
    bank_statement_import_id: 3,
    account_id: 1,
    line_order: 1,
    txn_date: '2026-05-05',
    amount_cents: -2500,
    description: 'Hydro bill',
    fingerprint: 'f-51',
    match_status: 'unmatched',
    balance_cents: null,
    match_confidence: null,
    matched_journal_line_id: null,
    created_journal_entry_id: null,
    import_status: 'committed',
    account_name: 'Chequing',
    account_code: '1000',
    ...overrides,
  }
}

function makeFake() {
  let lines = [line()]
  const list = vi.fn(async () => lines)
  const setExcluded = vi.fn(async (_slug: string, id: number, excluded: boolean) => {
    lines = lines.map((row) => (row.id === id ? { ...row, match_status: excluded ? 'ignored' : 'unmatched' } : row))
  })
  const transferPairs = vi.fn(async () => [
    {
      out_id: 61,
      in_id: 62,
      out_account_id: 1,
      in_account_id: 2,
      out_account_name: '1000 — Chequing',
      in_account_name: '1010 — Savings',
      amount_cents: 5000,
      txn_date: '2026-05-06',
      days_apart: 0,
    },
  ])
  const recordTransfer = vi.fn(async () => undefined)
  const api = { list, setExcluded, transferPairs, recordTransfer } as unknown as BankingReviewApi
  const rules = {
    listOptions: vi.fn(async () => ({
      accounts: [
        { id: 10, code: '5000', name: 'Utilities', type: 'expense', subtype: 'expense', active: true },
      ],
      contacts: [{ id: 4, display_name: 'City Power', is_vendor: true, active: true }],
    })),
    createFromStatementLine: vi.fn(async () => ({ id: 1 })),
  } as unknown as BankRulesApi
  const recordLine = vi.fn(async () => ({}))
  const statement = { recordLine } as unknown as BankStatementImportApi
  const accounts = {
    listAllAccounts: vi.fn(async () => [
      account(1, '1000', 'Chequing'),
      account(2, '1010', 'Savings'),
    ]),
  }
  return { api, rules, statement, accounts, list, setExcluded, recordLine, transferPairs, recordTransfer }
}

async function mountView(fake: ReturnType<typeof makeFake>) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/:company/banking/review', name: 'banking-review', component: BankingReviewView }],
  })
  await router.push('/acme/banking/review')
  await router.isReady()
  const i18n = createI18n({ legacy: false, locale: 'en', messages: { en } })
  const wrapper = mount(BankingReviewView, {
    props: { api: fake.api, rules: fake.rules, statement: fake.statement, accounts: fake.accounts },
    global: { plugins: [router, i18n] },
  })
  await flushPromises()
  await flushPromises()
  return wrapper
}

describe('BankingReviewView', () => {
  it('lists reviewable lines and records the chosen category', async () => {
    const fake = makeFake()
    const wrapper = await mountView(fake)
    expect(wrapper.get('[data-testid="review-table"]').text()).toContain('Hydro bill')
    await wrapper.get('[data-testid="review-category-51"]').setValue('10')
    await wrapper.get('[data-testid="add-line-51"]').trigger('click')
    await flushPromises()
    expect(fake.recordLine).toHaveBeenCalledWith('acme', 51, { account_id: 10 })
  })

  it('excludes a line and restores it from the excluded view', async () => {
    const fake = makeFake()
    const wrapper = await mountView(fake)
    const buttons = wrapper.findAll('button').filter((button) => button.text() === 'Exclude')
    await buttons[0].trigger('click')
    await flushPromises()
    expect(fake.setExcluded).toHaveBeenCalledWith('acme', 51, true)
    expect(fake.list).toHaveBeenLastCalledWith('acme', { showExcluded: false })
  })

  it('records a suggested inter-account transfer', async () => {
    const fake = makeFake()
    const wrapper = await mountView(fake)
    await wrapper.get('[data-testid="record-transfer-61"]').trigger('click')
    await flushPromises()
    expect(fake.recordTransfer).toHaveBeenCalledWith('acme', 61, 62)
  })
})
