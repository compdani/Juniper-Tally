<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { formatCents, parseDecimalToCents } from '@/accounting/api'
import { companyBySlug } from '@/auth/me'
import { cachedMe } from '@/auth/session'
import AppShell from '@/components/AppShell.vue'
import Notice from '@/components/Notice.vue'
import { contactsApi, type ContactsApi, type ContactRecord } from '@/contacts/api'
import {
  PAY_FREQUENCIES,
  PayrollApiError,
  payrollApi,
  type EmployeePayrollProfileDetail,
  type EmployeePayrollProfileWritePayload,
  type PayFrequency,
  type PayrollApi,
  type PayrollProfileOptions,
  type PayrollRecurringItem,
} from '@/payroll/api'

const props = defineProps<{
  api?: PayrollApi
  contacts?: Pick<ContactsApi, 'listContacts' | 'getContact'>
}>()

const api = props.api ?? payrollApi
const directory = props.contacts ?? contactsApi
const { t } = useI18n()
const route = useRoute()

const slug = computed(() => (typeof route.params.company === 'string' ? route.params.company : ''))
const me = computed(() => cachedMe('staff'))
const company = computed(() => (me.value ? companyBySlug(me.value, slug.value) : undefined))
const setupContactId = computed(() => Number(route.params.contact ?? 0))
const setupMode = computed(() => route.name === 'payroll-employee-setup')

const loading = ref(false)
const busy = ref(false)
const loadError = ref('')
const errorText = ref('')
const statusText = ref('')

function describe(err: unknown): string {
  if (err instanceof PayrollApiError) {
    return err.status === 0 ? t('payrollNetworkError') : err.message || t('payrollUnexpectedError')
  }
  if (err instanceof Error && err.message) {
    return err.message
  }
  return t('payrollUnexpectedError')
}

async function perform(fn: () => Promise<void>): Promise<boolean> {
  if (busy.value) {
    return false
  }
  busy.value = true
  errorText.value = ''
  statusText.value = ''
  try {
    await fn()
    return true
  } catch (err) {
    errorText.value = describe(err)
    return false
  } finally {
    busy.value = false
  }
}

function contactLabel(contact: ContactRecord): string {
  return contact.display_name || contact.company_name || contact.email || `#${contact.id}`
}

function frequencyLabel(frequency: string): string {
  switch (frequency) {
    case 'weekly':
      return t('payrollFrequencyWeekly')
    case 'biweekly':
      return t('payrollFrequencyBiweekly')
    case 'semi_monthly':
      return t('payrollFrequencySemiMonthly')
    case 'monthly':
      return t('payrollFrequencyMonthly')
    default:
      return frequency
  }
}

function payTypeLabel(payType: string): string {
  switch (payType) {
    case 'salary':
      return t('payrollPayTypeSalary')
    case 'hourly':
      return t('payrollPayTypeHourly')
    default:
      return payType
  }
}

function rateLabel(profile: EmployeePayrollProfileDetail): string {
  const amount = formatCents(profile.rate_cents)
  return profile.pay_type === 'hourly'
    ? t('payrollRateHourlyValue', { amount })
    : t('payrollRateAnnualValue', { amount })
}

// --- list ---------------------------------------------------------------

const employees = ref<ContactRecord[]>([])
const profiles = ref<EmployeePayrollProfileDetail[]>([])
const search = ref('')
const onlyUnenrolled = ref(false)

const profileByContact = computed(() => {
  const map = new Map<number, EmployeePayrollProfileDetail>()
  for (const profile of profiles.value) {
    map.set(profile.contact_id, profile)
  }
  return map
})

const visibleEmployees = computed(() => {
  const needle = search.value.trim().toLowerCase()
  return employees.value.filter((employee) => {
    if (needle && !contactLabel(employee).toLowerCase().includes(needle)) {
      return false
    }
    if (onlyUnenrolled.value && profileByContact.value.has(employee.id)) {
      return false
    }
    return true
  })
})

async function loadList(): Promise<void> {
  const [employeePage, profilePage] = await Promise.all([
    directory.listContacts(slug.value, { role: 'employee', limit: 200 }),
    api.listEmployeeProfiles(slug.value),
  ])
  employees.value = employeePage.items
  profiles.value = profilePage.items
}

// --- setup --------------------------------------------------------------

const contact = ref<ContactRecord | null>(null)
const hasProfile = ref(false)
const profileId = ref(0)
const profileFrequency = ref<PayFrequency>('biweekly')
const profilePayType = ref<'salary' | 'hourly' | 'commission'>('salary')
const profileRate = ref('')
const profileVacation = ref('4')
const profileHireDate = ref('')
const profileDateOfBirth = ref('')
const profileEmployeeId = ref('')
const profileJobTitle = ref('')
const profileBankedOvertimeEnabled = ref(false)
const profileBankedOvertimeAgreementDate = ref('')
const profileBankedOvertimeMultiplierBp = ref<number | null>(null)
const profileAccrueVacation = ref(false)
const profileActive = ref(true)
const profileTaxId = ref('')
const hasSavedTaxId = ref(false)
const formError = ref('')
const profileOptions = ref<PayrollProfileOptions>({
  members: [], time_off_policies: [], classes: [], locations: [], payroll_schedules: [], wage_expense_accounts: [],
})
const profileTerminationDate = ref('')
const profileClassID = ref<number | null>(null)
const profileLocationID = ref<number | null>(null)
const profileScheduleID = ref<number | null>(null)
const profileWageAccountID = ref<number | null>(null)
const profileApprover = ref('')
const inviteStatus = ref('')
const inviteError = ref('')
const inviting = ref(false)

interface PolicyAssignmentRow {
  time_off_policy_id: string
  opening_balance: string
}

const policyRows = ref<PolicyAssignmentRow[]>([])

interface RecurringRow {
  kind: 'earning' | 'deduction' | 'contribution'
  code: string
  name: string
  calcType: 'fixed' | 'percent_of_gross'
  amount: string
  percent: string
  active: boolean
}

const recurringRows = ref<RecurringRow[]>([])
// Accrual templates are out of scope for this editor, but a save replaces the
// whole list through PUT, so carry the loaded accruals through unchanged.
const preservedAccruals = ref<PayrollRecurringItem[]>([])

function resetProfileForm(): void {
  hasProfile.value = false
  profileId.value = 0
  profileFrequency.value = 'biweekly'
  profilePayType.value = 'salary'
  profileRate.value = ''
  profileVacation.value = '4'
  profileHireDate.value = ''
  profileTerminationDate.value = ''
  profileClassID.value = null
  profileLocationID.value = null
  profileScheduleID.value = null
  profileWageAccountID.value = null
  profileDateOfBirth.value = ''
  profileEmployeeId.value = ''
  profileJobTitle.value = ''
  profileBankedOvertimeEnabled.value = false
  profileBankedOvertimeAgreementDate.value = ''
  profileBankedOvertimeMultiplierBp.value = null
  profileAccrueVacation.value = false
  profileActive.value = true
  profileTaxId.value = ''
  hasSavedTaxId.value = false
  formError.value = ''
  profileApprover.value = ''
  policyRows.value = []
  recurringRows.value = []
  preservedAccruals.value = []
}

function fillProfile(profile: EmployeePayrollProfileDetail): void {
  hasProfile.value = true
  profileId.value = profile.id
  profileFrequency.value = (profile.pay_frequency as PayFrequency) || 'biweekly'
  profilePayType.value = profile.pay_type === 'commission' ? 'commission' : profile.pay_type === 'hourly' ? 'hourly' : 'salary'
  profileRate.value = centsToInput(profile.rate_cents)
  profileVacation.value = (profile.vacation_rate_bps / 100).toFixed(2)
  profileHireDate.value = profile.hire_date || ''
  profileTerminationDate.value = profile.termination_date || ''
  profileClassID.value = profile.class_id || null
  profileLocationID.value = profile.location_id || null
  profileScheduleID.value = profile.payroll_schedule_id || null
  profileWageAccountID.value = profile.wage_expense_account_id || null
  profileDateOfBirth.value = profile.date_of_birth || ''
  profileEmployeeId.value = profile.employee_id || ''
  profileJobTitle.value = profile.job_title || ''
  profileBankedOvertimeEnabled.value = profile.banked_overtime_enabled
  profileBankedOvertimeAgreementDate.value = profile.banked_overtime_agreement_date || ''
  profileBankedOvertimeMultiplierBp.value = profile.banked_overtime_multiplier_bp ?? null
  profileAccrueVacation.value = profile.accrue_vacation
  profileActive.value = profile.active
  hasSavedTaxId.value = profile.has_tax_id
  profileTaxId.value = ''
  profileApprover.value = profile.approver_user_id || ''
  policyRows.value = (profile.time_off_policies ?? []).map((assignment) => ({
    time_off_policy_id: String(assignment.time_off_policy_id),
    opening_balance: assignment.opening_balance,
  }))
}

function centsToInput(cents: number): string {
  return (cents / 100).toFixed(2)
}

function fillRecurring(items: PayrollRecurringItem[]): void {
  recurringRows.value = items.map((item) => ({
    kind:
      item.kind === 'deduction' || item.kind === 'contribution' ? item.kind : 'earning',
    code: item.code,
    name: item.name,
    calcType: item.calc_type === 'percent_of_gross' ? 'percent_of_gross' : 'fixed',
    amount: item.amount_cents ? centsToInput(item.amount_cents) : '',
    percent: item.percent_bp ? String(item.percent_bp / 100) : '',
    active: item.active,
  }))
}

async function loadSetup(): Promise<void> {
  resetProfileForm()
  const [employee, profileResult, options] = await Promise.all([
    directory.getContact(slug.value, setupContactId.value),
    api.getEmployeeProfile(slug.value, setupContactId.value).catch((err: unknown) => {
      if (err instanceof PayrollApiError && err.status === 404) {
        return null
      }
      throw err
    }),
    api.payrollProfileOptions(slug.value),
  ])
  profileOptions.value = options
  contact.value = employee
  if (profileResult) {
    fillProfile(profileResult)
    const recurring = await api.listPayrollRecurringItems(slug.value, setupContactId.value)
    fillRecurring(recurring.items.filter((item) => item.kind !== 'accrual'))
    preservedAccruals.value = recurring.items.filter((item) => item.kind === 'accrual')
  }
}

async function load(): Promise<void> {
  loading.value = true
  loadError.value = ''
  try {
    if (setupMode.value) {
      await loadSetup()
    } else {
      await loadList()
    }
  } catch (err) {
    loadError.value = describe(err)
  } finally {
    loading.value = false
  }
}

watch(
  () => [route.name, route.params.company, route.params.contact] as const,
  () => {
    errorText.value = ''
    statusText.value = ''
    void load()
  },
  { immediate: true },
)

function addRecurringRow(): void {
  recurringRows.value.push({
    kind: 'earning',
    code: '',
    name: '',
    calcType: 'fixed',
    amount: '',
    percent: '',
    active: true,
  })
}

function removeRecurringRow(index: number): void {
  recurringRows.value.splice(index, 1)
}

function recurringPayload(): PayrollRecurringItem[] | null {
  const items: PayrollRecurringItem[] = []
  for (const [index, row] of recurringRows.value.entries()) {
    const code = row.code.trim().toLowerCase()
    if (!/^[a-z0-9][a-z0-9_-]{0,39}$/.test(code)) {
      formError.value = t('payrollRecurringRequiredCode', { line: index + 1 })
      return null
    }
    const name = row.name.trim()
    if (!name) {
      formError.value = t('payrollRecurringRequiredName', { line: index + 1 })
      return null
    }
    const item: PayrollRecurringItem = {
      kind: row.kind,
      code,
      name,
      calc_type: row.calcType,
      amount_cents: 0,
      percent_bp: 0,
      add_to_bases_only: false,
      subtract_from_salary: false,
      active: row.active,
    }
    if (row.calcType === 'percent_of_gross') {
      const percent = Number(row.percent.trim())
      if (!Number.isFinite(percent) || percent < 0 || percent > 1000) {
        formError.value = t('payrollRecurringRequiredAmount', { line: index + 1 })
        return null
      }
      item.percent_bp = Math.round(percent * 100)
    } else {
      const cents = parseDecimalToCents(row.amount)
      if (cents === null || cents < 0) {
        formError.value = t('payrollRecurringRequiredAmount', { line: index + 1 })
        return null
      }
      item.amount_cents = cents
    }
    items.push(item)
  }
  return items
}

function addPolicyRow(): void {
  policyRows.value.push({ time_off_policy_id: '', opening_balance: '' })
}

function removePolicyRow(index: number): void {
  policyRows.value.splice(index, 1)
}

function policyUnit(policyID: string): string {
  const policy = profileOptions.value.time_off_policies.find((item) => String(item.id) === policyID)
  return policy?.unit === 'dollars' ? t('payrollPolicyUnitDollars') : t('payrollPolicyUnitHours')
}

function saveProfile(): void {
  formError.value = ''
  if (!contact.value) {
    formError.value = t('payrollRequiredEmployeeProfile')
    return
  }
  const rate = parseDecimalToCents(profileRate.value)
  if (rate === null || rate < 0) {
    formError.value = t('payrollRequiredRate')
    return
  }
  const vacation = parseDecimalToCents(profileVacation.value)
  if (vacation === null || vacation < 0 || vacation > 2500) {
    formError.value = t('payrollRequiredVacation')
    return
  }
  for (const value of [
    profileHireDate.value,
    profileDateOfBirth.value,
    profileBankedOvertimeAgreementDate.value,
  ]) {
    if (value.trim() && !/^\d{4}-\d{2}-\d{2}$/.test(value.trim())) {
      formError.value = t('payrollRequiredDates')
      return
    }
  }
  for (const [index, row] of policyRows.value.entries()) {
    if (!row.time_off_policy_id && row.opening_balance.trim()) {
      formError.value = t('payrollRequiredPolicy', { line: index + 1 })
      return
    }
    if (row.opening_balance.trim() && parseDecimalToCents(row.opening_balance) === null) {
      formError.value = t('payrollRequiredOpeningBalance', { line: index + 1 })
      return
    }
    if (row.opening_balance.trim()) {
      const cents = parseDecimalToCents(row.opening_balance)
      if (cents === null || cents < 0) {
        formError.value = t('payrollRequiredOpeningBalance', { line: index + 1 })
        return
      }
    }
  }

  const taxId = profileTaxId.value.trim()
  profileTaxId.value = ''

  const items = recurringPayload()
  if (!items) {
    return
  }
  const allItems = [...items, ...preservedAccruals.value]

  const payload: EmployeePayrollProfileWritePayload = {
    contact_id: contact.value.id,
    pay_frequency: profileFrequency.value,
    pay_type: profilePayType.value,
    rate_cents: rate,
    vacation_rate_bps: vacation,
    ...(taxId ? { tax_id: taxId } : {}),
    active: profileActive.value,
    accrue_vacation: profileAccrueVacation.value,
    hire_date: profileHireDate.value.trim(),
    termination_date: profileTerminationDate.value.trim(),
    date_of_birth: profileDateOfBirth.value.trim(),
    employee_id: profileEmployeeId.value.trim(),
    job_title: profileJobTitle.value.trim(),
    ...(profileClassID.value ? { class_id: profileClassID.value } : {}),
    ...(profileLocationID.value ? { location_id: profileLocationID.value } : {}),
    ...(profileScheduleID.value ? { payroll_schedule_id: profileScheduleID.value } : {}),
    ...(profileWageAccountID.value ? { wage_expense_account_id: profileWageAccountID.value } : {}),
    banked_overtime_enabled: profileBankedOvertimeEnabled.value,
    banked_overtime_agreement_date: profileBankedOvertimeAgreementDate.value.trim(),
    banked_overtime_multiplier_bp: profileBankedOvertimeMultiplierBp.value,
    approver_user_id: profileApprover.value,
    time_off_policies: policyRows.value
      .filter((row) => row.time_off_policy_id)
      .map((row) => ({
        time_off_policy_id: Number(row.time_off_policy_id),
        opening_balance: row.opening_balance.trim() || '0',
      })),
  }

  void perform(async () => {
    const result = await api.saveEmployeePayrollProfile(slug.value, payload)
    await api.savePayrollRecurringItems(slug.value, contact.value?.id ?? 0, allItems)
    hasProfile.value = true
    profileId.value = result.id
    hasSavedTaxId.value = result.has_tax_id
    statusText.value = t('payrollProfileSaved', {
      name: contact.value ? contactLabel(contact.value) : String(payload.contact_id),
    })
  })
}

function rateFor(contactId: number): string {
  const profile = profileByContact.value.get(contactId)
  return profile ? rateLabel(profile) : '—'
}

async function sendPortalInvite(): Promise<void> {
  if (!contact.value || !profileId.value) {
    inviteError.value = t('payrollPortalInviteNeedsProfile')
    return
  }
  inviting.value = true
  inviteStatus.value = ''
  inviteError.value = ''
  try {
    const result = await api.sendEmployeePortalInvite(slug.value, contact.value.id)
    inviteStatus.value = result.sent
      ? t('payrollPortalInviteSent', { email: result.email })
      : t('payrollPortalInvitePrepared', { email: result.email })
  } catch (err) {
    inviteError.value = err instanceof Error && err.message ? err.message : t('payrollPortalInviteError')
  } finally {
    inviting.value = false
  }
}
</script>

<template>
  <AppShell>
    <div class="flex flex-wrap items-start justify-between gap-4">
      <div>
        <p v-if="company" class="text-sm text-muted-foreground">{{ company.name }}</p>
        <h1 class="mt-1 text-2xl font-semibold">
          {{ setupMode ? t('payrollSetupHeading') : t('payrollEmployeesHeading') }}
        </h1>
        <p class="mt-2 max-w-2xl text-sm text-muted-foreground">
          {{ setupMode ? t('payrollSetupIntro') : t('payrollEmployeesIntro') }}
        </p>
      </div>
      <div class="flex flex-wrap gap-2">
        <RouterLink
          :to="{ name: 'payroll', params: { company: slug } }"
          class="inline-flex h-10 items-center justify-center rounded-md border border-border bg-card px-4 text-sm font-medium"
        >
          {{ t('payrollBackToPayroll') }}
        </RouterLink>
        <RouterLink
          v-if="setupMode"
          :to="{ name: 'payroll-employees', params: { company: slug } }"
          data-testid="back-to-employees"
          class="inline-flex h-10 items-center justify-center rounded-md border border-border bg-card px-4 text-sm font-medium"
        >
          {{ t('back') }}
        </RouterLink>
      </div>
    </div>

    <div class="mt-4 space-y-3">
      <Notice v-if="loadError" kind="error" :message="loadError" />
      <Notice v-if="errorText" kind="error" :message="errorText" />
      <Notice v-if="statusText" kind="status" :message="statusText" />
    </div>

    <p v-if="loading" class="mt-6 text-sm text-muted-foreground">{{ t('payrollLoading') }}</p>

    <template v-else>
      <section v-if="!setupMode" class="mt-6" data-testid="employees-panel">
        <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:gap-4">
          <input
            v-model="search"
            data-testid="employee-search"
            class="w-full rounded-md border border-border bg-card px-3 py-2 sm:max-w-md"
            type="search"
            :placeholder="t('payrollSearchEmployees')"
          />
          <label class="inline-flex items-center gap-2 text-sm">
            <input v-model="onlyUnenrolled" data-testid="only-unenrolled" type="checkbox" />
            {{ t('payrollOnlyUnenrolled') }}
          </label>
        </div>

        <p
          v-if="!visibleEmployees.length"
          class="mt-6 rounded-lg border border-border bg-card px-4 py-6 text-sm text-muted-foreground"
          data-testid="employees-empty"
        >
          {{ t('payrollNoEmployeesFound') }}
        </p>
        <div v-else class="mt-4 overflow-x-auto rounded-lg border border-border bg-card">
          <table class="w-full text-left text-sm" data-testid="employees-table">
            <thead class="bg-muted">
              <tr>
                <th class="px-3 py-2 font-medium">{{ t('payrollColEmployee') }}</th>
                <th class="px-3 py-2 font-medium">{{ t('payrollColStatus') }}</th>
                <th class="px-3 py-2 font-medium">{{ t('payrollColType') }}</th>
                <th class="px-3 py-2 text-right font-medium">{{ t('payrollColRate') }}</th>
                <th class="px-3 py-2 font-medium">{{ t('payrollColActions') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="employee in visibleEmployees"
                :key="employee.id"
                class="border-t border-border"
                :data-testid="`employee-row-${employee.id}`"
              >
                <td class="px-3 py-2 font-medium">{{ contactLabel(employee) }}</td>
                <td class="px-3 py-2">
                  <span
                    v-if="profileByContact.get(employee.id)"
                    class="rounded-full bg-positive-bg px-2 py-0.5 text-xs font-medium text-positive"
                  >
                    {{ t('payrollEnrolled') }}
                  </span>
                  <span v-else class="rounded-full bg-muted px-2 py-0.5 text-xs font-medium">
                    {{ t('payrollNotEnrolled') }}
                  </span>
                </td>
                <td class="px-3 py-2">
                  {{
                    profileByContact.get(employee.id)
                      ? payTypeLabel(profileByContact.get(employee.id)?.pay_type ?? '')
                      : '—'
                  }}
                </td>
                <td class="px-3 py-2 text-right font-mono tabular-nums">
                  {{ rateFor(employee.id) }}
                </td>
                <td class="px-3 py-2 text-right">
                  <RouterLink
                    :to="{
                      name: 'payroll-employee-setup',
                      params: { company: slug, contact: employee.id },
                    }"
                    :data-testid="`setup-employee-${employee.id}`"
                    class="inline-flex h-8 items-center justify-center rounded-md bg-primary px-3 text-xs font-medium text-primary-foreground"
                  >
                    {{
                      profileByContact.has(employee.id) ? t('payrollEdit') : t('payrollSetUp')
                    }}
                  </RouterLink>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>

      <section v-else class="mt-6" data-testid="profile-form-section">
        <form
          class="rounded-lg border border-border bg-card p-5"
          data-testid="profile-form"
          @submit.prevent="saveProfile"
        >
          <div class="flex flex-wrap items-center justify-between gap-3">
            <h2 class="text-lg font-semibold">
              {{ contact ? contactLabel(contact) : t('payrollProfileFormHeading') }}
            </h2>
            <button
              v-if="profileId"
              type="button"
              class="inline-flex h-8 items-center rounded-md border border-border bg-card px-3 text-xs font-medium"
              :disabled="inviting"
              data-testid="send-portal-invite"
              @click="sendPortalInvite"
            >
              {{ inviting ? t('working') : t('payrollSendPortalInvite') }}
            </button>
          </div>
          <Notice v-if="formError" kind="error" :message="formError" class="mt-3" />
          <Notice v-if="inviteError" kind="error" :message="inviteError" class="mt-3" />
          <Notice v-if="inviteStatus" kind="status" :message="inviteStatus" class="mt-3" />

          <div class="mt-4 grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
            <div>
              <label class="text-sm font-medium" for="profile-frequency">
                {{ t('payrollFrequency') }}
              </label>
              <select
                id="profile-frequency"
                v-model="profileFrequency"
                data-testid="profile-frequency"
                class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
              >
                <option v-for="frequency in PAY_FREQUENCIES" :key="frequency" :value="frequency">
                  {{ frequencyLabel(frequency) }}
                </option>
              </select>
            </div>
            <div>
              <label class="text-sm font-medium" for="profile-pay-type">{{ t('payrollPayType') }}</label>
              <select
                id="profile-pay-type"
                v-model="profilePayType"
                data-testid="profile-pay-type"
                class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
              >
                <option value="salary">{{ t('payrollPayTypeSalary') }}</option>
                <option value="hourly">{{ t('payrollPayTypeHourly') }}</option>
                <option value="commission">{{ t('payrollPayTypeCommission') }}</option>
              </select>
            </div>
            <div>
              <label class="text-sm font-medium" for="profile-rate">{{ t('payrollRate') }}</label>
              <input
                id="profile-rate"
                v-model="profileRate"
                data-testid="profile-rate"
                class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2 text-right font-mono"
                type="text"
                inputmode="decimal"
              />
            </div>
            <div>
              <label class="text-sm font-medium" for="profile-vacation">
                {{ t('payrollVacationRate') }}
              </label>
              <input
                id="profile-vacation"
                v-model="profileVacation"
                data-testid="profile-vacation"
                class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2 text-right font-mono"
                type="text"
                inputmode="decimal"
              />
            </div>
            <div>
              <label class="text-sm font-medium" for="profile-hire-date">{{ t('payrollHireDate') }}</label>
              <input
                id="profile-hire-date"
                v-model="profileHireDate"
                data-testid="profile-hire-date"
                class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
                type="date"
              />
            </div>
            <div>
              <label class="text-sm font-medium" for="profile-date-of-birth">
                {{ t('payrollDateOfBirth') }}
              </label>
              <input
                id="profile-date-of-birth"
                v-model="profileDateOfBirth"
                data-testid="profile-date-of-birth"
                class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
                type="date"
              />
            </div>
            <div>
              <label class="text-sm font-medium" for="profile-employee-id">
                {{ t('payrollEmployeeId') }}
              </label>
              <input
                id="profile-employee-id"
                v-model="profileEmployeeId"
                data-testid="profile-employee-id"
                class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
                type="text"
                autocomplete="off"
              />
            </div>
            <div>
              <label class="text-sm font-medium" for="profile-job-title">
                {{ t('payrollJobTitle') }}
              </label>
              <input
                id="profile-job-title"
                v-model="profileJobTitle"
                data-testid="profile-job-title"
                class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
                type="text"
                autocomplete="off"
              />
            </div>
            <div>
              <label class="text-sm font-medium" for="profile-termination-date">Termination date</label>
              <input id="profile-termination-date" v-model="profileTerminationDate" data-testid="profile-termination-date" class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2" type="date" />
            </div>
            <div>
              <label class="text-sm font-medium" for="profile-class">Class</label>
              <select id="profile-class" v-model="profileClassID" data-testid="profile-class" class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2">
                <option :value="null">None</option>
                <option v-for="row in profileOptions.classes" :key="row.id" :value="row.id">{{ row.name }}</option>
              </select>
            </div>
            <div>
              <label class="text-sm font-medium" for="profile-location">Location</label>
              <select id="profile-location" v-model="profileLocationID" data-testid="profile-location" class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2">
                <option :value="null">None</option>
                <option v-for="row in profileOptions.locations" :key="row.id" :value="row.id">{{ row.name }}</option>
              </select>
            </div>
            <div>
              <label class="text-sm font-medium" for="profile-schedule">Pay schedule</label>
              <select id="profile-schedule" v-model="profileScheduleID" data-testid="profile-schedule" class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2">
                <option :value="null">None</option>
                <option v-for="row in profileOptions.payroll_schedules" :key="row.id" :value="row.id">{{ row.name }}</option>
              </select>
            </div>
            <div>
              <label class="text-sm font-medium" for="profile-wage-account">Wage expense account</label>
              <select id="profile-wage-account" v-model="profileWageAccountID" data-testid="profile-wage-account" class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2">
                <option :value="null">Company default</option>
                <option v-for="row in profileOptions.wage_expense_accounts" :key="row.id" :value="row.id">{{ row.name }}</option>
              </select>
            </div>
            <div>
              <label class="text-sm font-medium" for="profile-tax-id">{{ t('payrollTaxId') }}</label>
              <input
                id="profile-tax-id"
                v-model="profileTaxId"
                data-testid="profile-tax-id"
                class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2 font-mono"
                type="password"
                maxlength="128"
                autocomplete="off"
                :placeholder="hasSavedTaxId ? t('payrollTaxIdOnFile') : t('payrollTaxIdHint')"
              />
              <p
                v-if="hasSavedTaxId"
                class="mt-1 text-xs text-muted-foreground"
                data-testid="profile-tax-id-on-file"
              >
                {{ t('payrollTaxIdOnFile') }}
              </p>
            </div>
          </div>

          <div class="mt-4 flex flex-wrap gap-5">
            <label class="inline-flex items-center gap-2 text-sm">
              <input v-model="profileAccrueVacation" data-testid="profile-accrue-vacation" type="checkbox" />
              {{ t('payrollAccrueVacation') }}
            </label>
            <label class="inline-flex items-center gap-2 text-sm">
              <input v-model="profileActive" data-testid="profile-active" type="checkbox" />
              {{ t('payrollActive') }}
            </label>
          </div>

          <h3 class="mt-8 text-lg font-semibold">{{ t('payrollTimeOffHeading') }}</h3>
          <p class="mt-1 text-sm text-muted-foreground">{{ t('payrollTimeOffIntro') }}</p>
          <div class="mt-4 grid gap-4 sm:grid-cols-2">
            <div>
              <label class="text-sm font-medium" for="profile-approver">{{ t('payrollTimeOffApprover') }}</label>
              <select
                id="profile-approver"
                v-model="profileApprover"
                data-testid="profile-approver"
                class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
              >
                <option value="">{{ t('payrollTimeOffApproverAny') }}</option>
                <option v-for="member in profileOptions.members" :key="member.user_id" :value="member.user_id">
                  {{ member.name }}
                </option>
              </select>
              <p class="mt-1 text-xs text-muted-foreground">{{ t('payrollTimeOffApproverHint') }}</p>
            </div>
          </div>

          <div class="mt-4 space-y-2">
            <div
              v-for="(row, index) in policyRows"
              :key="index"
              class="flex flex-wrap items-end gap-3"
              :data-testid="`policy-row-${index}`"
            >
              <div>
                <label class="text-sm" :for="`policy-select-${index}`">{{ t('payrollPolicy') }}</label>
                <select
                  :id="`policy-select-${index}`"
                  v-model="row.time_off_policy_id"
                  :data-testid="`policy-select-${index}`"
                  class="mt-1 w-full min-w-[220px] rounded-md border border-border bg-card px-3 py-2"
                >
                  <option value="">{{ t('payrollPolicySelect') }}</option>
                  <option v-for="policy in profileOptions.time_off_policies" :key="policy.id" :value="String(policy.id)">
                    {{ policy.name }}
                  </option>
                </select>
              </div>
              <div>
                <label class="text-sm" :for="`policy-opening-${index}`">{{ t('payrollPolicyOpening') }}</label>
                <input
                  :id="`policy-opening-${index}`"
                  v-model="row.opening_balance"
                  :data-testid="`policy-opening-${index}`"
                  class="mt-1 w-36 rounded-md border border-border bg-card px-3 py-2 text-right font-mono"
                  inputmode="decimal"
                />
                <p class="mt-1 text-xs text-muted-foreground">{{ policyUnit(row.time_off_policy_id) }}</p>
              </div>
              <button
                type="button"
                :data-testid="`remove-policy-${index}`"
                class="inline-flex h-9 items-center justify-center rounded-md border border-border bg-card px-3 text-sm font-medium"
                @click="removePolicyRow(index)"
              >
                {{ t('payrollRemoveItem') }}
              </button>
            </div>
          </div>
          <button
            type="button"
            data-testid="add-policy"
            class="mt-3 inline-flex h-9 items-center justify-center rounded-md border border-border bg-card px-3 text-sm font-medium disabled:opacity-60"
            :disabled="profileOptions.time_off_policies.length === 0"
            @click="addPolicyRow"
          >
            {{ t('payrollPolicyAdd') }}
          </button>

          <h3 class="mt-8 text-lg font-semibold">{{ t('payrollRecurringHeading') }}</h3>
          <p class="mt-1 text-sm text-muted-foreground">{{ t('payrollRecurringIntro') }}</p>
          <p
            v-if="!recurringRows.length"
            class="mt-3 rounded-lg border border-border bg-card px-4 py-4 text-sm text-muted-foreground"
            data-testid="recurring-empty"
          >
            {{ t('payrollRecurringEmpty') }}
          </p>
          <div v-else class="mt-3 space-y-3">
            <div
              v-for="(row, index) in recurringRows"
              :key="index"
              class="grid items-end gap-3 rounded-lg border border-border bg-card p-3 sm:grid-cols-2 lg:grid-cols-6"
              :data-testid="`recurring-row-${index}`"
            >
              <div>
                <label class="text-sm" :for="`recurring-kind-${index}`">
                  {{ t('payrollRecurringKind') }}
                </label>
                <select
                  :id="`recurring-kind-${index}`"
                  v-model="row.kind"
                  :data-testid="`recurring-kind-${index}`"
                  class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
                >
                  <option value="earning">{{ t('payrollRecurringKindEarning') }}</option>
                  <option value="deduction">{{ t('payrollRecurringKindDeduction') }}</option>
                  <option value="contribution">{{ t('payrollRecurringKindContribution') }}</option>
                </select>
              </div>
              <div>
                <label class="text-sm" :for="`recurring-code-${index}`">
                  {{ t('payrollRecurringCode') }}
                </label>
                <input
                  :id="`recurring-code-${index}`"
                  v-model="row.code"
                  :data-testid="`recurring-code-${index}`"
                  class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2 font-mono"
                  type="text"
                  autocomplete="off"
                />
              </div>
              <div>
                <label class="text-sm" :for="`recurring-name-${index}`">
                  {{ t('payrollRecurringName') }}
                </label>
                <input
                  :id="`recurring-name-${index}`"
                  v-model="row.name"
                  :data-testid="`recurring-name-${index}`"
                  class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
                  type="text"
                  autocomplete="off"
                />
              </div>
              <div>
                <label class="text-sm" :for="`recurring-calc-${index}`">
                  {{ t('payrollRecurringCalcType') }}
                </label>
                <select
                  :id="`recurring-calc-${index}`"
                  v-model="row.calcType"
                  :data-testid="`recurring-calc-${index}`"
                  class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
                >
                  <option value="fixed">{{ t('payrollRecurringCalcFixed') }}</option>
                  <option value="percent_of_gross">{{ t('payrollRecurringCalcPercent') }}</option>
                </select>
              </div>
              <div>
                <label class="text-sm" :for="`recurring-amount-${index}`">
                  {{
                    row.calcType === 'percent_of_gross'
                      ? t('payrollRecurringPercent')
                      : t('payrollRecurringAmount')
                  }}
                </label>
                <input
                  v-if="row.calcType === 'percent_of_gross'"
                  :id="`recurring-amount-${index}`"
                  v-model="row.percent"
                  :data-testid="`recurring-percent-${index}`"
                  class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2 text-right font-mono"
                  type="text"
                  inputmode="decimal"
                />
                <input
                  v-else
                  :id="`recurring-amount-${index}`"
                  v-model="row.amount"
                  :data-testid="`recurring-amount-${index}`"
                  class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2 text-right font-mono"
                  type="text"
                  inputmode="decimal"
                />
              </div>
              <div class="flex items-end gap-2">
                <label class="inline-flex items-center gap-2 text-sm">
                  <input
                    v-model="row.active"
                    :data-testid="`recurring-active-${index}`"
                    type="checkbox"
                  />
                  {{ t('payrollRecurringActive') }}
                </label>
                <button
                  type="button"
                  :data-testid="`remove-recurring-${index}`"
                  class="inline-flex h-9 items-center justify-center rounded-md border border-border bg-card px-3 text-sm font-medium"
                  @click="removeRecurringRow(index)"
                >
                  {{ t('payrollRemoveItem') }}
                </button>
              </div>
            </div>
          </div>
          <button
            type="button"
            data-testid="add-recurring"
            class="mt-3 inline-flex h-9 items-center justify-center rounded-md border border-border bg-card px-3 text-sm font-medium"
            @click="addRecurringRow"
          >
            {{ t('payrollRecurringAdd') }}
          </button>

          <div class="mt-6 flex flex-wrap gap-2">
            <button
              type="submit"
              data-testid="save-profile"
              class="inline-flex h-10 items-center justify-center rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground disabled:opacity-60"
              :disabled="busy"
            >
              {{ t('payrollSaveProfile') }}
            </button>
          </div>
        </form>
      </section>
    </template>
  </AppShell>
</template>
