import { describe, expect, it } from 'vitest'
import { formatDate, formatDateTime, isLegalDocumentURL, safeInternalPath } from './format'

describe('safeInternalPath', () => {
  it('keeps same-origin absolute paths only', () => {
    expect(safeInternalPath('/acme/dashboard?tab=1')).toBe('/acme/dashboard?tab=1')
    for (const value of ['//evil.example/x', 'https://evil.example', '/\\evil.example', 'acme/dashboard', '/x?u=https://evil', undefined, 42]) {
      expect(safeInternalPath(value), String(value)).toBeNull()
    }
  })
})

describe('isLegalDocumentURL', () => {
  it('allows the bundled notices and https links without credentials', () => {
    expect(isLegalDocumentURL('/terms.html')).toBe(true)
    expect(isLegalDocumentURL('/privacy.html')).toBe(true)
    expect(isLegalDocumentURL('https://lineledger.ca/terms')).toBe(true)
  })

  it('refuses script, plain-http, credentialed and other relative links', () => {
    for (const value of ['javascript:alert(1)', 'http://lineledger.ca/terms', 'https://u:p@lineledger.ca/terms', '/admin', '', null]) {
      expect(isLegalDocumentURL(value), String(value)).toBe(false)
    }
  })
})

describe('formatDate', () => {
  const day = new Intl.DateTimeFormat(undefined, { year: 'numeric', month: '2-digit', day: '2-digit' }).format(new Date(2026, 11, 3))

  it('writes calendar dates in the local format without moving the day', () => {
    expect(formatDate('2026-12-03')).toBe(day)
    expect(formatDate('2026-12-03 00:00:00.000Z')).toBe(day)
    expect(formatDateTime('2026-12-03')).toBe(day)
  })

  it('leaves empty and unreadable values alone', () => {
    expect(formatDate('')).toBe('')
    expect(formatDate(null)).toBe('')
    expect(formatDate('soon')).toBe('soon')
  })
})
