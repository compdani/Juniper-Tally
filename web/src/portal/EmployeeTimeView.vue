<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import {
  createPortalApi,
  PortalApiError,
  type EmployeePayCode,
  type EmployeeTimeEntry,
  type EmployeeTimeEntryPayload,
  type EmployeeTimeHistoryItem,
  type EmployeeTimePage,
  type PortalApi,
} from './api'

const props = defineProps<{
  slug: string
  api?: PortalApi
}>()

const { t } = useI18n()
const api = computed(() => props.api ?? createPortalApi('employee'))
const page = ref<EmployeeTimePage | null>(null)
const loading = ref(true)
const saving = ref(false)
const error = ref('')
const notice = ref('')
const view = ref<'calendar' | 'list'>('calendar')
const month = ref('')
const editingId = ref<number | null>(null)
const history = ref<EmployeeTimeHistoryItem[]>([])
const showForm = ref(false)
const form = ref<EmployeeTimeEntryPayload>({
  date_worked: '',
  hours: '8',
  pay_code: 'regular',
  description: '',
  billable: false,
  customer_id: 0,
  item_id: 0,
  class_id: 0,
})
let generation = 0

const payCodes = computed<EmployeePayCode[]>(() => {
  if (!page.value) return []
  if (page.value.pay_code_list?.length) return page.value.pay_code_list
  return Object.entries(page.value.pay_codes ?? {}).map(([code, label]) => ({ code, label }))
})

const entries = computed<EmployeeTimeEntry[]>(() => page.value?.entries ?? [])

const monthStart = computed(() => {
  const value = month.value || page.value?.today?.slice(0, 7) || ''
  if (!/^\d{4}-\d{2}$/.test(value)) return null
  return new Date(`${value}-01T00:00:00`)
})

const monthLabel = computed(() => {
  const start = monthStart.value
  if (!start) return ''
  return start.toLocaleDateString('en-US', { month: 'long', year: 'numeric' })
})

function dateKey(date: Date): string {
  const year = date.getFullYear()
  const monthValue = String(date.getMonth() + 1).padStart(2, '0')
  const day = String(date.getDate()).padStart(2, '0')
  return `${year}-${monthValue}-${day}`
}

const gridDays = computed(() => {
  const start = monthStart.value
  if (!start) return []
  const cursor = new Date(start)
  cursor.setDate(cursor.getDate() - cursor.getDay())
  const end = new Date(start.getFullYear(), start.getMonth() + 1, 0)
  end.setDate(end.getDate() + (6 - end.getDay()))
  const days: Array<{ date: string; day: number; inMonth: boolean }> = []
  for (; cursor <= end; cursor.setDate(cursor.getDate() + 1)) {
    days.push({
      date: dateKey(cursor),
      day: cursor.getDate(),
      inMonth: cursor.getMonth() === start.getMonth() && cursor.getFullYear() === start.getFullYear(),
    })
  }
  return days
})

const entriesByDay = computed<Record<string, EmployeeTimeEntry[]>>(() => {
  const grouped: Record<string, EmployeeTimeEntry[]> = {}
  for (const entry of entries.value) {
    grouped[entry.date_worked] = [...(grouped[entry.date_worked] ?? []), entry]
  }
  return grouped
})

const monthTotal = computed(() => {
  const start = monthStart.value
  if (!start) return 0
  const prefix = dateKey(start).slice(0, 7)
  return entries.value
    .filter((entry) => entry.date_worked.startsWith(prefix))
    .reduce((total, entry) => total + Number(entry.hours || 0), 0)
})

function dayHours(date: string): number {
  return (entriesByDay.value[date] ?? []).reduce((total, entry) => total + Number(entry.hours || 0), 0)
}

function editable(entry: EmployeeTimeEntry): boolean {
  return entry.status === 'pending' && !entry.pay_run_id && !entry.invoice_id
}

function moveMonth(offset: number): void {
  const start = monthStart.value
  if (!start) return
  const next = new Date(start.getFullYear(), start.getMonth() + offset, 1)
  month.value = dateKey(next).slice(0, 7)
}

function today(): void {
  month.value = page.value?.today?.slice(0, 7) ?? ''
}

function openCreate(date?: string): void {
  editingId.value = null
  history.value = []
  form.value = {
    date_worked: date || page.value?.today || '',
    hours: '8',
    pay_code: 'regular',
    description: '',
    billable: false,
    customer_id: 0,
    item_id: 0,
    class_id: 0,
  }
  showForm.value = true
}

function openEdit(entry: EmployeeTimeEntry): void {
  if (!editable(entry)) return
  editingId.value = entry.id
  form.value = {
    date_worked: entry.date_worked,
    hours: entry.hours,
    pay_code: entry.pay_code,
    description: entry.description,
    billable: entry.billable,
    customer_id: entry.customer_id ?? 0,
    item_id: entry.item_id ?? 0,
    class_id: entry.class_id ?? 0,
  }
  showForm.value = true
  void loadHistory(entry.id)
}

async function loadHistory(id: number): Promise<void> {
  history.value = []
  try {
    const result = await api.value.employeeTimeHistory(props.slug, id)
    history.value = result.items
  } catch {
    history.value = []
  }
}

async function load(): Promise<void> {
  const current = ++generation
  loading.value = true
  error.value = ''
  try {
    const result = await api.value.employeeTime(props.slug)
    if (current === generation) {
      page.value = result
      month.value = result.today.slice(0, 7)
    }
  } catch {
    if (current === generation) {
      error.value = t('portalSelfServiceError')
    }
  } finally {
    if (current === generation) {
      loading.value = false
    }
  }
}

async function save(): Promise<void> {
  saving.value = true
  error.value = ''
  notice.value = ''
  const payload: EmployeeTimeEntryPayload = {
    ...form.value,
    hours: String(form.value.hours ?? ''),
    customer_id: form.value.billable ? Number(form.value.customer_id) || 0 : 0,
    item_id: form.value.billable ? Number(form.value.item_id) || 0 : 0,
    class_id: Number(form.value.class_id) || 0,
  }
  try {
    if (editingId.value) {
      await api.value.updateEmployeeTime(props.slug, editingId.value, payload)
      notice.value = t('employeeTimeSaved')
    } else {
      await api.value.createEmployeeTime(props.slug, payload)
      notice.value = t('employeeTimeCreated')
    }
    showForm.value = false
    await load()
  } catch (err) {
    error.value = err instanceof PortalApiError && err.message && err.message !== 'network'
      ? err.message
      : t('employeeTimeSaveError')
  } finally {
    saving.value = false
  }
}

async function remove(entry: EmployeeTimeEntry): Promise<void> {
  if (!window.confirm(t('employeeTimeDeleteConfirm'))) return
  error.value = ''
  notice.value = ''
  try {
    await api.value.deleteEmployeeTime(props.slug, entry.id)
    notice.value = t('employeeTimeDeleted')
    if (editingId.value === entry.id) {
      showForm.value = false
    }
    await load()
  } catch (err) {
    error.value = err instanceof PortalApiError && err.message && err.message !== 'network'
      ? err.message
      : t('employeeTimeSaveError')
  }
}

function closeForm(): void {
  showForm.value = false
  editingId.value = null
  history.value = []
}

function changeEvent(event: Event): void {
  const target = event.target as HTMLInputElement
  form.value.billable = target.checked
}

onMounted(load)
watch(() => props.slug, load)
</script>

<template>
  <section class="flex flex-col gap-6" data-testid="employee-time-view">
    <div class="flex flex-wrap items-end justify-between gap-4">
      <div>
        <h1 class="text-2xl font-semibold">{{ t('employeeTimeHeading') }}</h1>
        <p class="mt-2 text-sm text-muted-foreground">{{ t('employeeTimeIntro') }}</p>
      </div>
      <div class="flex items-center gap-2 text-sm">
        <RouterLink class="text-primary underline-offset-2 hover:underline" :to="{ name: 'employee-home', params: { company: slug } }">{{ t('portalBackToDashboard') }}</RouterLink>
        <button class="inline-flex h-9 items-center rounded-md bg-primary px-3 font-medium text-primary-foreground" type="button" data-testid="employee-time-new" @click="openCreate()">
          {{ t('employeeTimeLog') }}
        </button>
      </div>
    </div>

    <p v-if="loading" class="text-sm text-muted-foreground">{{ t('portalSelfServiceLoading') }}</p>
    <p v-else-if="error && !page" class="rounded-md border border-destructive bg-danger-bg px-3 py-2 text-sm" role="alert">{{ error }}</p>
    <template v-else-if="page">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="flex gap-2 text-sm">
          <button type="button" class="rounded-md border px-3 py-1" :class="view === 'calendar' ? 'border-primary bg-primary text-primary-foreground' : 'border-border bg-card'" data-testid="employee-time-calendar-button" @click="view = 'calendar'">{{ t('employeeCalendar') }}</button>
          <button type="button" class="rounded-md border px-3 py-1" :class="view === 'list' ? 'border-primary bg-primary text-primary-foreground' : 'border-border bg-card'" data-testid="employee-time-list-button" @click="view = 'list'">{{ t('employeeList') }}</button>
        </div>
        <p class="text-sm" data-testid="employee-time-month-total">{{ t('employeeTimeMonthTotal', { hours: monthTotal.toFixed(2) }) }}</p>
      </div>

      <p v-if="notice" class="rounded-md border border-border bg-card px-3 py-2 text-sm" role="status" data-testid="employee-time-notice">{{ notice }}</p>
      <p v-if="error" class="rounded-md border border-destructive bg-danger-bg px-3 py-2 text-sm" role="alert" data-testid="employee-time-error">{{ error }}</p>

      <div v-if="showForm" class="rounded-lg border border-border bg-card p-4" data-testid="employee-time-form">
        <h2 class="text-lg font-semibold">{{ editingId ? t('employeeTimeEdit') : t('employeeTimeLog') }}</h2>
        <form class="mt-3 flex flex-col gap-3" @submit.prevent="save">
          <div class="grid gap-3 sm:grid-cols-2">
            <label class="text-sm"><span class="font-medium">{{ t('employeeTimeDate') }}</span>
              <input v-model="form.date_worked" class="mt-1 w-full rounded-md border border-border bg-background px-3 py-2" type="date" required data-testid="employee-time-date" />
            </label>
            <label class="text-sm"><span class="font-medium">{{ t('portalColHours') }}</span>
              <input v-model="form.hours" class="mt-1 w-full rounded-md border border-border bg-background px-3 py-2" type="number" min="0" max="24" step="0.25" required data-testid="employee-time-hours" />
            </label>
            <label class="text-sm"><span class="font-medium">{{ t('employeeTimePayType') }}</span>
              <select v-model="form.pay_code" class="mt-1 w-full rounded-md border border-border bg-background px-3 py-2" data-testid="employee-time-pay-code">
                <option v-for="code in payCodes" :key="code.code" :value="code.code">{{ code.label }}</option>
              </select>
            </label>
            <label class="text-sm"><span class="font-medium">{{ t('employeeTimeClass') }}</span>
              <select v-model.number="form.class_id" class="mt-1 w-full rounded-md border border-border bg-background px-3 py-2">
                <option :value="0">—</option>
                <option v-for="option in page.classes" :key="option.id" :value="option.id">{{ option.name }}</option>
              </select>
            </label>
          </div>
          <label class="text-sm"><span class="font-medium">{{ t('employeeTimeNotes') }}</span>
            <textarea v-model="form.description" class="mt-1 w-full rounded-md border border-border bg-background px-3 py-2" rows="2" maxlength="1000" />
          </label>
          <label class="flex items-center gap-2 text-sm">
            <input type="checkbox" :checked="form.billable" data-testid="employee-time-billable" @change="changeEvent" />
            <span>{{ t('employeeTimeBillable') }}</span>
          </label>
          <div v-if="form.billable" class="grid gap-3 sm:grid-cols-2">
            <label class="text-sm"><span class="font-medium">{{ t('employeeTimeCustomer') }}</span>
              <select v-model.number="form.customer_id" class="mt-1 w-full rounded-md border border-border bg-background px-3 py-2">
                <option :value="0">—</option>
                <option v-for="option in page.customers" :key="option.id" :value="option.id">{{ option.name }}</option>
              </select>
            </label>
            <label class="text-sm"><span class="font-medium">{{ t('employeeTimeService') }}</span>
              <select v-model.number="form.item_id" class="mt-1 w-full rounded-md border border-border bg-background px-3 py-2">
                <option :value="0">—</option>
                <option v-for="option in page.items" :key="option.id" :value="option.id">{{ option.name }}</option>
              </select>
            </label>
          </div>
          <div class="flex justify-end gap-2">
            <button type="button" class="inline-flex h-9 items-center rounded-md border border-border bg-card px-3 text-sm" @click="closeForm">{{ t('cancel') }}</button>
            <button type="submit" class="inline-flex h-9 items-center rounded-md bg-primary px-3 text-sm font-medium text-primary-foreground disabled:opacity-60" :disabled="saving" data-testid="employee-time-save">
              {{ saving ? t('working') : t('save') }}
            </button>
          </div>
        </form>
        <div v-if="editingId" class="mt-4 border-t border-border pt-3" data-testid="employee-time-history">
          <h3 class="text-sm font-semibold">{{ t('employeeTimeHistory') }}</h3>
          <p v-if="!history.length" class="mt-1 text-xs text-muted-foreground">{{ t('employeeTimeNoHistory') }}</p>
          <ul v-else class="mt-1 space-y-1 text-xs">
            <li v-for="item in history" :key="item.sequence" data-testid="employee-time-history-row">
              <span class="text-muted-foreground">{{ item.recorded_at }}</span>
              <span class="font-medium">{{ item.actor }}</span>
              <span>{{ item.label }}</span>
              <span v-if="item.payload.from || item.payload.to" class="text-muted-foreground"> {{ item.payload.from }} → {{ item.payload.to }}</span>
            </li>
          </ul>
        </div>
      </div>

      <template v-if="view === 'calendar'">
        <div class="rounded-lg border border-border bg-card">
          <div class="flex flex-wrap items-center justify-between gap-2 border-b border-border p-3">
            <div class="flex items-center gap-2">
              <button type="button" class="h-8 w-8 rounded-md border border-border" data-testid="employee-cal-prev" @click="moveMonth(-1)">‹</button>
              <button type="button" class="h-8 rounded-md border border-border px-2 text-sm" data-testid="employee-cal-today" @click="today">{{ t('employeeToday') }}</button>
              <button type="button" class="h-8 w-8 rounded-md border border-border" data-testid="employee-cal-next" @click="moveMonth(1)">›</button>
              <h2 class="ml-2 text-lg font-semibold" data-testid="employee-cal-month">{{ monthLabel }}</h2>
            </div>
          </div>
          <div class="grid grid-cols-7 border-b border-border bg-muted text-center text-xs font-medium text-muted-foreground">
            <div v-for="day in ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat']" :key="day" class="px-1 py-2">{{ day }}</div>
          </div>
          <div class="grid grid-cols-7">
            <button
              v-for="day in gridDays"
              :key="day.date"
              type="button"
              class="flex min-h-20 flex-col items-start gap-1 border-b border-r border-border p-1.5 text-left hover:bg-muted"
              :class="day.inMonth ? '' : 'bg-muted/40 text-muted-foreground'"
              :data-date="day.date"
              data-testid="employee-cal-day"
              @click="openCreate(day.date)"
            >
              <span class="text-xs">{{ day.day }}</span>
              <span v-if="dayHours(day.date) > 0" class="font-mono text-xs font-medium">{{ dayHours(day.date).toFixed(2) }}h</span>
              <span v-if="(entriesByDay[day.date] ?? []).length" class="flex flex-wrap gap-0.5">
                <span
                  v-for="entry in entriesByDay[day.date]"
                  :key="entry.id"
                  class="h-1.5 w-1.5 rounded-full"
                  :class="entry.status === 'approved' ? 'bg-green-500' : entry.status === 'rejected' ? 'bg-red-500' : 'bg-amber-500'"
                  :title="entry.pay_code_label || entry.pay_code"
                />
              </span>
            </button>
          </div>
        </div>
      </template>

      <div v-else class="overflow-x-auto rounded-lg border border-border bg-card">
        <table class="w-full text-left text-sm" data-testid="employee-time-table">
          <thead class="bg-muted">
            <tr>
              <th class="px-3 py-2 font-medium">{{ t('employeeTimeDate') }}</th>
              <th class="px-3 py-2 text-right font-medium">{{ t('portalColHours') }}</th>
              <th class="px-3 py-2 font-medium">{{ t('employeeTimePayType') }}</th>
              <th class="px-3 py-2 font-medium">{{ t('employeeTimeNotes') }}</th>
              <th class="px-3 py-2 font-medium">{{ t('portalColStatus') }}</th>
              <th class="px-3 py-2" />
            </tr>
          </thead>
          <tbody>
            <tr v-for="entry in entries" :key="entry.id" class="border-t border-border" data-testid="employee-time-row">
              <td class="px-3 py-2 whitespace-nowrap">{{ entry.date_worked }}</td>
              <td class="px-3 py-2 text-right font-mono tabular-nums">{{ Number(entry.hours).toFixed(2) }}</td>
              <td class="px-3 py-2">{{ entry.pay_code_label || entry.pay_code }}</td>
              <td class="px-3 py-2 text-muted-foreground">{{ entry.description }}</td>
              <td class="px-3 py-2">{{ entry.status }}</td>
              <td class="px-3 py-2 text-right">
                <template v-if="editable(entry)">
                  <button type="button" class="text-sm text-primary underline-offset-2 hover:underline" data-testid="employee-time-edit" @click="openEdit(entry)">{{ t('edit') }}</button>
                  <button type="button" class="ml-2 text-sm text-destructive underline-offset-2 hover:underline" data-testid="employee-time-delete" @click="remove(entry)">{{ t('delete') }}</button>
                </template>
              </td>
            </tr>
            <tr v-if="!entries.length"><td colspan="6" class="px-3 py-8 text-center text-muted-foreground">{{ t('employeeTimeEmpty') }}</td></tr>
          </tbody>
        </table>
      </div>

    </template>
  </section>
</template>
