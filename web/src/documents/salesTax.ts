/**
 * Line tax in integer cents. The rate is a percentage ("5", "9.975"), and the
 * tax is half away from zero, matching TaxCalculator / taxForCode. Primary and
 * secondary taxes both use the pre-tax subtotal; the secondary tax is not
 * compounded onto the primary tax.
 */
export function taxCentsFromPercent(subtotalCents: number, ratePercent: string): number | null {
  if (!Number.isSafeInteger(subtotalCents)) {
    return null
  }
  const trimmed = ratePercent.trim()
  if (!/^\d+(?:\.\d+)?$/.test(trimmed)) {
    return null
  }
  const [whole, fraction = ''] = trimmed.split('.')
  const digits = `${whole}${fraction}`.replace(/^0+(?=\d)/, '')
  const rate = BigInt(digits)
  const scale = 10n ** BigInt(fraction.length + 2)
  return Number(divHalfAway(BigInt(subtotalCents) * rate, scale))
}

function divHalfAway(numerator: bigint, denominator: bigint): bigint {
  const negative = numerator < 0n
  const absolute = negative ? -numerator : numerator
  let quotient = absolute / denominator
  const remainder = absolute % denominator
  if (remainder * 2n >= denominator) {
    quotient += 1n
  }
  return negative ? -quotient : quotient
}
