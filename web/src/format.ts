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

export function billStatusTone(status: string) {
  switch (status) {
    case 'draft': return 'warning'
    case 'posted': return 'info'
    case 'partial': return 'indigo'
    case 'paid': return 'positive'
    default: return 'neutral'
  }
}
