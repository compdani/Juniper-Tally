// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import type { ItemHistoryPage, ItemResult } from '@/inventory/api'
import ItemHistoryView from './ItemHistoryView.vue'

afterEach(() => {
  vi.restoreAllMocks()
  vi.clearAllMocks()
})

const item: ItemResult = {
  id: 7,
  item_category_id: 0,
  sku: 'WIDGET-7',
  name: 'Blue widget',
  description: '',
  type: 'inventory',
  track_inventory: true,
  income_account_id: 1,
  expense_account_id: 2,
  inventory_asset_account_id: 3,
  cogs_account_id: 4,
  default_price_cents: 1500,
  reorder_point: '0',
  qty_on_hand: '12.0000',
  avg_cost_cents: 725,
  active: true,
  created: '',
  updated: '',
}

const history: ItemHistoryPage = {
  items: [{
    id: 13, movement_date: '2026-02-01', source: 'StockAdjustment', source_id: 9,
    qty_change: '-12.0000', unit_cost_cents: 725, value_cents: -8700,
    notes: 'Void of adjustment ADJ-9', reversal: true,
  }],
  meta: { page: 1, per_page: 50, total: 51, total_pages: 2 },
}

function makeFake() {
  return {
    getItemHistory: vi.fn(async () => history),
    getItem: vi.fn(async () => item),
  }
}

async function mountView(fake: ReturnType<typeof makeFake>) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/:company/inventory', name: 'inventory', component: { template: '<div />' } },
      { path: '/:company/inventory/items/:id', name: 'inventory-item-history', component: ItemHistoryView },
    ],
  })
  await router.push('/acme/inventory/items/7')
  await router.isReady()
  const wrapper = mount(ItemHistoryView, {
    props: { itemsApi: fake },
    global: { plugins: [router], stubs: { AppShell: { template: '<main><slot /></main>' } } },
  })
  await flushPromises()
  return { wrapper, router }
}

describe('ItemHistoryView', () => {
  it('shows item quantities, cost and its movements', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake)

    expect(fake.getItem).toHaveBeenCalledWith('acme', 7)
    expect(fake.getItemHistory).toHaveBeenCalledWith('acme', 7, 1, expect.any(AbortSignal))
    expect(wrapper.text()).toContain('Blue widget')
    expect(wrapper.text()).toContain('WIDGET-7')
    expect(wrapper.text()).toContain('12')
    expect(wrapper.text()).toContain('7.25/unit')
    const table = wrapper.get('[data-testid="item-history-table"]')
    expect(table.text()).toContain('2026-02-01')
    expect(table.text()).toContain('StockAdjustment #9')
    expect(table.text()).toContain('Reversal')
    expect(table.text()).toContain('Void of adjustment ADJ-9')
    await wrapper.findAll('button').find((button) => button.text() === 'Next')?.trigger('click')
    await flushPromises()
    expect(fake.getItemHistory).toHaveBeenLastCalledWith('acme', 7, 2, expect.any(AbortSignal))
    expect(table.text()).toContain('87.00')
  })

  it('shows the empty state when there are no movements', async () => {
    const fake = makeFake()
    fake.getItemHistory.mockResolvedValue({ ...history, items: [] })
    const { wrapper } = await mountView(fake)
    expect(wrapper.get('[data-testid="item-history-empty"]').text()).toContain('No movements yet')
  })
})
