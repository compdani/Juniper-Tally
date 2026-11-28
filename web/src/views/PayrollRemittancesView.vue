<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import {
  accountingApi,
  formatCents,
  todayDateString,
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
  type PayrollApi,
  type PayrollRemittancePreview,
  type PayrollRemittanceSummaryRow,
  type RemittanceAgency,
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

const loading = ref(false)
const busy = ref(false)
const loadError = ref('')
const errorText = ref('')
const statusText = ref('')

const remittances = ref<PayrollRemittanceSummaryRow[]>([])
const accounts = ref<AccountSummary[]>([])
const formOpen = ref(false)
const formError = ref('')
const preview = ref<PayrollRemittancePreview | null>(null)

const agency = ref<RemittanceAgency>('cra')
const periodStart = ref('')
const periodEnd = ref('')
const dueDate = ref(todayDateString())
const paymentDate = ref(todayDateString())
const bankAccount = ref<number | null>(null)
const reference = ref('')
const notes = ref('')

const bankAccounts = computed(() =>
  accounts.value
    .filter((account) => account.active && account.subtype === 'bank')
    .sort((a, b) => a.code.localeCompare(b.code, undefined, { numeric: true })),
)

const previewDue = computed(() => {
  const value = preview.value?.remittance_due_cents
  return typeof value === 'number' ? value : null
})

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

function agencyLabel(value: string): string {
  switch (value) {
    case 'cra':
      return t('payrollRemittanceCra')
    case 'revenu_quebec':
      return t('payrollRemittanceRevenuQuebec')
    case 'workers_comp':
      return t('payrollRemittanceWorkersComp')
    default:
      return value
  }
}

function statusLabel(value: string): string {
  switch (value) {
    case 'paid':
      return t('payrollRemittanceStatusPaid')
    case 'voided':
    case 'void':
      return t('payrollRemittanceStatusVoid')
    default:
      return value
  }
}

function reportFor(value: RemittanceAgency): 'pd7a' | 'revenu-quebec' | 'workers-comp' {
  switch (value) {
    case 'revenu_quebec':
      return 'revenu-quebec'
    case 'workers_comp':
      return 'workers-comp'
    default:
      return 'pd7a'
  }
}

function validDate(value: string): boolean {
  return /^\d{4}-\d{2}-\d{2}$/.test(value)
}

async function load(): Promise<void> {
  loading.value = true
  loadError.value = ''
  try {
    const [page, accountList] = await Promise.all([
      api.listPayrollRemittances(slug.value),
      ledger.listAllAccounts(slug.value),
    ])
    remittances.value = page.items
    accounts.value = accountList
    if (!periodStart.value) {
      periodStart.value = todayDateString().slice(0, 8) + '01'
      periodEnd.value = todayDateString()
    }
    if (!bankAccount.value) {
      bankAccount.value = bankAccounts.value[0]?.id ?? null
    }
  } catch (err) {
    loadError.value = describe(err)
  } finally {
    loading.value = false
  }
}

function applyAgencyQuery(): void {
  const value = route.query.agency
  if (value === 'cra' || value === 'revenu_quebec' || value === 'workers_comp') {
    agency.value = value
    formOpen.value = true
  }
}

watch(
  () => [route.params.company, route.query.agency] as const,
  () => {
    errorText.value = ''
    statusText.value = ''
    applyAgencyQuery()
    void load()
  },
  { immediate: true },
)

function openForm(): void {
  formOpen.value = true
  formError.value = ''
  preview.value = null
}

function closeForm(): void {
  formOpen.value = false
  formError.value = ''
  preview.value = null
}

async function loadPreview(): Promise<void> {
  formError.value = ''
  preview.value = null
  if (!validDate(periodStart.value) || !validDate(periodEnd.value) || periodEnd.value < periodStart.value) {
    formError.value = t('payrollRemittanceRequiredPeriod')
    return
  }
  await perform(async () => {
    preview.value = await api.getPayrollRemittancePreview(
      slug.value,
      reportFor(agency.value),
      periodStart.value,
      periodEnd.value,
    )
  })
}

async function recordRemittance(): Promise<void> {
  formError.value = ''
  if (!validDate(periodStart.value) || !validDate(periodEnd.value) || periodEnd.value < periodStart.value) {
    formError.value = t('payrollRemittanceRequiredPeriod')
    return
  }
  if (!validDate(dueDate.value) || !validDate(paymentDate.value)) {
    formError.value = t('payrollRemittanceRequiredDates')
    return
  }
  if (!bankAccount.value) {
    formError.value = t('payrollRemittanceRequiredBank')
    return
  }
  await perform(async () => {
    const result = await api.createPayrollRemittance(slug.value, {
      agency: agency.value,
      period_start: periodStart.value,
      period_end: periodEnd.value,
      due_date: dueDate.value,
      payment_date: paymentDate.value,
      bank_account_id: bankAccount.value as number,
      ...(reference.value.trim() ? { reference: reference.value.trim() } : {}),
      ...(notes.value.trim() ? { notes: notes.value.trim() } : {}),
    })
    statusText.value = t('payrollRemittanceRecorded', {
      amount: formatCents(result.total_cents),
    })
    closeForm()
    reference.value = ''
    notes.value = ''
    await load()
  })
}

async function voidRemittance(item: PayrollRemittanceSummaryRow): Promise<void> {
  await perform(async () => {
    await api.voidPayrollRemittance(slug.value, item.id)
    statusText.value = t('payrollRemittanceVoided')
    await load()
  })
}
</script>

<template>
  <AppShell>
    <div class="flex flex-wrap items-start justify-between gap-4">
      <div>
        <p v-if="company" class="text-sm text-muted-foreground">{{ company.name }}</p>
        <h1 class="mt-1 text-2xl font-semibold">{{ t('payrollRemittancesHeading') }}</h1>
        <p class="mt-2 max-w-2xl text-sm text-muted-foreground">{{ t('payrollRemittancesIntro') }}</p>
      </div>
      <div class="flex flex-wrap gap-2">
        <RouterLink
          :to="{ name: 'payroll', params: { company: slug } }"
          class="inline-flex h-10 items-center justify-center rounded-md border border-border bg-card px-4 text-sm font-medium"
        >
          {{ t('payrollBackToPayroll') }}
        </RouterLink>
        <button
          type="button"
          data-testid="record-remittance"
          class="inline-flex h-10 items-center justify-center rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground disabled:opacity-60"
          :disabled="busy"
          @click="openForm"
        >
          {{ t('payrollRecordRemittance') }}
        </button>
      </div>
    </div>

    <div class="mt-4 space-y-3">
      <Notice v-if="loadError" kind="error" :message="loadError" />
      <Notice v-if="errorText" kind="error" :message="errorText" />
      <Notice v-if="statusText" kind="status" :message="statusText" />
    </div>

    <form
      v-if="formOpen"
      class="mt-6 rounded-lg border border-border bg-card p-5"
      data-testid="remittance-form"
      @submit.prevent="recordRemittance"
    >
      <h2 class="text-lg font-semibold">{{ t('payrollRecordRemittance') }}</h2>
      <Notice v-if="formError" kind="error" :message="formError" class="mt-3" />
      <div class="mt-4 grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
        <div>
          <label class="text-sm font-medium" for="remittance-agency">
            {{ t('payrollRemittanceAgency') }}
          </label>
          <select
            id="remittance-agency"
            v-model="agency"
            data-testid="remittance-agency"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            @change="preview = null"
          >
            <option value="cra">{{ t('payrollRemittanceCra') }}</option>
            <option value="revenu_quebec">{{ t('payrollRemittanceRevenuQuebec') }}</option>
            <option value="workers_comp">{{ t('payrollRemittanceWorkersComp') }}</option>
          </select>
        </div>
        <div>
          <label class="text-sm font-medium" for="remittance-period-start">
            {{ t('payrollPeriodStart') }}
          </label>
          <input
            id="remittance-period-start"
            v-model="periodStart"
            data-testid="remittance-period-start"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            type="date"
            @change="preview = null"
          />
        </div>
        <div>
          <label class="text-sm font-medium" for="remittance-period-end">
            {{ t('payrollPeriodEnd') }}
          </label>
          <input
            id="remittance-period-end"
            v-model="periodEnd"
            data-testid="remittance-period-end"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            type="date"
            @change="preview = null"
          />
        </div>
        <div>
          <label class="text-sm font-medium" for="remittance-due">
            {{ t('payrollRemittanceDue') }}
          </label>
          <input
            id="remittance-due"
            v-model="dueDate"
            data-testid="remittance-due"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            type="date"
          />
        </div>
        <div>
          <label class="text-sm font-medium" for="remittance-payment">
            {{ t('payrollRemittancePaid') }}
          </label>
          <input
            id="remittance-payment"
            v-model="paymentDate"
            data-testid="remittance-payment"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            type="date"
          />
        </div>
        <div>
          <label class="text-sm font-medium" for="remittance-bank">
            {{ t('payrollRemittanceBankAccount') }}
          </label>
          <select
            id="remittance-bank"
            v-model.number="bankAccount"
            data-testid="remittance-bank"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
          >
            <option :value="null">{{ t('payrollAccountPlaceholder') }}</option>
            <option v-for="account in bankAccounts" :key="account.id" :value="account.id">
              {{ account.code }} — {{ account.name }}
            </option>
          </select>
        </div>
        <div>
          <label class="text-sm font-medium" for="remittance-reference">
            {{ t('payrollRemittanceReference') }}
          </label>
          <input
            id="remittance-reference"
            v-model="reference"
            data-testid="remittance-reference"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            type="text"
            autocomplete="off"
          />
        </div>
        <div class="sm:col-span-2">
          <label class="text-sm font-medium" for="remittance-notes">
            {{ t('payrollRemittanceNotes') }}
          </label>
          <input
            id="remittance-notes"
            v-model="notes"
            data-testid="remittance-notes"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            type="text"
            autocomplete="off"
          />
        </div>
      </div>

      <div class="mt-4 flex flex-wrap items-center gap-3">
        <button
          type="button"
          data-testid="preview-remittance"
          class="inline-flex h-9 items-center justify-center rounded-md border border-border bg-card px-3 text-sm font-medium disabled:opacity-60"
          :disabled="busy"
          @click="loadPreview"
        >
          {{ t('payrollRemittancePreview') }}
        </button>
        <span v-if="previewDue !== null" class="text-sm" data-testid="remittance-preview-due">
          {{ t('payrollRemittancePreviewDue', { amount: formatCents(previewDue) }) }}
        </span>
      </div>

      <div class="mt-5 flex flex-wrap gap-2">
        <button
          type="submit"
          data-testid="save-remittance"
          class="inline-flex h-10 items-center justify-center rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground disabled:opacity-60"
          :disabled="busy"
        >
          {{ t('payrollRecordRemittance') }}
        </button>
        <button
          type="button"
          data-testid="cancel-remittance"
          class="inline-flex h-10 items-center justify-center rounded-md border border-border bg-card px-4 text-sm font-medium"
          @click="closeForm"
        >
          {{ t('payrollCancel') }}
        </button>
      </div>
    </form>

    <p v-if="loading" class="mt-6 text-sm text-muted-foreground">{{ t('payrollLoading') }}</p>
    <template v-else>
      <p
        v-if="!remittances.length"
        class="mt-6 rounded-lg border border-border bg-card px-4 py-6 text-sm text-muted-foreground"
        data-testid="remittances-empty"
      >
        {{ t('payrollRemittancesEmpty') }}
      </p>
      <div v-else class="mt-6 overflow-x-auto rounded-lg border border-border bg-card">
        <table class="w-full text-left text-sm" data-testid="remittance-table">
          <thead class="bg-muted">
            <tr>
              <th class="px-3 py-2 font-medium">{{ t('payrollRemittanceAgency') }}</th>
              <th class="px-3 py-2 font-medium">{{ t('payrollColPeriod') }}</th>
              <th class="px-3 py-2 font-medium">{{ t('payrollRemittanceDue') }}</th>
              <th class="px-3 py-2 font-medium">{{ t('payrollRemittancePaid') }}</th>
              <th class="px-3 py-2 text-right font-medium">{{ t('payrollRemittanceAmount') }}</th>
              <th class="px-3 py-2 font-medium">{{ t('payrollColStatus') }}</th>
              <th class="px-3 py-2 font-medium">{{ t('payrollColActions') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="item in remittances"
              :key="item.id"
              class="border-t border-border align-top"
              :class="item.status === 'voided' ? 'opacity-50' : ''"
              :data-testid="`remittance-row-${item.id}`"
            >
              <td class="px-3 py-2 font-medium">{{ agencyLabel(item.agency) }}</td>
              <td class="px-3 py-2">{{ item.period_start }} – {{ item.period_end }}</td>
              <td class="px-3 py-2 text-muted-foreground">{{ item.due_date }}</td>
              <td class="px-3 py-2 text-muted-foreground">
                {{ item.payment_date }}
                <div v-if="item.reference" class="text-xs">{{ item.reference }}</div>
              </td>
              <td
                class="px-3 py-2 text-right font-mono tabular-nums"
                :data-testid="`remittance-total-${item.id}`"
              >
                {{ formatCents(item.total_cents) }}
              </td>
              <td class="px-3 py-2">{{ statusLabel(item.status) }}</td>
              <td class="px-3 py-2">
                <button
                  v-if="item.status !== 'voided' && item.status !== 'void'"
                  type="button"
                  :data-testid="`void-remittance-${item.id}`"
                  class="inline-flex h-8 items-center justify-center rounded-md border border-destructive px-3 text-xs font-medium text-destructive disabled:opacity-60"
                  :disabled="busy"
                  @click="voidRemittance(item)"
                >
                  {{ t('payrollVoid') }}
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </template>
  </AppShell>
</template>
