<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { formatCents, todayDateString } from '@/accounting/api'
import { companyBySlug } from '@/auth/me'
import { cachedMe } from '@/auth/session'
import AppShell from '@/components/AppShell.vue'
import Notice from '@/components/Notice.vue'
import { contactsApi, type ContactsApi, type ContactRecord } from '@/contacts/api'
import {
  PayrollApiError,
  payrollApi,
  type PayrollApi,
  type PayrollROEReport,
} from '@/payroll/api'

const props = defineProps<{
  api?: PayrollApi
  contacts?: Pick<ContactsApi, 'listContacts'>
}>()

const api = props.api ?? payrollApi
const directory = props.contacts ?? contactsApi
const { t } = useI18n()
const route = useRoute()

const slug = computed(() => (typeof route.params.company === 'string' ? route.params.company : ''))
const me = computed(() => cachedMe('staff'))
const company = computed(() => (me.value ? companyBySlug(me.value, slug.value) : undefined))

const employees = ref<ContactRecord[]>([])
const contactId = ref<number | null>(null)
const lastDay = ref(todayDateString())
const reason = ref('A')
const report = ref<PayrollROEReport | null>(null)
const loading = ref(false)
const busy = ref(false)
const loadError = ref('')
const errorText = ref('')
const statusText = ref('')
const formError = ref('')

const reasons = ['A', 'E', 'D', 'M', 'G', 'N', 'K'] as const

function reasonLabel(value: string): string {
  switch (value) {
    case 'A':
      return t('payrollRoeReasonA')
    case 'E':
      return t('payrollRoeReasonE')
    case 'D':
      return t('payrollRoeReasonD')
    case 'M':
      return t('payrollRoeReasonM')
    case 'G':
      return t('payrollRoeReasonG')
    case 'N':
      return t('payrollRoeReasonN')
    case 'K':
      return t('payrollRoeReasonK')
    default:
      return value
  }
}

function contactLabel(contact: ContactRecord): string {
  return contact.display_name || contact.company_name || contact.email || `#${contact.id}`
}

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

async function load(): Promise<void> {
  loading.value = true
  loadError.value = ''
  try {
    const page = await directory.listContacts(slug.value, { role: 'employee', limit: 200 })
    employees.value = page.items
    if (contactId.value === null) {
      contactId.value = page.items[0]?.id ?? null
    }
  } catch (err) {
    loadError.value = describe(err)
  } finally {
    loading.value = false
  }
}

watch(
  () => route.params.company,
  () => {
    errorText.value = ''
    statusText.value = ''
    void load()
  },
  { immediate: true },
)

function validDate(value: string): boolean {
  return /^\d{4}-\d{2}-\d{2}$/.test(value)
}

async function preview(): Promise<void> {
  formError.value = ''
  report.value = null
  if (!contactId.value) {
    formError.value = t('payrollRoeRequiredEmployee')
    return
  }
  if (!validDate(lastDay.value)) {
    formError.value = t('payrollRoeRequiredLastDay')
    return
  }
  await perform(async () => {
    report.value = await api.getPayrollROE(
      slug.value,
      contactId.value as number,
      lastDay.value,
      reason.value,
    )
  })
}

function triggerDownload(blob: Blob, filename: string): void {
  if (typeof URL === 'undefined' || typeof URL.createObjectURL !== 'function') {
    return
  }
  const href = URL.createObjectURL(blob)
  const anchor = document.createElement('a')
  anchor.href = href
  anchor.download = filename
  document.body.appendChild(anchor)
  anchor.click()
  anchor.remove()
  setTimeout(() => URL.revokeObjectURL(href), 0)
}

async function downloadXml(): Promise<void> {
  if (!contactId.value) {
    formError.value = t('payrollRoeRequiredEmployee')
    return
  }
  await perform(async () => {
    const blob = await api.downloadPayrollROEXml(
      slug.value,
      contactId.value as number,
      lastDay.value,
      reason.value,
    )
    triggerDownload(blob, `roe-${contactId.value}.xml`)
    statusText.value = t('payrollSlipDownloaded')
  })
}
</script>

<template>
  <AppShell>
    <div class="flex flex-wrap items-start justify-between gap-4">
      <div>
        <p v-if="company" class="text-sm text-muted-foreground">{{ company.name }}</p>
        <h1 class="mt-1 text-2xl font-semibold">{{ t('payrollRoeTitle') }}</h1>
        <p class="mt-2 max-w-2xl text-sm text-muted-foreground">{{ t('payrollRoeIntro') }}</p>
      </div>
      <RouterLink
        :to="{ name: 'payroll', params: { company: slug } }"
        class="inline-flex h-10 items-center justify-center rounded-md border border-border bg-card px-4 text-sm font-medium"
      >
        {{ t('payrollBackToPayroll') }}
      </RouterLink>
    </div>

    <div class="mt-4 space-y-3">
      <Notice v-if="loadError" kind="error" :message="loadError" />
      <Notice v-if="errorText" kind="error" :message="errorText" />
      <Notice v-if="statusText" kind="status" :message="statusText" />
    </div>

    <section class="mt-6 rounded-lg border border-border bg-card p-5" data-testid="roe-form">
      <Notice v-if="formError" kind="error" :message="formError" class="mb-4" />
      <div class="grid gap-4 sm:grid-cols-3">
        <div>
          <label class="text-sm font-medium" for="roe-employee">{{ t('payrollRoeEmployee') }}</label>
          <select
            id="roe-employee"
            v-model.number="contactId"
            data-testid="roe-employee"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            @change="report = null"
          >
            <option :value="null">{{ t('payrollEmployeePlaceholder') }}</option>
            <option v-for="employee in employees" :key="employee.id" :value="employee.id">
              {{ contactLabel(employee) }}
            </option>
          </select>
        </div>
        <div>
          <label class="text-sm font-medium" for="roe-last-day">{{ t('payrollRoeLastDay') }}</label>
          <input
            id="roe-last-day"
            v-model="lastDay"
            data-testid="roe-last-day"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            type="date"
            @change="report = null"
          />
        </div>
        <div>
          <label class="text-sm font-medium" for="roe-reason">{{ t('payrollRoeReason') }}</label>
          <select
            id="roe-reason"
            v-model="reason"
            data-testid="roe-reason"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            @change="report = null"
          >
            <option v-for="value in reasons" :key="value" :value="value">
              {{ reasonLabel(value) }}
            </option>
          </select>
        </div>
      </div>
      <div class="mt-4 flex flex-wrap gap-2">
        <button
          type="button"
          data-testid="preview-roe"
          class="inline-flex h-10 items-center justify-center rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground disabled:opacity-60"
          :disabled="busy"
          @click="preview"
        >
          {{ t('payrollRoePreview') }}
        </button>
        <button
          type="button"
          data-testid="download-roe-xml"
          class="inline-flex h-10 items-center justify-center rounded-md border border-border bg-card px-4 text-sm font-medium disabled:opacity-60"
          :disabled="busy || !report"
          @click="downloadXml"
        >
          {{ t('payrollRoeDownloadXml') }}
        </button>
      </div>
    </section>

    <p v-if="loading" class="mt-6 text-sm text-muted-foreground">{{ t('payrollLoading') }}</p>

    <section v-if="report" class="mt-6" data-testid="roe-report">
      <div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <div class="rounded-lg border border-border bg-card p-3">
          <p class="text-xs text-muted-foreground">{{ t('payrollRoeFirstDay') }}</p>
          <p class="mt-1 font-mono">{{ report.first_day || '—' }}</p>
        </div>
        <div class="rounded-lg border border-border bg-card p-3">
          <p class="text-xs text-muted-foreground">{{ t('payrollRoeFinalPeriod') }}</p>
          <p class="mt-1 font-mono">{{ report.final_period_end || '—' }}</p>
        </div>
        <div class="rounded-lg border border-border bg-card p-3">
          <p class="text-xs text-muted-foreground">{{ t('payrollRoeInsurableHours') }}</p>
          <p class="mt-1 font-mono" data-testid="roe-hours">
            {{ report.total_insurable_hours.toFixed(2) }}
          </p>
        </div>
        <div class="rounded-lg border border-border bg-card p-3">
          <p class="text-xs text-muted-foreground">{{ t('payrollRoeInsurableEarnings') }}</p>
          <p class="mt-1 font-mono" data-testid="roe-earnings">
            {{ formatCents(report.total_insurable_earnings_cents) }}
          </p>
        </div>
      </div>

      <h2 class="mt-6 text-lg font-semibold">{{ t('payrollRoePeriods') }}</h2>
      <p
        v-if="!report.periods.length"
        class="mt-3 rounded-lg border border-border bg-card px-4 py-4 text-sm text-muted-foreground"
        data-testid="roe-periods-empty"
      >
        {{ t('payrollRoeEmptyPeriods') }}
      </p>
      <div v-else class="mt-3 overflow-x-auto rounded-lg border border-border bg-card">
        <table class="w-full text-left text-sm" data-testid="roe-period-table">
          <thead class="bg-muted">
            <tr>
              <th class="px-3 py-2 font-medium">{{ t('payrollRoePeriodEnd') }}</th>
              <th class="px-3 py-2 text-right font-medium">{{ t('payrollRoePeriodHours') }}</th>
              <th class="px-3 py-2 text-right font-medium">{{ t('payrollRoePeriodEarnings') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="(period, index) in report.periods"
              :key="index"
              class="border-t border-border"
              :data-testid="`roe-period-${index}`"
            >
              <td class="px-3 py-2 font-mono">{{ period.period_end }}</td>
              <td class="px-3 py-2 text-right font-mono tabular-nums">
                {{ period.insurable_hours.toFixed(2) }}
              </td>
              <td class="px-3 py-2 text-right font-mono tabular-nums">
                {{ formatCents(period.insurable_earnings_cents) }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
  </AppShell>
</template>
