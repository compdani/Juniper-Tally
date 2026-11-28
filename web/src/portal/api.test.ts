import { afterEach, describe, expect, it } from 'vitest'
import { createAudienceClients, resetClients, useClients } from '@/auth/clients'
import { MemoryStorage } from '@/auth/session-store'
import { tokenWithExp } from '@/auth/testing'
import { PortalApiError, createPortalApi } from './api'

interface CapturedCall {
  url: string
  method: string
  headers: Headers
}

function installFetch(
  respond: (call: CapturedCall) => Response,
): { calls: CapturedCall[]; fetchImpl: typeof fetch } {
  const calls: CapturedCall[] = []
  const fetchImpl = (async (input: RequestInfo | URL, init?: RequestInit) => {
    const call: CapturedCall = {
      url: String(input),
      method: (init?.method ?? 'GET').toUpperCase(),
      headers: new Headers(init?.headers),
    }
    calls.push(call)
    return respond(call)
  }) as typeof fetch
  return { calls, fetchImpl }
}

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'content-type': 'application/json' },
  })
}

afterEach(() => {
  resetClients()
})

const BASE = '/api/lineledger/portal'

describe('portal API client', () => {
  it('lists a customer invoices projection with the portal token', async () => {
    const invoice = {
      id: 41,
      invoice_no: 'INV-1001',
      invoice_date: '2026-03-01',
      due_date: '2026-03-31',
      status: 'posted',
      subtotal_cents: 100000,
      tax_cents: 14975,
      total_cents: 114975,
      amount_paid_cents: 50000,
      memo: 'March services',
    }
    const { calls, fetchImpl } = installFetch(() => jsonResponse({ items: [invoice] }))
    const api = createPortalApi('customer', { fetchImpl, token: () => 'customer-token' })

    const page = await api.listCustomerInvoices('acme')

    expect(page.items[0].invoice_no).toBe('INV-1001')
    expect(page.items[0].amount_paid_cents).toBe(50000)
    expect(calls[0].url).toBe(`${BASE}/customer/acme/invoices`)
    expect(calls[0].method).toBe('GET')
    expect(calls[0].headers.get('accept')).toBe('application/json')
    expect(calls[0].headers.get('authorization')).toBe('Bearer customer-token')
  })

  it('lists an employee pay stubs projection with exact cents and hours', async () => {
    const stub = {
      id: 12,
      pay_run_id: 7,
      pay_run_no: 'PR-000007',
      period_start: '2026-03-01',
      period_end: '2026-03-14',
      pay_date: '2026-03-20',
      province: 'QC',
      hours: '80',
      regular_pay_cents: 320000,
      vacation_pay_cents: 12800,
      gross_cents: 332800,
      cpp_cents: 17000,
      ei_cents: 5500,
      federal_tax_cents: 42000,
      provincial_tax_cents: 38000,
      net_pay_cents: 230300,
    }
    const { calls, fetchImpl } = installFetch(() => jsonResponse({ items: [stub] }))
    const api = createPortalApi('employee', { fetchImpl, token: () => 'employee-token' })

    const page = await api.listEmployeePayStubs('acme')

    expect(page.items[0].pay_run_no).toBe('PR-000007')
    expect(page.items[0].hours).toBe('80')
    expect(page.items[0].net_pay_cents).toBe(230300)
    expect(calls[0].url).toBe(`${BASE}/employee/acme/pay-stubs`)
    expect(calls[0].method).toBe('GET')
    expect(calls[0].headers.get('authorization')).toBe('Bearer employee-token')
  })

  it('defaults the token to the audience PocketBase session', async () => {
    const clients = createAudienceClients('http://line.test', new MemoryStorage())
    useClients(clients)
    clients.employee.authStore.save(tokenWithExp(3600))
    const { calls, fetchImpl } = installFetch(() => jsonResponse({ items: [] }))

    const api = createPortalApi('employee', { fetchImpl, baseUrl: 'http://line.test' })
    await api.listEmployeePayStubs('acme')

    expect(calls[0].url).toBe(`http://line.test${BASE}/employee/acme/pay-stubs`)
    expect(calls[0].headers.get('authorization')).toBe(
      `Bearer ${clients.employee.authStore.token}`,
    )
  })

  it('surfaces server messages and network failures', async () => {
    const denied = createPortalApi('customer', {
      token: () => 'customer-token',
      fetchImpl: installFetch(() => jsonResponse({ message: 'This link is not yours.' }, 403))
        .fetchImpl,
    })
    const error = await denied.listCustomerInvoices('acme').catch((err: unknown) => err)
    expect(error).toBeInstanceOf(PortalApiError)
    expect((error as PortalApiError).status).toBe(403)
    expect((error as PortalApiError).message).toBe('This link is not yours.')

    const offline = createPortalApi('employee', {
      token: () => 'employee-token',
      fetchImpl: (async () => {
        throw new Error('offline')
      }) as typeof fetch,
    })
    const networkError = await offline.listEmployeePayStubs('acme').catch((err: unknown) => err)
    expect(networkError).toBeInstanceOf(PortalApiError)
    expect((networkError as PortalApiError).status).toBe(0)
  })
})
