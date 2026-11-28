import { describe, expect, it } from 'vitest'
import { taxCentsFromPercent } from './salesTax'

describe('taxCentsFromPercent', () => {
  it('rounds each tax on the same subtotal, half away from zero', () => {
    // Mirrors TaxCalculator::line and InvoiceSecondaryTaxTest (GST 5% + PST 7% of 100.00).
    expect(taxCentsFromPercent(10000, '5')).toBe(500)
    expect(taxCentsFromPercent(10000, '7')).toBe(700)
    // 9.975% of 100.00 is 9.975, which rounds to 9.98, not QST-on-GST.
    expect(taxCentsFromPercent(10000, '9.975')).toBe(998)
    // 5% of 333 cents is 16.65, which rounds to 17 on each line.
    expect(taxCentsFromPercent(333, '5')).toBe(17)
    expect(taxCentsFromPercent(-10000, '5')).toBe(-500)
  })
})
