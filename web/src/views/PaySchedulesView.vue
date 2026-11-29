<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { companyBySlug } from '@/auth/me'
import { cachedMe } from '@/auth/session'
import { todayDateString } from '@/accounting/api'
import AppShell from '@/components/AppShell.vue'
import Notice from '@/components/Notice.vue'
import { useServerEditLock } from '@/editlock/useEditLock'
import type { EditLocksApi } from '@/editlock/api'
import {
  PAY_FREQUENCIES,
  payrollApi,
  type NextPayPeriod,
  type PayFrequency,
  type PayrollApi,
  type PayrollSchedule,
} from '@/payroll/api'
import { payrollSchedulePayload } from '@/payroll/forms'

const props = defineProps<{ api?: PayrollApi; locks?: EditLocksApi }>()
const api = props.api ?? payrollApi
const { t } = useI18n()
const route = useRoute()
const slug = computed(() => (typeof route.params.company === 'string' ? route.params.company : ''))
const me = computed(() => cachedMe('staff'))
const company = computed(() => (me.value ? companyBySlug(me.value, slug.value) : undefined))

const items = ref<PayrollSchedule[]>([])
const loading = ref(false)
const busy = ref(false)
const errorText = ref('')
const statusText = ref('')
const editingId = ref<number | null>(null)
const showForm = ref(false)
const preview = ref<NextPayPeriod | null>(null)
const previewFor = ref<number | null>(null)
const lock = useServerEditLock({ locks: props.locks, onError: (err) => { errorText.value = err instanceof Error ? err.message : t('payrollUnexpectedError') } })

const form = reactive({
  name: '',
  frequency: 'biweekly' as PayFrequency,
  anchor_period_end_date: '',
  default_pay_offset_days: 5,
  is_active: true,
})

function frequencyLabel(value: string): string {
  switch (value) {
    case 'weekly':
      return t('payrollFrequencyWeekly')
    case 'biweekly':
      return t('payrollFrequencyBiweekly')
    case 'semi_monthly':
      return t('payrollFrequencySemiMonthly')
    case 'monthly':
      return t('payrollFrequencyMonthly')
    default:
      return value
  }
}

function describe(err: unknown): string {
  return err instanceof Error && err.message ? err.message : t('payrollUnexpectedError')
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
    items.value = (await api.listPaySchedules(slug.value)).items
  } catch (err) {
    errorText.value = describe(err)
  } finally {
    loading.value = false
  }
}

function resetForm(): void {
  editingId.value = null
  form.name = ''
  form.frequency = 'biweekly'
  form.anchor_period_end_date = todayDateString()
  form.default_pay_offset_days = 5
  form.is_active = true
}

function openCreate(): void {
  void lock.release()
  resetForm()
  showForm.value = true
}

async function openEdit(schedule: PayrollSchedule): Promise<void> {
  const claimed = await lock.begin(slug.value, 'payroll_schedules', schedule.record_id)
  if (!claimed) {
    errorText.value = lock.message.value || t('editLockExpired')
    return
  }
  editingId.value = schedule.id
  form.name = schedule.name
  form.frequency = schedule.frequency as PayFrequency
  form.anchor_period_end_date = schedule.anchor_period_end_date
  form.default_pay_offset_days = schedule.default_pay_offset_days
  form.is_active = schedule.is_active
  showForm.value = true
}

async function save(): Promise<void> {
  await perform(async () => {
    if (!form.name.trim() || !form.anchor_period_end_date) {
      errorText.value = t('payrollRequiredSchedule')
      return
    }
    const payload = payrollSchedulePayload({
      ...(editingId.value ? { id: editingId.value } : {}),
      name: form.name.trim(),
      frequency: form.frequency,
      anchor_period_end_date: form.anchor_period_end_date,
      default_pay_offset_days: Number(form.default_pay_offset_days),
      is_active: form.is_active,
    })
    const saved = await api.savePaySchedule(slug.value, payload, lock.credentials.value)
    await lock.release()
    showForm.value = false
    statusText.value = t('payrollScheduleSaved', { name: saved.name })
    await load()
  })
}

async function showNextPeriod(schedule: PayrollSchedule): Promise<void> {
  await perform(async () => {
    preview.value = await api.nextPayPeriod(slug.value, schedule.id)
    previewFor.value = schedule.id
  })
}

void load()
</script>

<template>
  <AppShell>
    <div class="flex flex-wrap items-end justify-between gap-3">
      <div>
        <p v-if="company" class="text-sm text-muted-foreground">{{ company.name }}</p>
        <h1 class="mt-1 text-2xl font-semibold">{{ t('payrollSchedulesHeading') }}</h1>
        <p class="mt-2 max-w-2xl text-sm text-muted-foreground">{{ t('payrollSchedulesIntro') }}</p>
      </div>
      <button type="button" class="rounded-md bg-primary px-4 py-2 text-sm text-primary-foreground" data-testid="new-schedule" @click="openCreate">
        {{ t('payrollNewSchedule') }}
      </button>
    </div>

    <Notice v-if="errorText" class="mt-4" kind="error" :message="errorText" />
    <Notice v-if="statusText" class="mt-4" kind="status" :message="statusText" />

    <div v-if="showForm" class="mt-6 rounded-lg border border-border bg-card p-4">
      <h2 class="text-lg font-semibold">{{ editingId ? t('payrollEditSchedule') : t('payrollNewSchedule') }}</h2>
      <div class="mt-4 grid gap-4 sm:grid-cols-2">
        <label class="text-sm">
          {{ t('payrollScheduleName') }}
          <input v-model="form.name" data-testid="schedule-name" class="mt-1 w-full rounded-md border border-border bg-background px-3 py-2" />
        </label>
        <label class="text-sm">
          {{ t('payrollFrequency') }}
          <select v-model="form.frequency" data-testid="schedule-frequency" class="mt-1 w-full rounded-md border border-border bg-background px-3 py-2">
            <option v-for="frequency in PAY_FREQUENCIES" :key="frequency" :value="frequency">{{ frequencyLabel(frequency) }}</option>
          </select>
        </label>
        <label class="text-sm">
          {{ t('payrollScheduleAnchor') }}
          <input v-model="form.anchor_period_end_date" type="date" data-testid="schedule-anchor" class="mt-1 w-full rounded-md border border-border bg-background px-3 py-2" />
        </label>
        <label class="text-sm">
          {{ t('payrollScheduleOffset') }}
          <input v-model.number="form.default_pay_offset_days" type="number" min="0" max="60" data-testid="schedule-offset" class="mt-1 w-full rounded-md border border-border bg-background px-3 py-2" />
        </label>
      </div>
      <label class="mt-4 flex items-center gap-2 text-sm">
        <input v-model="form.is_active" type="checkbox" data-testid="schedule-active" />
        {{ t('payrollActive') }}
      </label>
      <div class="mt-4 flex gap-2">
        <button type="button" class="rounded-md bg-primary px-4 py-2 text-sm text-primary-foreground" :disabled="busy" data-testid="schedule-save" @click="save">
          {{ t('save') }}
        </button>
        <button type="button" class="rounded-md border border-border px-4 py-2 text-sm" @click="showForm = false; void lock.release()">{{ t('cancel') }}</button>
      </div>
    </div>

    <div class="mt-6 overflow-x-auto rounded-lg border border-border">
      <table class="w-full text-sm">
        <thead class="bg-muted text-left">
          <tr>
            <th class="px-4 py-2">{{ t('payrollScheduleName') }}</th>
            <th class="px-4 py-2">{{ t('payrollFrequency') }}</th>
            <th class="px-4 py-2 text-right">{{ t('payrollPeriodsPerYear') }}</th>
            <th class="px-4 py-2">{{ t('payrollScheduleAnchor') }}</th>
            <th class="px-4 py-2 text-right">{{ t('payrollScheduleOffset') }}</th>
            <th class="px-4 py-2"></th>
          </tr>
        </thead>
        <tbody class="divide-y divide-border">
          <tr v-if="loading"><td colspan="6" class="px-4 py-6 text-center text-muted-foreground">{{ t('payrollLoading') }}</td></tr>
          <tr v-else-if="items.length === 0"><td colspan="6" class="px-4 py-6 text-center text-muted-foreground">{{ t('payrollNoSchedules') }}</td></tr>
          <template v-for="schedule in items" :key="schedule.id">
            <tr :class="schedule.is_active ? '' : 'opacity-50'" data-testid="schedule-row">
              <td class="px-4 py-2 font-medium">{{ schedule.name }}</td>
              <td class="px-4 py-2">{{ frequencyLabel(schedule.frequency) }}</td>
              <td class="px-4 py-2 text-right font-mono">{{ schedule.periods_per_year }}</td>
              <td class="px-4 py-2">{{ schedule.anchor_period_end_date }}</td>
              <td class="px-4 py-2 text-right font-mono">{{ schedule.default_pay_offset_days }}</td>
              <td class="px-4 py-2 text-right">
                <button type="button" class="mr-3 text-sm underline" data-testid="schedule-next" @click="showNextPeriod(schedule)">{{ t('payrollNextPeriod') }}</button>
                <button type="button" class="text-sm underline" data-testid="schedule-edit" @click="openEdit(schedule)">{{ t('edit') }}</button>
              </td>
            </tr>
            <tr v-if="previewFor === schedule.id && preview">
              <td colspan="6" class="bg-muted/40 px-4 py-2 text-sm">
                {{ t('payrollNextPeriodValue', { start: preview.period_start, end: preview.period_end, pay: preview.pay_date }) }}
              </td>
            </tr>
          </template>
        </tbody>
      </table>
    </div>
  </AppShell>
</template>
