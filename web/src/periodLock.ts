import { ref } from 'vue'

export interface PeriodLockPrompt {
  mode: 'block' | 'warn'
  company: string
  confirm: (password: string) => Promise<string>
  cancel: () => void
}

/** The open closed-period question, shown by PeriodLockDialog. */
export const periodLockPrompt = ref<PeriodLockPrompt | null>(null)

const companyPath = /\/api\/lineledger\/companies\/([^/]+)\//

/**
 * Wraps fetch so every form that meets the lock date asks once and, when the
 * user confirms, repeats the same request with the one-use override.
 */
export function withPeriodLock(next: typeof fetch): typeof fetch {
  return async (input, init) => {
    const response = await next(input, init)
    const mode = response.headers?.get?.('X-Period-Locked')
    const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url
    const company = companyPath.exec(url)?.[1]
    if (response.ok || (mode !== 'block' && mode !== 'warn') || !company || typeof input === 'object' && 'url' in input) {
      return response
    }
    const token = await ask(next, url, company, mode, init)
    if (!token) return response
    const headers = new Headers(init?.headers)
    headers.set('X-Period-Override', token)
    return next(input, { ...init, headers })
  }
}

interface QueuedPrompt {
  prompt: PeriodLockPrompt
  resolve: (token: string) => void
}

// Requests that meet the lock date while another prompt is open wait their
// turn, so a second 423 never replaces (and strands) the first question.
const queue: QueuedPrompt[] = []

function showNext(): void {
  periodLockPrompt.value = queue[0]?.prompt ?? null
}

function settle(entry: QueuedPrompt, token: string): void {
  const index = queue.indexOf(entry)
  if (index === -1) return
  queue.splice(index, 1)
  entry.resolve(token)
  showNext()
}

/**
 * Declines every open or waiting period-lock question. The router calls this
 * on navigation so a prompt raised by the previous page never lingers over
 * the next one; each waiting request gets its original refusal back.
 */
export function cancelPeriodLockPrompts(): void {
  const pending = queue.splice(0, queue.length)
  periodLockPrompt.value = null
  for (const entry of pending) entry.resolve('')
}

function ask(next: typeof fetch, url: string, company: string, mode: 'block' | 'warn', init?: RequestInit): Promise<string> {
  return new Promise((resolve) => {
    const entry: QueuedPrompt = {
      resolve,
      prompt: {
        mode,
        company,
        cancel: () => settle(entry, ''),
        async confirm(password) {
          const headers = new Headers({ 'Content-Type': 'application/json' })
          const authorization = new Headers(init?.headers).get('Authorization')
          if (authorization) headers.set('Authorization', authorization)
          const base = url.slice(0, url.indexOf('/api/lineledger/'))
          const response = await next(`${base}/api/lineledger/companies/${company}/period-override`, {
            method: 'POST',
            headers,
            credentials: init?.credentials,
            body: JSON.stringify({ password }),
          })
          const data = (await response.json().catch(() => ({}))) as { token?: string; message?: string; errors?: { password?: string[] } }
          if (response.ok && data.token) {
            settle(entry, data.token)
            return ''
          }
          return data.errors?.password?.[0] ?? data.message ?? 'Try again.'
        },
      },
    }
    queue.push(entry)
    if (queue.length === 1) showNext()
  })
}
