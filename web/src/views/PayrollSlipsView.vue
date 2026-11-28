<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { formatCents } from '@/accounting/api'
import { companyBySlug } from '@/auth/me'
import { cachedMe } from '@/auth/session'
import AppShell from '@/components/AppShell.vue'
import Notice from '@/components/Notice.vue'
import {
  PayrollApiError,
  payrollApi,
  type PayrollApi,
  type PayrollSlipReport,
} from '@/payroll/api'

const props = defineProps<{ api?: PayrollApi }>()
const api = props.api ?? payrollApi
const { t } = useI18n()
const route = useRoute()

const slug = computed(() => (typeof route.params.company === 'string' ? route.params.company : ''))
const me = computed(() => cachedMe('staff'))
const company = computed(() => (me.value ? companyBySlug(me.value, slug.value) : undefined))
const kind = computed<'t4' | 'rl1'>(() => (route.name === 'payroll-rl1' ? 'rl1' : 't4'))

const year = ref(new Date().getFullYear() - 1)
const report = ref<PayrollSlipReport | null>(null)
const loading = ref(false)
const busy = ref(false)
const loadError = ref('')
const errorText = ref('')
const statusText = ref('')

const title = computed(() => (kind.value === 'rl1' ? t('payrollRl1Title') : t('payrollT4Title')))
const intro = computed(() => (kind.value === 'rl1' ? t('payrollRl1Intro') : t('payrollT4Intro')))
const downloadLabel = computed(() =>
  kind.value === 'rl1' ? t('payrollSlipDownloadRl1Xml') : t('payrollSlipDownloadXml'),
)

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
    report.value = await api.getPayrollSlips(slug.value, kind.value, year.value)
  } catch (err) {
    loadError.value = describe(err)
  } finally {
    loading.value = false
  }
}

watch(
  () => [route.name, route.params.company] as const,
  () => {
    errorText.value = ''
    statusText.value = ''
    void load()
  },
  { immediate: true },
)

function changeYear(): void {
  void load()
}

async function finalize(): Promise<void> {
  await perform(async () => {
    await api.setPayrollSlipsFinalized(slug.value, kind.value, year.value, true)
    statusText.value = t('payrollFinalized')
    await load()
  })
}

async function unlock(): Promise<void> {
  await perform(async () => {
    await api.setPayrollSlipsFinalized(slug.value, kind.value, year.value, false)
    statusText.value = t('payrollDraft')
    await load()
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
  await perform(async () => {
    const blob = await api.downloadPayrollSlipXml(slug.value, kind.value, year.value)
    triggerDownload(blob, `${kind.value}-${year.value}.xml`)
    statusText.value = t('payrollSlipDownloaded')
  })
}
</script>

<template>
  <AppShell>
    <div class="flex flex-wrap items-start justify-between gap-4">
      <div>
        <p v-if="company" class="text-sm text-muted-foreground">{{ company.name }}</p>
        <h1 class="mt-1 text-2xl font-semibold">{{ title }}</h1>
        <p class="mt-2 max-w-2xl text-sm text-muted-foreground">{{ intro }}</p>
      </div>
      <div class="flex flex-wrap items-end gap-2">
        <RouterLink
          :to="{ name: 'payroll', params: { company: slug } }"
          class="inline-flex h-10 items-center justify-center rounded-md border border-border bg-card px-4 text-sm font-medium"
        >
          {{ t('payrollBackToPayroll') }}
        </RouterLink>
        <div>
          <label class="text-sm font-medium" for="slip-year">{{ t('payrollTaxYear') }}</label>
          <input
            id="slip-year"
            v-model.number="year"
            data-testid="slip-year"
            class="mt-1 w-28 rounded-md border border-border bg-card px-3 py-2"
            type="number"
            min="1900"
            max="9999"
            @change="changeYear"
          />
        </div>
      </div>
    </div>

    <div class="mt-4 space-y-3">
      <Notice v-if="loadError" kind="error" :message="loadError" />
      <Notice v-if="errorText" kind="error" :message="errorText" />
      <Notice v-if="statusText" kind="status" :message="statusText" />
    </div>

    <div v-if="report" class="mt-4 flex flex-wrap items-center gap-3">
      <span
        v-if="report.finalized_at"
        data-testid="slip-finalized-badge"
        class="rounded-full bg-positive-bg px-2 py-0.5 text-xs font-medium text-positive"
      >
        {{ t('payrollFinalized') }}
      </span>
      <span v-else data-testid="slip-draft-badge" class="rounded-full bg-muted px-2 py-0.5 text-xs font-medium">
        {{ t('payrollDraft') }}
      </span>
      <button
        v-if="report.finalized_at"
        type="button"
        data-testid="unlock-slips"
        class="inline-flex h-9 items-center justify-center rounded-md border border-border bg-card px-3 text-sm font-medium disabled:opacity-60"
        :disabled="busy"
        @click="unlock"
      >
        {{ t('payrollUnlock') }}
      </button>
      <button
        v-else
        type="button"
        data-testid="finalize-slips"
        class="inline-flex h-9 items-center justify-center rounded-md border border-border bg-card px-3 text-sm font-medium disabled:opacity-60"
        :disabled="busy || !report.slips.length"
        @click="finalize"
      >
        {{ t('payrollFinalize', { year }) }}
      </button>
      <button
        type="button"
        data-testid="download-slips-xml"
        class="inline-flex h-9 items-center justify-center rounded-md bg-primary px-3 text-sm font-medium text-primary-foreground disabled:opacity-60"
        :disabled="busy || !report.slips.length"
        @click="downloadXml"
      >
        {{ downloadLabel }}
      </button>
    </div>

    <p
      v-if="report && report.finalized_at"
      class="mt-3 rounded-lg border border-border bg-muted/50 px-4 py-3 text-sm text-muted-foreground"
      data-testid="slip-finalized-note"
    >
      {{ t('payrollSlipFinalizedNote') }}
    </p>

    <p v-if="loading" class="mt-6 text-sm text-muted-foreground">{{ t('payrollLoading') }}</p>
    <template v-else-if="report">
      <p
        v-if="!report.slips.length"
        class="mt-6 rounded-lg border border-border bg-card px-4 py-6 text-sm text-muted-foreground"
        data-testid="slips-empty"
      >
        {{ t('payrollSlipsEmpty') }}
      </p>
      <div v-else class="mt-6 overflow-x-auto rounded-lg border border-border bg-card">
        <table class="w-full text-left text-sm" data-testid="slip-table">
          <thead class="bg-muted">
            <tr>
              <th class="px-3 py-2 font-medium">{{ t('payrollSlipEmployee') }}</th>
              <th class="px-3 py-2 font-medium">{{ t('payrollColProvince') }}</th>
              <th class="px-3 py-2 text-right font-medium">{{ t('payrollSlipEmployment') }}</th>
              <th class="px-3 py-2 text-right font-medium">{{ t('payrollSlipCpp') }}</th>
              <th class="px-3 py-2 text-right font-medium">{{ t('payrollSlipQpp') }}</th>
              <th class="px-3 py-2 text-right font-medium">{{ t('payrollSlipEi') }}</th>
              <th class="px-3 py-2 text-right font-medium">{{ t('payrollSlipQpip') }}</th>
              <th class="px-3 py-2 text-right font-medium">{{ t('payrollSlipIncomeTax') }}</th>
              <th class="px-3 py-2 text-right font-medium">{{ t('payrollSlipQuebecTax') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="slip in report.slips"
              :key="slip.contact_id"
              class="border-t border-border"
              :data-testid="`slip-row-${slip.contact_id}`"
            >
              <td class="px-3 py-2 font-medium">{{ slip.name }}</td>
              <td class="px-3 py-2">{{ slip.province }}</td>
              <td class="px-3 py-2 text-right font-mono tabular-nums">
                {{ formatCents(slip.employment_cents) }}
              </td>
              <td class="px-3 py-2 text-right font-mono tabular-nums">
                {{ formatCents(slip.cpp_cents) }}
              </td>
              <td class="px-3 py-2 text-right font-mono tabular-nums">
                {{ formatCents(slip.qpp_cents) }}
              </td>
              <td class="px-3 py-2 text-right font-mono tabular-nums">
                {{ formatCents(slip.ei_cents) }}
              </td>
              <td class="px-3 py-2 text-right font-mono tabular-nums">
                {{ formatCents(slip.qpip_cents) }}
              </td>
              <td class="px-3 py-2 text-right font-mono tabular-nums">
                {{ formatCents(slip.income_tax_cents) }}
              </td>
              <td class="px-3 py-2 text-right font-mono tabular-nums">
                {{ formatCents(slip.quebec_tax_cents) }}
              </td>
            </tr>
          </tbody>
          <tfoot class="border-t border-border bg-muted/50">
            <tr data-testid="slip-totals">
              <td class="px-3 py-2 font-semibold" colspan="2">{{ t('payrollSlipTotals') }}</td>
              <td class="px-3 py-2 text-right font-mono tabular-nums">
                {{ formatCents(report.totals.employment_cents) }}
              </td>
              <td class="px-3 py-2 text-right font-mono tabular-nums">
                {{ formatCents(report.totals.cpp_cents) }}
              </td>
              <td class="px-3 py-2 text-right font-mono tabular-nums">
                {{ formatCents(report.totals.qpp_cents) }}
              </td>
              <td class="px-3 py-2 text-right font-mono tabular-nums">
                {{ formatCents(report.totals.ei_cents) }}
              </td>
              <td class="px-3 py-2 text-right font-mono tabular-nums">
                {{ formatCents(report.totals.qpip_cents) }}
              </td>
              <td class="px-3 py-2 text-right font-mono tabular-nums">
                {{ formatCents(report.totals.income_tax_cents) }}
              </td>
              <td class="px-3 py-2 text-right font-mono tabular-nums">
                {{ formatCents(report.totals.quebec_tax_cents) }}
              </td>
            </tr>
          </tfoot>
        </table>
      </div>
    </template>
  </AppShell>
</template>
