// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'

const charts = vi.hoisted(() => [] as Array<{ destroy: ReturnType<typeof vi.fn> }>)

vi.mock('chart.js', () => {
  class Chart {
    static register = vi.fn()
    destroy = vi.fn()
    constructor() {
      charts.push(this)
    }
  }
  const part = {}
  return {
    Chart,
    BarController: part,
    BarElement: part,
    CategoryScale: part,
    Legend: part,
    LinearScale: part,
    Tooltip: part,
  }
})

import UiChartPanel from './UiChartPanel.vue'

afterEach(() => {
  charts.length = 0
  vi.restoreAllMocks()
})

const series = [{ label: 'Revenue', cents: [1000, 2000], color: '#000' }]

describe('UiChartPanel', () => {
  it('destroys the chart when the canvas goes away, not only when it is redrawn', async () => {
    vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue({} as never)
    const wrapper = mount(UiChartPanel, {
      props: { title: 'Sales', period: '2026', currency: 'USD', labels: ['Jan', 'Feb'], series },
    })
    await flushPromises()
    expect(charts).toHaveLength(1)

    // No data: the canvas leaves the DOM and draw() returns early.
    await wrapper.setProps({ series: [] })
    await flushPromises()
    expect(charts[0]!.destroy).toHaveBeenCalledTimes(1)

    wrapper.unmount()
    // Unmounting after the early return must not destroy the same chart twice.
    expect(charts[0]!.destroy).toHaveBeenCalledTimes(1)
  })
})
