import { clientFor } from '@/auth/clients'

/**
 * Staff recurring schedules.
 *
 * Recurring journal entries:
 *   GET/POST      /api/lineledger/companies/{slug}/recurring-journal-entries
 *   GET/PUT/DELETE /api/lineledger/companies/{slug}/recurring-journal-entries/{id}
 *
 * Recurring invoices and bills:
 *   GET/POST      /api/lineledger/companies/{slug}/recurring-documents/{kind}
 *   GET/PUT/DELETE /api/lineledger/companies/{slug}/recurring-documents/{kind}/{id}
 *
 * Schedules store a line template and a calendar rule. The hourly maintenance
 * job turns due schedules into drafts; these routes never generate a document
 * themselves and there is no staff "generate now" endpoint.
 */

const API_PREFIX = '/api/lineledger/companies'

function companyBase(slug: string): string {
  return `${API_PREFIX}/${encodeURIComponent(slug)}`
}

export type RecurrenceFrequency = 'weekly' | 'monthly' | 'quarterly' | 'semi_annual' | 'annual'

export type RecurrenceDayAnchor = 'day_of_month' | 'last_day' | 'last_business_day'

export type RecurrenceEndType = 'never' | 'on_date' | 'after_occurrences'

export type RecurringDocumentKind = 'invoice' | 'bill'

export type RecurringAutomationMode = 'draft' | 'post' | 'post_and_email'

export interface RecurringScheduleInput {
  name: string
  frequency: RecurrenceFrequency
  day_anchor: RecurrenceDayAnchor
  day_of_month: number
  start_date: string
  end_type: RecurrenceEndType
  end_date: string
  max_occurrences: number
  /** Only sent on updates: false pauses the schedule, true resumes it. */
  is_active?: boolean
  /** Optimistic concurrency token from the loaded projection. */
  expected_updated?: string
}

export interface RecurringJournalLineInput {
  account_id: number
  debit_cents: number
  credit_cents: number
  memo: string
  contact_id?: number
}

export interface RecurringJournalInput extends RecurringScheduleInput {
  memo: string
  lines: RecurringJournalLineInput[]
  /** Create only: copy the lines of an active journal-entry template. */
  journal_entry_template_id?: number
}

export interface RecurringJournal extends RecurringJournalInput {
  id: string
  next_run_date: string
  occurrences_generated: number
  last_generated_at: string
  paused_reason: string
  updated: string
}

export interface RecurringDocumentLineInput {
  account_id: number
  description: string
  quantity: string
  unit_price_cents: number
  item_id?: number
  tax_code_id?: number
  secondary_tax_code_id?: number
}

export interface RecurringDocumentInput extends RecurringScheduleInput {
  memo: string
  contact_id: number
  bill_type?: string
  vendor_reference?: string
  terms_id?: number
  automation_mode: RecurringAutomationMode
  lines: RecurringDocumentLineInput[]
}

export interface RecurringDocument extends RecurringDocumentInput {
  id: string
  document_type: RecurringDocumentKind
  next_run_date: string
  occurrences_generated: number
  last_generated_at: string
  paused_reason: string
  updated: string
}

export interface RecurringListResponse<T> {
  items: T[]
}

export interface RecurringApi {
  listJournals(slug: string): Promise<RecurringListResponse<RecurringJournal>>
  getJournal(slug: string, id: string): Promise<RecurringJournal>
  createJournal(slug: string, input: RecurringJournalInput): Promise<RecurringJournal>
  updateJournal(slug: string, id: string, input: RecurringJournalInput): Promise<RecurringJournal>
  removeJournal(slug: string, id: string): Promise<void>
  listDocuments(
    slug: string,
    kind: RecurringDocumentKind,
  ): Promise<RecurringListResponse<RecurringDocument>>
  getDocument(slug: string, kind: RecurringDocumentKind, id: string): Promise<RecurringDocument>
  createDocument(
    slug: string,
    kind: RecurringDocumentKind,
    input: RecurringDocumentInput,
  ): Promise<RecurringDocument>
  updateDocument(
    slug: string,
    kind: RecurringDocumentKind,
    id: string,
    input: RecurringDocumentInput,
  ): Promise<RecurringDocument>
  removeDocument(slug: string, kind: RecurringDocumentKind, id: string): Promise<void>
}

export interface RecurringApiOptions {
  fetchImpl?: typeof fetch
  token?: () => string | null
  baseUrl?: string
}

export class RecurringApiError extends Error {
  readonly status: number
  readonly payload: unknown

  constructor(status: number, message: string, payload: unknown = null) {
    super(message)
    this.name = 'RecurringApiError'
    this.status = status
    this.payload = payload
  }
}

export function createRecurringApi(options: RecurringApiOptions = {}): RecurringApi {
  const baseURL = options.baseUrl ?? ''

  async function request<T>(path: string, method = 'GET', body?: unknown): Promise<T> {
    const headers = new Headers({ Accept: 'application/json' })
    const token = options.token ? options.token() : clientFor('staff').authStore.token || null
    if (token) {
      headers.set('Authorization', `Bearer ${token}`)
    }
    if (body !== undefined) {
      headers.set('Content-Type', 'application/json')
    }
    const fetchImpl = options.fetchImpl ?? globalThis.fetch.bind(globalThis)
    const response = await fetchImpl(`${baseURL}${path}`, {
      method,
      headers,
      ...(body !== undefined ? { body: JSON.stringify(body) } : {}),
    })
    const text = await response.text()
    let payload: unknown = null
    if (text) {
      try {
        payload = JSON.parse(text) as unknown
      } catch {
        payload = text
      }
    }
    if (!response.ok) {
      const row = payload && typeof payload === 'object' ? (payload as Record<string, unknown>) : {}
      throw new RecurringApiError(
        response.status,
        typeof row.message === 'string'
          ? row.message
          : `Recurring schedule request failed (${response.status}).`,
        payload,
      )
    }
    return payload as T
  }

  const journals = (slug: string) => `${companyBase(slug)}/recurring-journal-entries`
  const documents = (slug: string, kind: RecurringDocumentKind) =>
    `${companyBase(slug)}/recurring-documents/${kind}`

  return {
    listJournals(slug) {
      return request(journals(slug))
    },
    getJournal(slug, id) {
      return request(`${journals(slug)}/${encodeURIComponent(id)}`)
    },
    createJournal(slug, input) {
      return request(journals(slug), 'POST', input)
    },
    updateJournal(slug, id, input) {
      return request(`${journals(slug)}/${encodeURIComponent(id)}`, 'PUT', input)
    },
    async removeJournal(slug, id) {
      await request(`${journals(slug)}/${encodeURIComponent(id)}`, 'DELETE')
    },
    listDocuments(slug, kind) {
      return request(documents(slug, kind))
    },
    getDocument(slug, kind, id) {
      return request(`${documents(slug, kind)}/${encodeURIComponent(id)}`)
    },
    createDocument(slug, kind, input) {
      return request(documents(slug, kind), 'POST', input)
    },
    updateDocument(slug, kind, id, input) {
      return request(`${documents(slug, kind)}/${encodeURIComponent(id)}`, 'PUT', input)
    },
    async removeDocument(slug, kind, id) {
      await request(`${documents(slug, kind)}/${encodeURIComponent(id)}`, 'DELETE')
    },
  }
}

export const recurringApi = createRecurringApi()
