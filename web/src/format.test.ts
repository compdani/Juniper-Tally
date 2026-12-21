import { describe, expect, it } from 'vitest'
import { isLegalDocumentURL, safeInternalPath } from './format'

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
