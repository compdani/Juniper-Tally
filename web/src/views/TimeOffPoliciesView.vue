<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { parseDecimalToCents } from '@/accounting/api'
import { companyBySlug } from '@/auth/me'
import { cachedMe } from '@/auth/session'
import AppShell from '@/components/AppShell.vue'
import Notice from '@/components/Notice.vue'
import { useServerEditLock } from '@/editlock/useEditLock'
import type { EditLocksApi } from '@/editlock/api'
import {
  payrollApi,
  type PayrollApi,
  type TimeOffAccrualMethod,
  type TimeOffPolicy,
  type TimeOffUnit,
} from '@/payroll/api'

const props = defineProps<{ api?: PayrollApi; locks?: EditLocksApi }>()
const api = props.api ?? payrollApi
const { t } = useI18n()
const route = useRoute()
const slug = computed(() => (typeof route.params.company === 'string' ? route.params.company : ''))
const me = computed(() => cachedMe('staff'))
const company = computed(() => (me.value ? companyBySlug(me.value, slug.value) : undefined))

const policies = ref<TimeOffPolicy[]>([])
const loading = ref(false)
const busy = ref(false)
const errorText = ref('')
const statusText = ref('')
const showForm = ref(false)
const editingId = ref<number | null>(null)
const lock = useServerEditLock({ locks: props.locks, onError: (err) => { errorText.value = err instanceof Error ? err.message : t('payrollUnexpectedError') } })
const form = reactive({
  name: '',
  code: '',
  category: 'sick',
  unit: 'hours' as TimeOffUnit,
  accrual_method: 'per_pay_period' as TimeOffAccrualMethod,
  rate: '',
  annual_cap: '',
  carryover: '',
  paid: true,
  is_default: false,
  is_active: true,
})

const categories = [
  ['vacation', 'Vacation'],
  ['sick', 'Sick'],
  ['personal', 'Personal'],
  ['bereavement', 'Bereavement'],
  ['other', 'Other'],
  ['unpaid', 'Unpaid'],
] as const
const accrualMethods = [
  ['manual', 'Manual'],
  ['per_pay_period', 'Per pay period'],
  ['per_hour_worked', 'Per hour worked'],
  ['beginning_of_year', 'Beginning of year'],
  ['anniversary', 'Anniversary'],
] as const

const isDollar = computed(() => form.unit === 'dollars')
const rateLabel = computed(() => {
  if (form.accrual_method === 'manual') return ''
  if (isDollar.value) return t('timeOffRatePercent')
  if (form.accrual_method === 'per_hour_worked') return t('timeOffRatePerHour')
  if (form.accrual_method === 'per_pay_period') return t('timeOffRatePerPeriod')
  return t('timeOffRatePerYear')
})
const unitLabel = computed(() => (isDollar.value ? '$' : 'hours'))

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
  try {
    policies.value = (await api.listTimeOffPolicies(slug.value)).items
  } catch (err) {
    errorText.value = describe(err)
  } finally {
    loading.value = false
  }
}

function resetForm(): void {
  editingId.value = null
  form.name = ''
  form.code = ''
  form.category = 'sick'
  form.unit = 'hours'
  form.accrual_method = 'per_pay_period'
  form.rate = ''
  form.annual_cap = ''
  form.carryover = ''
  form.paid = true
  form.is_default = false
  form.is_active = true
}

function openCreate(): void {
  void lock.release()
  resetForm()
  showForm.value = true
}

async function openEdit(policy: TimeOffPolicy): Promise<void> {
  const claimed = await lock.begin(slug.value, 'time_off_policies', policy.record_id)
  if (!claimed) {
    errorText.value = lock.message.value || t('editLockExpired')
    return
  }
  editingId.value = policy.id
  form.name = policy.name
  form.code = policy.code
  form.category = policy.category
  form.unit = policy.unit as TimeOffUnit
  form.accrual_method = policy.accrual_method as TimeOffAccrualMethod
  if (policy.unit === 'dollars') {
    form.rate = (policy.rate_bp / 100).toString()
  } else if (policy.accrual_method === 'per_hour_worked') {
    form.rate = (policy.rate_bp / 10000).toString()
  } else {
    form.rate = policy.rate_hours
  }
  form.annual_cap = policy.unit === 'dollars'
    ? (policy.annual_cap_cents === null ? '' : (policy.annual_cap_cents / 100).toString())
    : (policy.annual_cap_hours ?? '')
  form.carryover = policy.unit === 'dollars'
    ? (policy.carryover_max_cents === null ? '' : (policy.carryover_max_cents / 100).toString())
    : (policy.carryover_max_hours ?? '')
  form.paid = policy.paid
  form.is_default = policy.is_default
  form.is_active = policy.is_active
  showForm.value = true
}

async function save(): Promise<void> {
  await perform(async () => {
    if (!form.name.trim()) {
      errorText.value = t('timeOffRequiredPolicyName')
      return
    }
    const rate = Number(form.rate || 0)
    let rateHours = '0'
    let rateBp = 0
    if (isDollar.value) {
      const cents = parseDecimalToCents(form.rate || '0')
      if (cents === null) {
        errorText.value = t('timeOffRequiredRate')
        return
      }
      rateBp = cents
    } else if (form.accrual_method === 'per_hour_worked') {
      rateBp = Math.round(rate * 10000)
    } else {
      rateHours = String(rate)
    }
    const cap = form.annual_cap.trim()
    const carry = form.carryover.trim()
    let capHours: string | null = null
    let capCents: number | null = null
    let carryHours: string | null = null
    let carryCents: number | null = null
    if (isDollar.value) {
      if (cap) {
        const cents = parseDecimalToCents(cap)
        if (cents === null) { errorText.value = t('timeOffRequiredRate'); return }
        capCents = cents
      }
      if (carry) {
        const cents = parseDecimalToCents(carry)
        if (cents === null) { errorText.value = t('timeOffRequiredRate'); return }
        carryCents = cents
      }
    } else {
      if (cap) {
        if (Number.isNaN(Number(cap))) { errorText.value = t('timeOffRequiredRate'); return }
        capHours = cap
      }
      if (carry) {
        if (Number.isNaN(Number(carry))) { errorText.value = t('timeOffRequiredRate'); return }
        carryHours = carry
      }
    }
    const saved = await api.saveTimeOffPolicy(slug.value, {
      ...(editingId.value ? { id: editingId.value } : {}),
      name: form.name.trim(),
      code: form.code.trim(),
      category: form.category,
      unit: form.unit,
      accrual_method: form.accrual_method,
      rate_hours: rateHours,
      rate_bp: rateBp,
      annual_cap_hours: capHours,
      annual_cap_cents: capCents,
      carryover_max_hours: carryHours,
      carryover_max_cents: carryCents,
      paid: form.paid,
      is_default: form.is_default,
      is_active: form.is_active,
    }, lock.credentials.value)
    await lock.release()
    showForm.value = false
    statusText.value = t('timeOffPolicySaved', { name: saved.name })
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
        <h1 class="mt-1 text-2xl font-semibold">{{ t('timeOffPoliciesHeading') }}</h1>
        <p class="mt-2 max-w-2xl text-sm text-muted-foreground">{{ t('timeOffPoliciesIntro') }}</p>
      </div>
      <button type="button" class="rounded-md bg-primary px-4 py-2 text-sm text-primary-foreground" data-testid="new-policy" @click="openCreate">
        {{ t('timeOffNewPolicy') }}
      </button>
    </div>

    <Notice v-if="errorText" class="mt-4" kind="error" :message="errorText" />
    <Notice v-if="statusText" class="mt-4" kind="status" :message="statusText" />

    <div v-if="showForm" class="mt-6 rounded-lg border border-border bg-card p-4">
      <h2 class="text-lg font-semibold">{{ editingId ? t('timeOffEditPolicy') : t('timeOffNewPolicy') }}</h2>
      <div class="mt-4 grid gap-4 sm:grid-cols-2">
        <label class="text-sm">
          {{ t('timeOffPolicyName') }}
          <input v-model="form.name" data-testid="policy-name" class="mt-1 w-full rounded-md border border-border bg-background px-3 py-2" />
        </label>
        <label class="text-sm">
          {{ t('timeOffPolicyCode') }}
          <input v-model="form.code" data-testid="policy-code" class="mt-1 w-full rounded-md border border-border bg-background px-3 py-2" />
        </label>
        <label class="text-sm">
          {{ t('timeOffCategory') }}
          <select v-model="form.category" data-testid="policy-category" class="mt-1 w-full rounded-md border border-border bg-background px-3 py-2">
            <option v-for="[value, label] in categories" :key="value" :value="value">{{ label }}</option>
          </select>
        </label>
        <label class="text-sm">
          {{ t('timeOffUnit') }}
          <select v-model="form.unit" data-testid="policy-unit" class="mt-1 w-full rounded-md border border-border bg-background px-3 py-2">
            <option value="hours">Hours</option>
            <option value="dollars">Dollars</option>
          </select>
        </label>
        <label class="text-sm">
          {{ t('timeOffAccrualMethod') }}
          <select v-model="form.accrual_method" data-testid="policy-accrual-method" class="mt-1 w-full rounded-md border border-border bg-background px-3 py-2">
            <option v-for="[value, label] in accrualMethods" :key="value" :value="value">{{ label }}</option>
          </select>
        </label>
        <label v-if="rateLabel" class="text-sm">
          {{ rateLabel }}
          <input v-model="form.rate" data-testid="policy-rate" class="mt-1 w-full rounded-md border border-border bg-background px-3 py-2 text-right font-mono" />
        </label>
        <label class="text-sm">
          {{ t('timeOffAnnualCap', { unit: unitLabel }) }}
          <input v-model="form.annual_cap" data-testid="policy-cap" class="mt-1 w-full rounded-md border border-border bg-background px-3 py-2 text-right font-mono" />
        </label>
        <label class="text-sm">
          {{ t('timeOffCarryover', { unit: unitLabel }) }}
          <input v-model="form.carryover" data-testid="policy-carryover" class="mt-1 w-full rounded-md border border-border bg-background px-3 py-2 text-right font-mono" />
        </label>
      </div>
      <div class="mt-4 flex flex-wrap gap-6 text-sm">
        <label class="flex items-center gap-2"><input v-model="form.paid" type="checkbox" data-testid="policy-paid" /> {{ t('timeOffPaid') }}</label>
        <label class="flex items-center gap-2"><input v-model="form.is_default" type="checkbox" data-testid="policy-default" /> {{ t('timeOffDefault') }}</label>
        <label class="flex items-center gap-2"><input v-model="form.is_active" type="checkbox" data-testid="policy-active" /> {{ t('payrollActive') }}</label>
      </div>
      <div class="mt-4 flex gap-2">
        <button type="button" class="rounded-md bg-primary px-4 py-2 text-sm text-primary-foreground" :disabled="busy" data-testid="policy-save" @click="save">{{ t('save') }}</button>
        <button type="button" class="rounded-md border border-border px-4 py-2 text-sm" @click="showForm = false; void lock.release()">{{ t('cancel') }}</button>
      </div>
    </div>

    <div class="mt-6 overflow-x-auto rounded-lg border border-border">
      <table class="w-full text-sm">
        <thead class="bg-muted text-left">
          <tr>
            <th class="px-4 py-2">{{ t('timeOffPolicyName') }}</th>
            <th class="px-4 py-2">{{ t('timeOffCategory') }}</th>
            <th class="px-4 py-2">{{ t('timeOffAccrualMethod') }}</th>
            <th class="px-4 py-2">{{ t('timeOffPaid') }}</th>
            <th class="px-4 py-2"></th>
          </tr>
        </thead>
        <tbody class="divide-y divide-border">
          <tr v-if="loading"><td colspan="5" class="px-4 py-6 text-center text-muted-foreground">{{ t('payrollLoading') }}</td></tr>
          <tr v-else-if="policies.length === 0"><td colspan="5" class="px-4 py-6 text-center text-muted-foreground">{{ t('timeOffPoliciesEmpty') }}</td></tr>
          <tr v-for="policy in policies" :key="policy.id" :class="policy.is_active ? '' : 'opacity-50'" data-testid="policy-row">
            <td class="px-4 py-2 font-medium">{{ policy.name }} <span class="text-xs text-muted-foreground">{{ policy.code }}</span></td>
            <td class="px-4 py-2">{{ policy.category }}</td>
            <td class="px-4 py-2">{{ policy.accrual_method }}</td>
            <td class="px-4 py-2">{{ policy.paid ? t('yes') : t('no') }}</td>
            <td class="px-4 py-2 text-right"><button type="button" class="text-sm underline" data-testid="policy-edit" @click="openEdit(policy)">{{ t('edit') }}</button></td>
          </tr>
        </tbody>
      </table>
    </div>
  </AppShell>
</template>
