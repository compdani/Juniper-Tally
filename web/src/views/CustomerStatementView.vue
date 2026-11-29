<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { formatCents } from '@/accounting/api'
import { companyBySlug } from '@/auth/me'
import { cachedMe } from '@/auth/session'
import { clientFor } from '@/auth/clients'
import AppShell from '@/components/AppShell.vue'
import Notice from '@/components/Notice.vue'
import { createStaffReportApi, type ReportTable, type StaffReportApi } from '@/reports/staff'
import { ReportsApiError } from '@/reports/api'
import { invoiceSettingsApi } from '@/companies/invoiceSettings'

const props = defineProps<{ api?: StaffReportApi }>()
const api = props.api ?? createStaffReportApi()
const { t } = useI18n()
const route = useRoute()

const slug = computed(() => (typeof route.params.company === 'string' ? route.params.company : ''))
const contactId = computed(() => Number(route.params.id))
const me = computed(() => cachedMe('staff'))
const company = computed(() => (me.value ? companyBySlug(me.value, slug.value) : undefined))

function isoToday(offsetDays = 0): string {
  const date = new Date()
  date.setDate(date.getDate() + offsetDays)
  return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')}`
}

const type = ref<'open' | 'activity'>('open')
const start = ref(isoToday(-365))
const end = ref(isoToday())
const tables = ref<ReportTable[]>([])
const loading = ref(false)
const loadError = ref('')
const statusText = ref('')
const errorText = ref('')
const sending = ref(false)
const toEmail = ref('')
const ccEmail = ref('')
const message = ref(t('statementMessage'))

const statementColumns = ref<Record<string, string[]>>({
  'open-invoices': ['memo', 'due_date', 'original'],
  activity: ['type', 'memo'],
})

const optionalColumns = computed(() =>
  type.value === 'open'
    ? [
        { key: 'po', label: t('invoiceSettingsColumnPo') },
        { key: 'memo', label: t('invoiceSettingsColumnMemo') },
        { key: 'terms', label: t('invoiceSettingsColumnTerms') },
        { key: 'due_date', label: t('invoiceSettingsColumnDueDate') },
        { key: 'days_past_due', label: t('invoiceSettingsColumnDaysPastDue') },
        { key: 'original', label: t('invoiceSettingsColumnOriginal') },
        { key: 'paid', label: t('invoiceSettingsColumnPaid') },
      ]
    : [
        { key: 'type', label: t('invoiceSettingsColumnType') },
        { key: 'po', label: t('invoiceSettingsColumnPo') },
        { key: 'memo', label: t('invoiceSettingsColumnMemo') },
      ],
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

const printPath = computed(
  () => {
    const query = new URLSearchParams(
      type.value === 'open'
        ? { as_of: end.value, start: '' }
        : { start: start.value, end: end.value, type: 'activity' },
    )
    query.set('cols', activeColumnKeys.value.length ? activeColumnKeys.value.join(',') : 'none')
    return `/api/lineledger/companies/${encodeURIComponent(slug.value)}/customers/${contactId.value}/statement/print?` + query.toString()
  },
)
const downloadPath = computed(() => printPath.value.replace('/statement/print', '/statement/download'))

async function load(): Promise<void> {
  loading.value = true
  loadError.value = ''
  errorText.value = ''
  try {
    const query: Record<string, string> = {
      contact: String(contactId.value),
      start: type.value === 'open' ? '' : start.value,
      end: end.value,
      kind: 'ar',
      type: type.value === 'open' ? 'open-invoices' : 'activity',
    }
    const report = await api.run(slug.value, 'contact-statement', query)
    tables.value = report.tables
  } catch (err) {
    loadError.value =
      err instanceof ReportsApiError ? err.message : t('statementNoRows')
  } finally {
    loading.value = false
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
          start: start.value,
          end: end.value,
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

watch([type, start, end], () => {
  void load()
})

watch(
  () => route.fullPath,
  () => {
    void load()
  },
)

onMounted(() => {
  void load()
  void invoiceSettingsApi
    .get(slug.value)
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
})
</script>

<template>
  <AppShell>
    <p v-if="company" class="text-sm text-muted-foreground">{{ company.name }}</p>
    <h1 class="mt-1 text-2xl font-semibold">{{ t('statementTitle') }}</h1>
    <p class="mt-2 max-w-2xl text-sm text-muted-foreground">{{ t('statementIntro') }}</p>

    <fieldset v-if="!loading" class="mt-4 rounded-lg border border-border bg-card p-4" data-testid="statement-column-picker">
      <legend class="px-1 text-sm font-medium">{{ t('statementColumnsTitle') }}</legend>
      <p class="mt-1 text-xs text-muted-foreground">{{ t('statementColumnsHint') }}</p>
      <div class="mt-3 flex flex-wrap gap-4">
        <label v-for="column in optionalColumns" :key="column.key" class="flex items-center gap-2 text-sm">
          <input v-model="activeColumnKeys" type="checkbox" :value="column.key" :data-testid="`statement-column-${column.key}`" />
          {{ column.label }}
        </label>
      </div>
    </fieldset>

    <div class="mt-4 space-y-3">
      <Notice v-if="loadError" kind="error" :message="loadError" />
      <Notice v-if="errorText" kind="error" :message="errorText" />
      <Notice v-if="statusText" kind="status" :message="statusText" />
    </div>

    <div class="mt-6 grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
      <label class="text-sm font-medium">
        {{ t('statementType') }}
        <select v-model="type" data-testid="statement-type" class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2">
          <option value="open">{{ t('statementTypeOpen') }}</option>
          <option value="activity">{{ t('statementTypeActivity') }}</option>
        </select>
      </label>
      <label class="text-sm font-medium">
        {{ t('statementFrom') }}
        <input v-model="start" type="date" data-testid="statement-start" class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2" :disabled="type === 'open'" />
      </label>
      <label class="text-sm font-medium">
        {{ t('statementTo') }}
        <input v-model="end" type="date" data-testid="statement-end" class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2" />
      </label>
      <div class="flex items-end gap-2">
        <a :href="printPath" target="_blank" rel="noopener" class="inline-flex h-10 items-center rounded-md border border-border px-4 text-sm font-medium">{{ t('statementPrint') }}</a>
        <a :href="downloadPath" class="inline-flex h-10 items-center rounded-md border border-border px-4 text-sm font-medium">{{ t('statementDownload') }}</a>
      </div>
    </div>

    <p v-if="loading" class="mt-6 text-sm text-muted-foreground">{{ t('statementLoading') }}</p>
    <div v-else class="mt-6 space-y-6">
      <section v-for="table in tables" :key="table.key" class="overflow-x-auto rounded-lg border border-border">
        <table class="w-full text-left text-sm">
          <thead class="bg-muted">
            <tr>
              <th v-for="column in table.columns" :key="column.key" class="px-3 py-2">{{ column.label }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="!table.rows.length">
              <td :colspan="table.columns.length" class="px-3 py-6 text-center text-muted-foreground">{{ t('statementNoRows') }}</td>
            </tr>
            <tr v-for="(row, index) in table.rows" :key="index" class="border-t border-border">
              <td v-for="column in table.columns" :key="column.key" class="px-3 py-2" :class="column.type === 'cents' ? 'text-right font-mono' : ''">
                {{ cell(row.values[column.key]) }}
              </td>
            </tr>
          </tbody>
          <tfoot v-if="table.totals">
            <tr class="border-t border-border font-medium">
              <td v-for="column in table.columns" :key="column.key" class="px-3 py-2" :class="column.type === 'cents' ? 'text-right font-mono' : ''">
                {{ cell(table.totals[column.key]) }}
              </td>
            </tr>
          </tfoot>
        </table>
      </section>
    </div>

    <form class="mt-8 max-w-2xl rounded-lg border border-border bg-card p-5" data-testid="statement-email" @submit.prevent="send">
      <h2 class="text-lg font-semibold">{{ t('statementEmail') }}</h2>
      <div class="mt-4 grid gap-3 sm:grid-cols-2">
        <label class="text-sm font-medium">{{ t('statementToEmail') }}<input v-model="toEmail" type="email" class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2" /></label>
        <label class="text-sm font-medium">{{ t('statementCcEmail') }}<input v-model="ccEmail" type="email" class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2" /></label>
        <label class="text-sm font-medium sm:col-span-2">{{ t('statementMessage') }}<textarea v-model="message" rows="3" class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2" /></label>
      </div>
      <button type="submit" class="mt-4 inline-flex h-10 items-center rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground disabled:opacity-60" :disabled="sending">
        {{ t('statementSend') }}
      </button>
    </form>
  </AppShell>
</template>
