import { expect, it } from 'vitest'
import { rankOptions } from './comboSearch'

const options = ['1240 — Rent', '2410 — Payable 24', '240 — Old', '2400 — Client Disbursements', '1010 — BMO — USD', 'Café Société', 'Parent', '24 — Short']
const find = (query: string) => rankOptions(options, query, (option) => option)

it('follows the order of the Laravel account picker', () => {
  expect(find('')).toEqual(options)
  expect(find('24')).toEqual(['24 — Short', '2410 — Payable 24', '240 — Old', '2400 — Client Disbursements', '1240 — Rent'])
  expect(find('rent')).toEqual(['1240 — Rent', 'Parent'])
  expect(find('usd bmo')).toEqual(['1010 — BMO — USD'])
  expect(find('cafe societe')).toEqual(['Café Société'])
  expect(find('rent 99')).toEqual([])
  expect(find('—')).toEqual([])
})
