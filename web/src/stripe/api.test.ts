import { describe, expect, it } from 'vitest'
import { isStripeRedirectURL } from './api'

describe('isStripeRedirectURL', () => {
  it('accepts https links on stripe.com and its subdomains', () => {
    expect(isStripeRedirectURL('https://checkout.stripe.com/c/pay/cs_test_123')).toBe(true)
    expect(isStripeRedirectURL('https://connect.stripe.com/setup/s/abc')).toBe(true)
    expect(isStripeRedirectURL('https://stripe.com/')).toBe(true)
  })

  it('refuses anything a tampered response could use to leave Stripe', () => {
    for (const url of [
      'http://checkout.stripe.com/c/pay',
      'https://stripe.com.evil.example/',
      'https://evilstripe.com/',
      'https://user:pass@checkout.stripe.com/',
      'javascript:alert(1)',
      '/pay/acme',
      '',
    ]) {
      expect(isStripeRedirectURL(url), url).toBe(false)
    }
    expect(isStripeRedirectURL(undefined)).toBe(false)
  })
})
