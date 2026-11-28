<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import {
  accountingApi,
  formatCents,
  parseDecimalToCents,
  type AccountingApi,
  type AccountSummary,
} from '@/accounting/api'
import { companyBySlug } from '@/auth/me'
import { cachedMe } from '@/auth/session'
import AppShell from '@/components/AppShell.vue'
import Notice from '@/components/Notice.vue'
import {
  PayrollApiError,
  payrollApi,
  type CCAScheduleReport,
  type PayrollApi,
  type TaxAgencyResult,
  type TaxCodeResult,
  type TaxReturnSummary,
} from '@/payroll/api'

const props = defineProps<{
  api?: PayrollApi
  accounts?: Pick<AccountingApi, 'listAllAccounts'>
}>()

const api = props.api ?? payrollApi
const ledger = props.accounts ?? accountingApi

const { t } = useI18n()
const route = useRoute()

const slug = computed(() => (typeof route.params.company === 'string' ? route.params.company : ''))
const me = computed(() => cachedMe('staff'))
const company = computed(() => (me.value ? companyBySlug(me.value, slug.value) : undefined))

type Tab = 'returns' | 'agencies' | 'cca'

const tab = ref<Tab>('returns')

const returns = ref<TaxReturnSummary[]>([])
const agencies = ref<TaxAgencyResult[]>([])
const codes = ref<TaxCodeResult[]>([])
const accounts = ref<AccountSummary[]>([])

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
const liabilityAccounts = computed(() =>
  activeAccounts.value.filter((account) => account.type === 'liability'),
)

function accountLabel(account: AccountSummary): string {
  return `${account.code} — ${account.name}`
}

function agencyName(id: number): string {
  const found = agencies.value.find((agency) => agency.id === id)
  return found ? found.name : `#${id}`
}

function statusLabel(status: string): string {
  switch (status) {
    case 'prepared':
      return t('taxStatusPrepared')
    case 'filed':
      return t('taxStatusFiled')
    case 'voided':
      return t('taxStatusVoided')
    default:
      return status
  }
}

function statusClass(status: string): string {
  switch (status) {
    case 'filed':
      return 'bg-positive-bg text-positive'
    case 'voided':
      return 'bg-muted text-muted-foreground'
    default:
      return 'border border-border bg-card'
  }
}

function activeLabel(active: boolean): string {
  return active ? t('taxActiveYes') : t('taxActiveNo')
}

/** Go returns CCA rates as decimal fractions: 0.2 -> "20%", 1 -> "100%". */
function formatCcaRate(rate: number): string {
  return `${Math.round(rate * 10000) / 100}%`
}

function describe(err: unknown): string {
  if (err instanceof PayrollApiError) {
    if (err.status === 0) {
      return t('taxNetworkError')
    }
    return err.message || t('taxUnexpectedError')
  }
  if (err instanceof Error && err.message) {
    return err.message
  }
  return t('taxUnexpectedError')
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

async function refreshReturns(): Promise<void> {
  const page = await api.listTaxReturns(slug.value)
  returns.value = page.items
}

async function refreshAgencies(): Promise<void> {
  const page = await api.listTaxAgencies(slug.value)
  agencies.value = page.items
}

async function refreshCodes(): Promise<void> {
  const page = await api.listTaxCodes(slug.value)
  codes.value = page.items
}

async function loadInitial(): Promise<void> {
  loading.value = true
  loadError.value = ''
  try {
    const [returnPage, agencyPage, codePage, accountList] = await Promise.all([
      api.listTaxReturns(slug.value),
      api.listTaxAgencies(slug.value),
      api.listTaxCodes(slug.value),
      ledger.listAllAccounts(slug.value),
    ])
    returns.value = returnPage.items
    agencies.value = agencyPage.items
    codes.value = codePage.items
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

function validDate(value: string): boolean {
  return /^\d{4}-\d{2}-\d{2}$/.test(value)
}

/** Mirrors the decimal rate pattern enforced by internal/ledger/tax.go. */
const TAX_RATE_PATTERN = /^(?:0|[1-9][0-9]{0,11})(?:\.[0-9]{1,5})?$/

// --- Tax returns --------------------------------------------------------

const returnFormOpen = ref(false)
const returnAgency = ref<number | null>(null)
const returnPeriodStart = ref('')
const returnPeriodEnd = ref('')
const returnAdjustments = ref('')
const returnNotes = ref('')
const returnFormError = ref('')

const filingReturn = ref<TaxReturnSummary | null>(null)
const fileSettlement = ref<number | null>(null)
const fileError = ref('')

function openReturnForm(): void {
  errorText.value = ''
  statusText.value = ''
  filingReturn.value = null
  returnAgency.value = agencies.value[0]?.id ?? null
  returnPeriodStart.value = ''
  returnPeriodEnd.value = ''
  returnAdjustments.value = ''
  returnNotes.value = ''
  returnFormError.value = ''
  returnFormOpen.value = true
}

function closeReturnForm(): void {
  returnFormOpen.value = false
  returnFormError.value = ''
}

async function saveReturn(): Promise<void> {
  returnFormError.value = ''
  if (!returnAgency.value) {
    returnFormError.value = t('taxRequiredAgency')
    return
  }
  if (
    !validDate(returnPeriodStart.value.trim()) ||
    !validDate(returnPeriodEnd.value.trim()) ||
    returnPeriodEnd.value.trim() < returnPeriodStart.value.trim()
  ) {
    returnFormError.value = t('taxRequiredDates')
    return
  }
  let adjustments = 0
  if (returnAdjustments.value.trim()) {
    const parsed = parseDecimalToCents(returnAdjustments.value)
    if (parsed === null) {
      returnFormError.value = t('taxInvalidAmount')
      return
    }
    adjustments = parsed
  }
  await perform(async () => {
    const result = await api.createTaxReturn(slug.value, {
      tax_agency_id: returnAgency.value as number,
      period_start: returnPeriodStart.value.trim(),
      period_end: returnPeriodEnd.value.trim(),
      adjustments_cents: adjustments,
      ...(returnNotes.value.trim() ? { notes: returnNotes.value.trim() } : {}),
    })
    statusText.value = t('taxCreated', {
      agency: agencyName(result.tax_agency_id),
      period: `${result.period_start} – ${result.period_end}`,
    })
    closeReturnForm()
    await refreshReturns()
  })
}

function openFiling(item: TaxReturnSummary): void {
  errorText.value = ''
  statusText.value = ''
  returnFormOpen.value = false
  filingReturn.value = item
  fileSettlement.value = activeAccounts.value[0]?.id ?? null
  fileError.value = ''
}

function closeFiling(): void {
  filingReturn.value = null
  fileError.value = ''
}

async function submitFiling(): Promise<void> {
  const item = filingReturn.value
  if (!item) {
    return
  }
  fileError.value = ''
  if (!fileSettlement.value) {
    fileError.value = t('taxRequiredSettlement')
    return
  }
  await perform(async () => {
    const result = await api.fileTaxReturn(slug.value, item.id, {
      settlement_account_id: fileSettlement.value as number,
    })
    statusText.value = t('taxFiled', {
      agency: agencyName(result.tax_agency_id),
      period: `${result.period_start} – ${result.period_end}`,
    })
    closeFiling()
    await refreshReturns()
  })
}

async function voidReturn(item: TaxReturnSummary): Promise<void> {
  await perform(async () => {
    const result = await api.voidTaxReturn(slug.value, item.id)
    statusText.value = t('taxVoided', {
      agency: agencyName(result.tax_agency_id),
      period: `${result.period_start} – ${result.period_end}`,
    })
    await refreshReturns()
  })
}

// --- Agencies & codes ---------------------------------------------------

const agencyNameInput = ref('')
const agencyRegistration = ref('')
const agencyLiability = ref<number | null>(null)
const agencyActive = ref(true)
const agencyFormError = ref('')

function resetAgencyForm(): void {
  agencyNameInput.value = ''
  agencyRegistration.value = ''
  agencyLiability.value = liabilityAccounts.value[0]?.id ?? null
  agencyActive.value = true
  agencyFormError.value = ''
}

async function saveAgency(): Promise<void> {
  agencyFormError.value = ''
  if (!agencyNameInput.value.trim()) {
    agencyFormError.value = t('taxRequiredAgencyName')
    return
  }
  if (!agencyLiability.value) {
    agencyFormError.value = t('taxRequiredLiabilityAccount')
    return
  }
  await perform(async () => {
    const result = await api.createTaxAgency(slug.value, {
      name: agencyNameInput.value.trim(),
      registration_number: agencyRegistration.value.trim(),
      liability_account_id: agencyLiability.value as number,
      is_active: agencyActive.value,
    })
    statusText.value = t('taxAgencyCreated', { name: result.name })
    resetAgencyForm()
    await refreshAgencies()
  })
}

const codeAgency = ref<number | null>(null)
const codeCode = ref('')
const codeName = ref('')
const codeRate = ref('')
const codeRecoverable = ref(true)
const codeActive = ref(true)
const codeFormError = ref('')

function resetCodeForm(): void {
  codeAgency.value = agencies.value[0]?.id ?? null
  codeCode.value = ''
  codeName.value = ''
  codeRate.value = ''
  codeRecoverable.value = true
  codeActive.value = true
  codeFormError.value = ''
}

async function saveCode(): Promise<void> {
  codeFormError.value = ''
  if (!codeAgency.value) {
    codeFormError.value = t('taxRequiredCodeAgency')
    return
  }
  if (!codeCode.value.trim()) {
    codeFormError.value = t('taxRequiredCode')
    return
  }
  if (!codeName.value.trim()) {
    codeFormError.value = t('taxRequiredCodeName')
    return
  }
  const rate = codeRate.value.trim()
  if (!TAX_RATE_PATTERN.test(rate)) {
    codeFormError.value = t('taxRequiredCodeRate')
    return
  }
  await perform(async () => {
    const result = await api.createTaxCode(slug.value, {
      tax_agency_id: codeAgency.value as number,
      code: codeCode.value.trim(),
      name: codeName.value.trim(),
      rate,
      is_recoverable: codeRecoverable.value,
      is_active: codeActive.value,
    })
    statusText.value = t('taxCodeCreated', { code: result.code })
    resetCodeForm()
    await refreshCodes()
  })
}

// --- CCA schedule -------------------------------------------------------

const ccaYear = ref(String(new Date().getFullYear()))
const ccaReport = ref<CCAScheduleReport | null>(null)
const ccaLoading = ref(false)
const ccaError = ref('')

async function loadCca(): Promise<void> {
  ccaError.value = ''
  const year = Number(String(ccaYear.value).trim())
  if (!Number.isInteger(year) || year < 1900 || year > 9999) {
    ccaError.value = t('ccaRequiredYear')
    ccaReport.value = null
    return
  }
  ccaLoading.value = true
  try {
    ccaReport.value = await api.getCCASchedule(slug.value, year)
  } catch (err) {
    ccaError.value = describe(err)
    ccaReport.value = null
  } finally {
    ccaLoading.value = false
  }
}

watch(
  () => route.params.company,
  () => {
    void loadInitial()
  },
)

onMounted(async () => {
  await loadInitial()
  resetAgencyForm()
  resetCodeForm()
})
</script>

<template>
  <AppShell>
    <div class="flex flex-wrap items-start justify-between gap-4">
      <div>
        <p v-if="company" class="text-sm text-muted-foreground">{{ company.name }}</p>
        <h1 class="mt-1 text-2xl font-semibold">{{ t('taxTitle') }}</h1>
        <p class="mt-2 max-w-2xl text-sm text-muted-foreground">{{ t('taxIntro') }}</p>
      </div>
      <button
        v-if="tab === 'returns'"
        type="button"
        data-testid="new-tax-return"
        class="inline-flex h-10 items-center justify-center rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground disabled:opacity-60"
        :disabled="busy"
        @click="openReturnForm"
      >
        {{ t('taxNewReturn') }}
      </button>
    </div>

    <div class="mt-4 space-y-3">
      <Notice v-if="loadError" kind="error" :message="loadError" />
      <Notice v-if="errorText" kind="error" :message="errorText" />
      <Notice v-if="statusText" kind="status" :message="statusText" />
    </div>

    <div class="mt-6 flex flex-wrap gap-2" role="tablist" data-testid="tax-tabs">
      <button
        type="button"
        role="tab"
        data-testid="tab-returns"
        class="inline-flex h-9 items-center justify-center rounded-md px-4 text-sm font-medium"
        :class="tab === 'returns' ? 'bg-primary text-primary-foreground' : 'border border-border bg-card'"
        :aria-selected="tab === 'returns'"
        @click="selectTab('returns')"
      >
        {{ t('taxTabReturns') }}
      </button>
      <button
        type="button"
        role="tab"
        data-testid="tab-agencies"
        class="inline-flex h-9 items-center justify-center rounded-md px-4 text-sm font-medium"
        :class="tab === 'agencies' ? 'bg-primary text-primary-foreground' : 'border border-border bg-card'"
        :aria-selected="tab === 'agencies'"
        @click="selectTab('agencies')"
      >
        {{ t('taxTabAgencies') }}
      </button>
      <button
        type="button"
        role="tab"
        data-testid="tab-cca"
        class="inline-flex h-9 items-center justify-center rounded-md px-4 text-sm font-medium"
        :class="tab === 'cca' ? 'bg-primary text-primary-foreground' : 'border border-border bg-card'"
        :aria-selected="tab === 'cca'"
        @click="selectTab('cca')"
      >
        {{ t('taxTabCca') }}
      </button>
    </div>

    <section v-if="tab === 'returns'" class="mt-6" data-testid="returns-panel">
      <form
        v-if="returnFormOpen"
        class="rounded-lg border border-border bg-card p-5"
        data-testid="tax-return-form"
        @submit.prevent="saveReturn"
      >
        <h2 class="text-lg font-semibold">{{ t('taxReturnFormHeading') }}</h2>
        <Notice v-if="returnFormError" kind="error" :message="returnFormError" class="mt-3" />
        <div class="mt-4 grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
          <div>
            <label class="text-sm font-medium" for="return-agency">{{ t('taxAgency') }}</label>
            <select
              id="return-agency"
              v-model.number="returnAgency"
              data-testid="return-agency"
              class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            >
              <option :value="null">{{ t('taxAgencyPlaceholder') }}</option>
              <option v-for="agency in agencies" :key="agency.id" :value="agency.id">
                {{ agency.name }}
              </option>
            </select>
          </div>
          <div>
            <label class="text-sm font-medium" for="return-period-start">
              {{ t('taxPeriodStart') }}
            </label>
            <input
              id="return-period-start"
              v-model="returnPeriodStart"
              data-testid="return-period-start"
              class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
              type="date"
            />
          </div>
          <div>
            <label class="text-sm font-medium" for="return-period-end">{{ t('taxPeriodEnd') }}</label>
            <input
              id="return-period-end"
              v-model="returnPeriodEnd"
              data-testid="return-period-end"
              class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
              type="date"
            />
          </div>
          <div>
            <label class="text-sm font-medium" for="return-adjustments">
              {{ t('taxAdjustments') }}
            </label>
            <input
              id="return-adjustments"
              v-model="returnAdjustments"
              data-testid="return-adjustments"
              class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2 text-right font-mono"
              type="text"
              inputmode="decimal"
              :placeholder="t('taxAdjustmentsHint')"
            />
          </div>
          <div class="sm:col-span-2 lg:col-span-4">
            <label class="text-sm font-medium" for="return-notes">{{ t('taxNotes') }}</label>
            <input
              id="return-notes"
              v-model="returnNotes"
              data-testid="return-notes"
              class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
              type="text"
              autocomplete="off"
            />
          </div>
        </div>
        <div class="mt-5 flex flex-wrap gap-2">
          <button
            type="submit"
            data-testid="save-tax-return"
            class="inline-flex h-10 items-center justify-center rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground disabled:opacity-60"
            :disabled="busy || !agencies.length"
          >
            {{ t('taxPrepareReturn') }}
          </button>
          <button
            type="button"
            data-testid="cancel-tax-return"
            class="inline-flex h-10 items-center justify-center rounded-md border border-border bg-card px-4 text-sm font-medium"
            @click="closeReturnForm"
          >
            {{ t('taxCancel') }}
          </button>
        </div>
      </form>

      <form
        v-if="filingReturn"
        class="mt-6 rounded-lg border border-border bg-card p-5"
        data-testid="file-return-form"
        @submit.prevent="submitFiling"
      >
        <h2 class="text-lg font-semibold">
          {{ t('taxFileHeading', { agency: agencyName(filingReturn.tax_agency_id) }) }}
        </h2>
        <p class="mt-1 text-sm text-muted-foreground">
          {{ filingReturn.period_start }} – {{ filingReturn.period_end }} · {{ t('taxColNetTax') }}:
          <span class="font-mono tabular-nums">{{ formatCents(filingReturn.net_tax_cents) }}</span>
        </p>
        <Notice v-if="fileError" kind="error" :message="fileError" class="mt-3" />
        <div class="mt-4 max-w-sm">
          <label class="text-sm font-medium" for="file-settlement">
            {{ t('taxSettlementAccount') }}
          </label>
          <select
            id="file-settlement"
            v-model.number="fileSettlement"
            data-testid="file-settlement"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
          >
            <option :value="null">{{ t('taxSettlementPlaceholder') }}</option>
            <option v-for="account in activeAccounts" :key="account.id" :value="account.id">
              {{ accountLabel(account) }}
            </option>
          </select>
        </div>
        <div class="mt-5 flex flex-wrap gap-2">
          <button
            type="submit"
            data-testid="confirm-file-return"
            class="inline-flex h-10 items-center justify-center rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground disabled:opacity-60"
            :disabled="busy"
          >
            {{ t('taxFileReturn') }}
          </button>
          <button
            type="button"
            data-testid="cancel-file-return"
            class="inline-flex h-10 items-center justify-center rounded-md border border-border bg-card px-4 text-sm font-medium"
            @click="closeFiling"
          >
            {{ t('taxCancel') }}
          </button>
        </div>
      </form>

      <p v-if="loading" class="mt-6 text-sm text-muted-foreground">{{ t('taxLoading') }}</p>

      <template v-else>
        <p
          v-if="!returns.length"
          class="mt-6 rounded-lg border border-border bg-card px-4 py-6 text-sm text-muted-foreground"
          data-testid="tax-returns-empty"
        >
          {{ t('taxReturnsEmpty') }}
        </p>

        <div v-else class="mt-6 overflow-x-auto rounded-lg border border-border bg-card">
          <table class="w-full text-left text-sm" data-testid="tax-return-table">
            <thead class="bg-muted">
              <tr>
                <th class="px-3 py-2 font-medium">{{ t('taxColAgency') }}</th>
                <th class="px-3 py-2 font-medium">{{ t('taxColPeriod') }}</th>
                <th class="px-3 py-2 font-medium">{{ t('taxColStatus') }}</th>
                <th class="px-3 py-2 text-right font-medium">{{ t('taxColSalesTax') }}</th>
                <th class="px-3 py-2 text-right font-medium">{{ t('taxColInputTax') }}</th>
                <th class="px-3 py-2 text-right font-medium">{{ t('taxColAdjustments') }}</th>
                <th class="px-3 py-2 text-right font-medium">{{ t('taxColNetTax') }}</th>
                <th class="px-3 py-2 font-medium">{{ t('taxColFiled') }}</th>
                <th class="px-3 py-2 font-medium">{{ t('taxColActions') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="item in returns"
                :key="item.id"
                class="border-t border-border align-top"
                :data-testid="`tax-return-row-${item.id}`"
              >
                <td class="px-3 py-2 font-medium">{{ agencyName(item.tax_agency_id) }}</td>
                <td class="px-3 py-2">{{ item.period_start }} – {{ item.period_end }}</td>
                <td class="px-3 py-2">
                  <span
                    :data-testid="`return-status-${item.id}`"
                    class="rounded-full px-2 py-0.5 text-xs font-medium"
                    :class="statusClass(item.status)"
                  >
                    {{ statusLabel(item.status) }}
                  </span>
                </td>
                <td
                  class="px-3 py-2 text-right font-mono tabular-nums"
                  :data-testid="`return-sales-${item.id}`"
                >
                  {{ formatCents(item.sales_tax_cents) }}
                </td>
                <td
                  class="px-3 py-2 text-right font-mono tabular-nums"
                  :data-testid="`return-input-${item.id}`"
                >
                  {{ formatCents(item.input_tax_cents) }}
                </td>
                <td
                  class="px-3 py-2 text-right font-mono tabular-nums"
                  :data-testid="`return-adjustments-${item.id}`"
                >
                  {{ formatCents(item.adjustments_cents) }}
                </td>
                <td
                  class="px-3 py-2 text-right font-mono tabular-nums"
                  :data-testid="`return-net-${item.id}`"
                >
                  {{ formatCents(item.net_tax_cents) }}
                </td>
                <td class="px-3 py-2">{{ item.filed_at || '—' }}</td>
                <td class="px-3 py-2">
                  <div class="flex flex-wrap gap-2">
                    <button
                      v-if="item.status === 'prepared'"
                      type="button"
                      :data-testid="`file-return-${item.id}`"
                      class="inline-flex h-8 items-center justify-center rounded-md bg-primary px-3 text-xs font-medium text-primary-foreground disabled:opacity-60"
                      :disabled="busy"
                      @click="openFiling(item)"
                    >
                      {{ t('taxFileAction') }}
                    </button>
                    <button
                      v-if="item.status === 'filed'"
                      type="button"
                      :data-testid="`void-return-${item.id}`"
                      class="inline-flex h-8 items-center justify-center rounded-md border border-destructive px-3 text-xs font-medium text-destructive disabled:opacity-60"
                      :disabled="busy"
                      @click="voidReturn(item)"
                    >
                      {{ t('taxVoidAction') }}
                    </button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </template>
    </section>

    <section v-else-if="tab === 'agencies'" class="mt-6" data-testid="agencies-panel">
      <div class="grid gap-6 lg:grid-cols-2">
        <div>
          <h2 class="text-lg font-semibold">{{ t('taxAgenciesHeading') }}</h2>
          <form
            class="mt-3 rounded-lg border border-border bg-card p-5"
            data-testid="agency-form"
            @submit.prevent="saveAgency"
          >
            <h3 class="text-sm font-semibold">{{ t('taxAgencyFormHeading') }}</h3>
            <Notice v-if="agencyFormError" kind="error" :message="agencyFormError" class="mt-3" />
            <div class="mt-4 space-y-4">
              <div>
                <label class="text-sm font-medium" for="agency-name">{{ t('taxAgencyName') }}</label>
                <input
                  id="agency-name"
                  v-model="agencyNameInput"
                  data-testid="agency-name"
                  class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
                  type="text"
                  autocomplete="off"
                />
              </div>
              <div>
                <label class="text-sm font-medium" for="agency-registration">
                  {{ t('taxRegistrationNumber') }}
                </label>
                <input
                  id="agency-registration"
                  v-model="agencyRegistration"
                  data-testid="agency-registration"
                  class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
                  type="text"
                  autocomplete="off"
                />
              </div>
              <div>
                <label class="text-sm font-medium" for="agency-liability">
                  {{ t('taxLiabilityAccount') }}
                </label>
                <select
                  id="agency-liability"
                  v-model.number="agencyLiability"
                  data-testid="agency-liability"
                  class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
                >
                  <option :value="null">{{ t('taxAccountPlaceholder') }}</option>
                  <option v-for="account in liabilityAccounts" :key="account.id" :value="account.id">
                    {{ accountLabel(account) }}
                  </option>
                </select>
              </div>
              <label class="inline-flex items-center gap-2 text-sm">
                <input v-model="agencyActive" data-testid="agency-active" type="checkbox" />
                {{ t('taxActive') }}
              </label>
            </div>
            <div class="mt-5">
              <button
                type="submit"
                data-testid="save-agency"
                class="inline-flex h-10 items-center justify-center rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground disabled:opacity-60"
                :disabled="busy"
              >
                {{ t('taxSaveAgency') }}
              </button>
            </div>
          </form>
        </div>

        <div>
          <h2 class="text-lg font-semibold">{{ t('taxAgenciesListHeading') }}</h2>
          <p
            v-if="!agencies.length"
            class="mt-3 rounded-lg border border-border bg-card px-4 py-6 text-sm text-muted-foreground"
            data-testid="agencies-empty"
          >
            {{ t('taxAgenciesEmpty') }}
          </p>
          <div v-else class="mt-3 overflow-x-auto rounded-lg border border-border bg-card">
            <table class="w-full text-left text-sm" data-testid="agency-table">
              <thead class="bg-muted">
                <tr>
                  <th class="px-3 py-2 font-medium">{{ t('taxColAgencyName') }}</th>
                  <th class="px-3 py-2 font-medium">{{ t('taxColRegistration') }}</th>
                  <th class="px-3 py-2 font-medium">{{ t('taxColLiabilityAccount') }}</th>
                  <th class="px-3 py-2 font-medium">{{ t('taxColActive') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr
                  v-for="agency in agencies"
                  :key="agency.id"
                  class="border-t border-border"
                  :data-testid="`agency-row-${agency.id}`"
                >
                  <td class="px-3 py-2 font-medium">{{ agency.name }}</td>
                  <td class="px-3 py-2">{{ agency.registration_number || '—' }}</td>
                  <td class="px-3 py-2 font-mono tabular-nums">{{ agency.liability_account_id }}</td>
                  <td class="px-3 py-2">{{ activeLabel(agency.is_active) }}</td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </div>

      <div class="mt-8 grid gap-6 lg:grid-cols-2">
        <div>
          <h2 class="text-lg font-semibold">{{ t('taxCodesHeading') }}</h2>
          <form
            class="mt-3 rounded-lg border border-border bg-card p-5"
            data-testid="tax-code-form"
            @submit.prevent="saveCode"
          >
            <h3 class="text-sm font-semibold">{{ t('taxCodeFormHeading') }}</h3>
            <Notice v-if="codeFormError" kind="error" :message="codeFormError" class="mt-3" />
            <div class="mt-4 space-y-4">
              <div>
                <label class="text-sm font-medium" for="code-agency">{{ t('taxCodeAgency') }}</label>
                <select
                  id="code-agency"
                  v-model.number="codeAgency"
                  data-testid="code-agency"
                  class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
                >
                  <option :value="null">{{ t('taxAgencyPlaceholder') }}</option>
                  <option v-for="agency in agencies" :key="agency.id" :value="agency.id">
                    {{ agency.name }}
                  </option>
                </select>
              </div>
              <div class="grid gap-4 sm:grid-cols-2">
                <div>
                  <label class="text-sm font-medium" for="code-code">{{ t('taxCodeCode') }}</label>
                  <input
                    id="code-code"
                    v-model="codeCode"
                    data-testid="code-code"
                    class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
                    type="text"
                    autocomplete="off"
                  />
                </div>
                <div>
                  <label class="text-sm font-medium" for="code-name">{{ t('taxCodeName') }}</label>
                  <input
                    id="code-name"
                    v-model="codeName"
                    data-testid="code-name"
                    class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
                    type="text"
                    autocomplete="off"
                  />
                </div>
              </div>
              <div class="max-w-xs">
                <label class="text-sm font-medium" for="code-rate">{{ t('taxCodeRate') }}</label>
                <input
                  id="code-rate"
                  v-model="codeRate"
                  data-testid="code-rate"
                  class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2 text-right font-mono"
                  type="text"
                  inputmode="decimal"
                />
              </div>
              <div class="flex flex-wrap gap-5">
                <label class="inline-flex items-center gap-2 text-sm">
                  <input v-model="codeRecoverable" data-testid="code-recoverable" type="checkbox" />
                  {{ t('taxCodeRecoverable') }}
                </label>
                <label class="inline-flex items-center gap-2 text-sm">
                  <input v-model="codeActive" data-testid="code-active" type="checkbox" />
                  {{ t('taxActive') }}
                </label>
              </div>
            </div>
            <div class="mt-5">
              <button
                type="submit"
                data-testid="save-tax-code"
                class="inline-flex h-10 items-center justify-center rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground disabled:opacity-60"
                :disabled="busy"
              >
                {{ t('taxSaveCode') }}
              </button>
            </div>
          </form>
        </div>

        <div>
          <h2 class="text-lg font-semibold">{{ t('taxCodesListHeading') }}</h2>
          <p
            v-if="!codes.length"
            class="mt-3 rounded-lg border border-border bg-card px-4 py-6 text-sm text-muted-foreground"
            data-testid="tax-codes-empty"
          >
            {{ t('taxCodesEmpty') }}
          </p>
          <div v-else class="mt-3 overflow-x-auto rounded-lg border border-border bg-card">
            <table class="w-full text-left text-sm" data-testid="tax-code-table">
              <thead class="bg-muted">
                <tr>
                  <th class="px-3 py-2 font-medium">{{ t('taxColCode') }}</th>
                  <th class="px-3 py-2 font-medium">{{ t('taxColCodeName') }}</th>
                  <th class="px-3 py-2 font-medium">{{ t('taxColAgencyName') }}</th>
                  <th class="px-3 py-2 text-right font-medium">{{ t('taxColRate') }}</th>
                  <th class="px-3 py-2 font-medium">{{ t('taxColRecoverable') }}</th>
                  <th class="px-3 py-2 font-medium">{{ t('taxColActive') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr
                  v-for="code in codes"
                  :key="code.id"
                  class="border-t border-border"
                  :data-testid="`code-row-${code.id}`"
                >
                  <td class="px-3 py-2 font-medium">{{ code.code }}</td>
                  <td class="px-3 py-2">{{ code.name }}</td>
                  <td class="px-3 py-2">{{ agencyName(code.tax_agency_id) }}</td>
                  <td class="px-3 py-2 text-right font-mono tabular-nums">{{ code.rate }}%</td>
                  <td class="px-3 py-2">
                    {{ code.is_recoverable ? t('taxActiveYes') : t('taxActiveNo') }}
                  </td>
                  <td class="px-3 py-2">{{ activeLabel(code.is_active) }}</td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </div>
    </section>

    <section v-else class="mt-6" data-testid="cca-panel">
      <h2 class="text-lg font-semibold">{{ t('ccaHeading') }}</h2>
      <p class="mt-2 max-w-2xl text-sm text-muted-foreground">{{ t('ccaIntro') }}</p>

      <form class="mt-4 flex flex-wrap items-end gap-3" data-testid="cca-form" @submit.prevent="loadCca">
        <div>
          <label class="text-sm font-medium" for="cca-year">{{ t('ccaYear') }}</label>
          <input
            id="cca-year"
            v-model="ccaYear"
            data-testid="cca-year"
            class="mt-1 w-32 rounded-md border border-border bg-card px-3 py-2 text-right font-mono"
            type="number"
            min="1900"
            max="9999"
          />
        </div>
        <button
          type="submit"
          data-testid="load-cca"
          class="inline-flex h-10 items-center justify-center rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground disabled:opacity-60"
          :disabled="ccaLoading"
        >
          {{ t('ccaLoad') }}
        </button>
      </form>

      <Notice v-if="ccaError" kind="error" :message="ccaError" class="mt-4" />
      <p v-if="ccaLoading" class="mt-4 text-sm text-muted-foreground">{{ t('ccaLoading') }}</p>

      <template v-else-if="ccaReport">
        <p
          v-if="!ccaReport.rows.length"
          class="mt-4 rounded-lg border border-border bg-card px-4 py-6 text-sm text-muted-foreground"
          data-testid="cca-empty"
        >
          {{ t('ccaEmpty') }}
        </p>

        <div v-else class="mt-4 overflow-x-auto rounded-lg border border-border bg-card">
          <table class="w-full text-left text-sm" data-testid="cca-table">
            <thead class="bg-muted">
              <tr>
                <th class="px-3 py-2 font-medium">{{ t('ccaColClass') }}</th>
                <th class="px-3 py-2 font-medium">{{ t('ccaColLabel') }}</th>
                <th class="px-3 py-2 text-right font-medium">{{ t('ccaColRate') }}</th>
                <th class="px-3 py-2 text-right font-medium">{{ t('ccaColOpening') }}</th>
                <th class="px-3 py-2 text-right font-medium">{{ t('ccaColAdditions') }}</th>
                <th class="px-3 py-2 text-right font-medium">{{ t('ccaColCca') }}</th>
                <th class="px-3 py-2 text-right font-medium">{{ t('ccaColClosing') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="row in ccaReport.rows"
                :key="String(row.class)"
                class="border-t border-border"
                :data-testid="`cca-row-${row.class}`"
              >
                <td class="px-3 py-2 font-medium">{{ row.class }}</td>
                <td class="px-3 py-2">{{ row.label }}</td>
                <td class="px-3 py-2 text-right font-mono tabular-nums">{{ formatCcaRate(row.rate) }}</td>
                <td class="px-3 py-2 text-right font-mono tabular-nums">
                  {{ formatCents(row.opening_cents) }}
                </td>
                <td class="px-3 py-2 text-right font-mono tabular-nums">
                  {{ formatCents(row.additions_cents) }}
                </td>
                <td
                  class="px-3 py-2 text-right font-mono tabular-nums"
                  :data-testid="`cca-claim-${row.class}`"
                >
                  {{ formatCents(row.cca_cents) }}
                </td>
                <td class="px-3 py-2 text-right font-mono tabular-nums">
                  {{ formatCents(row.closing_cents) }}
                </td>
              </tr>
            </tbody>
            <tfoot>
              <tr class="border-t border-border bg-muted">
                <td class="px-3 py-2 font-semibold" colspan="5">{{ t('ccaTotal') }}</td>
                <td
                  class="px-3 py-2 text-right font-mono font-semibold tabular-nums"
                  data-testid="cca-total"
                >
                  {{ formatCents(ccaReport.total_cca_cents) }}
                </td>
                <td class="px-3 py-2"></td>
              </tr>
            </tfoot>
          </table>
        </div>
      </template>
    </section>
  </AppShell>
</template>
