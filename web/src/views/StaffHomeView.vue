<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { formatCents } from '@/accounting/api'
import { companyBySlug } from '@/auth/me'
import { cachedMe } from '@/auth/session'
import AppShell from '@/components/AppShell.vue'
import Notice from '@/components/Notice.vue'
import DashboardTips from '@/components/DashboardTips.vue'
import { insightsApi, type InsightsApi, type TodayInsight } from '@/insights/api'
import {
  workspaceApi,
  workspaceMessage,
  type Dashboard,
  type OnboardingAction,
  type WorkspaceApi,
} from '@/workspace/api'

const props = defineProps<{ api?: WorkspaceApi; insights?: InsightsApi }>()
const api = props.api ?? workspaceApi
const insightApi = props.insights ?? insightsApi

const { t } = useI18n()
const route = useRoute()
const me = computed(() => cachedMe('staff'))
const slug = computed(() => (typeof route.params.company === 'string' ? route.params.company : ''))
const company = computed(() => (me.value ? companyBySlug(me.value, slug.value) : undefined))

const dashboard = ref<Dashboard | null>(null)
const todayInsight = ref<TodayInsight | null>(null)
const insightDismissed = ref(false)
const loading = ref(true)
const loadError = ref('')
const bannerDismissing = ref(false)
const bannerError = ref('')

const visibleInsight = computed(() => {
  if (insightDismissed.value) return null
  const insight = todayInsight.value?.insight
  if (!insight || todayInsight.value?.enabled === false) return null
  return insight
})

function insightDismissKey(): string {
  const insight = todayInsight.value?.insight
  const companyID = company.value?.id ?? ''
  if (!insight || !companyID) return ''
  return `insight-dismissed-${companyID}-${insight.date}`
}

function syncInsightDismissal(): void {
  const key = insightDismissKey()
  insightDismissed.value = key !== '' && globalThis.localStorage?.getItem(key) === '1'
}

function dismissInsight(): void {
  const key = insightDismissKey()
  if (!key) return
  globalThis.localStorage?.setItem(key, '1')
  insightDismissed.value = true
}

function describe(error: unknown): string {
  return workspaceMessage(error)
}

async function load(): Promise<void> {
  if (!slug.value) return
  loading.value = true
  loadError.value = ''
  try {
    dashboard.value = await api.dashboard(slug.value)
  } catch (error) {
    loadError.value = describe(error)
    dashboard.value = null
  } finally {
    loading.value = false
  }
  try {
    todayInsight.value = await insightApi.today(slug.value)
    syncInsightDismissal()
  } catch {
    // The insight card is supplementary; its failure must not hide the books.
    todayInsight.value = null
  }
}

async function dismissBanner(): Promise<void> {
  if (!slug.value || bannerDismissing.value) return
  bannerDismissing.value = true
  bannerError.value = ''
  try {
    await api.dismissImportBanner(slug.value)
    if (dashboard.value) {
      dashboard.value = { ...dashboard.value, quickbooks_import: undefined }
    }
  } catch (error) {
    bannerError.value = describe(error)
  } finally {
    bannerDismissing.value = false
  }
}

async function updateOnboarding(action: OnboardingAction): Promise<void> {
  const companySlug = slug.value
  const onboarding = await api.updateOnboarding(companySlug, action)
  if (dashboard.value && slug.value === companySlug) {
    dashboard.value = { ...dashboard.value, onboarding }
  }
}

function percentLabel(value: number | null | undefined): string {
  if (value === null || value === undefined) return ''
  const rounded = Math.abs(value).toFixed(1)
  return `${value >= 0 ? '+' : '−'}${rounded}%`
}

function changeClass(value: number | null | undefined): string {
  if (value === null || value === undefined) return 'text-muted-foreground'
  return value >= 0 ? 'text-emerald-600' : 'text-red-600'
}

const importPath = computed(() => (slug.value ? `/${slug.value}/import-from-quickbooks` : '/companies'))

watch(
  () => route.params.company,
  () => {
    void load()
  },
)

onMounted(load)
</script>

<template>
  <AppShell>
    <p v-if="company" class="text-sm text-muted-foreground">{{ company.name }} · {{ t('dashboardOverview') }}</p>
    <h1 class="mt-1 text-2xl font-semibold">{{ t('dashboard') }}</h1>
    <DashboardTips
      v-if="dashboard?.onboarding"
      :key="slug"
      :onboarding="dashboard.onboarding"
      :update="updateOnboarding"
    />

    <div
      v-if="visibleInsight"
      class="mt-5 rounded-lg border border-indigo-300 bg-indigo-50 p-4"
      data-testid="daily-insight-card"
    >
      <div class="flex items-start gap-3">
        <span aria-hidden="true" class="mt-0.5 text-lg text-indigo-600">✦</span>
        <div class="flex-1">
          <div class="flex flex-wrap items-center gap-2">
            <p class="text-xs font-medium uppercase tracking-wide text-indigo-700">{{ t('insightsDailyLabel') }}</p>
            <span
              v-if="visibleInsight.source === 'ai'"
              class="rounded bg-indigo-600 px-1.5 py-0.5 text-[10px] font-semibold uppercase text-white"
              :title="t('insightsAiBadgeTitle')"
              data-testid="daily-insight-ai-badge"
            >
              {{ t('insightsAiBadge') }}
            </span>
          </div>
          <p class="mt-1 font-medium text-indigo-900" data-testid="daily-insight-headline">{{ visibleInsight.headline }}</p>
          <p class="mt-1 text-sm text-indigo-800/80">{{ visibleInsight.body }}</p>
          <div class="mt-3 flex flex-wrap items-center gap-2">
            <RouterLink
              v-if="visibleInsight.cta"
              :to="visibleInsight.cta.route"
              class="rounded-md bg-primary px-3 py-1.5 text-sm font-medium text-primary-foreground"
              data-testid="daily-insight-cta"
            >
              {{ visibleInsight.cta.label }}
            </RouterLink>
            <RouterLink
              :to="`/${slug}/insights`"
              class="text-sm underline-offset-2 hover:underline"
              data-testid="daily-insight-history"
            >
              {{ t('insightsPast') }}
            </RouterLink>
          </div>
        </div>
        <button
          type="button"
          class="rounded p-1 text-indigo-700 hover:bg-indigo-100"
          :aria-label="t('insightsDismiss')"
          data-testid="daily-insight-dismiss"
          @click="dismissInsight"
        >
          ✕
        </button>
      </div>
    </div>

    <div v-if="dashboard?.quickbooks_import" class="mt-5 rounded-lg border border-amber-300 bg-amber-50 p-4" data-testid="dashboard-import-banner">
      <p class="font-medium text-amber-900">{{ t('dashboardFinishSetup') }}</p>
      <p class="mt-1 text-sm text-amber-800">{{ t('dashboardImportNote') }}</p>
      <div class="mt-3 flex flex-wrap items-center gap-3">
        <RouterLink
          :to="importPath"
          class="rounded-md bg-primary px-3 py-1.5 text-sm font-medium text-primary-foreground"
          data-testid="dashboard-continue-import"
        >
          {{ t('dashboardContinueImport') }}
        </RouterLink>
        <button
          type="button"
          class="text-sm underline-offset-2 hover:underline disabled:opacity-60"
          :disabled="bannerDismissing"
          data-testid="dashboard-dismiss-import"
          @click="dismissBanner"
        >
          {{ t('dashboardDismiss') }}
        </button>
      </div>
      <Notice v-if="bannerError" class="mt-3" kind="error" :message="bannerError" />
    </div>

    <Notice v-if="loadError" class="mt-5" kind="error" :message="loadError" />
    <p v-else-if="loading" class="mt-6 text-sm text-muted-foreground">{{ t('dashboardLoading') }}</p>

    <template v-else-if="dashboard">
      <div class="mt-6 grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <RouterLink
          v-if="dashboard.cash"
          :to="`/${slug}/banking/register`"
          class="block rounded-lg border border-border bg-card p-4 hover:bg-muted"
          data-testid="dashboard-cash"
        >
          <p class="text-sm text-muted-foreground">{{ t('dashboardCash') }}</p>
          <p class="mt-1.5 text-2xl font-medium tabular-nums">{{ formatCents(dashboard.cash.cents) }}</p>
          <p v-if="dashboard.cash.change_pct !== null" class="mt-1 text-xs" :class="changeClass(dashboard.cash.change_pct)">
            {{ percentLabel(dashboard.cash.change_pct) }} {{ t('dashboardVs30Days') }}
          </p>
          <p v-else class="mt-1 text-xs text-muted-foreground">{{ t('dashboardNoPriorData') }}</p>
        </RouterLink>

        <RouterLink
          v-if="dashboard.accounts_receivable"
          :to="`/${slug}/reports/aging?kind=receivable`"
          class="block rounded-lg border border-border bg-card p-4 hover:bg-muted"
          data-testid="dashboard-receivable"
        >
          <p class="text-sm text-muted-foreground">{{ t('dashboardReceivable') }}</p>
          <p class="mt-1.5 text-2xl font-medium tabular-nums">{{ formatCents(dashboard.accounts_receivable.cents) }}</p>
          <p class="mt-1 text-xs text-muted-foreground">
            {{ t('dashboardOpenInvoices', { count: dashboard.accounts_receivable.count ?? 0 }) }}
          </p>
          <p v-if="dashboard.accounts_receivable.overdue_cents > 0" class="mt-1 text-xs text-red-600">
            {{ t('dashboardOverdue', { amount: formatCents(dashboard.accounts_receivable.overdue_cents) }) }}
          </p>
        </RouterLink>

        <RouterLink
          v-if="dashboard.accounts_payable"
          :to="`/${slug}/reports/aging?kind=payable`"
          class="block rounded-lg border border-border bg-card p-4 hover:bg-muted"
          data-testid="dashboard-payable"
        >
          <p class="text-sm text-muted-foreground">{{ t('dashboardPayable') }}</p>
          <p class="mt-1.5 text-2xl font-medium tabular-nums">{{ formatCents(dashboard.accounts_payable.cents) }}</p>
          <p v-if="(dashboard.accounts_payable.due_this_week ?? 0) > 0" class="mt-1 text-xs text-red-600">
            {{ t('dashboardDueThisWeek', { count: dashboard.accounts_payable.due_this_week ?? 0 }) }}
          </p>
          <p v-else class="mt-1 text-xs text-muted-foreground">{{ t('dashboardNoneDue') }}</p>
          <p v-if="dashboard.accounts_payable.overdue_cents > 0" class="mt-1 text-xs text-red-600">
            {{ t('dashboardOverdue', { amount: formatCents(dashboard.accounts_payable.overdue_cents) }) }}
          </p>
        </RouterLink>

        <RouterLink
          v-if="dashboard.profit"
          :to="`/${slug}/reports/financial-statements`"
          class="block rounded-lg border border-border bg-card p-4 hover:bg-muted"
          data-testid="dashboard-profit"
        >
          <p class="text-sm text-muted-foreground">{{ t('dashboardNetIncomeMtd') }}</p>
          <p class="mt-1.5 text-2xl font-medium tabular-nums">{{ formatCents(dashboard.profit.mtd_net_cents) }}</p>
          <p v-if="dashboard.profit.mtd_change_pct !== null" class="mt-1 text-xs" :class="changeClass(dashboard.profit.mtd_change_pct)">
            {{ percentLabel(dashboard.profit.mtd_change_pct) }} {{ t('dashboardVsPriorMonth') }}
          </p>
          <p v-else class="mt-1 text-xs text-muted-foreground">{{ t('dashboardNoPriorData') }}</p>
        </RouterLink>
      </div>

      <section v-if="dashboard.profit" class="mt-5 rounded-lg border border-border bg-card p-5" data-testid="dashboard-profit-summary">
        <div class="flex flex-wrap items-baseline justify-between gap-2">
          <h2 class="font-medium">{{ t('dashboardProfitSummary') }}</h2>
          <p class="text-xs text-muted-foreground">{{ t('dashboardFiscalYearToDate', { start: dashboard.profit.ytd_start }) }}</p>
        </div>
        <dl class="mt-4 grid gap-3 sm:grid-cols-3">
          <div>
            <dt class="text-sm text-muted-foreground">{{ t('dashboardIncome') }}</dt>
            <dd class="mt-1 font-mono text-lg tabular-nums">{{ formatCents(dashboard.profit.ytd_income_cents) }}</dd>
          </div>
          <div>
            <dt class="text-sm text-muted-foreground">{{ t('dashboardExpenses') }}</dt>
            <dd class="mt-1 font-mono text-lg tabular-nums">{{ formatCents(dashboard.profit.ytd_expense_cents) }}</dd>
          </div>
          <div>
            <dt class="text-sm text-muted-foreground">{{ t('dashboardNetIncome') }}</dt>
            <dd class="mt-1 font-mono text-lg tabular-nums">{{ formatCents(dashboard.profit.ytd_net_cents) }}</dd>
          </div>
        </dl>
      </section>

      <div v-if="dashboard.cash?.accounts.length" class="mt-5 rounded-lg border border-border bg-card p-5" data-testid="dashboard-bank-balances">
        <h2 class="font-medium">{{ t('dashboardBankBalances') }}</h2>
        <ul class="mt-3 divide-y divide-border text-sm">
          <li v-for="account in dashboard.cash.accounts" :key="`${account.code}-${account.name}`" class="flex items-center justify-between gap-3 py-2">
            <span>
              <span class="font-mono text-xs text-muted-foreground">{{ account.code }}</span>
              <span class="ml-2">{{ account.name }}</span>
            </span>
            <span class="font-mono tabular-nums">{{ formatCents(account.balance_cents) }}</span>
          </li>
        </ul>
      </div>

      <section class="mt-5 rounded-lg border border-border bg-card p-5" data-testid="dashboard-recent">
        <h2 class="font-medium">{{ t('dashboardRecentActivity') }}</h2>
        <p v-if="!dashboard.recent.length" class="mt-4 text-sm text-muted-foreground">{{ t('dashboardNoTransactions') }}</p>
        <ul v-else class="mt-3 divide-y divide-border text-sm">
          <li v-for="row in dashboard.recent" :key="`${row.kind}-${row.id}`">
            <RouterLink :to="row.url" class="flex items-center gap-3 py-2.5 hover:bg-muted">
              <span class="flex-1 truncate">{{ row.label }}</span>
              <span class="shrink-0 text-muted-foreground">{{ row.date }}</span>
              <span class="w-28 shrink-0 text-right font-mono tabular-nums">
                {{ row.direction === 'out' ? '−' : '' }}{{ formatCents(row.cents) }}
              </span>
            </RouterLink>
          </li>
        </ul>
      </section>

      <section v-if="dashboard.shortcuts.length" class="mt-5" data-testid="dashboard-shortcuts">
        <h2 class="font-medium">{{ t('dashboardShortcuts') }}</h2>
        <div class="mt-3 grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          <RouterLink
            v-for="shortcut in dashboard.shortcuts"
            :key="shortcut.key"
            :to="shortcut.path"
            class="block rounded-lg border border-border bg-card px-4 py-3 text-sm font-medium text-primary hover:bg-muted"
          >
            {{ shortcut.label }}
          </RouterLink>
        </div>
      </section>
    </template>
  </AppShell>
</template>
