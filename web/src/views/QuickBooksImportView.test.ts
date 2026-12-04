// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type DOMWrapper } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter, type Router } from 'vue-router'
import { en } from '@/i18n/en'
import {
  QuickBooksApiError,
  type ControlAccountsState,
  type QuickBooksApi,
  type QuickBooksChartResult,
  type QuickBooksJob,
  type QuickBooksReplayResult,
  type QuickBooksRun,
  type QuickBooksSetupPayload,
  type StartRunOptions,
} from '@/quickbooks/api'
import { stepsForMode } from '@/quickbooks/wizard'
import QuickBooksImportView from './QuickBooksImportView.vue'

afterEach(() => {
  vi.clearAllMocks()
})

function clone<T>(value: T): T {
  return JSON.parse(JSON.stringify(value)) as T
}

function makeRun(overrides: Partial<QuickBooksRun> = {}): QuickBooksRun {
  const mode = overrides.mode ?? 'opening_balance'
  return {
    id: 'run-1',
    mode,
    status: 'in_progress',
    conversion_date: '2025-12-31',
    history_start_date: '',
    current_step: 1,
    step_key: 'setup',
    steps: [...stepsForMode(mode)],
    revision: 1,
    open_invoices_use_original_date: true,
    open_bills_use_original_date: true,
    auto_create_accounts: false,
    link_contact_names: true,
    reconstruct_documents: false,
    source_format: 'csv',
    step_results: {},
    is_fresh: true,
    ...overrides,
  }
}

const CHART_PREVIEW: QuickBooksChartResult = {
  is_dry_run: true,
  preview_rows: [
    { row: 1, code: '1000', name: 'Cash', parent: null, action: 'create' },
    { row: 2, code: '1010', name: 'Chequing', parent: 'Cash', action: 'skip (exists)' },
  ],
  errors: [{ row: 3, message: 'Unknown subtype "mystery".' }],
  created_ids: [],
  summary: { rows: 3, created: 0, skipped_existing: 1, would_create: 1, errors: 1 },
}

const CHART_COMMIT: QuickBooksChartResult = {
  ...CHART_PREVIEW,
  is_dry_run: false,
  created_ids: [7],
}

const REPLAY_PREVIEW: QuickBooksReplayResult = {
  is_dry_run: true,
  preview_rows: [
    { trans: 'T1', date: '2024-01-02', type: 'Journal', num: '1', name: 'Ada', lines: 2, debit: '100.00', status: 'ok' },
  ],
  errors: [],
  created_ids: [],
  summary: {
    transactions: 1,
    committed: 0,
    skipped_duplicate: 0,
    skipped_zero: 0,
    lines: 2,
    unbalanced: 0,
    rounding_adjusted: 0,
    would_create_accounts: 0,
    ar_balance_cents: 0,
    ap_balance_cents: 0,
    date_min: '2024-01-02',
    date_max: '2024-01-02',
    documents_created: 0,
    unresolved_accounts: 0,
    unresolved_account_names: [],
    unmatched_names: 0,
  },
}

function job(id: string, status: QuickBooksJob['status'], done = 0, total = 0): QuickBooksJob {
  return {
    id,
    run_id: 'run-1',
    kind: 'quickbooks_full_history_replay',
    status,
    fencing_token: 0,
    progress_total: total,
    progress_done: done,
    attempts: status === 'queued' ? 0 : 1,
    max_attempts: 3,
    last_error: '',
    created: '2026-01-01T00:00:00Z',
    updated: '2026-01-01T00:00:00Z',
  }
}

function account(id: number, code: string, name: string, subtype: string) {
  return {
    id,
    parent_id: 0,
    code,
    name,
    type: 'asset',
    subtype,
    normal_balance: 'debit',
    description: '',
    active: true,
    system: false,
    balance_cents: 0,
    updated: '2026-01-01 00:00:00.000Z',
  }
}

const ROLE_KEYS = [
  'accounts_receivable',
  'accounts_payable',
  'undeposited_funds',
  'tax_payable',
  'employee_reimbursements',
  'inventory',
  'cogs',
  'retained_earnings',
  'opening_balance_equity',
]

function controlState(): ControlAccountsState {
  const receivable = account(1, '1100', 'Accounts Receivable', 'accounts_receivable')
  const trade = account(2, '1110', 'Trade Receivables', 'accounts_receivable')
  const payable = account(3, '2000', 'Accounts Payable', 'accounts_payable')
  return {
    roles: ROLE_KEYS.map((key) => ({
      key,
      label: key.replace(/_/g, ' '),
      description: `${key} role`,
      subtype: 'x',
      match_strategy: 'is_system',
    })),
    mapping: Object.fromEntries(ROLE_KEYS.map((key) => [key, receivable])),
    candidates: [receivable, trade, payable],
  }
}

interface FakeOptions {
  run?: Partial<QuickBooksRun>
  chart?: QuickBooksChartResult
  replay?: QuickBooksReplayResult
  control?: ControlAccountsState
  replayJobs?: QuickBooksJob[]
}

function makeFakeApi(options: FakeOptions = {}) {
  let state = makeRun(options.run)
  const chart = options.chart ?? CHART_PREVIEW
  const replay = options.replay ?? REPLAY_PREVIEW
  const control = options.control ?? controlState()
  const replayJobs = [...(options.replayJobs ?? [])]
  let replayJobIndex = 0
  function nextReplayJob(): QuickBooksJob {
    const index = Math.min(replayJobIndex, replayJobs.length - 1)
    const next = replayJobs[index]
    replayJobIndex++
    return clone(next ?? job('job-1', 'completed'))
  }

  function commit(step: string): QuickBooksRun {
    state = {
      ...state,
      step_results: {
        ...state.step_results,
        [step]: { committed_at: '2026-01-01T00:00:00Z' },
      },
    }
    return state
  }

  function applySetup(payload: QuickBooksSetupPayload): QuickBooksRun {
    const next: QuickBooksRun = { ...state }
    if (payload.mode && payload.mode !== state.mode) {
      next.mode = payload.mode
      next.steps = [...stepsForMode(payload.mode)]
      next.current_step = 1
      next.step_results = {}
    }
    if (payload.conversion_date !== undefined) next.conversion_date = payload.conversion_date
    if (payload.history_start_date !== undefined) next.history_start_date = payload.history_start_date
    if (payload.open_invoices_use_original_date !== undefined) {
      next.open_invoices_use_original_date = payload.open_invoices_use_original_date
    }
    if (payload.open_bills_use_original_date !== undefined) {
      next.open_bills_use_original_date = payload.open_bills_use_original_date
    }
    if (payload.auto_create_accounts !== undefined) next.auto_create_accounts = payload.auto_create_accounts
    if (payload.link_contact_names !== undefined) next.link_contact_names = payload.link_contact_names
    if (payload.reconstruct_documents !== undefined) {
      next.reconstruct_documents = payload.reconstruct_documents
    }
    if (payload.source_format !== undefined) next.source_format = payload.source_format
    state = next
    return state
  }

  const api: QuickBooksApi = {
    startOrResumeRun: vi.fn(async (_slug: string, opts?: StartRunOptions) => {
      if (opts?.mode && state.is_fresh && opts.mode !== state.mode) {
        state = {
          ...state,
          mode: opts.mode,
          steps: [...stepsForMode(opts.mode)],
          current_step: 1,
        }
      }
      return clone(state)
    }),

    updateSetup: vi.fn(async (_slug: string, payload: QuickBooksSetupPayload) => clone(applySetup(payload))),

    jumpToStep: vi.fn(async (_slug: string, step: number) => {
      state = { ...state, current_step: Math.min(Math.max(step, 1), state.steps.length) }
      return clone(state)
    }),

    skipStep: vi.fn(async (_slug: string, step: string) => {
      const results = {
        ...state.step_results,
        [step]: { skipped: true, skipped_at: '2026-01-01T00:00:00Z' },
      }
      const index = state.steps.indexOf(step)
      state = {
        ...state,
        step_results: results,
        current_step: Math.min(index + 2, state.steps.length),
      }
      return clone(state)
    }),

    finalizeRun: vi.fn(async (_slug: string) => {
      state = { ...state, status: 'completed' }
      return clone(state)
    }),

    abandonRun: vi.fn(async () => ({ run: clone(state), removed_journal_entries: 0 })),

    rollbackFullHistory: vi.fn(async () => ({ removed_journal_entries: 4 })),

    templateUrl: (slug: string, step: string) =>
      `/api/lineledger/companies/${slug}/import-from-quickbooks/templates/${step}`,

    downloadTemplate: vi.fn(async (_slug: string, step: string) => ({
      blob: new Blob(['code,name,subtype\n'], { type: 'text/csv' }),
      filename: `qb-import-${step}-template.csv`,
    })),

    uploadChart: vi.fn(async (_slug: string, mode: 'preview' | 'commit') => {
      if (mode === 'commit') {
        commit('chart_of_accounts')
        return clone(CHART_COMMIT)
      }
      return clone(chart)
    }),

    getControlAccounts: vi.fn(async () => clone(control)),

    saveControlAccounts: vi.fn(async () => clone(control)),

    uploadGeneralLedger: vi.fn(async (_slug: string, mode: 'preview' | 'commit') => {
      if (mode === 'commit') {
        commit('general_ledger')
        return clone({ ...replay, is_dry_run: false })
      }
      return clone(replay)
    }),

    startGeneralLedgerReplay: vi.fn(async () => {
      commit('general_ledger')
      return nextReplayJob()
    }),

    getReplayJob: vi.fn(async () => nextReplayJob()),

    cancelReplayJob: vi.fn(async () => clone(job('job-1', 'canceled'))),

    uploadTrialBalance: vi.fn(async () => ({
      is_dry_run: true,
      preview_rows: [{ row: 1, code: '1000', name: 'Cash', debit: '10.00', credit: '0.00' }],
      errors: [],
      created_ids: [],
      summary: { rows: 1, accepted: 1, total_debit_cents: 1000, total_credit_cents: 0, plug_cents: 1000 },
    })),

    uploadSubledgerStep: vi.fn(async () => ({
      is_dry_run: true,
      preview_rows: [{ row: 1, name: 'Example' }],
      errors: [],
      created_ids: [],
      summary: { rows: 1, accepted: 1 },
    })),
  }

  return { api, getRun: () => state }
}

async function mountView(api: QuickBooksApi, path = '/acme/import-from-quickbooks') {
  const router: Router = createRouter({
    history: createMemoryHistory(),
    routes: [
      {
        path: '/:company/import-from-quickbooks',
        name: 'quickbooks-import',
        component: QuickBooksImportView,
      },
      { path: '/:company/dashboard', name: 'staff-home', component: { template: '<div />' } },
    ],
  })
  await router.push(path)
  await router.isReady()

  const i18n = createI18n({ legacy: false, locale: 'en', messages: { en } })
  const wrapper = mount(QuickBooksImportView, {
    props: { api },
    global: { plugins: [router, i18n] },
  })
  await flushPromises()
  await flushPromises()
  return { wrapper, router }
}

function navButtons(wrapper: Awaited<ReturnType<typeof mountView>>['wrapper']) {
  return wrapper.findAll('[data-testid="step-nav"] button')
}

async function selectFiles(
  input: Omit<DOMWrapper<HTMLInputElement>, 'exists'>,
  files: File[],
): Promise<void> {
  Object.defineProperty(input.element, 'files', { configurable: true, value: files })
  await input.trigger('change')
}

describe('QuickBooksImportView', () => {
  it('starts in opening balances and resumes from the persisted current step', async () => {
    const first = makeFakeApi()
    const started = await mountView(first.api)

    expect(first.api.startOrResumeRun).toHaveBeenCalledWith('acme', { mode: 'opening_balance' })
    expect(navButtons(started.wrapper)).toHaveLength(12)
    expect(started.wrapper.get('h2').text()).toBe('Setup')

    const resumedApi = makeFakeApi({ run: { current_step: 4, step_key: 'customers' } }).api
    const resumed = await mountView(resumedApi)

    expect(resumed.wrapper.get('h2').text()).toBe('Customers')
    expect(resumed.wrapper.text()).toContain('Resumed at Customers.')
  })

  it('honours the full_history query parameter on first load', async () => {
    const fake = makeFakeApi()
    const { wrapper } = await mountView(fake.api, '/acme/import-from-quickbooks?mode=full_history')

    expect(fake.api.startOrResumeRun).toHaveBeenCalledWith('acme', { mode: 'full_history' })
    expect(navButtons(wrapper)).toHaveLength(9)
  })

  it('switches modes while fresh and disables the selector after a commit', async () => {
    const fresh = makeFakeApi()
    const { wrapper } = await mountView(fresh.api)

    await wrapper.get('input[value="full_history"]').setValue()
    await flushPromises()

    expect(fresh.api.updateSetup).toHaveBeenCalledWith('acme', { mode: 'full_history' })
    expect(navButtons(wrapper)).toHaveLength(9)
    expect(wrapper.find('#history-start-date').exists()).toBe(true)

    const lockedApi = makeFakeApi({
      run: {
        current_step: 1,
        is_fresh: false,
        step_results: { customers: { committed_at: '2026-01-01T00:00:00Z' } },
      },
    }).api
    const locked = await mountView(lockedApi)

    const radio = locked.wrapper.get('input[value="full_history"]').element as HTMLInputElement
    expect(radio.disabled).toBe(true)
    expect(locked.wrapper.text()).toContain('the import mode can no longer change')
  })

  it('shows opening balance defaults and saves them before continuing', async () => {
    const fake = makeFakeApi()
    const { wrapper } = await mountView(fake.api)

    expect((wrapper.get('#conversion-date').element as HTMLInputElement).value).toBe('2025-12-31')
    const checkboxes = wrapper.findAll('input[type="checkbox"]')
    expect((checkboxes[0].element as HTMLInputElement).checked).toBe(true)
    expect((checkboxes[1].element as HTMLInputElement).checked).toBe(true)

    await wrapper.get('#conversion-date').setValue('2025-06-30')
    await checkboxes[1].setValue(false)
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(fake.api.updateSetup).toHaveBeenCalledWith('acme', {
      mode: 'opening_balance',
      conversion_date: '2025-06-30',
      open_invoices_use_original_date: true,
      open_bills_use_original_date: false,
    })
    expect(fake.api.jumpToStep).toHaveBeenCalledWith('acme', 2)
    expect(wrapper.get('h2').text()).toBe('Chart of accounts')
  })

  it('shows full history defaults from the run and saves the full option set', async () => {
    const fake = makeFakeApi()
    const { wrapper } = await mountView(fake.api)

    await wrapper.get('input[value="full_history"]').setValue()
    await flushPromises()

    expect((wrapper.get('#history-start-date').element as HTMLInputElement).value).toBe('2025-12-31')
    expect((wrapper.get('#source-format').element as HTMLSelectElement).value).toBe('csv')
    const checkboxes = wrapper.findAll('input[type="checkbox"]')
    expect((checkboxes[0].element as HTMLInputElement).checked).toBe(false)
    expect((checkboxes[1].element as HTMLInputElement).checked).toBe(true)
    expect((checkboxes[2].element as HTMLInputElement).checked).toBe(false)

    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(fake.api.updateSetup).toHaveBeenLastCalledWith('acme', {
      mode: 'full_history',
      history_start_date: '2025-12-31',
      source_format: 'csv',
      auto_create_accounts: false,
      link_contact_names: true,
      reconstruct_documents: false,
    })
    expect(fake.api.jumpToStep).toHaveBeenCalledWith('acme', 2)
  })

  it('skips optional steps and returns to an earlier committed step without losing results', async () => {
    const fake = makeFakeApi({
      run: {
        current_step: 6,
        step_results: { customers: { committed_at: '2026-01-01T00:00:00Z' } },
      },
    })
    const { wrapper } = await mountView(fake.api)

    expect(wrapper.get('h2').text()).toBe('Items')
    await wrapper.get('[data-testid="skip-step"]').trigger('click')
    await flushPromises()

    expect(fake.api.skipStep).toHaveBeenCalledWith('acme', 'items')
    expect(wrapper.get('h2').text()).toBe('Open invoices')
    const itemsNav = navButtons(wrapper)[5]
    expect(itemsNav.text()).toContain('Skipped')

    await navButtons(wrapper)[1].trigger('click')
    await flushPromises()

    expect(fake.api.jumpToStep).toHaveBeenCalledWith('acme', 2)
    expect(wrapper.get('h2').text()).toBe('Chart of accounts')
    const customersNav = navButtons(wrapper)[3]
    expect(customersNav.text()).toContain('Done')
    expect(fake.getRun().step_results.customers?.committed_at).toBe('2026-01-01T00:00:00Z')
  })

  it('can skip the optional chart import and keep the seeded accounts', async () => {
    const fake = makeFakeApi({ run: { current_step: 2 } })
    const { wrapper } = await mountView(fake.api)
    await wrapper.get('[data-testid="skip-step"]').trigger('click')
    await flushPromises()
    expect(fake.api.skipStep).toHaveBeenCalledWith('acme', 'chart_of_accounts')
    expect(wrapper.get('h2').text()).toBe('Confirm control accounts')
  })

  it('previews and commits the chart, showing summary rows and diagnostics', async () => {
    const fake = makeFakeApi({ run: { current_step: 2 } })
    const { wrapper } = await mountView(fake.api)

    const file = new File(['code,name'], 'chart.csv', { type: 'text/csv' })
    await selectFiles(wrapper.get<HTMLInputElement>('#upload-file'), [file])
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(fake.api.uploadChart).toHaveBeenCalledWith('acme', 'preview', file)
    const panel = wrapper.get('[data-testid="preview-panel"]')
    expect(panel.text()).toContain('Would create')
    expect(panel.text()).toContain('Row 3:')
    expect(panel.text()).toContain('Unknown subtype "mystery".')
    expect(wrapper.get('[data-testid="preview-table"]').text()).toContain('Cash')
    expect(wrapper.get('[data-testid="preview-table"]').text()).toContain('1000')

    await wrapper.get('[data-testid="commit"]').trigger('click')
    await flushPromises()

    expect(fake.api.uploadChart).toHaveBeenLastCalledWith('acme', 'commit', file)
    expect(navButtons(wrapper)[1].text()).toContain('Done')
  })

  it('shows upload errors inline', async () => {
    const fake = makeFakeApi({ run: { current_step: 2 } })
    const { wrapper } = await mountView(fake.api)
    vi.mocked(fake.api.uploadChart).mockRejectedValueOnce(
      new QuickBooksApiError(400, 'The chart import contains invalid values.'),
    )

    await selectFiles(wrapper.get<HTMLInputElement>('#upload-file'), [new File(['x'], 'chart.csv')])
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(wrapper.get('[role="alert"]').text()).toContain('The chart import contains invalid values.')
    expect(wrapper.find('[data-testid="preview-panel"]').exists()).toBe(false)
  })

  it('loads the nine control accounts and saves a remapped role', async () => {
    const fake = makeFakeApi({ run: { current_step: 3 } })
    const { wrapper } = await mountView(fake.api)

    expect(fake.api.getControlAccounts).toHaveBeenCalledWith('acme')
    expect(wrapper.findAll('select[data-role]')).toHaveLength(9)
    expect(
      (wrapper.get('select[data-role="accounts_receivable"]').element as HTMLSelectElement).value,
    ).toBe('1')

    await wrapper.get('select[data-role="accounts_receivable"]').setValue('2')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(fake.api.saveControlAccounts).toHaveBeenCalledWith(
      'acme',
      expect.objectContaining({ accounts_receivable: 2, accounts_payable: 1 }),
    )
    expect(fake.api.jumpToStep).toHaveBeenCalledWith('acme', 4)
    expect(wrapper.text()).toContain('Control accounts saved.')
  })

  it('labels the first-file preview and sends every general ledger file', async () => {
    const fake = makeFakeApi({ run: { mode: 'full_history', current_step: 6 } })
    const { wrapper } = await mountView(fake.api, '/acme/import-from-quickbooks?mode=full_history')

    const first = new File(['a'], 'jan.csv', { type: 'text/csv' })
    const second = new File(['b'], 'feb.csv', { type: 'text/csv' })
    await selectFiles(wrapper.get<HTMLInputElement>('#upload-file'), [first, second])

    expect(wrapper.get('[data-testid="first-file-note"]').text()).toContain(
      'Preview inspects the first selected file. Commit includes all 2 files.',
    )

    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(fake.api.uploadGeneralLedger).toHaveBeenCalledTimes(1)
    const call = vi.mocked(fake.api.uploadGeneralLedger).mock.calls[0]
    expect(call[0]).toBe('acme')
    expect(call[1]).toBe('preview')
    expect(call[2].files.map((file) => file.name)).toEqual(['jan.csv', 'feb.csv'])
    expect(call[2].sourceFormat).toBe('csv')
    expect(call[2].linkContactNames).toBe(true)
    expect(call[2].autoCreateAccounts).toBe(false)
    expect(wrapper.get('[data-testid="preview-first-file-note"]').text()).toContain(
      'Preview shows the first selected file only.',
    )
    expect(wrapper.get('[data-testid="preview-panel"]').text()).toContain('Transactions')
  })

  it('starts, polls and cancels a general-ledger replay job', async () => {
    const completedResult = { ...REPLAY_PREVIEW, is_dry_run: false }
    const fake = makeFakeApi({
      run: { mode: 'full_history', current_step: 6 },
      replayJobs: [
        job('job-9', 'queued', 0, 10),
        job('job-9', 'running', 4, 10),
        { ...job('job-9', 'completed', 10, 10), result: completedResult },
      ],
    })
    const { wrapper } = await mountView(fake.api, '/acme/import-from-quickbooks?mode=full_history')
    await selectFiles(wrapper.get<HTMLInputElement>('#upload-file'), [
      new File(['a'], 'jan.csv', { type: 'text/csv' }),
    ])

    await wrapper.get('[data-testid="commit"]').trigger('click')
    await flushPromises()
    expect(fake.api.startGeneralLedgerReplay).toHaveBeenCalledTimes(1)
    expect(wrapper.get('[data-testid="replay-panel"]').text()).toContain('of 10')

    expect(fake.api.getReplayJob).toHaveBeenCalledWith('acme', 'job-9')
    expect(wrapper.get('[data-testid="replay-panel"]').text()).toContain('4 of 10')
    expect(wrapper.find('[data-testid="replay-cancel"]').exists()).toBe(true)

    await wrapper.get('[data-testid="replay-cancel"]').trigger('click')
    await flushPromises()
    expect(fake.api.cancelReplayJob).toHaveBeenCalledWith('acme', 'job-9')
    expect(wrapper.text()).toContain('Replay canceled')
  })

  it('resumes polling a replay after a page reload', async () => {
    const completedResult = { ...REPLAY_PREVIEW, is_dry_run: false }
    const fake = makeFakeApi({
      run: {
        mode: 'full_history',
        current_step: 6,
        step_results: { general_ledger: { status: 'running', job_id: 'job-7', progress: 3 } },
      },
      replayJobs: [{ ...job('job-7', 'completed', 10, 10), result: completedResult }],
    })
    const { wrapper } = await mountView(fake.api, '/acme/import-from-quickbooks?mode=full_history')

    await new Promise((resolve) => setTimeout(resolve, 10))
    await flushPromises()
    expect(fake.api.getReplayJob).toHaveBeenCalledWith('acme', 'job-7')
    expect(wrapper.text()).toContain('General ledger committed.')
    expect(wrapper.find('[data-testid="replay-panel"]').exists()).toBe(false)
  })

  it('finalizes full history open by default and locks only when asked', async () => {
    const openApi = makeFakeApi({ run: { mode: 'full_history', current_step: 9 } }).api
    const open = await mountView(openApi, '/acme/import-from-quickbooks?mode=full_history')

    expect((open.wrapper.get('[data-testid="lock-history"]').element as HTMLInputElement).checked).toBe(false)
    await open.wrapper.get('[data-testid="finalize"]').trigger('click')
    await flushPromises()
    expect(openApi.finalizeRun).toHaveBeenCalledWith('acme', false)
    expect(open.wrapper.text()).toContain('Import complete.')

    const lockedApi = makeFakeApi({ run: { mode: 'full_history', current_step: 9 } }).api
    const locked = await mountView(lockedApi, '/acme/import-from-quickbooks?mode=full_history')
    await locked.wrapper.get('[data-testid="lock-history"]').setValue(true)
    await locked.wrapper.get('[data-testid="finalize"]').trigger('click')
    await flushPromises()
    expect(lockedApi.finalizeRun).toHaveBeenCalledWith('acme', true)
  })

  it('locks opening balances through the conversion date without asking', async () => {
    const fake = makeFakeApi({ run: { current_step: 12 } })
    const { wrapper } = await mountView(fake.api)

    expect(wrapper.text()).toContain('locks the books through 2025-12-31')
    await wrapper.get('[data-testid="finalize"]').trigger('click')
    await flushPromises()

    expect(fake.api.finalizeRun).toHaveBeenCalledWith('acme', true)
  })

  it('rolls back full history journals after confirmation', async () => {
    const fake = makeFakeApi({ run: { mode: 'full_history', current_step: 9 } })
    const { wrapper } = await mountView(fake.api, '/acme/import-from-quickbooks?mode=full_history')

    await wrapper.get('[data-testid="rollback"]').trigger('click')
    expect(wrapper.find('[data-testid="rollback-confirm"]').exists()).toBe(true)
    await wrapper.get('[data-testid="rollback-confirm"]').trigger('click')
    await flushPromises()

    expect(fake.api.rollbackFullHistory).toHaveBeenCalledWith('acme')
    expect(wrapper.text()).toContain('Removed 4 journal entries.')
  })

  it('closes the abandon confirmation on native dialog cancellation', async () => {
    const fake = makeFakeApi()
    const { wrapper } = await mountView(fake.api)
    const opener = wrapper.get('[data-testid="abandon"]')
    await opener.trigger('click')
    const dialog = wrapper.get<HTMLDialogElement>('dialog[aria-label="Abandon migration"]')
    expect(dialog.element.open).toBe(true)
    expect(dialog.text()).toContain('Already-imported data stays in the company.')
    await dialog.trigger('cancel')
    expect(dialog.element.open).toBe(false)
    expect(wrapper.find('[data-testid="abandon-confirm"]').exists()).toBe(false)
    expect(fake.api.abandonRun).not.toHaveBeenCalled()
  })

  it('keeps the import when abandoning is declined', async () => {
    const fake = makeFakeApi()
    const { wrapper } = await mountView(fake.api)
    await wrapper.get('[data-testid="abandon"]').trigger('click')
    const dialog = wrapper.get<HTMLDialogElement>('dialog[aria-label="Abandon migration"]')
    await dialog.findAll('button').find((node) => node.text() === en.quickbooksAbandonNo)!.trigger('click')
    expect(dialog.element.open).toBe(false)
    expect(fake.api.abandonRun).not.toHaveBeenCalled()
  })

  it('abandons the import and returns to the dashboard', async () => {
    const fake = makeFakeApi()
    const { wrapper, router } = await mountView(fake.api)

    await wrapper.get('[data-testid="abandon"]').trigger('click')
    await wrapper.get('[data-testid="abandon-confirm"]').trigger('click')
    await flushPromises()

    expect(fake.api.abandonRun).toHaveBeenCalledWith('acme')
    expect(router.currentRoute.value.name).toBe('staff-home')
    expect(router.currentRoute.value.path).toBe('/acme/dashboard')
  })

  it('finishes later without abandoning the run', async () => {
    const fake = makeFakeApi()
    const { wrapper, router } = await mountView(fake.api)

    await wrapper.get('[data-testid="finish-later"]').trigger('click')
    await flushPromises()

    expect(fake.api.abandonRun).not.toHaveBeenCalled()
    expect(router.currentRoute.value.name).toBe('staff-home')
    expect(router.currentRoute.value.path).toBe('/acme/dashboard')
  })

  it('downloads the CSV template through the authenticated API client', async () => {
    const fake = makeFakeApi({ run: { current_step: 2 } })
    const { wrapper } = await mountView(fake.api)
    const createObjectURL = vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:template-csv')
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
    const originalCreateElement = document.createElement.bind(document)
    let createdAnchors: HTMLAnchorElement[] = []
    const createElement = vi.spyOn(document, 'createElement').mockImplementation(((tagName: string) => {
      const el = originalCreateElement(tagName)
      if (tagName.toLowerCase() === 'a') {
        createdAnchors.push(el as HTMLAnchorElement)
      }
      return el
    }) as typeof document.createElement)

    try {
      await wrapper.get('[data-testid="template-link"]').trigger('click')
      await flushPromises()

      expect(fake.api.downloadTemplate).toHaveBeenCalledWith('acme', 'chart_of_accounts')
      expect(createObjectURL).toHaveBeenCalledTimes(1)
      expect(click).toHaveBeenCalledTimes(1)
      expect(createdAnchors[0]?.download).toBe('qb-import-chart_of_accounts-template.csv')
      expect(createdAnchors[0]?.href).toBe('blob:template-csv')
    } finally {
      createElement.mockRestore()
      click.mockRestore()
      createObjectURL.mockRestore()
    }
  })

  it('shows an error when the CSV template download fails', async () => {
    const fake = makeFakeApi({ run: { current_step: 2 } })
    fake.api.downloadTemplate = vi.fn(async () => {
      throw new QuickBooksApiError(401, 'Sign in again to download the template.')
    })
    const { wrapper } = await mountView(fake.api)

    await wrapper.get('[data-testid="template-link"]').trigger('click')
    await flushPromises()

    expect(wrapper.text()).toContain('Sign in again to download the template.')
  })
})
