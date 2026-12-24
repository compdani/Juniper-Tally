// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount, type DOMWrapper } from '@vue/test-utils'
import { defineComponent, ref } from 'vue'
import { vAmount } from './amountInput'

const submitted = vi.fn()
const changed = vi.fn()
const escaped = vi.fn()

const Host = defineComponent({
  directives: { amount: vAmount },
  setup: () => ({ amount: ref(''), submitted, changed, escaped }),
  template: `<form @submit.prevent="submitted" @keydown.esc="escaped">
    <input v-amount v-model="amount" @change="changed($event.target.value)" />
    <output>{{ amount }}</output>
  </form>`,
})

function mountHost() {
  const wrapper = mount(Host, { attachTo: document.body })
  return { wrapper, input: wrapper.get('input'), model: () => wrapper.get('output').text() }
}

const tape = () => document.querySelector<HTMLElement>('[data-testid="amount-tape"]')
const total = () => tape()?.querySelector('[data-testid="amount-tape-total"]')?.textContent

/** Unlike setValue, this does not also fire `change`, which would commit the sum. */
async function type(input: Pick<DOMWrapper<HTMLInputElement>, 'element' | 'trigger'>, value: string): Promise<void> {
  input.element.value = value
  await input.trigger('input')
}

function press(input: Element, key: string): KeyboardEvent {
  const event = new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true })
  input.dispatchEvent(event)
  return event
}

afterEach(() => {
  vi.clearAllMocks()
  document.body.innerHTML = ''
})

describe('vAmount', () => {
  it('shows each step while typing and puts the total in the field on Enter', async () => {
    const { wrapper, input, model } = mountHost()
    await type(input, '100*1.13')
    expect(tape()?.textContent).toContain('100.00')
    expect(tape()?.textContent).toContain('×1.13')
    expect(total()).toBe('=113.00')

    const enter = press(input.element, 'Enter')
    await wrapper.vm.$nextTick()
    expect(enter.defaultPrevented).toBe(true)
    expect(input.element.value).toBe('113.00')
    expect(model()).toBe('113.00')
    expect(changed).toHaveBeenLastCalledWith('113.00')
    expect(tape()).toBeNull()
    wrapper.unmount()
  })

  it('commits when leaving the field, before its own handlers read the value', async () => {
    const { wrapper, input, model } = mountHost()
    await type(input, '250/4')
    changed.mockClear()
    await input.trigger('change')
    expect(changed).toHaveBeenCalledExactlyOnceWith('62.50')
    await type(input, '1050+52.50')
    await input.trigger('blur')
    expect(model()).toBe('1102.50')
    expect(tape()).toBeNull()
    wrapper.unmount()
  })

  it('leaves plain and negative amounts alone, so Enter still submits', async () => {
    const { wrapper, input, model } = mountHost()
    for (const value of ['12.5', '-25', '']) {
      await type(input, value)
      expect(tape()).toBeNull()
      expect(press(input.element, 'Enter').defaultPrevented).toBe(false)
      await input.trigger('blur')
      expect(model()).toBe(value)
    }
    wrapper.unmount()
  })

  it('never commits a division by zero or something it cannot read', async () => {
    const { wrapper, input, model } = mountHost()
    await type(input, '10/0')
    expect(total()).toBe('=Error')
    press(input.element, 'Enter')
    expect(tape()).not.toBeNull()
    await input.trigger('blur')
    expect(model()).toBe('10/0')
    expect(tape()).toBeNull()

    await type(input, '12+abc')
    expect(tape()).toBeNull()
    await input.trigger('blur')
    expect(model()).toBe('12+abc')
    wrapper.unmount()
  })

  it('closes only the tape on the first Escape', async () => {
    const { wrapper, input } = mountHost()
    await type(input, '5+5')
    expect(press(input.element, 'Escape').defaultPrevented).toBe(true)
    expect(escaped).not.toHaveBeenCalled()
    expect(tape()).toBeNull()
    expect(input.element.value).toBe('5+5')
    press(input.element, 'Escape')
    expect(escaped).toHaveBeenCalledOnce()
    wrapper.unmount()
  })

  it('removes the tape with the field', async () => {
    const { wrapper, input } = mountHost()
    await type(input, '5+5')
    wrapper.unmount()
    expect(tape()).toBeNull()
  })
})
