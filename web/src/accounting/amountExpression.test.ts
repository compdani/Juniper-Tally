import { describe, expect, it } from 'vitest'
import { evaluateAmountExpression, formatAmount, isAmountExpression, roundHalfUp } from './amountExpression'

const plain = (input: string, decimals = 2) => evaluateAmountExpression(input, decimals)?.plain
const steps = (input: string) => evaluateAmountExpression(input)?.steps

describe('evaluateAmountExpression', () => {
  it.each([
    ['2+3*4', '14.00'], ['2*3+4', '10.00'], ['10-2-3', '5.00'], ['8/2/2', '2.00'],
    ['10/4', '2.50'], ['100*1.13', '113.00'],
    ['0.1+0.2', '0.30'], ['10/3*3', '10.00'], ['1050+52.50', '1102.50'], ['+1102.50-25', '1077.50'],
    ['2*-3', '-6.00'], ['-25*2', '-50.00'], ['5*+3', '15.00'], ['+5', '5.00'],
    ['3x4', '12.00'], ['3X4', '12.00'], ['3×4', '12.00'], ['12÷4', '3.00'], ['5−2', '3.00'],
    ['1,000*2', '2000.00'], ['1 000 * 2', '2000.00'],
    ['1.005*1', '1.01'], ['2.675*1', '2.68'], ['-1.005*1', '-1.01'], ['7/3', '2.33'],
    ['2/3', '0.67'], ['1.0625*2', '2.13'], ['0.004*-1', '0.00'],
  ])('works out %s as %s', (input, expected) => {
    expect(plain(input)).toBe(expected)
  })

  it.each([
    ['100*', '100.00'], ['100*-', '100.00'], ['100*.', '100.00'], ['100*2.', '200.00'], ['5-', '5.00'],
  ])('ignores the unfinished end of %s', (input, expected) => {
    expect(plain(input)).toBe(expected)
  })

  it.each(['10/0', '0/0'])('reports %s as an error with nothing to commit', (input) => {
    const result = evaluateAmountExpression(input)
    expect(result).toMatchObject({ ok: false, plain: null, display: 'Error' })
    expect(result?.steps).toHaveLength(2)
  })

  it.each(['12+abc', '1.2.3', '5(3)', '+', '.', ''])('rejects %j', (input) => {
    expect(evaluateAmountExpression(input)).toBeNull()
  })

  it('lists each step for the tape', () => {
    expect(steps('100*1.13')).toEqual([{ op: '', value: '100.00' }, { op: '×', value: '1.13' }])
    expect(steps('10-2/5')?.map((step) => step.op)).toEqual(['', '−', '÷'])
    expect(steps('-25*2')?.[0]).toEqual({ op: '−', value: '25.00' })
    expect(evaluateAmountExpression('1050+52.50')?.display).toBe('1,102.50')
  })

  it('supports other precisions', () => {
    expect(plain('10/3', 4)).toBe('3.3333')
    expect(plain('1.0625*2', 4)).toBe('2.1250')
  })
})

it.each(['-25', '12.50', '1,000', '.5', '', 'abc', '*5', null, undefined])('treats %j as a plain amount', (input) => {
  expect(isAmountExpression(input)).toBe(false)
})

it.each(['+5', '100*', '3x4', '5-2', '-25*2', '1 000 * 2'])('treats %j as a sum', (input) => {
  expect(isAmountExpression(input)).toBe(true)
})

it('rounds half away from zero', () => {
  expect(roundHalfUp(2.5, 0)).toBe(3)
  expect(roundHalfUp(-2.5, 0)).toBe(-3)
  expect(roundHalfUp(1.005)).toBe(1.01)
  expect(roundHalfUp(Infinity)).toBe(Infinity)
  expect(Object.is(roundHalfUp(-0.001), 0)).toBe(true)
})

it('formats tape amounts', () => {
  expect(formatAmount(3)).toBe('3.00')
  expect(formatAmount(1.0625)).toBe('1.0625')
  expect(formatAmount(1234.5)).toBe('1,234.50')
  expect(formatAmount(Infinity)).toBe('Error')
  expect(formatAmount(-0)).toBe('0.00')
})
