import { clientFor } from '@/auth/clients'
import { ReportsApiError } from './api'

/**
 * Combined report groups (cross-company). Mirrors internal/web/report_groups.go
 * and the Laravel /settings/report-groups routes.
 */

const API_PREFIX = '/api/lineledger/settings/report-groups'

export interface ReportGroup {
  id: string
  name: string
  currency_code?: string
  companies: string[]
  settings: Record<string, unknown>
  updated?: string
}

export interface ReportGroupPayload {
  name: string
  companies: string[]
  settings?: Record<string, unknown>
  updated?: string
}

export interface ReportGroupsApi {
  list(signal?: AbortSignal): Promise<{ items: ReportGroup[] }>
  get(id: string, signal?: AbortSignal): Promise<ReportGroup>
  create(payload: ReportGroupPayload, signal?: AbortSignal): Promise<ReportGroup>
  update(id: string, payload: ReportGroupPayload, signal?: AbortSignal): Promise<ReportGroup>
  remove(id: string, signal?: AbortSignal): Promise<void>
}

export function createReportGroupsApi(
  fetchImpl: typeof fetch = (...args) => globalThis.fetch(...args),
  token = () => clientFor('staff').authStore.token,
): ReportGroupsApi {
  async function request(method: string, path: string, body?: unknown, signal?: AbortSignal): Promise<Response> {
    const headers = new Headers({ Accept: 'application/json' })
    if (body !== undefined) headers.set('Content-Type', 'application/json')
    const bearer = token()
    if (bearer) headers.set('Authorization', `Bearer ${bearer}`)
    let response: Response
    try {
      response = await fetchImpl(path, {
        method,
        headers,
        ...(body === undefined ? {} : { body: JSON.stringify(body) }),
        signal,
      })
    } catch (error) {
      if (signal?.aborted) throw error
      throw new ReportsApiError(0, 'Could not reach LineLedger.')
    }
    if (!response.ok) {
      const payload = await response.json().catch(() => null)
      throw new ReportsApiError(response.status, payload?.message || 'Could not save this report group.', payload)
    }
    return response
  }

  async function json<T>(method: string, path: string, body?: unknown, signal?: AbortSignal): Promise<T> {
    return (await request(method, path, body, signal)).json()
  }

  return {
    list: (signal) => json('GET', API_PREFIX, undefined, signal),
    get: (id, signal) => json('GET', `${API_PREFIX}/${encodeURIComponent(id)}/edit`, undefined, signal),
    create: (payload, signal) => json('POST', API_PREFIX, payload, signal),
    update: (id, payload, signal) => json('PUT', `${API_PREFIX}/${encodeURIComponent(id)}/edit`, payload, signal),
    remove: async (id, signal) => {
      await request('DELETE', `${API_PREFIX}/${encodeURIComponent(id)}`, undefined, signal)
    },
  }
}

export const reportGroupsApi = createReportGroupsApi()

export function reportGroupMessage(error: unknown): string {
  return error instanceof Error ? error.message : 'Could not load report groups.'
}
