// @vitest-environment happy-dom
import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { defineComponent, ref } from 'vue'
import UiAccountCombo from './UiAccountCombo'
import UiContactCombo from './UiContactCombo'
import UiItemCombo from './UiItemCombo'

describe('searchable pickers', () => {
  it('searches labels and codes, skips disabled rows, selects the typed ID, and keeps focus', async () => {
    const model = ref(0)
    const component = defineComponent({
      components: { UiAccountCombo },
      setup: () => ({
        model,
        options: [
          { value: 0, label: 'Select an account', disabled: true },
          { value: 3, label: 'Consulting', search: '4100' },
          { value: 4, label: 'Rent', search: '5100' },
        ],
      }),
      template: '<UiAccountCombo v-model="model" :options="options" aria-label="Account" />',
    })
    const wrapper = mount(component, { attachTo: document.body })
    try {
      const input = wrapper.get('input')
      input.element.focus()
      await input.trigger('keydown', { key: 'ArrowDown' })
      const first = wrapper.get('#' + input.attributes('aria-activedescendant'))
      expect(first.text()).toBe('Consulting')
      await input.setValue('5100')
      expect(wrapper.findAll('[role="option"]').map((option) => option.text())).toEqual(['Rent'])
      await input.trigger('keydown', { key: 'ArrowDown' })
      await input.trigger('keydown', { key: 'Enter' })
      expect(model.value).toBe(4)
      expect(input.element.value).toBe('Rent')
      expect(input.attributes('aria-expanded')).toBe('false')
      expect(document.activeElement).toBe(input.element)
    } finally {
      wrapper.unmount()
    }
  })

  it('only offers creation for a new name, retains edits, and clears the name on cancel', async () => {
    const model = ref<number | null>(9)
    const name = ref('')
    const component = defineComponent({
      components: { UiContactCombo },
      setup: () => ({ model, name, options: [{ value: null, label: 'Select a customer' }, { value: 9, label: 'Maple Studio' }] }),
      template: '<UiContactCombo v-model="model" v-model:new-name="name" :options="options" create-label="customer" />',
    })
    const wrapper = mount(component)
    const input = wrapper.get('input')
    await input.setValue('  maple STUDIO  ')
    expect(wrapper.findAll('[role="option"]').map((option) => option.text())).toEqual(['Maple Studio'])
    await input.setValue('  River Studio  ')
    await input.trigger('keydown', { key: 'ArrowDown' })
    await input.trigger('keydown', { key: 'Enter' })
    expect(model.value).toBeNull()
    expect(name.value).toBe('River Studio')
    await input.setValue('River Design Studio')
    expect(name.value).toBe('River Design Studio')
    await wrapper.get('[aria-label="Cancel new name"]').trigger('click')
    expect(name.value).toBe('')
    await wrapper.get('[role="option"][data-value="9"]').trigger('click')
    expect(model.value).toBe(9)
    expect(input.element.value).toBe('Maple Studio')
  })

  it('restores the selected item on Escape and never publishes the search text', async () => {
    const wrapper = mount(UiItemCombo, {
      props: { modelValue: 'stamp', options: [{ value: 'stamp', label: 'Postage stamp' }] },
    })
    const input = wrapper.get('input')
    await input.setValue('envelope')
    expect(wrapper.get('[role="listbox"]').text()).toContain('No matches found.')
    await input.trigger('keydown', { key: 'Escape' })
    expect(wrapper.find('[role="listbox"]').exists()).toBe(false)
    expect(input.element.value).toBe('Postage stamp')
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
  })
})
