import { parseDecimalToCents } from '@/accounting/api'

/**
 * Catalog defaults for an invoice or credit-memo line. Mirrors the invoice
 * form: the account follows the item, a blank description is filled, and the
 * price and tax codes are filled only while the line has no price yet.
 */
export interface CatalogSalesItem {
  id: number
  name: string
  description: string
  income_account_id: number
  default_price_cents: number
  default_tax_code_id?: number
  default_secondary_tax_code_id?: number
  track_inventory: boolean
}

export interface SalesLineDefaults {
  account_id: number | null
  description: string
  unit_price: string
  tax_code_id: number | null
  secondary_tax_code_id: number | null
}

export function lineHasPrice(unitPrice: string): boolean {
  const text = unitPrice.trim()
  if (text === '') {
    return false
  }
  const cents = parseDecimalToCents(text)
  return cents !== null && cents !== 0
}

export function applyCatalogItem<T extends SalesLineDefaults>(
  line: T,
  item: CatalogSalesItem,
  priceText: (cents: number) => string,
): T & { tracked: boolean } {
  if (item.track_inventory) {
    return { ...line, tracked: true }
  }
  const next: T & { tracked: boolean } = { ...line, tracked: false }
  if (item.income_account_id) {
    next.account_id = item.income_account_id
  }
  if (next.description.trim() === '') {
    next.description = item.description.trim() || item.name
  }
  if (!lineHasPrice(line.unit_price)) {
    next.unit_price = priceText(item.default_price_cents)
    next.tax_code_id = item.default_tax_code_id || null
    next.secondary_tax_code_id = item.default_secondary_tax_code_id || null
  }
  return next
}
