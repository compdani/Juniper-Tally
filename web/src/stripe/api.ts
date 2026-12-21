import { clientFor } from '@/auth/clients'

export interface StripeStatus {
  configured: boolean
  account_id: string
  needs_attention: boolean
}

export async function stripeRequest<T>(audience: 'staff' | 'customer', path: string, method = 'GET', body?: object): Promise<T> {
  const token = clientFor(audience).authStore.token
  if (!token) throw new Error('Sign in to continue.')
  const response = await fetch(path, {
    method,
    headers: {
      Authorization: `Bearer ${token}`,
      Accept: 'application/json',
      ...(body ? { 'Content-Type': 'application/json' } : {}),
    },
    ...(body ? { body: JSON.stringify(body) } : {}),
  })
  if (response.status === 204) return undefined as T
  const payload = await response.json()
  if (!response.ok) throw new Error(typeof payload?.message === 'string' ? payload.message : 'Stripe request failed.')
  return payload as T
}

/**
 * Accepts only an https URL on stripe.com or one of its subdomains, so a
 * tampered or misconfigured API response cannot send the browser elsewhere.
 */
export function isStripeRedirectURL(value: unknown): value is string {
  if (typeof value !== 'string') return false
  try {
    const parsed = new URL(value)
    const host = parsed.hostname.toLowerCase()
    return (
      parsed.protocol === 'https:' &&
      parsed.username === '' &&
      parsed.password === '' &&
      (host === 'stripe.com' || host.endsWith('.stripe.com'))
    )
  } catch {
    return false
  }
}
