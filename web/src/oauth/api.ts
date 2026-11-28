import { clientFor } from '@/auth/clients'

export interface ConsentPreview {
  client: string
  company: string
  scopes: string[]
  redirect_uri: string
  consent_token: string
}

export interface AuthorizedApp {
  client_id: string
  name: string
  companies: string[]
  scopes: string[]
  sessions: number
}

export function consentRequest(hash: string): string | null {
  const encoded = hash.slice(1)
  if (!hash.startsWith('#') || !/^[A-Za-z0-9_-]{1,11000}$/.test(encoded)) return null
  try {
    const request = atob(encoded.replaceAll('-', '+').replaceAll('_', '/'))
    return request.length <= 8192 && new URLSearchParams(request).has('code_challenge') ? request : null
  } catch {
    return null
  }
}

async function request(path: string, init: RequestInit = {}): Promise<Response> {
  const token = clientFor('staff').authStore.token
  const response = await fetch(`/api/lineledger/oauth/${path}`, {
    ...init,
    cache: 'no-store',
    headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
  })
  if (!response.ok) {
    throw new Error(response.status === 403
      ? 'You do not have access to authorize this connection.'
      : 'The authorization request could not be completed.')
  }
  return response
}

export async function previewConsent(query: string): Promise<ConsentPreview> {
  const response = await request('consent', { method: 'POST', body: JSON.stringify({ request: query }) })
  return response.json()
}

export async function decideConsent(query: string, preview: ConsentPreview, decision: 'allow' | 'deny'): Promise<string> {
  const response = await request('consent', {
    method: 'POST',
    body: JSON.stringify({ request: query, decision, consent_token: preview.consent_token }),
  })
  const { redirect }: { redirect: string } = await response.json()
  const expected = new URL(preview.redirect_uri)
  const callback = new URL(redirect)
  if (!['http:', 'https:'].includes(callback.protocol) || callback.username || callback.password ||
      callback.origin !== expected.origin || callback.pathname !== expected.pathname ||
      [...expected.searchParams].some(([key, value]) => !callback.searchParams.getAll(key).includes(value))) {
    throw new Error('The connector returned an invalid callback.')
  }
  return callback.href
}

export async function authorizedApps(): Promise<AuthorizedApp[]> {
  const response = await request('apps')
  const { apps }: { apps: AuthorizedApp[] } = await response.json()
  return apps
}

export async function revokeAuthorizedApp(id: string): Promise<void> {
  await request(`apps/${encodeURIComponent(id)}`, { method: 'DELETE' })
}

export function scopeLabel(scope: string): string {
  if (scope === 'mcp:write') return 'Propose and confirm ledger entries'
  if (scope === 'mcp:read') return 'Read company data'
  return scope
}
