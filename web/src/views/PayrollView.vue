<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import {
  accountingApi,
  formatCents,
  parseDecimalToCents,
  todayDateString,
  type AccountingApi,
  type AccountSummary,
} from '@/accounting/api'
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
  type EmployeePayrollProfileResult,
  type PayFrequency,
  type PayRunLineInput,
  type PayRunPostingAccounts,
  type PayRunSummary,
  type PayRunWritePayload,
  type PayrollApi,
  type ProvinceCode,
} from '@/payroll/api'

const props = defineProps<{
  api?: PayrollApi
  accounts?: Pick<AccountingApi, 'listAllAccounts'>
  contacts?: Pick<ContactsApi, 'listContacts'>
}>()

const api = props.api ?? payrollApi
const ledger = props.accounts ?? accountingApi
const directory = props.contacts ?? contactsApi

const { t } = useI18n()
const route = useRoute()

const slug = computed(() => (typeof route.params.company === 'string' ? route.params.company : ''))
const me = computed(() => cachedMe('staff'))
const company = computed(() => (me.value ? companyBySlug(me.value, slug.value) : undefined))

type Tab = 'runs' | 'profiles'

const tab = ref<Tab>('runs')

const payRuns = ref<PayRunSummary[]>([])
const employees = ref<ContactRecord[]>([])
const accounts = ref<AccountSummary[]>([])
const savedProfiles = ref<EmployeePayrollProfileResult[]>([])

const loading = ref(true)
const busy = ref(false)
const loadError = ref('')
const errorText = ref('')
const statusText = ref('')

const selectableAccounts = computed(() =>
  [...accounts.value].sort(
    (a, b) =>
      a.code.localeCompare(b.code, undefined, { numeric: true }) ||
      a.name.localeCompare(b.name) ||
      a.id - b.id,
  ),
)
const activeAccounts = computed(() => selectableAccounts.value.filter((account) => account.active))
const expenseAccounts = computed(() =>
  activeAccounts.value.filter((account) => account.type === 'expense'),
)
const liabilityAccounts = computed(() =>
  activeAccounts.value.filter((account) => account.type === 'liability'),
)
const clearingAccounts = computed(() =>
  activeAccounts.value.filter(
    (account) => account.type === 'asset' || account.type === 'liability',
  ),
)

const employeeOptions = computed(() =>
  [...employees.value].sort(
    (a, b) =>
      contactLabel(a).localeCompare(contactLabel(b)) ||
      a.id - b.id,
  ),
)

function contactLabel(contact: ContactRecord): string {
  return contact.display_name || contact.company_name || contact.email || `#${contact.id}`
}

function employeeName(contactId: number): string {
  const found = employees.value.find((contact) => contact.id === contactId)
  return found ? contactLabel(found) : `#${contactId}`
}

function accountLabel(account: AccountSummary): string {
  return `${account.code} — ${account.name}`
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

function statusLabel(status: string): string {
  switch (status) {
    case 'draft':
      return t('payrollStatusDraft')
    case 'posted':
      return t('payrollStatusPosted')
    case 'voided':
      return t('payrollStatusVoided')
    default:
      return status
  }
}

function statusClass(status: string): string {
  switch (status) {
    case 'posted':
      return 'bg-positive-bg text-positive'
    case 'voided':
      return 'bg-muted text-muted-foreground'
    default:
      return 'border border-border bg-card'
  }
}

function describe(err: unknown): string {
  if (err instanceof PayrollApiError) {
    if (err.status === 0) {
      return t('payrollNetworkError')
    }
    return err.message || t('payrollUnexpectedError')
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

async function refreshPayRuns(): Promise<void> {
  const page = await api.listPayRuns(slug.value)
  payRuns.value = page.items
}

async function loadInitial(): Promise<void> {
  loading.value = true
  loadError.value = ''
  try {
    const [, employeePage, accountList] = await Promise.all([
      refreshPayRuns(),
      directory.listContacts(slug.value, { role: 'employee', limit: 200 }),
      ledger.listAllAccounts(slug.value),
    ])
    employees.value = employeePage.items
    accounts.value = accountList
  } catch (err) {
    loadError.value = describe(err)
  } finally {
    loading.value = false
  }
}

function selectTab(next: Tab): void {
  if (tab.value === next) {
    return
  }
  tab.value = next
}

// --- Pay runs -----------------------------------------------------------

interface RunLineDraft {
  contactId: number | null
  hours: string
  regularPay: string
}

const runFormOpen = ref(false)
const runNumber = ref('')
const runFrequency = ref<PayFrequency>('biweekly')
const runPeriodStart = ref('')
const runPeriodEnd = ref('')
const runPayDate = ref(todayDateString())
const runLines = ref<RunLineDraft[]>([])
const runFormError = ref('')

const postingRun = ref<PayRunSummary | null>(null)
const postWages = ref<number | null>(null)
const postEmployerTax = ref<number | null>(null)
const postCpp = ref<number | null>(null)
const postQpp = ref<number | null>(null)
const postEi = ref<number | null>(null)
const postQpip = ref<number | null>(null)
const postIncomeTax = ref<number | null>(null)
const postQuebecTax = ref<number | null>(null)
const postClearing = ref<number | null>(null)
const postError = ref('')

function emptyLine(): RunLineDraft {
  return { contactId: null, hours: '', regularPay: '' }
}

function openRunForm(): void {
  tab.value = 'runs'
  errorText.value = ''
  statusText.value = ''
  postingRun.value = null
  runNumber.value = ''
  runFrequency.value = 'biweekly'
  runPeriodStart.value = ''
  runPeriodEnd.value = ''
  runPayDate.value = todayDateString()
  runLines.value = [emptyLine()]
  runFormError.value = ''
  runFormOpen.value = true
}

function closeRunForm(): void {
  runFormOpen.value = false
  runFormError.value = ''
}

function addRunLine(): void {
  runLines.value.push(emptyLine())
}

function removeRunLine(index: number): void {
  runLines.value.splice(index, 1)
  if (!runLines.value.length) {
    runLines.value.push(emptyLine())
  }
}

function validDate(value: string): boolean {
  return /^\d{4}-\d{2}-\d{2}$/.test(value)
}

function buildRunPayload(): PayRunWritePayload | null {
  runFormError.value = ''
  if (!validDate(runPeriodStart.value.trim()) || !validDate(runPeriodEnd.value.trim())) {
    runFormError.value = t('payrollRequiredDates')
    return null
  }
  if (runPeriodEnd.value.trim() < runPeriodStart.value.trim()) {
    runFormError.value = t('payrollRequiredDates')
    return null
  }
  if (!validDate(runPayDate.value.trim())) {
    runFormError.value = t('payrollRequiredDates')
    return null
  }
  if (!runLines.value.length) {
    runFormError.value = t('payrollRequiredItems')
    return null
  }
  const items: PayRunLineInput[] = []
  for (const [index, line] of runLines.value.entries()) {
    if (!line.contactId) {
      runFormError.value = t('payrollRequiredEmployee', { line: index + 1 })
      return null
    }
    const item: PayRunLineInput = { contact_id: line.contactId }
    if (line.hours.trim()) {
      if (!/^\d+(?:\.\d{1,2})?$/.test(line.hours.trim())) {
        runFormError.value = t('payrollRequiredHoursOrPay', { line: index + 1 })
        return null
      }
      item.hours = line.hours.trim()
    }
    if (line.regularPay.trim()) {
      const cents = parseDecimalToCents(line.regularPay)
      if (cents === null || cents < 0) {
        runFormError.value = t('payrollRequiredHoursOrPay', { line: index + 1 })
        return null
      }
      item.regular_pay_cents = cents
    }
    items.push(item)
  }
  const payload: PayRunWritePayload = {
    pay_frequency: runFrequency.value,
    period_start: runPeriodStart.value.trim(),
    period_end: runPeriodEnd.value.trim(),
    pay_date: runPayDate.value.trim(),
    items,
  }
  if (runNumber.value.trim()) {
    payload.pay_run_no = runNumber.value.trim()
  }
  return payload
}

async function saveRun(): Promise<void> {
  const payload = buildRunPayload()
  if (!payload) {
    return
  }
  await perform(async () => {
    const result = await api.createPayRun(slug.value, payload)
    statusText.value = t('payrollCreated', {
      no: result.pay_run_no,
      net: formatCents(result.net_cents),
    })
    closeRunForm()
    await refreshPayRuns()
  })
}

function openPosting(run: PayRunSummary): void {
  errorText.value = ''
  statusText.value = ''
  runFormOpen.value = false
  postingRun.value = run
  postWages.value = expenseAccounts.value[0]?.id ?? null
  postEmployerTax.value = expenseAccounts.value[1]?.id ?? expenseAccounts.value[0]?.id ?? null
  postCpp.value = liabilityAccounts.value[0]?.id ?? null
  postQpp.value = null
  postEi.value = null
  postQpip.value = null
  postIncomeTax.value = null
  postQuebecTax.value = null
  postClearing.value = clearingAccounts.value[0]?.id ?? null
  postError.value = ''
}

function closePosting(): void {
  postingRun.value = null
  postError.value = ''
}

function buildPostingAccounts(): PayRunPostingAccounts | null {
  postError.value = ''
  if (!postWages.value) {
    postError.value = t('payrollRequiredWagesAccount')
    return null
  }
  if (!postEmployerTax.value) {
    postError.value = t('payrollRequiredEmployerTaxAccount')
    return null
  }
  if (!postClearing.value) {
    postError.value = t('payrollRequiredNetPayAccount')
    return null
  }
  const payload: PayRunPostingAccounts = {
    wages_expense_account_id: postWages.value,
    employer_tax_expense_account_id: postEmployerTax.value,
    net_pay_clearing_account_id: postClearing.value,
  }
  if (postCpp.value) {
    payload.cpp_payable_account_id = postCpp.value
  }
  if (postQpp.value) {
    payload.qpp_payable_account_id = postQpp.value
  }
  if (postEi.value) {
    payload.ei_payable_account_id = postEi.value
  }
  if (postQpip.value) {
    payload.qpip_payable_account_id = postQpip.value
  }
  if (postIncomeTax.value) {
    payload.income_tax_payable_account_id = postIncomeTax.value
  }
  if (postQuebecTax.value) {
    payload.quebec_tax_payable_account_id = postQuebecTax.value
  }
  return payload
}

async function submitPosting(): Promise<void> {
  const run = postingRun.value
  if (!run) {
    return
  }
  const payload = buildPostingAccounts()
  if (!payload) {
    return
  }
  await perform(async () => {
    const result = await api.postPayRun(slug.value, run.id, payload)
    statusText.value = t('payrollPosted', { no: result.pay_run_no })
    closePosting()
    await refreshPayRuns()
  })
}

async function voidRun(run: PayRunSummary): Promise<void> {
  await perform(async () => {
    const result = await api.voidPayRun(slug.value, run.id)
    statusText.value = t('payrollVoided', { no: result.pay_run_no })
    await refreshPayRuns()
  })
}

// --- Employee profiles --------------------------------------------------

const profileContact = ref<number | null>(null)
const profileProvince = ref<ProvinceCode>('ON')
const profileFrequency = ref<PayFrequency>('biweekly')
const profilePayType = ref<'salary' | 'hourly'>('salary')
const profileRate = ref('')
const profileFederalTd1 = ref('')
const profileProvincialTd1 = ref('')
const profileVacation = ref('4')
const profileSin = ref('')
const profileCppExempt = ref(false)
const profileEiExempt = ref(false)
const profileQpipExempt = ref(false)
const profileActive = ref(true)
const profileError = ref('')

function resetProfileForm(): void {
  profileContact.value = null
  profileProvince.value = 'ON'
  profileFrequency.value = 'biweekly'
  profilePayType.value = 'salary'
  profileRate.value = ''
  profileFederalTd1.value = ''
  profileProvincialTd1.value = ''
  profileVacation.value = '4'
  profileSin.value = ''
  profileCppExempt.value = false
  profileEiExempt.value = false
  profileQpipExempt.value = false
  profileActive.value = true
  profileError.value = ''
}

function saveProfile(): void {
  profileError.value = ''
  if (!profileContact.value) {
    profileError.value = t('payrollRequiredEmployeeProfile')
    return
  }
  if (!profileProvince.value) {
    profileError.value = t('payrollRequiredProvince')
    return
  }
  const rate = parseDecimalToCents(profileRate.value)
  if (rate === null || rate < 0) {
    profileError.value = t('payrollRequiredRate')
    return
  }
  const federal = profileFederalTd1.value.trim()
    ? parseDecimalToCents(profileFederalTd1.value)
    : 0
  const provincial = profileProvincialTd1.value.trim()
    ? parseDecimalToCents(profileProvincialTd1.value)
    : 0
  if (federal === null || provincial === null || federal < 0 || provincial < 0) {
    profileError.value = t('payrollInvalidAmount')
    return
  }
  const vacation = parseDecimalToCents(profileVacation.value)
  if (vacation === null || vacation < 0 || vacation > 2500) {
    profileError.value = t('payrollRequiredVacation')
    return
  }
  void perform(async () => {
    const result = await api.saveEmployeePayrollProfile(slug.value, {
      contact_id: profileContact.value as number,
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
      ...(profileSin.value.trim() ? { sin: profileSin.value.trim() } : {}),
      active: profileActive.value,
    })
    savedProfiles.value = [
      result,
      ...savedProfiles.value.filter((profile) => profile.id !== result.id),
    ]
    statusText.value = t('payrollProfileSaved', { name: employeeName(result.contact_id) })
    resetProfileForm()
  })
}

function profileRateLabel(profile: EmployeePayrollProfileResult): string {
  const amount = formatCents(profile.rate_cents)
  return profile.pay_type === 'hourly'
    ? t('payrollRateHourlyValue', { amount })
    : t('payrollRateAnnualValue', { amount })
}

function hasSinLabel(hasSin: boolean): string {
  return hasSin ? t('payrollHasSinYes') : t('payrollHasSinNo')
}

function vacationLabel(bps: number): string {
  return `${(bps / 100).toFixed(2)}%`
}

watch(
  () => route.params.company,
  () => {
    void loadInitial()
  },
)

onMounted(loadInitial)
</script>

<template>
  <AppShell>
    <div class="flex flex-wrap items-start justify-between gap-4">
      <div>
        <p v-if="company" class="text-sm text-muted-foreground">{{ company.name }}</p>
        <h1 class="mt-1 text-2xl font-semibold">{{ t('payrollTitle') }}</h1>
        <p class="mt-2 max-w-2xl text-sm text-muted-foreground">{{ t('payrollIntro') }}</p>
      </div>
      <button
        v-if="tab === 'runs'"
        type="button"
        data-testid="new-pay-run"
        class="inline-flex h-10 items-center justify-center rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground disabled:opacity-60"
        :disabled="busy"
        @click="openRunForm"
      >
        {{ t('payrollNewRun') }}
      </button>
    </div>

    <div class="mt-4 space-y-3">
      <Notice v-if="loadError" kind="error" :message="loadError" />
      <Notice v-if="errorText" kind="error" :message="errorText" />
      <Notice v-if="statusText" kind="status" :message="statusText" />
    </div>

    <div class="mt-6 flex flex-wrap gap-2" role="tablist" data-testid="payroll-tabs">
      <button
        type="button"
        role="tab"
        data-testid="tab-pay-runs"
        class="inline-flex h-9 items-center justify-center rounded-md px-4 text-sm font-medium"
        :class="tab === 'runs' ? 'bg-primary text-primary-foreground' : 'border border-border bg-card'"
        :aria-selected="tab === 'runs'"
        @click="selectTab('runs')"
      >
        {{ t('payrollTabRuns') }}
      </button>
      <button
        type="button"
        role="tab"
        data-testid="tab-profiles"
        class="inline-flex h-9 items-center justify-center rounded-md px-4 text-sm font-medium"
        :class="tab === 'profiles' ? 'bg-primary text-primary-foreground' : 'border border-border bg-card'"
        :aria-selected="tab === 'profiles'"
        @click="selectTab('profiles')"
      >
        {{ t('payrollTabProfiles') }}
      </button>
    </div>

    <section v-if="tab === 'runs'" class="mt-6" data-testid="pay-runs-panel">
      <form
        v-if="runFormOpen"
        class="rounded-lg border border-border bg-card p-5"
        data-testid="pay-run-form"
        @submit.prevent="saveRun"
      >
        <h2 class="text-lg font-semibold">{{ t('payrollFormHeading') }}</h2>
        <Notice v-if="runFormError" kind="error" :message="runFormError" class="mt-3" />
        <div class="mt-4 grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
          <div>
            <label class="text-sm font-medium" for="run-number">{{ t('payrollRunNo') }}</label>
            <input
              id="run-number"
              v-model="runNumber"
              data-testid="run-number"
              class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
              type="text"
              autocomplete="off"
              :placeholder="t('payrollRunNoHint')"
            />
          </div>
          <div>
            <label class="text-sm font-medium" for="run-frequency">{{ t('payrollFrequency') }}</label>
            <select
              id="run-frequency"
              v-model="runFrequency"
              data-testid="run-frequency"
              class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            >
              <option v-for="frequency in PAY_FREQUENCIES" :key="frequency" :value="frequency">
                {{ frequencyLabel(frequency) }}
              </option>
            </select>
          </div>
          <div>
            <label class="text-sm font-medium" for="run-period-start">
              {{ t('payrollPeriodStart') }}
            </label>
            <input
              id="run-period-start"
              v-model="runPeriodStart"
              data-testid="run-period-start"
              class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
              type="date"
            />
          </div>
          <div>
            <label class="text-sm font-medium" for="run-period-end">{{ t('payrollPeriodEnd') }}</label>
            <input
              id="run-period-end"
              v-model="runPeriodEnd"
              data-testid="run-period-end"
              class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
              type="date"
            />
          </div>
          <div>
            <label class="text-sm font-medium" for="run-pay-date">{{ t('payrollPayDate') }}</label>
            <input
              id="run-pay-date"
              v-model="runPayDate"
              data-testid="run-pay-date"
              class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
              type="date"
            />
          </div>
        </div>

        <h3 class="mt-6 text-sm font-semibold">{{ t('payrollItems') }}</h3>
        <p v-if="!employeeOptions.length" class="mt-2 text-sm text-muted-foreground">
          {{ t('payrollNoEmployees') }}
        </p>
        <div class="mt-3 space-y-3">
          <div
            v-for="(line, index) in runLines"
            :key="index"
            class="grid items-end gap-3 sm:grid-cols-2 lg:grid-cols-4"
            :data-testid="`run-line-${index}`"
          >
            <div>
              <label class="text-sm font-medium" :for="`line-employee-${index}`">
                {{ t('payrollLineEmployee') }}
              </label>
              <select
                :id="`line-employee-${index}`"
                v-model.number="line.contactId"
                :data-testid="`line-employee-${index}`"
                class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
              >
                <option :value="null">{{ t('payrollLineEmployeePlaceholder') }}</option>
                <option v-for="employee in employeeOptions" :key="employee.id" :value="employee.id">
                  {{ contactLabel(employee) }}
                </option>
              </select>
            </div>
            <div>
              <label class="text-sm font-medium" :for="`line-hours-${index}`">
                {{ t('payrollLineHours') }}
              </label>
              <input
                :id="`line-hours-${index}`"
                v-model="line.hours"
                :data-testid="`line-hours-${index}`"
                class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2 text-right font-mono"
                type="text"
                inputmode="decimal"
              />
            </div>
            <div>
              <label class="text-sm font-medium" :for="`line-pay-${index}`">
                {{ t('payrollLineRegularPay') }}
              </label>
              <input
                :id="`line-pay-${index}`"
                v-model="line.regularPay"
                :data-testid="`line-pay-${index}`"
                class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2 text-right font-mono"
                type="text"
                inputmode="decimal"
              />
            </div>
            <div>
              <button
                type="button"
                :data-testid="`remove-run-line-${index}`"
                class="inline-flex h-10 items-center justify-center rounded-md border border-border bg-card px-3 text-sm font-medium"
                @click="removeRunLine(index)"
              >
                {{ t('payrollRemoveItem') }}
              </button>
            </div>
          </div>
        </div>
        <div class="mt-4 flex flex-wrap gap-2">
          <button
            type="button"
            data-testid="add-run-line"
            class="inline-flex h-9 items-center justify-center rounded-md border border-border bg-card px-3 text-sm font-medium"
            @click="addRunLine"
          >
            {{ t('payrollAddItem') }}
          </button>
        </div>
        <p class="mt-3 text-xs text-muted-foreground">{{ t('payrollItemsHint') }}</p>

        <div class="mt-5 flex flex-wrap gap-2">
          <button
            type="submit"
            data-testid="save-pay-run"
            class="inline-flex h-10 items-center justify-center rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground disabled:opacity-60"
            :disabled="busy"
          >
            {{ t('payrollCreateRun') }}
          </button>
          <button
            type="button"
            data-testid="cancel-pay-run"
            class="inline-flex h-10 items-center justify-center rounded-md border border-border bg-card px-4 text-sm font-medium"
            @click="closeRunForm"
          >
            {{ t('payrollCancel') }}
          </button>
        </div>
      </form>

      <form
        v-if="postingRun"
        class="mt-6 rounded-lg border border-border bg-card p-5"
        data-testid="post-run-form"
        @submit.prevent="submitPosting"
      >
        <h2 class="text-lg font-semibold">
          {{ t('payrollPostHeading', { no: postingRun.pay_run_no }) }}
        </h2>
        <p class="mt-1 text-sm text-muted-foreground">
          {{ t('payrollColNet') }}:
          <span class="font-mono tabular-nums">{{ formatCents(postingRun.net_cents) }}</span>
          · {{ t('payrollColEmployer') }}:
          <span class="font-mono tabular-nums">
            {{ formatCents(postingRun.employer_contributions_cents) }}
          </span>
        </p>
        <Notice v-if="postError" kind="error" :message="postError" class="mt-3" />
        <div class="mt-4 grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
          <div>
            <label class="text-sm font-medium" for="post-wages">{{ t('payrollWagesAccount') }}</label>
            <select
              id="post-wages"
              v-model.number="postWages"
              data-testid="post-wages"
              class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            >
              <option :value="null">{{ t('payrollAccountPlaceholder') }}</option>
              <option v-for="account in expenseAccounts" :key="account.id" :value="account.id">
                {{ accountLabel(account) }}
              </option>
            </select>
          </div>
          <div>
            <label class="text-sm font-medium" for="post-employer-tax">
              {{ t('payrollEmployerTaxAccount') }}
            </label>
            <select
              id="post-employer-tax"
              v-model.number="postEmployerTax"
              data-testid="post-employer-tax"
              class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            >
              <option :value="null">{{ t('payrollAccountPlaceholder') }}</option>
              <option v-for="account in expenseAccounts" :key="account.id" :value="account.id">
                {{ accountLabel(account) }}
              </option>
            </select>
          </div>
          <div>
            <label class="text-sm font-medium" for="post-cpp">{{ t('payrollCppPayable') }}</label>
            <select
              id="post-cpp"
              v-model.number="postCpp"
              data-testid="post-cpp"
              class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            >
              <option :value="null">{{ t('payrollAccountNone') }}</option>
              <option v-for="account in liabilityAccounts" :key="account.id" :value="account.id">
                {{ accountLabel(account) }}
              </option>
            </select>
          </div>
          <div>
            <label class="text-sm font-medium" for="post-qpp">{{ t('payrollQppPayable') }}</label>
            <select
              id="post-qpp"
              v-model.number="postQpp"
              data-testid="post-qpp"
              class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            >
              <option :value="null">{{ t('payrollAccountNone') }}</option>
              <option v-for="account in liabilityAccounts" :key="account.id" :value="account.id">
                {{ accountLabel(account) }}
              </option>
            </select>
          </div>
          <div>
            <label class="text-sm font-medium" for="post-ei">{{ t('payrollEiPayable') }}</label>
            <select
              id="post-ei"
              v-model.number="postEi"
              data-testid="post-ei"
              class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            >
              <option :value="null">{{ t('payrollAccountNone') }}</option>
              <option v-for="account in liabilityAccounts" :key="account.id" :value="account.id">
                {{ accountLabel(account) }}
              </option>
            </select>
          </div>
          <div>
            <label class="text-sm font-medium" for="post-qpip">{{ t('payrollQpipPayable') }}</label>
            <select
              id="post-qpip"
              v-model.number="postQpip"
              data-testid="post-qpip"
              class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            >
              <option :value="null">{{ t('payrollAccountNone') }}</option>
              <option v-for="account in liabilityAccounts" :key="account.id" :value="account.id">
                {{ accountLabel(account) }}
              </option>
            </select>
          </div>
          <div>
            <label class="text-sm font-medium" for="post-income-tax">
              {{ t('payrollIncomeTaxPayable') }}
            </label>
            <select
              id="post-income-tax"
              v-model.number="postIncomeTax"
              data-testid="post-income-tax"
              class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            >
              <option :value="null">{{ t('payrollAccountNone') }}</option>
              <option v-for="account in liabilityAccounts" :key="account.id" :value="account.id">
                {{ accountLabel(account) }}
              </option>
            </select>
          </div>
          <div>
            <label class="text-sm font-medium" for="post-quebec-tax">
              {{ t('payrollQuebecTaxPayable') }}
            </label>
            <select
              id="post-quebec-tax"
              v-model.number="postQuebecTax"
              data-testid="post-quebec-tax"
              class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            >
              <option :value="null">{{ t('payrollAccountNone') }}</option>
              <option v-for="account in liabilityAccounts" :key="account.id" :value="account.id">
                {{ accountLabel(account) }}
              </option>
            </select>
          </div>
          <div>
            <label class="text-sm font-medium" for="post-clearing">
              {{ t('payrollNetPayClearing') }}
            </label>
            <select
              id="post-clearing"
              v-model.number="postClearing"
              data-testid="post-clearing"
              class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            >
              <option :value="null">{{ t('payrollAccountPlaceholder') }}</option>
              <option v-for="account in clearingAccounts" :key="account.id" :value="account.id">
                {{ accountLabel(account) }}
              </option>
            </select>
          </div>
        </div>
        <div class="mt-5 flex flex-wrap gap-2">
          <button
            type="submit"
            data-testid="confirm-post-run"
            class="inline-flex h-10 items-center justify-center rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground disabled:opacity-60"
            :disabled="busy"
          >
            {{ t('payrollConfirmPost') }}
          </button>
          <button
            type="button"
            data-testid="cancel-post-run"
            class="inline-flex h-10 items-center justify-center rounded-md border border-border bg-card px-4 text-sm font-medium"
            @click="closePosting"
          >
            {{ t('payrollCancel') }}
          </button>
        </div>
      </form>

      <p v-if="loading" class="mt-6 text-sm text-muted-foreground">{{ t('payrollLoading') }}</p>

      <template v-else>
        <p
          v-if="!payRuns.length"
          class="mt-6 rounded-lg border border-border bg-card px-4 py-6 text-sm text-muted-foreground"
          data-testid="pay-runs-empty"
        >
          {{ t('payrollRunsEmpty') }}
        </p>

        <div v-else class="mt-6 overflow-x-auto rounded-lg border border-border bg-card">
          <table class="w-full text-left text-sm" data-testid="pay-run-table">
            <thead class="bg-muted">
              <tr>
                <th class="px-3 py-2 font-medium">{{ t('payrollColRunNo') }}</th>
                <th class="px-3 py-2 font-medium">{{ t('payrollColFrequency') }}</th>
                <th class="px-3 py-2 font-medium">{{ t('payrollColPeriod') }}</th>
                <th class="px-3 py-2 font-medium">{{ t('payrollColPayDate') }}</th>
                <th class="px-3 py-2 font-medium">{{ t('payrollColStatus') }}</th>
                <th class="px-3 py-2 text-right font-medium">{{ t('payrollColGross') }}</th>
                <th class="px-3 py-2 text-right font-medium">{{ t('payrollColDeductions') }}</th>
                <th class="px-3 py-2 text-right font-medium">{{ t('payrollColNet') }}</th>
                <th class="px-3 py-2 text-right font-medium">{{ t('payrollColEmployer') }}</th>
                <th class="px-3 py-2 font-medium">{{ t('payrollColActions') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="run in payRuns"
                :key="run.id"
                class="border-t border-border align-top"
                :data-testid="`pay-run-row-${run.id}`"
              >
                <td class="px-3 py-2 font-medium">{{ run.pay_run_no }}</td>
                <td class="px-3 py-2">{{ frequencyLabel(run.pay_frequency) }}</td>
                <td class="px-3 py-2">{{ run.period_start }} – {{ run.period_end }}</td>
                <td class="px-3 py-2">{{ run.pay_date }}</td>
                <td class="px-3 py-2">
                  <span
                    :data-testid="`run-status-${run.id}`"
                    class="rounded-full px-2 py-0.5 text-xs font-medium"
                    :class="statusClass(run.status)"
                  >
                    {{ statusLabel(run.status) }}
                  </span>
                </td>
                <td
                  class="px-3 py-2 text-right font-mono tabular-nums"
                  :data-testid="`run-gross-${run.id}`"
                >
                  {{ formatCents(run.gross_cents) }}
                </td>
                <td
                  class="px-3 py-2 text-right font-mono tabular-nums"
                  :data-testid="`run-deductions-${run.id}`"
                >
                  {{ formatCents(run.employee_deductions_cents) }}
                </td>
                <td
                  class="px-3 py-2 text-right font-mono tabular-nums"
                  :data-testid="`run-net-${run.id}`"
                >
                  {{ formatCents(run.net_cents) }}
                </td>
                <td
                  class="px-3 py-2 text-right font-mono tabular-nums"
                  :data-testid="`run-employer-${run.id}`"
                >
                  {{ formatCents(run.employer_contributions_cents) }}
                </td>
                <td class="px-3 py-2">
                  <div class="flex flex-wrap gap-2">
                    <button
                      v-if="run.status === 'draft'"
                      type="button"
                      :data-testid="`post-run-${run.id}`"
                      class="inline-flex h-8 items-center justify-center rounded-md bg-primary px-3 text-xs font-medium text-primary-foreground disabled:opacity-60"
                      :disabled="busy"
                      @click="openPosting(run)"
                    >
                      {{ t('payrollPost') }}
                    </button>
                    <button
                      v-if="run.status === 'draft' || run.status === 'posted'"
                      type="button"
                      :data-testid="`void-run-${run.id}`"
                      class="inline-flex h-8 items-center justify-center rounded-md border border-destructive px-3 text-xs font-medium text-destructive disabled:opacity-60"
                      :disabled="busy"
                      @click="voidRun(run)"
                    >
                      {{ t('payrollVoid') }}
                    </button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </template>
    </section>

    <section v-else class="mt-6" data-testid="profiles-panel">
      <form
        class="rounded-lg border border-border bg-card p-5"
        data-testid="profile-form"
        @submit.prevent="saveProfile"
      >
        <h2 class="text-lg font-semibold">{{ t('payrollProfileFormHeading') }}</h2>
        <p class="mt-1 text-sm text-muted-foreground">{{ t('payrollProfilesNote') }}</p>
        <Notice v-if="profileError" kind="error" :message="profileError" class="mt-3" />

        <div class="mt-4 grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
          <div>
            <label class="text-sm font-medium" for="profile-employee">{{ t('payrollEmployee') }}</label>
            <select
              id="profile-employee"
              v-model.number="profileContact"
              data-testid="profile-employee"
              class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            >
              <option :value="null">{{ t('payrollEmployeePlaceholder') }}</option>
              <option v-for="employee in employeeOptions" :key="employee.id" :value="employee.id">
                {{ contactLabel(employee) }}
              </option>
            </select>
          </div>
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
            <label class="text-sm font-medium" for="profile-sin">{{ t('payrollSin') }}</label>
            <input
              id="profile-sin"
              v-model="profileSin"
              data-testid="profile-sin"
              class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2 font-mono"
              type="password"
              autocomplete="off"
              :placeholder="t('payrollSinHint')"
            />
          </div>
        </div>

        <div class="mt-4 flex flex-wrap gap-5">
          <label class="inline-flex items-center gap-2 text-sm">
            <input
              v-model="profileCppExempt"
              data-testid="profile-cpp-exempt"
              type="checkbox"
            />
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
            <input v-model="profileActive" data-testid="profile-active" type="checkbox" />
            {{ t('payrollActive') }}
          </label>
        </div>

        <div class="mt-5 flex flex-wrap gap-2">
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

      <h2 class="mt-8 text-lg font-semibold">{{ t('payrollSavedProfilesHeading') }}</h2>
      <p
        v-if="!savedProfiles.length"
        class="mt-3 rounded-lg border border-border bg-card px-4 py-6 text-sm text-muted-foreground"
        data-testid="profiles-empty"
      >
        {{ t('payrollSavedProfilesEmpty') }}
      </p>
      <div v-else class="mt-3 overflow-x-auto rounded-lg border border-border bg-card">
        <table class="w-full text-left text-sm" data-testid="profile-table">
          <thead class="bg-muted">
            <tr>
              <th class="px-3 py-2 font-medium">{{ t('payrollColEmployee') }}</th>
              <th class="px-3 py-2 font-medium">{{ t('payrollColProvince') }}</th>
              <th class="px-3 py-2 font-medium">{{ t('payrollColType') }}</th>
              <th class="px-3 py-2 text-right font-medium">{{ t('payrollColRate') }}</th>
              <th class="px-3 py-2 text-right font-medium">{{ t('payrollColVacation') }}</th>
              <th class="px-3 py-2 font-medium">{{ t('payrollColHasSin') }}</th>
              <th class="px-3 py-2 font-medium">{{ t('payrollColStatus') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="profile in savedProfiles"
              :key="profile.id"
              class="border-t border-border"
              :data-testid="`profile-row-${profile.id}`"
            >
              <td class="px-3 py-2 font-medium">{{ employeeName(profile.contact_id) }}</td>
              <td class="px-3 py-2">{{ profile.province }}</td>
              <td class="px-3 py-2">{{ payTypeLabel(profile.pay_type) }}</td>
              <td class="px-3 py-2 text-right font-mono tabular-nums">
                {{ profileRateLabel(profile) }}
              </td>
              <td class="px-3 py-2 text-right font-mono tabular-nums">
                {{ vacationLabel(profile.vacation_rate_bps) }}
              </td>
              <td class="px-3 py-2" :data-testid="`profile-has-sin-${profile.id}`">
                {{ hasSinLabel(profile.has_sin) }}
              </td>
              <td class="px-3 py-2">
                {{ profile.active ? t('payrollActive') : t('payrollInactive') }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
  </AppShell>
</template>
