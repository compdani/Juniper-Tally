import { clientFor } from '@/auth/clients'

/**
 * QuickBooks onboarding wizard API.
 *
 * Every request uses the active staff PocketBase bearer token. The endpoints
 * mirror internal/web/quickbooks_*.go: the wizard run lifecycle, control
 * account confirmation, and the staged file preview/commit routes.
 */

export type QuickBooksMode = 'opening_balance' | 'full_history'
export type QuickBooksStatus = 'in_progress' | 'completed' | 'abandoned'
export type QuickBooksSourceFormat = 'csv' | 'iif'
export type QuickBooksUploadMode = 'preview' | 'commit'

export interface Diagnostic {
  row: number
  message: string
}

export interface QuickBooksStepResult {
  committed_at?: string
  skipped?: boolean
  skipped_at?: string
  file_sha256?: string
  status?: 'queued' | 'running' | 'done' | 'failed' | 'canceled'
  progress?: number
  job_id?: string
  message?: string
  errors?: Diagnostic[]
  warnings?: Diagnostic[]
  [key: string]: unknown
}

export type QuickBooksJobStatus = 'queued' | 'running' | 'completed' | 'failed' | 'canceled'

/** Durable replay row polled by the wizard; result is the finished replay. */
export interface QuickBooksJob {
  id: string
  run_id: string
  kind: string
  status: QuickBooksJobStatus
  fencing_token: number
  progress_total: number
  progress_done: number
  attempts: number
  max_attempts: number
  last_error?: string
  result?: QuickBooksReplayResult
  started_at?: string
  completed_at?: string
  canceled_at?: string
  created: string
  updated: string
}

/** Serialized run state from ledger.QuickBooksMigrationRun. */
export interface QuickBooksRun {
  id: string
  mode: QuickBooksMode
  status: QuickBooksStatus
  conversion_date: string
  history_start_date?: string
  current_step: number
  step_key: string
  steps: string[]
  revision: number
  open_invoices_use_original_date: boolean
  open_bills_use_original_date: boolean
  auto_create_accounts: boolean
  link_contact_names: boolean
  reconstruct_documents: boolean
  source_format?: QuickBooksSourceFormat | ''
  step_results: Record<string, QuickBooksStepResult>
  is_fresh: boolean
  started_at?: string
  completed_at?: string
}

/** PATCH .../run/setup body. Unknown keys are rejected by the server. */
export interface QuickBooksSetupPayload {
  mode?: QuickBooksMode
  conversion_date?: string
  history_start_date?: string
  open_invoices_use_original_date?: boolean
  open_bills_use_original_date?: boolean
  auto_create_accounts?: boolean
  link_contact_names?: boolean
  reconstruct_documents?: boolean
  source_format?: QuickBooksSourceFormat
}

export interface StartRunOptions {
  mode?: QuickBooksMode
  conversionDate?: string
}

export interface QuickBooksChartPreviewRow {
  row: number
  code: string
  name: string
  parent: string | null
  action: string
}

export interface QuickBooksChartSummary {
  rows: number
  created: number
  skipped_existing: number
  would_create: number
  errors: number
}

export interface QuickBooksChartResult {
  format?: string
  is_dry_run: boolean
  preview_rows: QuickBooksChartPreviewRow[]
  errors: Diagnostic[]
  created_ids: number[]
  summary: QuickBooksChartSummary
  preview_truncated?: boolean
  errors_truncated?: boolean
}

export interface QuickBooksTrialBalancePreviewRow {
  row: number
  code: string
  name: string
  debit: string
  credit: string
}

export interface QuickBooksTrialBalanceSummary {
  rows: number
  accepted: number
  total_debit_cents: number
  total_credit_cents: number
  plug_cents: number
}

export interface QuickBooksTrialBalanceResult {
  is_dry_run: boolean
  preview_rows: QuickBooksTrialBalancePreviewRow[]
  errors: Diagnostic[]
  created_ids: number[]
  summary: QuickBooksTrialBalanceSummary
}

export interface QuickBooksReplayPreviewRow {
  trans: string
  date: string
  type: string
  num: string
  name: string
  lines: number
  debit: string
  status: string
}

export interface QuickBooksReplaySummary {
  transactions: number
  committed: number
  skipped_duplicate: number
  skipped_zero: number
  lines: number
  unbalanced: number
  rounding_adjusted: number
  would_create_accounts: number
  ar_balance_cents: number
  ap_balance_cents: number
  date_min: string | null
  date_max: string | null
  documents_created: number
  unresolved_accounts: number
  unresolved_account_names: string[]
  unmatched_names: number
}

export interface QuickBooksReplayResult {
  is_dry_run: boolean
  preview_rows: QuickBooksReplayPreviewRow[]
  errors: Diagnostic[]
  created_ids: number[]
  summary: QuickBooksReplaySummary
}

/**
 * Shape returned by the list-steps (subledger) upload routes. Step-specific
 * summary counts stay open-ended, so the wizard renders them generically.
 */
export interface QuickBooksSubledgerResult {
  is_dry_run: boolean
  preview_rows: Array<Record<string, unknown>>
  errors: Diagnostic[]
  created_ids?: number[]
  summary?: Record<string, unknown>
}

export interface ControlAccountRole {
  key: string
  label: string
  description: string
  subtype: string
  match_strategy: string
  required_name?: string
  accepted_names?: string[]
}

export interface AccountSummary {
  id: number
  parent_id: number
  code: string
  name: string
  type: string
  subtype: string
  normal_balance: string
  description: string
  active: boolean
  system: boolean
  balance_cents: number
  updated: string
}

/** GET/PUT .../control-accounts; mapping values are null when unassigned. */
export interface ControlAccountsState {
  roles: ControlAccountRole[]
  mapping: Record<string, AccountSummary | null>
  candidates: AccountSummary[]
}

export interface AbandonRunResult {
  run: QuickBooksRun
  removed_journal_entries: number
}

export interface RollbackResult {
  removed_journal_entries: number
}

export interface GeneralLedgerUploadOptions {
  files: File[]
  accountTypesFile?: File | null
  sourceFormat?: QuickBooksSourceFormat
  autoCreateAccounts?: boolean
  linkContactNames?: boolean
  reconstructDocuments?: boolean
}

export interface DownloadedTemplate {
  blob: Blob
  filename: string
}

export interface QuickBooksApi {
  startOrResumeRun(slug: string, opts?: StartRunOptions): Promise<QuickBooksRun>
  updateSetup(slug: string, payload: QuickBooksSetupPayload): Promise<QuickBooksRun>
  jumpToStep(slug: string, step: number): Promise<QuickBooksRun>
  skipStep(slug: string, step: string): Promise<QuickBooksRun>
  finalizeRun(slug: string, lockBooks: boolean): Promise<QuickBooksRun>
  abandonRun(slug: string): Promise<AbandonRunResult>
  rollbackFullHistory(slug: string): Promise<RollbackResult>
  templateUrl(slug: string, step: string): string
  downloadTemplate(slug: string, step: string): Promise<DownloadedTemplate>
  uploadChart(slug: string, mode: QuickBooksUploadMode, file: File): Promise<QuickBooksChartResult>
  getControlAccounts(slug: string): Promise<ControlAccountsState>
  saveControlAccounts(slug: string, mapping: Record<string, number>): Promise<ControlAccountsState>
  uploadGeneralLedger(
    slug: string,
    mode: QuickBooksUploadMode,
    opts: GeneralLedgerUploadOptions,
  ): Promise<QuickBooksReplayResult>
  startGeneralLedgerReplay(
    slug: string,
    opts: GeneralLedgerUploadOptions,
  ): Promise<QuickBooksJob>
  getReplayJob(slug: string, id: string): Promise<QuickBooksJob>
  cancelReplayJob(slug: string, id: string): Promise<QuickBooksJob>
  uploadTrialBalance(
    slug: string,
    mode: QuickBooksUploadMode,
    conversionDate: string,
    file: File,
  ): Promise<QuickBooksTrialBalanceResult>
  uploadSubledgerStep(
    slug: string,
    step: string,
    mode: QuickBooksUploadMode,
    formData: FormData,
  ): Promise<QuickBooksSubledgerResult>
}

export interface QuickBooksApiOptions {
  /** Injectable fetch for unit tests. Defaults to the global fetch. */
  fetchImpl?: typeof fetch
  /** Injectable staff token source. Defaults to the staff PocketBase store. */
  token?: () => string | null
  /** Same-origin by default; tests may pass an absolute origin. */
  baseUrl?: string
}

export class QuickBooksApiError extends Error {
  readonly status: number
  readonly payload: unknown

  constructor(status: number, message: string, payload: unknown = null) {
    super(message)
    this.name = 'QuickBooksApiError'
    this.status = status
    this.payload = payload
  }
}

const API_PREFIX = '/api/lineledger/companies'

function companyBase(slug: string): string {
  return `${API_PREFIX}/${encodeURIComponent(slug)}/import-from-quickbooks`
}

function generalLedgerForm(opts: GeneralLedgerUploadOptions): FormData {
  const form = new FormData()
  for (const file of opts.files) {
    form.append('files', file)
  }
  if (opts.accountTypesFile) {
    form.append('account_types_file', opts.accountTypesFile)
  }
  form.append('source_format', opts.sourceFormat ?? 'csv')
  form.append('auto_create_accounts', opts.autoCreateAccounts ? '1' : '0')
  form.append('link_contact_names', opts.linkContactNames === false ? '0' : '1')
  form.append('reconstruct_documents', opts.reconstructDocuments ? '1' : '0')
  return form
}

export function createQuickBooksApi(options: QuickBooksApiOptions = {}): QuickBooksApi {
  const baseURL = options.baseUrl ?? ''

  function staffToken(): string | null {
    if (options.token) {
      return options.token()
    }
    return clientFor('staff').authStore.token || null
  }

  async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
    const headers = new Headers(init.headers)
    headers.set('Accept', 'application/json')
    const token = staffToken()
    if (token) {
      headers.set('Authorization', `Bearer ${token}`)
    }

    let body = init.body
    if (body !== undefined && body !== null && !(body instanceof FormData)) {
      headers.set('Content-Type', 'application/json')
      body = JSON.stringify(body)
    }

    const fetchImpl = options.fetchImpl ?? globalThis.fetch.bind(globalThis)
    let response: Response
    try {
      response = await fetchImpl(`${baseURL}${path}`, { ...init, headers, body })
    } catch {
      throw new QuickBooksApiError(0, 'network')
    }

    const payload = await readPayload(response)
    if (!response.ok) {
      throw new QuickBooksApiError(response.status, errorMessage(payload, response.status), payload)
    }
    return payload as T
  }

  function json<T>(path: string, method: string, body?: unknown): Promise<T> {
    return request<T>(path, {
      method,
      ...(body === undefined ? {} : { body: body as BodyInit }),
    })
  }

  return {
    startOrResumeRun(slug, opts = {}) {
      const query = new URLSearchParams()
      if (opts.mode) {
        query.set('mode', opts.mode)
      }
      if (opts.conversionDate) {
        query.set('conversion_date', opts.conversionDate)
      }
      const suffix = query.toString()
      return request<QuickBooksRun>(`${companyBase(slug)}/run${suffix ? `?${suffix}` : ''}`)
    },

    updateSetup(slug, payload) {
      return json<QuickBooksRun>(`${companyBase(slug)}/run/setup`, 'PATCH', payload)
    },

    jumpToStep(slug, step) {
      return json<QuickBooksRun>(`${companyBase(slug)}/run/step`, 'POST', { step })
    },

    skipStep(slug, step) {
      return json<QuickBooksRun>(`${companyBase(slug)}/run/skip`, 'POST', { step })
    },

    finalizeRun(slug, lockBooks) {
      return json<QuickBooksRun>(`${companyBase(slug)}/run/finalize`, 'POST', { lock_books: lockBooks })
    },

    abandonRun(slug) {
      return json<AbandonRunResult>(`${companyBase(slug)}/run/abandon`, 'POST')
    },

    rollbackFullHistory(slug) {
      return json<RollbackResult>(`${companyBase(slug)}/run/rollback`, 'POST')
    },

    templateUrl(slug, step) {
      return `${companyBase(slug)}/templates/${encodeURIComponent(step)}`
    },

    async downloadTemplate(slug, step) {
      const headers = new Headers()
      headers.set('Accept', 'text/csv, application/json')
      const token = staffToken()
      if (token) {
        headers.set('Authorization', `Bearer ${token}`)
      }
      const fetchImpl = options.fetchImpl ?? globalThis.fetch.bind(globalThis)
      let response: Response
      try {
        response = await fetchImpl(`${baseURL}${companyBase(slug)}/templates/${encodeURIComponent(step)}`, {
          method: 'GET',
          headers,
        })
      } catch {
        throw new QuickBooksApiError(0, 'network')
      }
      if (!response.ok) {
        const payload = await readPayload(response)
        throw new QuickBooksApiError(response.status, errorMessage(payload, response.status), payload)
      }
      const disposition = response.headers.get('Content-Disposition') ?? ''
      const filename =
        disposition.match(/filename="([^"]+)"/)?.[1] ??
        disposition.match(/filename=([^;\s]+)/)?.[1] ??
        `qb-import-${step}-template.csv`
      return {
        blob: await response.blob(),
        filename,
      }
    },

    uploadChart(slug, mode, file) {
      const form = new FormData()
      form.append('file', file)
      return request<QuickBooksChartResult>(`${companyBase(slug)}/chart/${mode}`, {
        method: 'POST',
        body: form,
      })
    },

    getControlAccounts(slug) {
      return request<ControlAccountsState>(`${companyBase(slug)}/control-accounts`)
    },

    saveControlAccounts(slug, mapping) {
      return json<ControlAccountsState>(`${companyBase(slug)}/control-accounts`, 'PUT', { mapping })
    },

    uploadGeneralLedger(slug, mode, opts) {
      return request<QuickBooksReplayResult>(`${companyBase(slug)}/general-ledger/${mode}`, {
        method: 'POST',
        body: generalLedgerForm(opts),
      })
    },

    startGeneralLedgerReplay(slug, opts) {
      return request<QuickBooksJob>(`${companyBase(slug)}/general-ledger/commit`, {
        method: 'POST',
        body: generalLedgerForm(opts),
      })
    },

    getReplayJob(slug, id) {
      return request<QuickBooksJob>(
        `${companyBase(slug)}/general-ledger/jobs/${encodeURIComponent(id)}`,
      )
    },

    cancelReplayJob(slug, id) {
      return request<QuickBooksJob>(
        `${companyBase(slug)}/general-ledger/jobs/${encodeURIComponent(id)}/cancel`,
        { method: 'POST' },
      )
    },

    uploadTrialBalance(slug, mode, conversionDate, file) {
      const form = new FormData()
      form.append('conversion_date', conversionDate)
      form.append('file', file)
      return request<QuickBooksTrialBalanceResult>(`${companyBase(slug)}/trial-balance/${mode}`, {
        method: 'POST',
        body: form,
      })
    },

    uploadSubledgerStep(slug, step, mode, formData) {
      return request<QuickBooksSubledgerResult>(
        `${companyBase(slug)}/${encodeURIComponent(step)}/${mode}`,
        { method: 'POST', body: formData },
      )
    },
  }
}

async function readPayload(response: Response): Promise<unknown> {
  const text = await response.text()
  if (!text) {
    return null
  }
  try {
    return JSON.parse(text) as unknown
  } catch {
    return text
  }
}

function errorMessage(payload: unknown, status: number): string {
  if (payload && typeof payload === 'object' && 'message' in payload) {
    const message = (payload as { message?: unknown }).message
    if (typeof message === 'string' && message.trim()) {
      return message
    }
  }
  if (typeof payload === 'string' && payload.trim()) {
    return payload
  }
  return `QuickBooks import request failed (${status}).`
}

/** Default client bound to the same-origin staff session. */
export const quickBooksApi: QuickBooksApi = createQuickBooksApi()
