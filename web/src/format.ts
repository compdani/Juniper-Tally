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
