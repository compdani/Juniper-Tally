<script setup lang="ts">
import UiDropdown from '@/components/ui/UiDropdown.vue'
import UiIcon from '@/components/ui/UiIcon.vue'
import UiModal from '@/components/ui/UiModal.vue'
import UiPageHeader from '@/components/ui/UiPageHeader.vue'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { formatCents } from '@/accounting/api'
import { clientFor } from '@/auth/clients'
import AppShell from '@/components/AppShell.vue'
import Notice from '@/components/Notice.vue'
import DocumentPrintButton from '@/components/DocumentPrintButton.vue'
import { createStaffReportApi, type ReportTable, type StaffReportApi } from '@/reports/staff'
import { ReportsApiError } from '@/reports/api'
import { invoiceSettingsApi } from '@/companies/invoiceSettings'

const props = defineProps<{ api?: StaffReportApi }>()
const api = props.api ?? createStaffReportApi()
const { t } = useI18n()
const route = useRoute()

const slug = computed(() => (typeof route.params.company === 'string' ? route.params.company : ''))
const contactId = computed(() => Number(route.params.id))

const presets = {
  custom: 'Custom',
  this_month: 'This Month',
  this_month_to_date: 'This Month-to-date',
  this_fiscal_quarter: 'This Fiscal Quarter',
  this_fiscal_quarter_to_date: 'This Fiscal Quarter-to-date',
  this_fiscal_year: 'This Fiscal Year',
  this_fiscal_year_to_date: 'This Fiscal Year-to-date',
  last_month: 'Last Month',
  last_fiscal_quarter: 'Last Fiscal Quarter',
  last_fiscal_year: 'Last Fiscal Year',
  last_fiscal_year_to_date: 'Last Fiscal Year-to-date',
  all: 'All',
}

function defaultPreset(kind: 'open' | 'activity'): keyof typeof presets {
  return kind === 'open' ? 'all' : 'this_fiscal_year_to_date'
}

const columnsOpen = ref(false)
const emailOpen = ref(false)
const type = ref<'open' | 'activity'>('open')
const preset = ref<keyof typeof presets>('all')
const start = ref('')
const end = ref('')
const dates = computed(() => {
  const query: Record<string, string> = { range: preset.value }
  if (preset.value === 'custom') {
    query.start = start.value
    query.end = end.value
  }
  return query
})
const tables = ref<ReportTable[]>([])
const loading = ref(false)
const loadError = ref('')
const statusText = ref('')
const errorText = ref('')
const sending = ref(false)
const toEmail = ref('')
const ccEmail = ref('')
const ccSelf = ref(false)
const message = ref(t('statementMessage'))

const statementColumns = ref<Record<string, string[]>>({
  'open-invoices': ['memo', 'due_date', 'original'],
  activity: ['type', 'memo'],
})

const optionalColumns = computed(() =>
  statementColumnDefinitions.value
    .filter((column) => !column.fixed)
    .map((column) => ({ key: column.key, label: t(column.labelKey) })),
)

const activeColumnKeys = computed({
  get: () =>
    type.value === 'open'
      ? statementColumns.value['open-invoices'] ?? []
      : statementColumns.value.activity ?? [],
  set: (keys: string[]) => {
    statementColumns.value = {
      ...statementColumns.value,
      [type.value === 'open' ? 'open-invoices' : 'activity']: keys,
    }
  },
})

type StatementColumnFormat = 'text' | 'date' | 'cents' | 'number'

interface StatementColumnDefinition {
  key: string
  reportKey: string
  labelKey: string
  format: StatementColumnFormat
  numeric: boolean
  fixed: boolean
}

// Laravel's StatementColumns registry. The preview and the PDF share the same
// keys, so this is also the order the PDF prints.
const statementColumnDefinitions = computed<StatementColumnDefinition[]>(() =>
  type.value === 'open'
    ? [
        { key: 'invoice_date', reportKey: 'invoice_date', labelKey: 'statementColumnDate', format: 'date', numeric: false, fixed: true },
        { key: 'invoice_no', reportKey: 'invoice_no', labelKey: 'statementColumnInvoiceNumber', format: 'text', numeric: false, fixed: true },
        { key: 'po', reportKey: 'customer_po', labelKey: 'statementColumnPo', format: 'text', numeric: false, fixed: false },
        { key: 'memo', reportKey: 'memo', labelKey: 'statementColumnMemo', format: 'text', numeric: false, fixed: false },
        { key: 'terms', reportKey: 'terms', labelKey: 'statementColumnTerms', format: 'text', numeric: false, fixed: false },
        { key: 'due_date', reportKey: 'due_date', labelKey: 'statementColumnDueDate', format: 'date', numeric: false, fixed: false },
        { key: 'days_past_due', reportKey: 'days_past_due', labelKey: 'statementColumnDaysPastDue', format: 'number', numeric: true, fixed: false },
        { key: 'original', reportKey: 'total', labelKey: 'statementColumnOriginal', format: 'cents', numeric: true, fixed: false },
        { key: 'paid', reportKey: 'paid', labelKey: 'statementColumnPaid', format: 'cents', numeric: true, fixed: false },
        { key: 'balance', reportKey: 'balance', labelKey: 'statementColumnBalance', format: 'cents', numeric: true, fixed: true },
      ]
    : [
        { key: 'date', reportKey: 'date', labelKey: 'statementColumnDate', format: 'date', numeric: false, fixed: true },
        { key: 'type', reportKey: 'type', labelKey: 'statementColumnType', format: 'text', numeric: false, fixed: false },
        { key: 'doc_no', reportKey: 'doc_no', labelKey: 'statementColumnDocument', format: 'text', numeric: false, fixed: true },
        { key: 'po', reportKey: 'customer_po', labelKey: 'statementColumnPo', format: 'text', numeric: false, fixed: false },
        { key: 'memo', reportKey: 'memo', labelKey: 'statementColumnMemo', format: 'text', numeric: false, fixed: false },
        { key: 'charges', reportKey: 'debit', labelKey: 'statementColumnCharges', format: 'cents', numeric: true, fixed: true },
        { key: 'payments', reportKey: 'credit', labelKey: 'statementColumnPayments', format: 'cents', numeric: true, fixed: true },
        { key: 'running', reportKey: 'running', labelKey: 'statementColumnBalance', format: 'cents', numeric: true, fixed: true },
      ],
)

const visibleStatementColumns = computed(() => {
  const chosen = new Set(activeColumnKeys.value)
  return statementColumnDefinitions.value
    .filter((column) => column.fixed || chosen.has(column.key))
    .map((column) => ({ ...column, label: t(column.labelKey) }))
})

const printPath = computed(
  () => {
    const query = new URLSearchParams({ ...dates.value, type: type.value })
    query.set('cols', activeColumnKeys.value.length ? activeColumnKeys.value.join(',') : 'none')
    return `customers/${contactId.value}/statement/print?` + query.toString()
  },
)
const downloadPath = computed(() => printPath.value.replace('/statement/print', '/statement/download'))

async function load(signal: AbortSignal): Promise<void> {
  loading.value = true
  loadError.value = ''
  errorText.value = ''
  try {
    const query: Record<string, string> = {
      ...dates.value,
      kind: 'ar',
      type: type.value === 'open' ? 'open-invoices' : 'activity',
    }
    const report = await api.statement(slug.value, contactId.value, query, signal)
    if (signal.aborted) return
    tables.value = report.tables
    if (preset.value !== 'custom') {
      start.value = report.parameters?.start || (preset.value === 'all' ? '1970-01-01' : '')
      end.value = report.parameters?.end ?? ''
    }
  } catch (err) {
    if (signal.aborted) return
    loadError.value =
      err instanceof ReportsApiError ? err.message : t('statementNoRows')
  } finally {
    if (!signal.aborted) loading.value = false
  }
}

async function send(): Promise<void> {
  sending.value = true
  errorText.value = ''
  statusText.value = ''
  try {
    const headers = new Headers({ Accept: 'application/json', 'Content-Type': 'application/json' })
    const token = clientFor('staff').authStore.token
    if (token) headers.set('Authorization', `Bearer ${token}`)
    const response = await fetch(
      `/api/lineledger/companies/${encodeURIComponent(slug.value)}/customers/${contactId.value}/statement/email`,
      {
        method: 'POST',
        headers,
        body: JSON.stringify({
          type: type.value,
          ...dates.value,
          cols: activeColumnKeys.value.join(',') || 'none',
          cc_self: ccSelf.value,
          to: toEmail.value.trim(),
          cc: ccEmail.value.trim(),
          message: message.value,
        }),
      },
    )
    if (!response.ok) {
      const payload = (await response.json().catch(() => null)) as { message?: string } | null
      throw new Error(payload?.message || t('statementNoRows'))
    }
    statusText.value = t('statementSent')
    emailOpen.value = false
  } catch (err) {
    errorText.value = err instanceof Error ? err.message : t('statementNoRows')
  } finally {
    sending.value = false
  }
}

function cell(value: unknown): string {
  if (typeof value === 'number') return formatCents(value)
  if (value === null || value === undefined) return ''
  return String(value)
}

function cellFor(column: StatementColumnDefinition, value: unknown): string {
  if (column.format === 'cents') {
    return typeof value === 'number' ? formatCents(value) : ''
  }
  if (column.format === 'number') {
    return typeof value === 'number' ? String(Math.trunc(value)) : ''
  }
  if (column.format === 'date') {
    if (typeof value !== 'string' || !/^\d{4}-\d{2}-\d{2}$/.test(value)) {
      return value === null || value === undefined ? '' : String(value)
    }
    const [year, month, day] = value.split('-')
    return `${Number(month)}/${Number(day)}/${year}`
  }
  return cell(value)
}

function summaryLabel(values: Record<string, unknown>): string {
  const label = values.label
  return typeof label === 'string' && label ? label : ''
}

function statementTotal(totals: Record<string, unknown>): unknown {
  if (type.value === 'open') {
    return totals.total_due ?? totals.balance_forward ?? 0
  }
  return totals.closing ?? 0
}

function totalLabel(totals: Record<string, unknown>): string {
  const total = statementTotal(totals)
  if (typeof total === 'number' && total < 0) return t('statementCreditBalance')
  return type.value === 'open' ? t('statementTotalDue') : t('statementBalanceDue')
}

watch(type, (kind, previous) => {
  if (preset.value === defaultPreset(previous)) preset.value = defaultPreset(kind)
}, { flush: 'sync' })

watch(() => route.fullPath, () => {
  type.value = route.query.type === 'activity' ? 'activity' : 'open'
  const range = route.query.range
  preset.value = typeof range === 'string' && range !== 'custom' && Object.hasOwn(presets, range)
    ? range as keyof typeof presets
    : defaultPreset(type.value)
  if (typeof route.query.start === 'string' && typeof route.query.end === 'string') {
    start.value = route.query.start
    end.value = route.query.end
    if (typeof range !== 'string' || range === 'custom') preset.value = 'custom'
  }
}, { immediate: true })

watch([type, dates, slug, contactId], (_, __, onCleanup) => {
  const request = new AbortController()
  onCleanup(() => request.abort())
  void load(request.signal)
}, { immediate: true })

watch(slug, () => {
  void invoiceSettingsApi
    .forDocuments(slug.value)
    .then((settings) => {
      if (settings.statement_columns) {
        statementColumns.value = {
          'open-invoices':
            settings.statement_columns['open-invoices'] ?? statementColumns.value['open-invoices'],
          activity: settings.statement_columns.activity ?? statementColumns.value.activity,
        }
      }
    })
    .catch(() => {
      // The picker keeps the registry defaults when settings cannot load.
    })
}, { immediate: true })
</script>

<template>
  <AppShell>
    <RouterLink :to="`/${slug}/customers`" class="mb-2 inline-flex items-center gap-1 text-sm text-muted-foreground hover:underline">
      <UiIcon name="chevron-left" /> Customers
    </RouterLink>
    <UiPageHeader :title="t('statementTitle')" :description="t('statementIntro')">
      <div class="flex flex-wrap gap-2">
        <div @keydown.esc.stop="columnsOpen = false">
        <UiDropdown :open="columnsOpen" end @toggle="columnsOpen = !columnsOpen" @close="columnsOpen = false">
          <template #trigger="{ expanded }">
            <button type="button" class="ui-button ui-button-ghost" data-testid="statement-columns-button"
              :aria-expanded="expanded" @click="columnsOpen = !columnsOpen" @keydown.esc.stop="columnsOpen = false"
            >
              <UiIcon name="table-cells" /> Columns <UiIcon name="chevron-down" />
            </button>
          </template>
          <fieldset class="grid gap-1 p-2" data-testid="statement-column-picker">
            <legend class="sr-only">{{ t('statementColumnsTitle') }}</legend>
            <label v-for="column in optionalColumns" :key="column.key" class="flex items-center gap-2 text-sm">
              <input v-model="activeColumnKeys" type="checkbox" :value="column.key" :data-testid="`statement-column-${column.key}`" />
              {{ column.label }}
            </label>
          </fieldset>
        </UiDropdown>
        </div>
        <DocumentPrintButton :company="slug" :path="printPath" label="View PDF" data-testid="statement-print" />
        <DocumentPrintButton :company="slug" :path="downloadPath" :label="t('statementDownload')" download data-testid="statement-download" />
        <button type="button" class="ui-button ui-button-primary" data-testid="statement-email-open" @click="emailOpen = true">
          <UiIcon name="envelope" /> Email…
        </button>
      </div>
    </UiPageHeader>

    <div class="mt-4 space-y-3">
      <Notice v-if="loadError" kind="error" :message="loadError" />
      <Notice v-if="errorText" kind="error" :message="errorText" />
      <Notice v-if="statusText" kind="status" :message="statusText" />
    </div>

    <div class="mt-6 grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
      <label class="text-sm font-medium">
        {{ t('statementType') }}
        <select v-model="type" data-testid="statement-type" class="ui-field px-3 py-2">
          <option value="open">{{ t('statementTypeOpen') }}</option>
          <option value="activity">{{ t('statementTypeActivity') }}</option>
        </select>
      </label>
      <label class="text-sm font-medium">
        Date range
        <select v-model="preset" data-testid="statement-range" class="ui-field px-3 py-2">
          <option v-for="(label, key) in presets" :key="key" :value="key">{{ label }}</option>
        </select>
      </label>
      <label class="text-sm font-medium">
        {{ t('statementFrom') }}
        <input v-model="start" type="date" data-testid="statement-start" class="ui-field px-3 py-2" @input="preset = 'custom'" />
      </label>
      <label class="text-sm font-medium">
        {{ t('statementTo') }}
        <input v-model="end" type="date" data-testid="statement-end" @input="preset = 'custom'" class="ui-field px-3 py-2" />
      </label>
    </div>

    <p v-if="loading" class="mt-6 text-sm text-muted-foreground">{{ t('statementLoading') }}</p>
    <div v-else class="mt-6 space-y-6">
      <section v-for="table in tables" :key="table.key" class="ui-card overflow-x-auto">
        <table class="ui-table" data-testid="statement-preview">
          <thead class="bg-muted">
            <tr>
              <th
                v-for="column in visibleStatementColumns"
                :key="column.key"
                class="px-3 py-2"
                :class="column.numeric ? 'text-right' : 'text-left'"
                :data-testid="`statement-column-header-${column.key}`"
              >
                {{ column.label }}
              </th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="!table.rows.length">
              <td :colspan="visibleStatementColumns.length" class="px-3 py-6 text-center text-muted-foreground">{{ t('statementNoRows') }}</td>
            </tr>
            <tr v-for="(row, index) in table.rows" :key="index" class="border-t border-border">
              <template v-if="summaryLabel(row.values)">
                <td :colspan="visibleStatementColumns.length - 1" class="px-3 py-2 italic text-muted-foreground">
                  {{ summaryLabel(row.values) }}
                </td>
                <td class="px-3 py-2 whitespace-nowrap text-right font-mono">
                  {{ cell(row.values.balance ?? row.values.total) }}
                </td>
              </template>
              <template v-else>
                <td
                  v-for="column in visibleStatementColumns"
                  :key="column.key"
                  class="px-3 py-2"
                  :class="column.numeric ? 'whitespace-nowrap text-right font-mono' : ''"
                >
                  {{ cellFor(column, row.values[column.reportKey]) }}
                </td>
              </template>
            </tr>
          </tbody>
          <tfoot v-if="table.totals">
            <tr class="border-t border-border font-medium">
              <td :colspan="visibleStatementColumns.length - 1" class="px-3 py-2 text-right">
                {{ totalLabel(table.totals) }}
              </td>
              <td class="px-3 py-2 whitespace-nowrap text-right font-mono" data-testid="statement-total">
                {{ cell(statementTotal(table.totals)) }}
              </td>
            </tr>
          </tfoot>
        </table>
      </section>
    </div>

    <UiModal v-if="emailOpen" :open="true" :label="t('statementEmail')" class="max-w-xl" @close="emailOpen = false">
    <form class="p-5 sm:p-6" data-testid="statement-email" @submit.prevent="send">
      <h2 class="text-lg font-semibold">{{ t('statementEmail') }}</h2>
      <p class="mt-1 text-sm text-muted-foreground">They get a one-click link to view their statement online, with the PDF attached exactly as previewed.</p>
      <Notice v-if="errorText" kind="error" :message="errorText" class="mt-3" />
      <div class="mt-4 grid gap-3 sm:grid-cols-2">
        <label class="text-sm font-medium">{{ t('statementToEmail') }}<input v-model="toEmail" type="email" multiple class="ui-field px-3 py-2" /></label>
        <label class="text-sm font-medium">{{ t('statementCcEmail') }}<input v-model="ccEmail" type="email" multiple class="ui-field px-3 py-2" /></label>
        <label class="flex items-center gap-2 text-sm sm:col-span-2"><input v-model="ccSelf" type="checkbox" data-testid="statement-cc-self" />CC my business email</label>
        <label class="text-sm font-medium sm:col-span-2">{{ t('statementMessage') }}<textarea v-model="message" rows="3" class="ui-field px-3 py-2" /></label>
      </div>
      <div class="mt-4 flex justify-end gap-2">
        <button type="button" class="ui-button ui-button-ghost" @click="emailOpen = false">Close</button>
        <button type="submit" class="ui-button ui-button-primary" :disabled="sending">{{ t('statementSend') }}</button>
      </div>
    </form>
    </UiModal>
  </AppShell>
</template>
