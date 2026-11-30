<script setup lang="ts">
import { documentStatusLabel } from '@/format'
import { computed, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { parseDecimalToCents, todayDateString } from '@/accounting/api'
import { companyBySlug } from '@/auth/me'
import { cachedMe } from '@/auth/session'
import AppShell from '@/components/AppShell.vue'
import Notice from '@/components/Notice.vue'
import {
  payrollApi,
  type PayrollApi,
  type TimeEntry,
  type TimeEntryHistoryItem,
  type TimeEntryOptions,
} from '@/payroll/api'
import { timeEntryFormPayload } from '@/payroll/forms'

const props = defineProps<{ api?: PayrollApi }>()
const api = props.api ?? payrollApi
const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const slug = computed(() => (typeof route.params.company === 'string' ? route.params.company : ''))
const me = computed(() => cachedMe('staff'))
const company = computed(() => (me.value ? companyBySlug(me.value, slug.value) : undefined))

const entries = ref<TimeEntry[]>([])
const payCodes = ref<Record<string, string>>({})
const options = ref<TimeEntryOptions>({ employees: [], customers: [], items: [], classes: [], locations: [] })
const selected = ref<number[]>([])
const loading = ref(false)
const busy = ref(false)
const errorText = ref('')
const statusText = ref('')
const showForm = ref(false)
const editingId = ref<number | null>(null)
const history = ref<TimeEntryHistoryItem[]>([])
const historyLoading = ref(false)
const filters = reactive({ status: '', employee: '', customer: '', payCode: '' })

const form = reactive({
  contact_id: '',
  date_worked: todayDateString(),
  hours: '',
  pay_code: 'regular',
  description: '',
  billable: false,
  customer_id: '',
  item_id: '',
  rate: '',
  class_id: '',
})

function describe(err: unknown): string {
  return err instanceof Error && err.message ? err.message : t('payrollUnexpectedError')
}

function historyValue(value: unknown): string {
  if (value === null || value === undefined || value === '') return '—'
  if (typeof value === 'boolean') return value ? t('yes') : t('no')
  return String(value)
}

async function perform(fn: () => Promise<void>): Promise<void> {
  if (busy.value) return
  busy.value = true
  errorText.value = ''
  statusText.value = ''
  try {
    await fn()
  } catch (err) {
    errorText.value = describe(err)
  } finally {
    busy.value = false
  }
}

async function load(): Promise<void> {
  loading.value = true
  errorText.value = ''
  try {
    const [entriesPage, codesPage, optionsPage] = await Promise.all([
      api.listTimeEntries(slug.value),
      api.timeEntryPayCodes(slug.value),
      api.timeEntryOptions(slug.value),
    ])
    entries.value = entriesPage.items
    payCodes.value = codesPage.options
    options.value = optionsPage
    selected.value = selected.value.filter((id) => entries.value.some((entry) => entry.id === id))
  } catch (err) {
    errorText.value = describe(err)
  } finally {
    loading.value = false
  }
}

const filtered = computed(() =>
  entries.value.filter((entry) => {
    if (filters.status && entry.status !== filters.status) return false
    if (filters.employee && entry.contact_id !== Number(filters.employee)) return false
    if (filters.customer && entry.customer_id !== Number(filters.customer)) return false
    if (filters.payCode && entry.pay_code !== filters.payCode) return false
    return true
  }),
)

const selectable = computed(() =>
  filtered.value.filter((entry) => entry.status === 'pending' && !entry.pay_run_id && !entry.invoice_id),
)

const billableForCustomer = computed(() => {
  if (!filters.customer) return 0
  const customerID = Number(filters.customer)
  return entries.value.filter(
    (entry) =>
      entry.customer_id === customerID &&
      entry.billable &&
      entry.status === 'approved' &&
      entry.invoice_id === null,
  ).length
})

const allSelected = computed(
  () => selectable.value.length > 0 && selectable.value.every((entry) => selected.value.includes(entry.id)),
)

function toggleAll(): void {
  selected.value = allSelected.value ? [] : selectable.value.map((entry) => entry.id)
}

function toggle(entry: TimeEntry): void {
  selected.value = selected.value.includes(entry.id)
    ? selected.value.filter((id) => id !== entry.id)
    : [...selected.value, entry.id]
}

function employeeName(id: number): string {
  return options.value.employees.find((employee) => employee.id === id)?.name ?? `#${id}`
}

function customerName(id: number | null): string {
  if (!id) return t('payrollNoCustomer')
  return options.value.customers.find((customer) => customer.id === id)?.name ?? `#${id}`
}

function resetForm(): void {
  editingId.value = null
  history.value = []
  form.contact_id = ''
  form.date_worked = todayDateString()
  form.hours = ''
  form.pay_code = payCodes.value.regular ? 'regular' : (Object.keys(payCodes.value)[0] ?? 'regular')
  form.description = ''
  form.billable = false
  form.customer_id = ''
  form.item_id = ''
  form.rate = ''
  form.class_id = ''
}

function openCreate(): void {
  resetForm()
  showForm.value = true
}

function openEdit(entry: TimeEntry): void {
  editingId.value = entry.id
  history.value = []
  form.contact_id = String(entry.contact_id)
  form.date_worked = entry.date_worked
  form.hours = entry.hours
  form.pay_code = entry.pay_code
  form.description = entry.description
  form.billable = entry.billable
  form.customer_id = entry.customer_id ? String(entry.customer_id) : ''
  form.item_id = entry.item_id ? String(entry.item_id) : ''
  form.rate = entry.billable_rate_cents === null ? '' : (entry.billable_rate_cents / 100).toFixed(2)
  form.class_id = entry.class_id ? String(entry.class_id) : ''
  showForm.value = true
  historyLoading.value = true
  void api.timeEntryHistory(slug.value, entry.id)
    .then((result) => {
      if (editingId.value === entry.id) history.value = result.items
    })
    .catch(() => {
      if (editingId.value === entry.id) history.value = []
    })
    .finally(() => {
      historyLoading.value = false
    })
}

async function createInvoice(): Promise<void> {
  if (!filters.customer) return
  await perform(async () => {
    const invoice = await api.billTimeEntries(slug.value, Number(filters.customer))
    statusText.value = t('timeEntryInvoiceCreated')
    await router.push({
      name: 'sales-invoices-edit',
      params: { company: slug.value, id: String(invoice.id) },
    })
  })
}

async function save(): Promise<void> {
  await perform(async () => {
    if (!form.contact_id || !form.date_worked || !form.hours || !form.pay_code) {
      errorText.value = t('payrollRequiredTimeEntry')
      return
    }
    let rateCents: number | null = null
    if (form.billable && form.rate.trim()) {
      rateCents = parseDecimalToCents(form.rate)
      if (rateCents === null) {
        errorText.value = t('payrollRequiredTimeEntry')
        return
      }
    }
    const saved = await api.saveTimeEntry(slug.value, timeEntryFormPayload({
      ...(editingId.value ? { id: editingId.value } : {}),
      contact_id: Number(form.contact_id),
      date_worked: form.date_worked,
      hours: form.hours.trim(),
      pay_code: form.pay_code,
      description: form.description,
      billable: form.billable,
      customer_id: form.billable && form.customer_id ? Number(form.customer_id) : null,
      item_id: form.billable && form.item_id ? Number(form.item_id) : null,
      billable_rate_cents: rateCents,
      class_id: form.class_id ? Number(form.class_id) : null,
      location_id: editingId.value ? (entries.value.find((entry) => entry.id === editingId.value)?.location_id ?? null) : null,
    }))
    showForm.value = false
    statusText.value = t('payrollTimeEntrySaved', { date: saved.date_worked })
    await load()
  })
}

async function setStatus(entry: TimeEntry, status: 'approved' | 'rejected'): Promise<void> {
  await perform(async () => {
    await api.setTimeEntryStatus(slug.value, [entry.id], status)
    statusText.value = t('payrollTimeEntryStatusSaved')
    await load()
  })
}

async function approveSelected(): Promise<void> {
  if (selected.value.length === 0) return
  await perform(async () => {
    const result = await api.setTimeEntryStatus(slug.value, selected.value, 'approved')
    selected.value = []
    statusText.value = t('payrollTimeEntriesApproved', { count: result.changed })
    await load()
  })
}

void load()
</script>

<template>
  <AppShell>
    <div class="flex flex-wrap items-end justify-between gap-3">
      <div>
        <p v-if="company" class="text-sm text-muted-foreground">{{ company.name }}</p>
        <h1 class="mt-1 text-2xl font-semibold">{{ t('timeEntriesHeading') }}</h1>
        <p class="mt-2 max-w-2xl text-sm text-muted-foreground">{{ t('timeEntriesIntro') }}</p>
      </div>
      <button type="button" class="rounded-md bg-primary px-4 py-2 text-sm text-primary-foreground" data-testid="new-time-entry" @click="openCreate">
        {{ t('timeEntriesNew') }}
      </button>
    </div>

    <Notice v-if="errorText" class="mt-4" kind="error" :message="errorText" />
    <Notice v-if="statusText" class="mt-4" kind="status" :message="statusText" />

    <div class="mt-4 flex flex-wrap gap-3 text-sm">
      <select v-model="filters.status" data-testid="time-entry-status-filter" class="rounded-md border border-border bg-background px-3 py-2">
        <option value="">{{ t('payrollFilterAll') }}</option>
        <option value="pending">{{ t('timeEntryStatusPending') }}</option>
        <option value="approved">{{ t('timeEntryStatusApproved') }}</option>
        <option value="rejected">{{ t('timeEntryStatusRejected') }}</option>
      </select>
      <select v-model="filters.employee" class="rounded-md border border-border bg-background px-3 py-2">
        <option value="">{{ t('timeOffAllEmployees') }}</option>
        <option v-for="employee in options.employees" :key="employee.id" :value="String(employee.id)">{{ employee.name }}</option>
      </select>
      <select v-model="filters.customer" data-testid="time-entry-customer-filter" class="rounded-md border border-border bg-background px-3 py-2">
        <option value="">{{ t('timeEntryAllCustomers') }}</option>
        <option v-for="customer in options.customers" :key="customer.id" :value="String(customer.id)">{{ customer.name }}</option>
      </select>
      <select v-model="filters.payCode" class="rounded-md border border-border bg-background px-3 py-2">
        <option value="">{{ t('timeEntryAllPayTypes') }}</option>
        <option v-for="(label, code) in payCodes" :key="code" :value="code">{{ label }}</option>
      </select>
      <button
        v-if="billableForCustomer > 0"
        type="button"
        class="rounded-md bg-primary px-4 py-2 text-primary-foreground"
        data-testid="bill-time-entries"
        @click="createInvoice"
      >
        {{ t('timeEntryCreateInvoice', { count: billableForCustomer }) }}
      </button>
      <button v-if="selected.length" type="button" class="rounded-md bg-primary px-4 py-2 text-primary-foreground" data-testid="approve-selected" @click="approveSelected">
        {{ t('timeEntryApproveSelected', { count: selected.length }) }}
      </button>
    </div>

    <div v-if="showForm" class="mt-6 rounded-lg border border-border bg-card p-4">
      <h2 class="text-lg font-semibold">{{ editingId ? t('timeEntryEdit') : t('timeEntriesNew') }}</h2>
      <div class="mt-4 grid gap-4 sm:grid-cols-2">
        <label class="text-sm">
          {{ t('payrollEmployee') }}
          <select v-model="form.contact_id" data-testid="time-entry-employee" class="mt-1 w-full rounded-md border border-border bg-background px-3 py-2">
            <option value="">{{ t('payrollEmployeePlaceholder') }}</option>
            <option v-for="employee in options.employees" :key="employee.id" :value="String(employee.id)">{{ employee.name }}</option>
          </select>
        </label>
        <label class="text-sm">
          {{ t('timeEntryDate') }}
          <input v-model="form.date_worked" type="date" data-testid="time-entry-date" class="mt-1 w-full rounded-md border border-border bg-background px-3 py-2" />
        </label>
        <label class="text-sm">
          {{ t('payrollLineHours') }}
          <input v-model="form.hours" data-testid="time-entry-hours" class="mt-1 w-full rounded-md border border-border bg-background px-3 py-2 text-right font-mono" />
        </label>
        <label class="text-sm">
          {{ t('timeEntryPayType') }}
          <select v-model="form.pay_code" data-testid="time-entry-pay-code" class="mt-1 w-full rounded-md border border-border bg-background px-3 py-2">
            <option v-for="(label, code) in payCodes" :key="code" :value="code">{{ label }}</option>
          </select>
        </label>
        <label class="text-sm sm:col-span-2">
          {{ t('timeEntryDescription') }}
          <textarea v-model="form.description" rows="2" class="mt-1 w-full rounded-md border border-border bg-background px-3 py-2" />
        </label>
        <label class="text-sm">
          {{ t('timeEntryClass') }}
          <select v-model="form.class_id" class="mt-1 w-full rounded-md border border-border bg-background px-3 py-2">
            <option value="">{{ t('payrollAccountNone') }}</option>
            <option v-for="row in options.classes" :key="row.id" :value="String(row.id)">{{ row.name }}</option>
          </select>
        </label>
      </div>
      <label class="mt-4 flex items-center gap-2 text-sm">
        <input v-model="form.billable" type="checkbox" data-testid="time-entry-billable" />
        {{ t('timeEntryBillable') }}
      </label>
      <div v-if="form.billable" class="mt-4 grid gap-4 sm:grid-cols-3">
        <label class="text-sm">
          {{ t('timeEntryCustomer') }}
          <select v-model="form.customer_id" data-testid="time-entry-customer" class="mt-1 w-full rounded-md border border-border bg-background px-3 py-2">
            <option value="">{{ t('payrollEmployeePlaceholder') }}</option>
            <option v-for="customer in options.customers" :key="customer.id" :value="String(customer.id)">{{ customer.name }}</option>
          </select>
        </label>
        <label class="text-sm">
          {{ t('timeEntryItem') }}
          <select v-model="form.item_id" class="mt-1 w-full rounded-md border border-border bg-background px-3 py-2">
            <option value="">{{ t('payrollAccountNone') }}</option>
            <option v-for="item in options.items" :key="item.id" :value="String(item.id)">{{ item.name }}</option>
          </select>
        </label>
        <label class="text-sm">
          {{ t('timeEntryRate') }}
          <input v-model="form.rate" inputmode="decimal" class="mt-1 w-full rounded-md border border-border bg-background px-3 py-2 text-right font-mono" />
        </label>
      </div>
      <div v-if="editingId" class="mt-6 border-t border-border pt-4" data-testid="time-entry-history">
        <h3 class="text-sm font-semibold">{{ t('timeEntryHistory') }}</h3>
        <p v-if="historyLoading" class="mt-2 text-xs text-muted-foreground">{{ t('payrollLoading') }}</p>
        <p v-else-if="history.length === 0" class="mt-2 text-xs text-muted-foreground">{{ t('timeEntryHistoryEmpty') }}</p>
        <ul v-else class="mt-2 max-h-48 space-y-2 overflow-y-auto text-xs">
          <li v-for="row in history" :key="row.sequence" data-testid="time-entry-history-row">
            <span class="text-muted-foreground">{{ row.recorded_at }}</span>
            <span class="ml-1 font-medium">{{ row.actor }}</span>
            <span class="ml-1">{{ row.label }}</span>
            <span v-if="row.payload.from !== undefined && row.payload.to !== undefined" class="ml-1 text-muted-foreground">
              {{ t('timeEntryHistoryStatus') }}: {{ row.payload.from }} → {{ row.payload.to }}
            </span>
            <div v-for="(change, field) in row.payload.changes" :key="field" class="ml-4 text-muted-foreground">
              {{ field }}: {{ historyValue(change?.from) }} → {{ historyValue(change?.to) }}
            </div>
          </li>
        </ul>
      </div>
      <div class="mt-4 flex gap-2">
        <button type="button" class="rounded-md bg-primary px-4 py-2 text-sm text-primary-foreground" :disabled="busy" data-testid="time-entry-save" @click="save">
          {{ t('save') }}
        </button>
        <button type="button" class="rounded-md border border-border px-4 py-2 text-sm" @click="showForm = false">{{ t('cancel') }}</button>
      </div>
    </div>

    <div class="mt-6 overflow-x-auto rounded-lg border border-border">
      <table class="w-full text-sm">
        <thead class="bg-muted text-left">
          <tr>
            <th class="w-8 px-3 py-2">
              <input type="checkbox" :checked="allSelected" :disabled="selectable.length === 0" data-testid="select-all-pending" @change="toggleAll" />
            </th>
            <th class="px-3 py-2">{{ t('timeEntryDate') }}</th>
            <th class="px-3 py-2">{{ t('payrollEmployee') }}</th>
            <th class="px-3 py-2 text-right">{{ t('payrollLineHours') }}</th>
            <th class="px-3 py-2">{{ t('timeEntryPayType') }}</th>
            <th class="px-3 py-2">{{ t('timeEntryBillableTo') }}</th>
            <th class="px-3 py-2">{{ t('payrollColStatus') }}</th>
            <th class="px-3 py-2"></th>
          </tr>
        </thead>
        <tbody class="divide-y divide-border">
          <tr v-if="loading"><td colspan="8" class="px-3 py-6 text-center text-muted-foreground">{{ t('payrollLoading') }}</td></tr>
          <tr v-else-if="filtered.length === 0"><td colspan="8" class="px-3 py-6 text-center text-muted-foreground">{{ t('timeEntriesEmpty') }}</td></tr>
          <tr v-for="entry in filtered" :key="entry.id" data-testid="time-entry-row">
            <td class="px-3 py-2">
              <input v-if="entry.status === 'pending' && !entry.pay_run_id && !entry.invoice_id" type="checkbox" :checked="selected.includes(entry.id)" data-testid="select-entry" @change="toggle(entry)" />
            </td>
            <td class="px-3 py-2 whitespace-nowrap">
              {{ entry.date_worked }}
              <span v-if="entry.description" :title="entry.description" data-testid="time-entry-note" class="ml-1 text-muted-foreground">✎</span>
            </td>
            <td class="px-3 py-2">{{ employeeName(entry.contact_id) }}</td>
            <td class="px-3 py-2 text-right font-mono">{{ entry.hours }}</td>
            <td class="px-3 py-2">{{ entry.pay_code_label }}</td>
            <td class="px-3 py-2">{{ entry.billable ? customerName(entry.customer_id) : t('timeEntryNonBillable') }}</td>
            <td class="px-3 py-2">
              <span class="rounded-full border border-border px-2 py-0.5 text-xs">{{ documentStatusLabel(entry.status) }}</span>
              <span v-if="entry.pay_run_id" class="ml-1 rounded-full bg-muted px-2 py-0.5 text-xs">{{ t('timeEntryPaid') }}</span>
              <span v-if="entry.invoice_id" class="ml-1 rounded-full bg-muted px-2 py-0.5 text-xs">{{ t('timeEntryBilled') }}</span>
            </td>
            <td class="px-3 py-2 text-right whitespace-nowrap">
              <template v-if="entry.status === 'pending' && !entry.pay_run_id && !entry.invoice_id">
                <button type="button" class="mr-2 text-sm underline" data-testid="approve-entry" @click="setStatus(entry, 'approved')">{{ t('timeEntryApprove') }}</button>
                <button type="button" class="mr-2 text-sm underline" data-testid="reject-entry" @click="setStatus(entry, 'rejected')">{{ t('timeEntryReject') }}</button>
              </template>
              <button v-if="!entry.pay_run_id && !entry.invoice_id" type="button" class="text-sm underline" data-testid="time-entry-edit" @click="openEdit(entry)">{{ t('edit') }}</button>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </AppShell>
</template>
