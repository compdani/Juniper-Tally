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
import type { MessageKey } from '@/i18n/en'
import {
  PAY_FREQUENCIES,
  PROVINCES,
  PayrollApiError,
  payrollApi,
  type EmployeePayrollProfileDetail,
  type EmployeePayrollProfileWritePayload,
  type PayFrequency,
  type PayrollApi,
  type PayrollRecurringItem,
  type ProvinceCode,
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

function provinceLabel(province: string): string {
  return t(`payrollProvince${province}` as MessageKey)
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
const profileProvince = ref<ProvinceCode>('ON')
const profileFrequency = ref<PayFrequency>('biweekly')
const profilePayType = ref<'salary' | 'hourly'>('salary')
const profileRate = ref('')
const profileFederalTd1 = ref('')
const profileProvincialTd1 = ref('')
const profileVacation = ref('4')
const profileDefaultHours = ref('')
const profileAdditionalTax = ref('')
const profileAnnualDeductions = ref('')
const profileHireDate = ref('')
const profileDateOfBirth = ref('')
const profileCpt30Date = ref('')
const profileEmployeeId = ref('')
const profileJobTitle = ref('')
const profileDocumentLocale = ref('')
const profileDentalCode = ref(0)
const profileIndianActExempt = ref(false)
const profileBankedOvertimeEnabled = ref(false)
const profileBankedOvertimeAgreementDate = ref('')
const profileBankedOvertimeMultiplierBp = ref<number | null>(null)
const profileWorkersCompRate = ref('')
const profileAccrueVacation = ref(false)
const profileIncomeTaxExempt = ref(false)
const profileFederalClaimZero = ref(false)
const profileProvincialClaimZero = ref(false)
const profileCppExempt = ref(false)
const profileEiExempt = ref(false)
const profileQpipExempt = ref(false)
const profileWorkersCompExempt = ref(false)
const profileActive = ref(true)
const profileSin = ref('')
const maskedSin = ref('')
const hasSavedSin = ref(false)
const sinError = ref('')
const formError = ref('')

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
  profileProvince.value = 'ON'
  profileFrequency.value = 'biweekly'
  profilePayType.value = 'salary'
  profileRate.value = ''
  profileFederalTd1.value = ''
  profileProvincialTd1.value = ''
  profileVacation.value = '4'
  profileDefaultHours.value = ''
  profileAdditionalTax.value = ''
  profileAnnualDeductions.value = ''
  profileHireDate.value = ''
  profileDateOfBirth.value = ''
  profileCpt30Date.value = ''
  profileEmployeeId.value = ''
  profileJobTitle.value = ''
  profileDocumentLocale.value = ''
  profileDentalCode.value = 0
  profileIndianActExempt.value = false
  profileBankedOvertimeEnabled.value = false
  profileBankedOvertimeAgreementDate.value = ''
  profileBankedOvertimeMultiplierBp.value = null
  profileWorkersCompRate.value = ''
  profileAccrueVacation.value = false
  profileIncomeTaxExempt.value = false
  profileFederalClaimZero.value = false
  profileProvincialClaimZero.value = false
  profileCppExempt.value = false
  profileEiExempt.value = false
  profileQpipExempt.value = false
  profileWorkersCompExempt.value = false
  profileActive.value = true
  profileSin.value = ''
  maskedSin.value = ''
  hasSavedSin.value = false
  sinError.value = ''
  formError.value = ''
  recurringRows.value = []
  preservedAccruals.value = []
}

function fillProfile(profile: EmployeePayrollProfileDetail): void {
  hasProfile.value = true
  profileId.value = profile.id
  profileProvince.value = (profile.province as ProvinceCode) || 'ON'
  profileFrequency.value = (profile.pay_frequency as PayFrequency) || 'biweekly'
  profilePayType.value = profile.pay_type === 'hourly' ? 'hourly' : 'salary'
  profileRate.value = centsToInput(profile.rate_cents)
  profileFederalTd1.value = centsToInput(profile.federal_td1_cents)
  profileProvincialTd1.value = centsToInput(profile.provincial_td1_cents)
  profileVacation.value = (profile.vacation_rate_bps / 100).toFixed(2)
  profileDefaultHours.value = profile.default_hours_per_period
    ? String(profile.default_hours_per_period)
    : ''
  profileAdditionalTax.value = centsToInput(profile.additional_tax_cents)
  profileAnnualDeductions.value = centsToInput(profile.annual_tax_deductions_cents)
  profileHireDate.value = profile.hire_date || ''
  profileDateOfBirth.value = profile.date_of_birth || ''
  profileCpt30Date.value = profile.cpt30_election_date || ''
  profileEmployeeId.value = profile.employee_id || ''
  profileJobTitle.value = profile.job_title || ''
  profileDocumentLocale.value = profile.document_locale || ''
  profileDentalCode.value = profile.dental_benefits_code ?? 0
  profileIndianActExempt.value = profile.indian_act_exempt
  profileBankedOvertimeEnabled.value = profile.banked_overtime_enabled
  profileBankedOvertimeAgreementDate.value = profile.banked_overtime_agreement_date || ''
  profileBankedOvertimeMultiplierBp.value = profile.banked_overtime_multiplier_bp ?? null
  profileWorkersCompRate.value =
    profile.workers_comp_rate_bp != null ? String(profile.workers_comp_rate_bp / 100) : ''
  profileAccrueVacation.value = profile.accrue_vacation
  profileIncomeTaxExempt.value = profile.income_tax_exempt
  profileFederalClaimZero.value = profile.federal_claim_zero
  profileProvincialClaimZero.value = profile.provincial_claim_zero
  profileCppExempt.value = profile.cpp_exempt
  profileEiExempt.value = profile.ei_exempt
  profileQpipExempt.value = profile.qpip_exempt
  profileWorkersCompExempt.value = profile.workers_comp_exempt
  profileActive.value = profile.active
  hasSavedSin.value = profile.has_sin
  profileSin.value = ''
  maskedSin.value = ''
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
  const [employee, profileResult] = await Promise.all([
    directory.getContact(slug.value, setupContactId.value),
    api.getEmployeeProfile(slug.value, setupContactId.value).catch((err: unknown) => {
      if (err instanceof PayrollApiError && err.status === 404) {
        return null
      }
      throw err
    }),
  ])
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

function saveProfile(): void {
  formError.value = ''
  sinError.value = ''
  if (!contact.value) {
    formError.value = t('payrollRequiredEmployeeProfile')
    return
  }
  const rate = parseDecimalToCents(profileRate.value)
  if (rate === null || rate < 0) {
    formError.value = t('payrollRequiredRate')
    return
  }
  const federal = profileFederalTd1.value.trim()
    ? parseDecimalToCents(profileFederalTd1.value)
    : 0
  const provincial = profileProvincialTd1.value.trim()
    ? parseDecimalToCents(profileProvincialTd1.value)
    : 0
  const additional = profileAdditionalTax.value.trim()
    ? parseDecimalToCents(profileAdditionalTax.value)
    : 0
  const deductions = profileAnnualDeductions.value.trim()
    ? parseDecimalToCents(profileAnnualDeductions.value)
    : 0
  if (
    federal === null ||
    provincial === null ||
    additional === null ||
    deductions === null ||
    federal < 0 ||
    provincial < 0 ||
    additional < 0 ||
    deductions < 0
  ) {
    formError.value = t('payrollInvalidAmount')
    return
  }
  const vacation = parseDecimalToCents(profileVacation.value)
  if (vacation === null || vacation < 0 || vacation > 2500) {
    formError.value = t('payrollRequiredVacation')
    return
  }
  if (profileDefaultHours.value.trim() && !/^\d+(?:\.\d{1,2})?$/.test(profileDefaultHours.value.trim())) {
    formError.value = t('payrollRequiredDefaultHours')
    return
  }
  for (const value of [
    profileHireDate.value,
    profileDateOfBirth.value,
    profileCpt30Date.value,
    profileBankedOvertimeAgreementDate.value,
  ]) {
    if (value.trim() && !/^\d{4}-\d{2}-\d{2}$/.test(value.trim())) {
      formError.value = t('payrollRequiredDates')
      return
    }
  }

  // The raw SIN is copied to a local, cleared from component state before the
  // request starts, and never retained or rendered.
  const rawSin = profileSin.value.replace(/\D/g, '')
  profileSin.value = ''
  if (rawSin && rawSin.length !== 9) {
    sinError.value = t('payrollSinInvalid')
    return
  }
  const lastThree = rawSin ? rawSin.slice(-3) : ''

  const workersCompRate = profileWorkersCompRate.value.trim()
  const workersCompBp = workersCompRate ? Math.round(Number(workersCompRate) * 100) : null
  if (workersCompRate && (!Number.isFinite(workersCompBp) || (workersCompBp ?? 0) < 0)) {
    formError.value = t('payrollRequiredRateWithDecimals')
    return
  }

  const items = recurringPayload()
  if (!items) {
    return
  }
  const allItems = [...items, ...preservedAccruals.value]

  const payload: EmployeePayrollProfileWritePayload = {
    contact_id: contact.value.id,
    province: profileProvince.value,
    pay_frequency: profileFrequency.value,
    pay_type: profilePayType.value,
    rate_cents: rate,
    federal_td1_cents: federal,
    provincial_td1_cents: provincial,
    vacation_rate_bps: vacation,
    cpp_exempt: profileCppExempt.value,
    ei_exempt: profileEiExempt.value,
    qpip_exempt: profileQpipExempt.value,
    ...(rawSin ? { sin: rawSin } : {}),
    active: profileActive.value,
    accrue_vacation: profileAccrueVacation.value,
    income_tax_exempt: profileIncomeTaxExempt.value,
    federal_claim_zero: profileFederalClaimZero.value,
    provincial_claim_zero: profileProvincialClaimZero.value,
    annual_tax_deductions_cents: deductions,
    additional_tax_cents: additional,
    hire_date: profileHireDate.value.trim(),
    date_of_birth: profileDateOfBirth.value.trim(),
    cpt30_election_date: profileCpt30Date.value.trim(),
    employee_id: profileEmployeeId.value.trim(),
    job_title: profileJobTitle.value.trim(),
    document_locale: profileDocumentLocale.value,
    dental_benefits_code: profileDentalCode.value,
    indian_act_exempt: profileIndianActExempt.value,
    banked_overtime_enabled: profileBankedOvertimeEnabled.value,
    banked_overtime_agreement_date: profileBankedOvertimeAgreementDate.value.trim(),
    banked_overtime_multiplier_bp: profileBankedOvertimeMultiplierBp.value,
    workers_comp_exempt: profileWorkersCompExempt.value,
    workers_comp_rate_bp: workersCompBp,
    ...(profileDefaultHours.value.trim()
      ? { default_hours_per_period: Number(profileDefaultHours.value.trim()) }
      : {}),
  }

  void perform(async () => {
    const result = await api.saveEmployeePayrollProfile(slug.value, payload)
    await api.savePayrollRecurringItems(slug.value, contact.value?.id ?? 0, allItems)
    hasProfile.value = true
    profileId.value = result.id
    hasSavedSin.value = rawSin ? true : hasSavedSin.value
    if (lastThree) {
      maskedSin.value = `••• ••• ${lastThree}`
    }
    statusText.value = t('payrollProfileSaved', {
      name: contact.value ? contactLabel(contact.value) : String(payload.contact_id),
    })
  })
}

function rateFor(contactId: number): string {
  const profile = profileByContact.value.get(contactId)
  return profile ? rateLabel(profile) : '—'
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
                <th class="px-3 py-2 font-medium">{{ t('payrollColProvince') }}</th>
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
                  {{ profileByContact.get(employee.id)?.province ?? '—' }}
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
          <h2 class="text-lg font-semibold">
            {{ contact ? contactLabel(contact) : t('payrollProfileFormHeading') }}
          </h2>
          <Notice v-if="formError" kind="error" :message="formError" class="mt-3" />
          <Notice v-if="sinError" kind="error" :message="sinError" class="mt-3" />

          <div class="mt-4 grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
            <div>
              <label class="text-sm font-medium" for="profile-province">{{ t('payrollProvince') }}</label>
              <select
                id="profile-province"
                v-model="profileProvince"
                data-testid="profile-province"
                class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
              >
                <option v-for="province in PROVINCES" :key="province" :value="province">
                  {{ province }} — {{ provinceLabel(province) }}
                </option>
              </select>
            </div>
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
              <label class="text-sm font-medium" for="profile-default-hours">
                {{ t('payrollDefaultHours') }}
              </label>
              <input
                id="profile-default-hours"
                v-model="profileDefaultHours"
                data-testid="profile-default-hours"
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
              <label class="text-sm font-medium" for="profile-federal-td1">
                {{ t('payrollFederalTd1') }}
              </label>
              <input
                id="profile-federal-td1"
                v-model="profileFederalTd1"
                data-testid="profile-federal-td1"
                class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2 text-right font-mono"
                type="text"
                inputmode="decimal"
              />
            </div>
            <div>
              <label class="text-sm font-medium" for="profile-provincial-td1">
                {{ t('payrollProvincialTd1') }}
              </label>
              <input
                id="profile-provincial-td1"
                v-model="profileProvincialTd1"
                data-testid="profile-provincial-td1"
                class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2 text-right font-mono"
                type="text"
                inputmode="decimal"
              />
            </div>
            <div>
              <label class="text-sm font-medium" for="profile-additional-tax">
                {{ t('payrollAdditionalTax') }}
              </label>
              <input
                id="profile-additional-tax"
                v-model="profileAdditionalTax"
                data-testid="profile-additional-tax"
                class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2 text-right font-mono"
                type="text"
                inputmode="decimal"
              />
            </div>
            <div>
              <label class="text-sm font-medium" for="profile-annual-deductions">
                {{ t('payrollAnnualTaxDeductions') }}
              </label>
              <input
                id="profile-annual-deductions"
                v-model="profileAnnualDeductions"
                data-testid="profile-annual-deductions"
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
              <label class="text-sm font-medium" for="profile-workers-comp-rate">
                {{ t('payrollWorkersCompRate') }}
              </label>
              <input
                id="profile-workers-comp-rate"
                v-model="profileWorkersCompRate"
                data-testid="profile-workers-comp-rate"
                class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2 text-right font-mono"
                type="text"
                inputmode="decimal"
              />
            </div>
            <div>
              <label class="text-sm font-medium" for="profile-sin">{{ t('payrollSin') }}</label>
              <input
                id="profile-sin"
                v-model="profileSin"
                data-testid="profile-sin"
                class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2 font-mono"
                type="password"
                autocomplete="off"
                :placeholder="hasSavedSin ? t('payrollSinOnFile') : t('payrollSinHint')"
              />
              <p
                v-if="maskedSin"
                class="mt-1 text-xs text-muted-foreground"
                data-testid="profile-sin-masked"
              >
                {{ t('payrollSinMasked', { masked: maskedSin }) }}
              </p>
              <p
                v-else-if="hasSavedSin"
                class="mt-1 text-xs text-muted-foreground"
                data-testid="profile-sin-on-file"
              >
                {{ t('payrollSinOnFile') }}
              </p>
            </div>
          </div>

          <div class="mt-4 flex flex-wrap gap-5">
            <label class="inline-flex items-center gap-2 text-sm">
              <input v-model="profileAccrueVacation" data-testid="profile-accrue-vacation" type="checkbox" />
              {{ t('payrollAccrueVacation') }}
            </label>
            <label class="inline-flex items-center gap-2 text-sm">
              <input v-model="profileIncomeTaxExempt" data-testid="profile-income-tax-exempt" type="checkbox" />
              {{ t('payrollIncomeTaxExempt') }}
            </label>
            <label class="inline-flex items-center gap-2 text-sm">
              <input v-model="profileFederalClaimZero" data-testid="profile-federal-claim-zero" type="checkbox" />
              {{ t('payrollFederalClaimZero') }}
            </label>
            <label class="inline-flex items-center gap-2 text-sm">
              <input v-model="profileProvincialClaimZero" data-testid="profile-provincial-claim-zero" type="checkbox" />
              {{ t('payrollProvincialClaimZero') }}
            </label>
            <label class="inline-flex items-center gap-2 text-sm">
              <input v-model="profileCppExempt" data-testid="profile-cpp-exempt" type="checkbox" />
              {{ t('payrollCppExempt') }}
            </label>
            <label class="inline-flex items-center gap-2 text-sm">
              <input v-model="profileEiExempt" data-testid="profile-ei-exempt" type="checkbox" />
              {{ t('payrollEiExempt') }}
            </label>
            <label class="inline-flex items-center gap-2 text-sm">
              <input v-model="profileQpipExempt" data-testid="profile-qpip-exempt" type="checkbox" />
              {{ t('payrollQpipExempt') }}
            </label>
            <label class="inline-flex items-center gap-2 text-sm">
              <input v-model="profileWorkersCompExempt" data-testid="profile-workers-comp-exempt" type="checkbox" />
              {{ t('payrollWorkersCompExempt') }}
            </label>
            <label class="inline-flex items-center gap-2 text-sm">
              <input v-model="profileActive" data-testid="profile-active" type="checkbox" />
              {{ t('payrollActive') }}
            </label>
          </div>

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
