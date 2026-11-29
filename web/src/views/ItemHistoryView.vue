<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { formatCents } from '@/accounting/api'
import AppShell from '@/components/AppShell.vue'
import Notice from '@/components/Notice.vue'
import { inventoryApi, type InventoryApi, type ItemResult } from '@/inventory/api'
import { reportMessage, staffReportApi, type ReportCell, type StaffReportApi, type StaffReport } from '@/reports/staff'

const props = defineProps<{
  api?: Pick<StaffReportApi, 'run'>
  itemsApi?: Pick<InventoryApi, 'getItem'>
}>()
const api = props.api ?? staffReportApi
const itemsApi = props.itemsApi ?? inventoryApi
const route = useRoute()
const company = computed(() => String(route.params.company ?? ''))
const itemId = computed(() => String(route.params.id ?? ''))
const item = ref<ItemResult>()
const report = ref<StaffReport>()
const loading = ref(true)
const error = ref('')

function quantity(value: string | undefined): string {
  if (!value) return '0'
  return String(Number(value))
}

function cellText(value: ReportCell | undefined, type?: string): string {
  if (value === null || value === undefined) return '—'
  if (type === 'cents' && typeof value === 'number') return formatCents(value)
  if (typeof value === 'boolean') return value ? 'Yes' : 'No'
  if (Array.isArray(value)) return value.join(', ')
  return String(value)
}

watch([company, itemId], async ([slug, id], _, onCleanup) => {
  const request = new AbortController()
  onCleanup(() => request.abort())
  if (!slug || !id) return
  loading.value = true
  error.value = ''
  try {
    const [loaded, history] = await Promise.all([
      itemsApi.getItem(slug, Number(id)),
      api.run(slug, 'reports.inventory-movement', { item: id }, request.signal),
    ])
    if (request.signal.aborted) return
    item.value = loaded
    report.value = history
  } catch (err) {
    if (!request.signal.aborted) error.value = reportMessage(err)
  } finally {
    if (!request.signal.aborted) loading.value = false
  }
}, { immediate: true })
</script>

<template>
  <AppShell>
    <RouterLink :to="`/${company}/inventory`" class="text-sm font-medium text-primary hover:underline">Back to inventory</RouterLink>
    <Notice v-if="error" class="mt-4" kind="error" :message="error" />
    <p v-if="loading" class="mt-4 text-sm text-muted-foreground" role="status">Loading item history…</p>

    <template v-else-if="item">
      <div class="mt-4 flex flex-wrap items-start justify-between gap-4">
        <div>
          <h1 class="text-2xl font-semibold">{{ item.name }}</h1>
          <p class="mt-1 text-sm text-muted-foreground">
            {{ item.sku || '—' }}
            <span v-if="!item.track_inventory" class="ml-2 rounded bg-muted px-2 py-0.5 text-xs">Not tracked</span>
          </p>
        </div>
        <div class="text-right">
          <p class="text-xl font-semibold tabular-nums">{{ quantity(item.qty_on_hand) }}</p>
          <p class="text-sm text-muted-foreground">on hand @ {{ formatCents(item.avg_cost_cents) }}/unit</p>
        </div>
      </div>

      <p v-if="!report || report.tables.every((table) => table.rows.length === 0)" class="mt-6 text-sm text-muted-foreground" data-testid="item-history-empty">
        No stock movements.
      </p>
      <section v-for="table in report?.tables ?? []" :key="table.key" class="mt-6">
        <div class="overflow-x-auto rounded-lg border border-border bg-card">
          <table class="min-w-full whitespace-nowrap text-sm" data-testid="item-history-table">
            <thead class="bg-muted text-left">
              <tr>
                <th v-for="column in table.columns" :key="column.key" scope="col" class="px-3 py-2 font-medium"
                  :class="{ 'text-right': column.type === 'cents' || column.type === 'decimal' }">
                  {{ column.label }}
                </th>
              </tr>
            </thead>
            <tbody class="divide-y divide-border">
              <tr v-for="(row, index) in table.rows" :key="index">
                <td v-for="column in table.columns" :key="column.key" class="px-3 py-2"
                  :class="{ 'text-right tabular-nums': column.type === 'cents' || column.type === 'decimal' }">
                  <template v-if="column.key === 'kind' && typeof row.values[column.key] === 'string'">
                    {{ String(row.values[column.key]).replace(/_/g, ' ') }}
                  </template>
                  <template v-else>{{ cellText(row.values[column.key], column.type) }}</template>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>
    </template>
  </AppShell>
</template>
