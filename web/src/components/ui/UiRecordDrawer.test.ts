// @vitest-environment happy-dom
import { mount } from '@vue/test-utils'
import { afterEach, describe, expect, it } from 'vitest'
import UiRecordDrawer from './UiRecordDrawer.vue'

afterEach(() => {
  localStorage.clear()
})

describe('UiRecordDrawer', () => {
  it('opens in modal state, toggles expanded width, and emits close on Escape or close button', async () => {
    const wrapper = mount(UiRecordDrawer, {
      attachTo: document.body,
      props: { label: 'Check #1001', title: 'Check #1001', open: false },
      slots: { default: '<p>Check details</p>' },
    })
    try {
      expect(wrapper.find('[role="dialog"]').exists()).toBe(false)

      await wrapper.setProps({ open: true })
      const dialog = wrapper.get('[role="dialog"]')
      expect(dialog.attributes('aria-label')).toBe('Check #1001')
      expect(dialog.attributes('data-expanded')).toBe('false')
      expect(wrapper.text()).toContain('Check details')

      await wrapper.get('[data-testid="record-drawer-expand"]').trigger('click')
      expect(dialog.attributes('data-expanded')).toBe('true')
      expect(localStorage.getItem('lineledger.record-drawer-expanded')).toBe('1')

      await wrapper.get('[data-testid="record-drawer-close"]').trigger('click')
      expect(wrapper.emitted('close')).toHaveLength(1)

      window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', cancelable: true }))
      expect(wrapper.emitted('close')).toHaveLength(2)

      await wrapper.setProps({ open: false })
      expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
    } finally {
      wrapper.unmount()
    }
  })

  it('defaults to expanded when defaultWide is true', async () => {
    const wrapper = mount(UiRecordDrawer, {
      attachTo: document.body,
      props: { label: 'New invoice', title: 'New invoice', open: true, defaultWide: true },
      slots: { default: '<p>Form</p>' },
    })
    try {
      expect(wrapper.get('[role="dialog"]').attributes('data-expanded')).toBe('true')
    } finally {
      wrapper.unmount()
    }
  })
})
