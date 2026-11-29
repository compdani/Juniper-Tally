// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import type { InventoryApi, ItemResult } from '@/inventory/api'
import type { StaffReport, StaffReportApi } from '@/reports/staff'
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

const history: StaffReport = {
  key: 'reports.inventory-movement',
  currency: 'USD',
  parameters: {},
  tables: [{
    key: 'movements',
    columns: [
      { key: 'date', label: 'Date', type: 'date' },
      { key: 'kind', label: 'Type', type: 'text' },
      { key: 'qty', label: 'Quantity Change', type: 'decimal' },
      { key: 'value', label: 'Value', type: 'cents' },
    ],
    rows: [{ values: { date: '2026-02-01', kind: 'purchase_receipt', qty: '12.0000', value: 8700 } }],
  }],
}

function makeFake() {
  const run = vi.fn(async () => history)
  const getItem = vi.fn(async () => item)
  return {
    run,
    getItem,
    api: { run } as unknown as Pick<StaffReportApi, 'run'>,
    itemsApi: { getItem } as unknown as Pick<InventoryApi, 'getItem'>,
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
    props: { api: fake.api, itemsApi: fake.itemsApi },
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
    expect(fake.run).toHaveBeenCalledWith('acme', 'reports.inventory-movement', { item: '7' }, expect.any(AbortSignal))
    expect(wrapper.text()).toContain('Blue widget')
    expect(wrapper.text()).toContain('WIDGET-7')
    expect(wrapper.text()).toContain('12')
    expect(wrapper.text()).toContain('7.25/unit')
    const table = wrapper.get('[data-testid="item-history-table"]')
    expect(table.text()).toContain('2026-02-01')
    expect(table.text()).toContain('purchase receipt')
    expect(table.text()).toContain('87.00')
  })

  it('shows the empty state when there are no movements', async () => {
    const fake = makeFake()
    fake.run.mockResolvedValue({ ...history, tables: [{ ...history.tables[0], rows: [] }] })
    const { wrapper } = await mountView(fake)
    expect(wrapper.get('[data-testid="item-history-empty"]').text()).toContain('No stock movements')
  })
})
