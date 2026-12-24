import type { Directive } from 'vue'
import { evaluateAmountExpression, isAmountExpression, type AmountResult } from '@/accounting/amountExpression'
import { i18n } from '@/i18n'
import { followPopup, positionPopup } from './anchoredPopup'

const cleanups = new WeakMap<HTMLInputElement, () => void>()

function row(className: string, op: string, value: string): HTMLElement {
  const element = document.createElement('div')
  element.className = `flex justify-between gap-6 ${className}`
  const sign = document.createElement('span')
  sign.className = 'w-3 text-muted-foreground'
  sign.textContent = op
  const amount = document.createElement('span')
  amount.className = 'tabular-nums'
  amount.textContent = value
  element.append(sign, amount)
  return element
}

function attach(input: HTMLInputElement): () => void {
  let tape: HTMLElement | null = null
  let unfollow: (() => void) | null = null

  const position = () => {
    if (tape) positionPopup(input, tape, { minWidth: 160, maxHeight: 320, end: true })
  }

  function hide(): void {
    unfollow?.()
    unfollow = null
    tape?.remove()
    tape = null
  }

  function show(result: AmountResult): void {
    if (!tape) {
      tape = document.createElement('div')
      tape.className = 'fixed inset-auto z-50 m-0 overflow-auto rounded-lg border border-border bg-card p-2 font-mono text-xs text-foreground shadow-lg'
      tape.dataset.testid = 'amount-tape'
      // The top layer keeps the tape clear of scrolling tables and open dialogs.
      tape.popover = 'manual'
      ;(input.closest('dialog') ?? document.body).append(tape)
      tape.showPopover?.()
      unfollow = followPopup(tape, position)
    }
    const total = row('mt-1 border-t border-border pt-1 font-semibold', '=', result.display)
    total.dataset.testid = 'amount-tape-total'
    total.setAttribute('aria-live', 'polite')
    const hint = document.createElement('div')
    hint.className = 'mt-1 font-sans text-muted-foreground'
    hint.textContent = i18n.global.t('amountTapeHint')
    tape.replaceChildren(...result.steps.map((step) => row('py-0.5', step.op, step.value)), total, hint)
    position()
  }

  /** Replaces a finished sum with its total. A division by zero stays as typed. */
  function commit(notifyChange: boolean): void {
    if (!isAmountExpression(input.value)) return hide()
    const result = evaluateAmountExpression(input.value)
    if (result && !result.ok) return
    hide()
    if (!result?.plain) return
    input.value = result.plain
    input.dispatchEvent(new Event('input', { bubbles: true }))
    if (notifyChange) input.dispatchEvent(new Event('change', { bubbles: true }))
  }

  const onInput = () => {
    const result = isAmountExpression(input.value) ? evaluateAmountExpression(input.value) : null
    if (result) show(result)
    else hide()
  }
  const onChange = () => commit(false)
  const onBlur = () => {
    commit(true)
    hide()
  }
  const onKeydown = (event: KeyboardEvent) => {
    if (event.isComposing) return
    if (event.key === 'Enter' && isAmountExpression(input.value)) {
      event.preventDefault()
      commit(true)
    } else if (event.key === 'Escape' && tape) {
      event.preventDefault()
      event.stopPropagation()
      hide()
    }
  }

  // Capture, so a finished sum is replaced before the field's own handlers read it.
  input.addEventListener('input', onInput, true)
  input.addEventListener('change', onChange, true)
  input.addEventListener('blur', onBlur, true)
  input.addEventListener('keydown', onKeydown, true)
  return () => {
    hide()
    input.removeEventListener('input', onInput, true)
    input.removeEventListener('change', onChange, true)
    input.removeEventListener('blur', onBlur, true)
    input.removeEventListener('keydown', onKeydown, true)
  }
}

/**
 * Lets an amount input work out sums. Typing `1050+52.50` shows a tape of the
 * steps; Enter or leaving the field replaces the sum with its total.
 */
export const vAmount: Directive<HTMLInputElement> = {
  created(input) {
    cleanups.set(input, attach(input))
  },
  beforeUnmount(input) {
    cleanups.get(input)?.()
    cleanups.delete(input)
  },
}
