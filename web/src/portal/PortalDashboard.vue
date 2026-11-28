<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import { formatCents } from '@/accounting/api'
import { createPortalApi, type PortalApi, type PortalInvoice, type PortalInvoiceListResponse } from './api'
import PortalPDFButton from './PortalPDFButton.vue'

const props = defineProps<{
  slug: string
  api?: PortalApi
}>()

const { t } = useI18n()
const api = computed(() => props.api ?? createPortalApi('customer'))

const state = ref<PortalInvoiceListResponse | null>(null)
const loading = ref(true)
const error = ref('')
const filter = ref<'open' | 'all'>('open')
let generation = 0

const invoices = computed<PortalInvoice[]>(() => {
  if (!state.value) return []
  return filter.value === 'open' ? state.value.items.filter((invoice) => invoice.open) : state.value.items
})

const emptyText = computed(() =>
  filter.value === 'open' ? t('portalNoOpenInvoices') : t('portalInvoicesEmpty'),
)

async function load(): Promise<void> {
  const current = ++generation
  loading.value = true
  error.value = ''
  try {
    const result = await api.value.listCustomerInvoices(props.slug)
    if (current === generation) {
      state.value = result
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

function invoicePDF(invoice: PortalInvoice): () => Promise<Blob> {
  return () => api.value.customerInvoicePDF(props.slug, invoice.id)
}

onMounted(load)
watch(() => props.slug, load)
</script>

<template>
  <section class="flex flex-col gap-6" data-testid="portal-dashboard">
    <div class="flex flex-wrap items-end justify-between gap-4">
      <div>
        <h1 class="text-2xl font-semibold">
          {{ state ? t('portalDashboardGreeting', { name: state.customer.name }) : t('loading') }}
        </h1>
        <p class="mt-2 text-sm text-muted-foreground">{{ t('portalDashboardIntro') }}</p>
      </div>
      <RouterLink
        v-if="state"
        class="inline-flex h-9 items-center rounded-md border border-border bg-card px-3 text-sm font-medium"
        :to="{ name: 'customer-statement', params: { company: slug } }"
        data-testid="portal-view-statement"
      >
        {{ t('portalViewStatement') }}
      </RouterLink>
    </div>

    <p v-if="loading" class="text-sm text-muted-foreground" data-testid="portal-dashboard-loading">
      {{ t('portalSelfServiceLoading') }}
    </p>
    <p
      v-else-if="error"
      class="rounded-md border border-destructive bg-danger-bg px-3 py-2 text-sm"
      role="alert"
      data-testid="portal-dashboard-error"
    >
      {{ error }}
    </p>
    <template v-else-if="state">
      <div class="flex flex-wrap items-center justify-between gap-4 rounded-lg border border-border bg-card p-4">
        <div>
          <p class="text-sm text-muted-foreground">{{ t('portalTotalDue') }}</p>
          <p class="font-mono text-2xl font-semibold" data-testid="portal-total-due">
            {{ formatCents(state.total_due_cents) }}
            <span class="text-base font-normal text-muted-foreground">{{ state.company.currency_code }}</span>
          </p>
        </div>
        <!--
          Pay now renders only when a card-payment integration reports itself
          enabled. Stripe Connect is a separate task, so portalPaymentsEnabled is
          false today and no payment control is shown.
        -->
        <span v-if="state.payments_enabled && state.total_due_cents > 0" class="hidden" data-testid="portal-pay-now" />
      </div>

      <div class="flex items-center justify-between gap-3">
        <h2 class="text-lg font-semibold">{{ t('portalInvoicesHeading') }}</h2>
        <div class="flex gap-2 text-sm">
          <button
            type="button"
            class="rounded-md border px-3 py-1"
            :class="filter === 'open' ? 'border-primary bg-primary text-primary-foreground' : 'border-border bg-card'"
            data-testid="portal-filter-open"
            @click="filter = 'open'"
          >
            {{ t('portalFilterOpen') }}
          </button>
          <button
            type="button"
            class="rounded-md border px-3 py-1"
            :class="filter === 'all' ? 'border-primary bg-primary text-primary-foreground' : 'border-border bg-card'"
            data-testid="portal-filter-all"
            @click="filter = 'all'"
          >
            {{ t('portalFilterAll') }}
          </button>
        </div>
      </div>

      <p
        v-if="!invoices.length"
        class="rounded-lg border border-border bg-card px-4 py-6 text-sm text-muted-foreground"
        data-testid="portal-invoices-empty"
      >
        {{ emptyText }}
      </p>
      <div v-else class="overflow-x-auto rounded-lg border border-border bg-card">
        <table class="w-full text-left text-sm" data-testid="portal-invoices-table">
          <thead class="bg-muted">
            <tr>
              <th class="px-3 py-2 font-medium">{{ t('portalColInvoiceNo') }}</th>
              <th class="px-3 py-2 font-medium">{{ t('portalColInvoiceDate') }}</th>
              <th class="px-3 py-2 font-medium">{{ t('portalColDueDate') }}</th>
              <th class="px-3 py-2 text-right font-medium">{{ t('portalColTotal') }}</th>
              <th class="px-3 py-2 text-right font-medium">{{ t('portalColBalanceDue') }}</th>
              <th class="px-3 py-2" />
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="invoice in invoices"
              :key="invoice.id"
              class="border-t border-border align-top"
              :data-testid="`portal-invoice-row-${invoice.id}`"
            >
              <td class="px-3 py-2 font-medium">
                <RouterLink
                  class="text-primary underline-offset-2 hover:underline"
                  :to="{ name: 'customer-invoice', params: { company: slug, invoice: invoice.id } }"
                >
                  {{ invoice.invoice_no }}
                </RouterLink>
              </td>
              <td class="px-3 py-2">{{ invoice.invoice_date }}</td>
              <td class="px-3 py-2">{{ invoice.due_date }}</td>
              <td class="px-3 py-2 text-right font-mono tabular-nums">
                {{ formatCents(invoice.total_cents) }}
              </td>
              <td class="px-3 py-2 text-right font-mono tabular-nums">
                {{ formatCents(invoice.balance_cents) }}
              </td>
              <td class="px-3 py-2 text-right">
                <PortalPDFButton
                  :label="t('portalDownloadInvoicePDF')"
                  :load="invoicePDF(invoice)"
                  :testid="`portal-invoice-pdf-${invoice.id}`"
                />
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </template>
  </section>
</template>
