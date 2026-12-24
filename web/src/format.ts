export function formatRemaining(ms: number): string {
  const total = Math.max(0, Math.ceil(ms / 1000))
  const minutes = Math.floor(total / 60)
  const seconds = total % 60
  return `${minutes}:${String(seconds).padStart(2, '0')}`
}

export function safeInternalPath(value: unknown): string | null {
  if (typeof value !== 'string' || !value.startsWith('/') || value.startsWith('//') || value.includes('\\') || value.includes('://')) {
    return null
  }
  return value
}

// The access service links the fork notices at /terms.html and /privacy.html.
// Absolute https URLs remain valid.
export function isLegalDocumentURL(url: unknown): url is string {
  if (typeof url !== 'string') {
    return false
  }
  if (url === '/terms.html' || url === '/privacy.html') {
    return true
  }
  try {
    const parsed = new URL(url)
    return parsed.protocol === 'https:' && parsed.username === '' && parsed.password === ''
  } catch {
    return false
  }
}

export function documentStatusLabel(status: string): string {
  if (status === 'voided') return 'Void'
  return status.charAt(0).toUpperCase() + status.slice(1)
}

export function identifierLabel(value: string): string {
  const words = value.replace(/[_.-]+/g, ' ').trim()
  return words.charAt(0).toUpperCase() + words.slice(1)
}

const shortUSDate = new Intl.DateTimeFormat('en-US', {
  month: 'short',
  day: 'numeric',
  year: 'numeric',
  timeZone: 'UTC',
})

export function formatShortUSDate(value?: string | null): string {
  if (!value) return '—'
  const date = new Date(value.slice(0, 10) + 'T00:00:00Z')
  return Number.isNaN(date.valueOf()) ? value : shortUSDate.format(date)
}

export function formatRelativeTime(value?: string | null, now = Date.now()): string {
  if (!value) return '—'
  const normalized = value.includes('T') ? value : value.replace(' ', 'T')
  const parsed = Date.parse(normalized.endsWith('Z') || /[+-]\d{2}:?\d{2}$/.test(normalized) ? normalized : `${normalized}Z`)
  if (Number.isNaN(parsed)) return value
  const diffSec = Math.round((now - parsed) / 1000)
  if (diffSec < 60) return 'just now'
  const diffMin = Math.round(diffSec / 60)
  if (diffMin < 60) return `${diffMin}m ago`
  const diffHr = Math.round(diffMin / 60)
  if (diffHr < 24) return `${diffHr}h ago`
  const diffDays = Math.round(diffHr / 24)
  if (diffDays < 30) return `${diffDays}d ago`
  return formatShortUSDate(value)
}

export function billStatusTone(status: string) {
  switch (status) {
    case 'draft': return 'warning'
    case 'posted': return 'info'
    case 'partial': return 'indigo'
    case 'paid': return 'positive'
    default: return 'neutral'
  }
}

/** Drops the stored trailing zeros from a quantity: "1.0000" reads as "1". */
export function trimQuantity(raw: string): string {
  const value = raw.trim()
  if (!value.includes('.')) return value || '0'
  const trimmed = value.replace(/0+$/, '').replace(/\.$/, '')
  return trimmed === '' || trimmed === '-' ? '0' : trimmed
}

const localDate = new Intl.DateTimeFormat(undefined, { year: 'numeric', month: '2-digit', day: '2-digit' })
const localCalendarDate = new Intl.DateTimeFormat(undefined, { year: 'numeric', month: '2-digit', day: '2-digit', timeZone: 'UTC' })
const localDateTime = new Intl.DateTimeFormat(undefined, {
  year: 'numeric', month: '2-digit', day: '2-digit', hour: 'numeric', minute: '2-digit',
})

function parseTimestamp(value: string): Date {
  const iso = value.trim().replace(' ', 'T')
  return new Date(/(Z|[+-]\d{2}:?\d{2})$/.test(iso) ? iso : `${iso}Z`)
}

// A plain calendar date, or one stored as midnight UTC: never shift its day.
const calendarDate = /^(\d{4}-\d{2}-\d{2})(?:[T ]00:00(?::00(?:\.0+)?)?Z?)?$/

/** A date in the reader's own format, the same one date fields use. Empty stays empty. */
export function formatDate(value?: string | null): string {
  if (!value) return ''
  const day = calendarDate.exec(value.trim())
  const date = day ? new Date(`${day[1]}T00:00:00Z`) : parseTimestamp(value)
  if (Number.isNaN(date.valueOf())) return value
  return (day ? localCalendarDate : localDate).format(date)
}

/** A moment in the reader's own format and time zone. */
export function formatDateTime(value?: string | null): string {
  if (!value) return ''
  if (calendarDate.test(value.trim())) return formatDate(value)
  const date = parseTimestamp(value)
  return Number.isNaN(date.valueOf()) ? value : localDateTime.format(date)
}
