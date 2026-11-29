<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { formatCents } from '@/accounting/api'
import { documentsApi } from '@/documents/api'
import AppShell from '@/components/AppShell.vue'
import Notice from '@/components/Notice.vue'
import { filterLabel, reportFilter } from '@/reports/filters'
import {
  reportDrill, reportKey, reportMessage, staffReportApi,
  type ReportCell, type ReportDefinition, type ReportQuery, type ReportTable, type StaffReport, type StaffReportApi,
} from '@/reports/staff'

const props = defineProps<{ report?: string; api?: StaffReportApi }>()
const api = props.api ?? staffReportApi
const route = useRoute()
const router = useRouter()
const company = computed(() => String(route.params.company ?? ''))
const key = computed(() => reportKey(props.report ?? String(route.params.report ?? '')))
const definition = ref<ReportDefinition>()
const result = ref<StaffReport>()
const form = ref<ReportQuery>({})
const error = ref('')
const fileError = ref('')
const loading = ref(true)
const exporting = ref(false)
const verifying = ref(false)
const auditStatus = ref('')
const auditDetail = ref('')
const reconciling = ref(false)
const reconciliationStatus = ref('')
let identified = ''
let exportRequest: AbortController | undefined

const fixed: Record<string, string> = { 'reports.sales-by-rep-detail': 'rep', 'reports.contact-statement': 'contact', 'reports.inventory-movement': 'item' }
const fields = computed(() => (definition.value?.parameters ?? []).filter((name) => {
  if (name === 'page' || name === fixed[key.value]) return false
  if (name === 'action') return form.value.view !== 'security'
  if (name === 'event') return form.value.view === 'security'
  return true
}).map((name) => ({ name, ...reportFilter(key.value, name, form.value.view) })))

function currentQuery(): ReportQuery {
  const query: ReportQuery = {}
  for (const [name, value] of Object.entries(route.query)) {
    const first = Array.isArray(value) ? value[0] : value
    if (typeof first === 'string') query[name] = first
  }
  const fixedParam = fixed[key.value]
  if (fixedParam && typeof route.params.id === 'string') query[fixedParam] = route.params.id
  return query
}

watch(() => [route.fullPath, key.value] as const, async (_, __, onCleanup) => {
  const request = new AbortController()
  onCleanup(() => request.abort())
  exportRequest?.abort()
  loading.value = true
  result.value = undefined
  error.value = ''
  fileError.value = ''
  reconciliationStatus.value = ''
  const query = currentQuery()
  form.value = { ...query }
  const slug = company.value
  const report = key.value
  const identity = `${slug}/${report}`
  if (identified !== identity) definition.value = undefined
  try {
    if (!definition.value) {
      const next = await api.definition(slug, report, request.signal)
      if (request.signal.aborted) return
      definition.value = next
      identified = identity
    }
    for (const name of definition.value.parameters) form.value[name] ??= ''
    const next = await api.run(slug, report, query, request.signal)
    if (!request.signal.aborted) {
      result.value = next
      for (const name of ['start', 'end', 'as_of'] as const) {
        if (!form.value[name] && next.parameters[name]) form.value[name] = next.parameters[name]
      }
    }
  } catch (err) {
    if (!request.signal.aborted) error.value = reportMessage(err)
  } finally {
    if (!request.signal.aborted) loading.value = false
  }
}, { immediate: true })

onBeforeUnmount(() => exportRequest?.abort())

async function applyFilters(): Promise<void> {
  const query: ReportQuery = {}
  for (const { name } of fields.value) {
    const value = String(form.value[name] ?? '').trim()
    if (value) query[name] = value
  }
  await router.push({ path: route.path, query })
}

async function reconcileSettled(): Promise<void> {
  const slug = company.value
  const report = key.value
  const currentPath = route.fullPath
  const collection = report === 'reports.open-invoices' ? 'invoices' : 'bills'
  reconciling.value = true
  reconciliationStatus.value = ''
  fileError.value = ''
  try {
    const closed = await documentsApi.reconcileSettled(slug, collection)
    if (route.fullPath !== currentPath) return
    reconciliationStatus.value = closed.cents > 0
      ? `Closed ${formatCents(closed.cents)} across ${closed.documents} documents.`
      : 'No ledger-settled balances to close.'
    const refreshed = await api.run(slug, report, currentQuery())
    if (route.fullPath === currentPath) result.value = refreshed
  } catch (err) {
    if (route.fullPath === currentPath) fileError.value = reportMessage(err)
  } finally {
    reconciling.value = false
  }
}

function changePage(page: number): void {
  if (page > 0) void router.push({ path: route.path, query: { ...route.query, page: String(page) } })
}

const page = computed(() => result.value?.parameters.page ?? 0)
const canAdvance = computed(() => {
  const limit = result.value?.parameters.per_page
  if (!limit || !result.value) return false
  return result.value.tables.some((table) => {
    const count = table.totals?.[table.key === 'entries' ? 'entry_count' : 'count'] ?? table.totals?.line_count
    return typeof count === 'number' && count > page.value * limit
  })
})

const activePeriod = computed(() => {
  const p = result.value?.parameters
  if (p?.as_of) return `As of ${p.as_of}`
  if (p?.start && p.end) return `${p.start} to ${p.end}`
  return ''
})

async function verifyChain(): Promise<void> {
  verifying.value = true
  auditStatus.value = ''
  auditDetail.value = ''
  fileError.value = ''
  try {
    const report = await api.verifyAudit(company.value)
    auditStatus.value = report.ok ? `Chain intact (${report.checked_rows} rows)` : 'Chain broken'
    auditDetail.value = report.ok ? '' : (report.issues ?? []).map((issue) => `${issue.code} at #${issue.sequence}`).join(', ')
  } catch (err) {
    auditStatus.value = ''
    fileError.value = reportMessage(err)
  } finally {
    verifying.value = false
  }
}

async function download(format: 'csv' | 'xlsx'): Promise<void> {
  const request = new AbortController()
  exportRequest = request
  fileError.value = ''
  exporting.value = true
  try {
    const file = await api.export(company.value, key.value, currentQuery(), format, request.signal)
    if (request.signal.aborted) return
    const url = URL.createObjectURL(file.blob)
    const anchor = document.createElement('a')
    anchor.href = url
    anchor.download = file.name
    anchor.click()
    window.setTimeout(() => URL.revokeObjectURL(url), 1000)
  } catch (err) {
    if (!request.signal.aborted) fileError.value = reportMessage(err)
  } finally {
    if (request === exportRequest) exporting.value = false
  }
}

function cellText(value: ReportCell | undefined, type?: string): string {
  if (value === null || value === undefined) return '—'
  if (type === 'cents' && typeof value === 'number') return formatCents(value)
  if (typeof value === 'boolean') return value ? 'Yes' : 'No'
  if (Array.isArray(value)) return value.join(', ')
  return String(value)
}

function extraTotals(table: ReportTable) {
  return Object.entries(table.totals ?? {}).filter(([key]) => !table.columns.some((column) => column.key === key))
}

function totalText(key: string, value: ReportCell) {
  const money = key.endsWith('_cents') || ['opening', 'page_opening', 'closing', 'net', 'total_debit', 'total_credit'].includes(key)
  return cellText(value, money ? 'cents' : undefined)
}
</script>

<template>
  <AppShell>
    <RouterLink :to="`/${company}/reports`" class="text-sm font-medium text-primary hover:underline">Reports</RouterLink>
    <div class="mt-2 flex flex-wrap items-start justify-between gap-3">
      <div>
        <h1 class="text-2xl font-semibold">{{ definition?.label ?? 'Report' }}</h1>
        <p v-if="result" class="mt-1 text-sm text-muted-foreground">
          {{ [activePeriod, result.currency].filter(Boolean).join(' · ') }}
        </p>
      </div>
      <div v-if="result" class="flex flex-wrap gap-2">
        <button v-if="key === 'reports.audit-log'" type="button" :disabled="verifying"
          class="rounded-md border border-border bg-card px-3 py-2 text-sm disabled:opacity-50" data-testid="verify-chain" @click="verifyChain">
          Verify chain
        </button>
        <span v-if="auditStatus" class="self-center rounded-md bg-muted px-3 py-2 text-sm" data-testid="audit-status">
          {{ auditStatus }}<template v-if="auditDetail"> — {{ auditDetail }}</template>
        </span>
        <button v-if="key === 'reports.open-invoices' || key === 'reports.open-bills'" type="button" :disabled="reconciling"
          class="rounded-md border border-border bg-card px-3 py-2 text-sm disabled:opacity-50" @click="reconcileSettled">
          Close settled balances
        </button>
        <button v-if="key !== 'reports.audit-log'" type="button" :disabled="exporting" class="rounded-md border border-border bg-card px-3 py-2 text-sm disabled:opacity-50" @click="download('csv')">
          Export CSV
        </button>
        <button v-if="key !== 'reports.audit-log'" type="button" :disabled="exporting" class="rounded-md border border-border bg-card px-3 py-2 text-sm disabled:opacity-50" @click="download('xlsx')">
          Export XLSX
        </button>
        <RouterLink
          v-if="definition?.printable"
          :to="{ name: 'report-print', params: { company, reportKey: key }, query: route.query }"
          class="rounded-md border border-border bg-card px-3 py-2 text-sm"
        >Print PDF</RouterLink>
        <RouterLink
          v-if="['reports.income-statement', 'reports.balance-sheet', 'reports.cash-flow'].includes(key)"
          :to="`/${company}/reports/${key.replace('reports.', '')}/sections`"
          class="rounded-md border border-border bg-card px-3 py-2 text-sm"
          data-testid="report-sections-link"
        >Sections</RouterLink>
      </div>
    </div>

    <form v-if="fields.length" class="mt-5 flex flex-wrap items-end gap-3 rounded-lg border border-border bg-card p-4" @submit.prevent="applyFilters">
      <label v-for="field in fields" :key="field.name" class="grid gap-1 text-sm font-medium">
        {{ field.label }}
        <select v-if="field.options" v-model="form[field.name]" :name="field.name" class="rounded-md border border-border bg-background px-3 py-2">
          <option value="">Default</option>
          <option v-for="(label, value) in field.options" :key="value" :value="value">{{ label }}</option>
        </select>
        <input
          v-else
          v-model="form[field.name]"
          :name="field.name"
          :type="field.type ?? 'text'"
          :min="field.min"
          :step="field.step"
          class="min-w-0 rounded-md border border-border bg-background px-3 py-2"
        />
      </label>
      <button type="submit" class="rounded-md bg-primary px-4 py-2 text-sm font-medium text-primary-foreground">Run report</button>
    </form>

    <Notice v-if="reconciliationStatus" class="mt-4" kind="status" :message="reconciliationStatus" />
    <Notice class="mt-4" kind="error" :message="error || fileError" />
    <p v-if="loading" class="mt-4 text-sm text-muted-foreground" role="status">Loading report…</p>

    <section v-for="table in result?.tables ?? []" :key="table.key" class="mt-6">
      <h2 v-if="result && result.tables.length > 1" class="mb-2 text-lg font-semibold">{{ table.label || filterLabel(table.key) }}</h2>
      <div class="overflow-x-auto rounded-lg border border-border bg-card">
        <table class="min-w-full whitespace-nowrap text-sm" :aria-label="table.label || filterLabel(table.key)">
          <thead class="bg-muted text-left">
            <tr>
              <th v-for="column in table.columns" :key="column.key" scope="col" class="px-3 py-2 font-medium"
                :class="{ 'text-right': column.type === 'cents' }">{{ column.label }}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-border">
            <tr v-for="(row, index) in table.rows" :key="index">
              <td v-for="column in table.columns" :key="column.key" class="px-3 py-2"
                :class="{ 'text-right tabular-nums': column.type === 'cents' }">
                <RouterLink
                  v-if="reportDrill(company, row.drills?.[column.key])"
                  :to="reportDrill(company, row.drills?.[column.key])!"
                  class="text-primary underline underline-offset-2"
                >{{ cellText(row.values[column.key], column.type) }}</RouterLink>
                <template v-else>{{ cellText(row.values[column.key], column.type) }}</template>
              </td>
            </tr>
            <tr v-if="table.rows.length === 0">
              <td :colspan="table.columns.length" class="px-3 py-4 text-muted-foreground">No matching records.</td>
            </tr>
          </tbody>
          <tfoot v-if="table.columns.some((column) => table.totals?.[column.key] !== undefined)" class="border-t border-border bg-muted font-medium">
            <tr>
              <td v-for="(column, index) in table.columns" :key="column.key" class="px-3 py-2"
                :class="{ 'text-right tabular-nums': column.type === 'cents' }">
                {{ table.totals?.[column.key] !== undefined ? cellText(table.totals[column.key], column.type) : index === 0 ? 'Total' : '' }}
              </td>
            </tr>
          </tfoot>
        </table>
      </div>
      <dl v-if="extraTotals(table).length" class="mt-2 flex flex-wrap gap-x-5 gap-y-1 text-sm">
        <div v-for="[name, value] in extraTotals(table)" :key="name" class="flex gap-2">
          <dt class="text-muted-foreground">{{ filterLabel(name.replace(/_cents$/, '')) }}</dt>
          <dd class="font-medium tabular-nums">{{ totalText(name, value) }}</dd>
        </div>
      </dl>
    </section>

    <nav v-if="page && (page > 1 || canAdvance)" class="mt-5 flex items-center gap-3 text-sm" aria-label="Report pages">
      <button type="button" :disabled="page <= 1" class="rounded-md border border-border px-3 py-2 disabled:opacity-50" @click="changePage(page - 1)">Previous</button>
      <span>Page {{ page }}</span>
      <button type="button" :disabled="!canAdvance" class="rounded-md border border-border px-3 py-2 disabled:opacity-50" @click="changePage(page + 1)">Next</button>
    </nav>
  </AppShell>
</template>
