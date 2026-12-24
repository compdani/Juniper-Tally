/**
 * Evaluates the sums people type into amount fields. Kept free of the DOM so it
 * can be tested on its own; `vAmount` wires it to an input.
 *
 * Grammar: standard precedence, left-associative, no parentheses, because the
 * tape is a flat list and cannot show grouping:
 *
 *   expr   := term (('+'|'-') term)*
 *   term   := factor (('*'|'/') factor)*
 *   factor := ('+'|'-')* number
 *
 * `x`, `X` and `×` also multiply, `÷` divides, and `−` (U+2212) subtracts.
 * Commas and whitespace are ignored. Only the final total is rounded, half away
 * from zero, so 10/3*3 is 10.00 and not 9.99.
 */
export interface AmountStep {
  op: string
  value: string
}

export interface AmountResult {
  /** False for a division by zero. Never commit such a result. */
  ok: boolean
  total: number
  /** The plain decimal to put in the field, or null when `ok` is false. */
  plain: string | null
  display: string
  steps: AmountStep[]
}

type Operator = '+' | '-' | '*' | '/'

const GLYPHS: Record<Operator, string> = { '+': '+', '-': '−', '*': '×', '/': '÷' }

/** A trailing operator, with an optional lone dot, while the user is still typing. */
const DANGLING = /[+\-*/]+\.?$/

function normalize(text: string | null | undefined): string {
  return (text ?? '')
    .replace(/[\s,]/g, '')
    .replace(/[×xX]/g, '*')
    .replace(/÷/g, '/')
    .replace(/−/g, '-')
}

/**
 * Whether the text is a sum and not a plain amount. A leading "+" counts as a
 * sum; otherwise an operator must follow a digit or dot, so "-25" stays a
 * negative amount.
 */
export function isAmountExpression(text: string | null | undefined): boolean {
  const normalized = normalize(text)
  return normalized.startsWith('+') || /[\d.][+\-*/]/.test(normalized)
}

/**
 * Rounds half away from zero. The epsilon lifts a scaled value that sits just
 * under an exact tie (1.005 * 100 is 100.49999999999999) back over it.
 */
export function roundHalfUp(value: number, decimals = 2): number {
  if (!Number.isFinite(value)) return value
  const factor = 10 ** decimals
  const sign = value < 0 ? -1 : 1
  const rounded = (sign * Math.round(Math.abs(value) * factor * (1 + Number.EPSILON))) / factor
  return rounded === 0 ? 0 : rounded
}

/** Groups thousands and shows at least `decimals` places, at most four. */
export function formatAmount(value: number, decimals = 2): string {
  if (!Number.isFinite(value)) return 'Error'
  return (value === 0 ? 0 : value).toLocaleString('en-US', {
    minimumFractionDigits: decimals,
    maximumFractionDigits: Math.max(decimals, 4),
  })
}

function tokenize(text: string): string[] | null {
  const token = /\d+\.?\d*|\.\d+|[+\-*/]/y
  const tokens: string[] = []
  while (token.lastIndex < text.length) {
    const match = token.exec(text)
    if (!match) return null
    tokens.push(match[0])
  }
  return tokens
}

function parse(tokens: string[], decimals: number): { total: number; steps: AmountStep[] } | null {
  const steps: AmountStep[] = []
  let position = 0
  let valid = true

  function factor(introducedBy: Operator | null): number {
    let sign = 1
    while (tokens[position] === '+' || tokens[position] === '-') {
      if (tokens[position] === '-') sign = -sign
      position++
    }
    const token = tokens[position]
    if (token === undefined || !/^[\d.]/.test(token)) {
      valid = false
      return 0
    }
    position++
    const value = sign * Number(token)
    steps.push(introducedBy === null
      ? { op: value < 0 ? '−' : '', value: formatAmount(Math.abs(value), decimals) }
      : { op: GLYPHS[introducedBy], value: formatAmount(value, decimals) })
    return value
  }

  function term(introducedBy: Operator | null): number {
    let value = factor(introducedBy)
    while (valid && (tokens[position] === '*' || tokens[position] === '/')) {
      const op = tokens[position++] as Operator
      const right = factor(op)
      value = op === '*' ? value * right : value / right
    }
    return value
  }

  let total = term(null)
  while (valid && (tokens[position] === '+' || tokens[position] === '-')) {
    const op = tokens[position++] as Operator
    const right = term(op)
    total = op === '+' ? total + right : total - right
  }
  return valid && position === tokens.length ? { total, steps } : null
}

/** Evaluates a sum, or returns null when the text is empty or not a valid one. */
export function evaluateAmountExpression(
  text: string | null | undefined,
  decimals = 2,
): AmountResult | null {
  const normalized = normalize(text).replace(DANGLING, '')
  if (normalized === '') return null
  const tokens = tokenize(normalized)
  const parsed = tokens && parse(tokens, decimals)
  if (!parsed) return null

  const total = roundHalfUp(parsed.total, decimals)
  const ok = Number.isFinite(total)
  return {
    ok,
    total,
    plain: ok ? total.toFixed(decimals) : null,
    display: formatAmount(total, decimals),
    steps: parsed.steps,
  }
}
