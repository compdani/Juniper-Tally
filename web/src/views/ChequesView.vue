<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { formatCents, type AccountingApi } from '@/accounting/api'
import { BankingApiError, bankingApi, type BankingApi, type ChequeSummary } from '@/banking/api'
import type { ContactsApi } from '@/contacts/api'
import type { EditLocksApi } from '@/editlock/api'
import type { ReferenceListsApi } from '@/reference/api'
import UiBadge from '@/components/ui/UiBadge.vue'
import UiIcon from '@/components/ui/UiIcon.vue'
import AppShell from '@/components/AppShell.vue'
import ChequeRecordDrawer from '@/components/ChequeRecordDrawer.vue'
import { useCompanyFeatures } from '@/companies/features'
import Notice from '@/components/Notice.vue'
import { formatDate } from '@/format'

const props = defineProps<{
  api?: BankingApi
  accounts?: Pick<AccountingApi, 'listAllAccounts'>
  contacts?: Pick<ContactsApi, 'listContacts'>
  taxCodesApi?: Pick<ReferenceListsApi, 'get'>
  locks?: EditLocksApi
}>()

const api = props.api ?? bankingApi
const { t } = useI18n()
const route = useRoute()
const router = useRouter()

const slug = computed(() => String(route.params.company ?? ''))
const companyFeatures = useCompanyFeatures(slug)
void companyFeatures.load()

const routeID = computed(() => {
  const parsed = Number.parseInt(String(route.params.id ?? ''), 10)
  return Number.isFinite(parsed) && parsed > 0 ? parsed : undefined
})
const fromID = computed(() => {
  const parsed = Number(route.query.from)
  return Number.isSafeInteger(parsed) && parsed > 0 ? parsed : undefined
})

const isCreate = computed(() => route.name === 'cheques-create')
const isEdit = computed(() => route.name === 'cheques-edit')
const isShow = computed(() => route.name === 'cheques-show')
const drawerOpen = computed(() => isCreate.value || isEdit.value || isShow.value)
const drawerMode = computed<'show' | 'create' | 'edit'>(() => (isCreate.value ? 'create' : isEdit.value ? 'edit' : 'show'))

const cheques = ref<ChequeSummary[]>([])
const loading = ref(true)
const errorText = ref('')
const search = ref(typeof route.query.q === 'string' ? route.query.q : '')
const listPage = ref(
  typeof route.query.page === 'string' && Number.isInteger(Number(route.query.page)) && Number(route.query.page) > 0
    ? Number(route.query.page)
    : 1,
)
const listMeta = ref<{ page: number; per_page: number; total: number; total_pages: number } | null>(null)
let loadedSlug = ''
let listGeneration = 0

function describe(err: unknown): string {
  if (err instanceof BankingApiError) {
    if (err.status === 0) return t('documentNetworkError')
    return err.message || t('documentUnexpectedError')
  }
  if (err instanceof Error && err.message) return err.message
  return t('documentUnexpectedError')
}

function statusLabel(status: string): string {
  switch (status) {
    case 'draft': return t('documentStatusDraft')
    case 'posted': return t('documentStatusPosted')
    case 'voided': return t('documentStatusVoided')
    default: return status
  }
}

function statusTone(status: string): 'neutral' | 'positive' | 'warning' {
  if (status === 'draft') return 'warning'
  return status === 'posted' ? 'positive' : 'neutral'
}

function listQuery(): Record<string, string> {
  return {
    ...(search.value.trim() ? { q: search.value.trim() } : {}),
    ...(listPage.value > 1 ? { page: String(listPage.value) } : {}),
  }
}

async function refreshList(): Promise<void> {
  const generation = ++listGeneration
  errorText.value = ''
  try {
    const page = await api.listCheques(slug.value, { search: search.value, page: listPage.value, per_page: 25 })
    if (generation !== listGeneration) return
    cheques.value = page.items
    listMeta.value = page.meta ?? null
    loadedSlug = slug.value
  } catch (err) {
    if (generation === listGeneration) errorText.value = describe(err)
  } finally {
    if (generation === listGeneration) loading.value = false
  }
}

function applyChequeSearch(): void {
  listPage.value = 1
  void router.replace({ name: 'cheques', params: { company: slug.value }, query: listQuery() })
  void refreshList()
}

function changeChequePage(page: number): void {
  listPage.value = Math.max(1, page)
  void router.replace({ name: 'cheques', params: { company: slug.value }, query: listQuery() })
  void refreshList()
}

watch(
  () => [slug.value, route.name, route.query.q, route.query.page] as const,
  ([nextSlug, nextName, q, page]) => {
    if (nextName === 'cheques') {
      search.value = typeof q === 'string' ? q : ''
      listPage.value = typeof page === 'string' && Number.isInteger(Number(page)) && Number(page) > 0 ? Number(page) : 1
      loading.value = cheques.value.length === 0 || loadedSlug !== nextSlug
      void refreshList()
    } else {
      loading.value = false
    }
  },
  { immediate: true },
)

function closeDrawer(): void {
  void router.push({ name: 'cheques', params: { company: slug.value }, query: listQuery() })
}

function handleDrawerNavigate(target: { mode: 'show' | 'create' | 'edit'; id?: number; fromId?: number }): void {
  if (target.mode === 'create') {
    void router.push({
      name: 'cheques-create',
      params: { company: slug.value },
      query: target.fromId ? { from: String(target.fromId) } : undefined,
    })
  } else if (target.mode === 'edit' && target.id) {
    void router.push({ name: 'cheques-edit', params: { company: slug.value, id: target.id } })
  } else if (target.mode === 'show' && target.id) {
    void router.push({ name: 'cheques-show', params: { company: slug.value, id: target.id } })
  }
}
</script>

<template>
  <AppShell>
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <RouterLink :to="{ name: 'banking', params: { company: slug } }" class="mb-2 inline-flex items-center gap-1 text-sm text-muted-foreground hover:underline">
          <UiIcon name="chevron-left" /> {{ t('bankingLink') }}
        </RouterLink>
        <h1 class="text-2xl leading-tight font-semibold tracking-tight">{{ t('chequesTitle') }}</h1>
        <p class="text-sm text-muted-foreground">{{ t('chequesIntro') }}</p>
      </div>
      <RouterLink
        :to="{ name: 'cheques-create', params: { company: slug } }"
        class="ui-button ui-button-primary"
        data-testid="new-cheque"
      >
        <UiIcon name="plus" class="size-4" />
        {{ t('chequesNew') }}
      </RouterLink>
    </div>

    <Notice v-if="errorText && !drawerOpen" kind="error" :message="errorText" class="mt-4" />
    <p v-if="loading && !cheques.length" class="mt-5 text-sm text-muted-foreground" role="status">{{ t('chequesLoading') }}</p>

    <section v-else class="mt-5">
      <form class="mt-4 flex flex-col gap-3 sm:flex-row" @submit.prevent="applyChequeSearch">
        <input v-model="search" type="search" :placeholder="t('chequesSearch')" class="ui-field px-3 py-2 text-sm sm:max-w-md" data-testid="cheque-search">
        <button type="submit" class="ui-button ui-button-outline">Search</button>
      </form>

      <p v-if="cheques.length === 0" class="mt-6 text-sm text-muted-foreground">{{ t('chequesEmpty') }}</p>
      <div v-if="cheques.length" class="mt-4 space-y-3 lg:hidden">
        <RouterLink
          v-for="cheque in cheques"
          :key="`${cheque.type ?? 'expense'}-${cheque.id}`"
          :to="cheque.type === 'payroll'
            ? { name: 'pay-runs-show', params: { company: slug, id: String(cheque.pay_run_id ?? 0) } }
            : { name: 'cheques-show', params: { company: slug, id: cheque.id } }"
          class="ui-card block p-4 hover:bg-muted"
        >
          <div class="flex items-start justify-between gap-3">
            <span class="min-w-0 truncate font-mono font-semibold" :title="cheque.cheque_no">{{ cheque.cheque_no }}</span>
            <UiBadge :tone="statusTone(cheque.status)">{{ statusLabel(cheque.status) }}</UiBadge>
          </div>
          <p class="mt-1 text-sm wrap-anywhere">{{ cheque.payee_name }}</p>
          <p class="mt-1 text-sm text-muted-foreground wrap-anywhere">{{ cheque.bank_account_name }}</p>
          <div class="mt-3 flex flex-wrap items-end justify-between gap-2">
            <span class="text-xs text-muted-foreground">{{ formatDate(cheque.cheque_date) }}</span>
            <span class="font-mono font-semibold tabular-nums">{{ formatCents(cheque.amount_cents) }}</span>
          </div>
        </RouterLink>
      </div>
      <div v-if="cheques.length" class="ui-card mt-4 hidden min-w-0 overflow-x-auto lg:block">
        <table class="ui-table" data-testid="cheque-table">
          <thead class="bg-muted">
            <tr>
              <th class="px-4 py-2 text-left">{{ t('chequesColDate') }}</th>
              <th class="px-4 py-2 text-left">{{ t('chequesColNumber') }}</th>
              <th class="px-4 py-2 text-left">{{ t('chequesColPayee') }}</th>
              <th v-if="companyFeatures.enabled('features_payroll')" class="px-4 py-2 text-left">{{ t('chequesColPayRun') }}</th>
              <th class="px-4 py-2 text-left">{{ t('chequesColBank') }}</th>
              <th class="px-4 py-2 text-right">{{ t('chequesColAmount') }}</th>
              <th class="px-4 py-2 text-left">{{ t('chequesColStatus') }}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-border">
            <tr
              v-for="cheque in cheques"
              :key="`${cheque.type ?? 'expense'}-${cheque.id}`"
              :class="{ 'bg-muted/60': drawerOpen && cheque.type !== 'payroll' && routeID === cheque.id }"
              :data-testid="cheque.type === 'payroll' ? `payroll-cheque-row-${cheque.id}` : `cheque-row-${cheque.id}`"
            >
              <td class="px-4 py-2 whitespace-nowrap">{{ formatDate(cheque.cheque_date) }}</td>
              <td class="px-4 py-2 font-mono wrap-break-word">
                <div class="inline-flex items-center gap-1.5">
                  <RouterLink
                    v-if="cheque.type === 'payroll'"
                    :to="{ name: 'pay-runs-show', params: { company: slug, id: String(cheque.pay_run_id ?? 0) } }"
                    class="text-primary hover:underline inline-block max-w-40 truncate align-bottom"
                    :title="cheque.cheque_no"
                  >{{ cheque.cheque_no }}</RouterLink>
                  <RouterLink
                    v-else
                    :to="{ name: 'cheques-show', params: { company: slug, id: cheque.id } }"
                    class="text-primary hover:underline inline-block max-w-40 truncate align-bottom"
                    :title="cheque.cheque_no"
                  >{{ cheque.cheque_no }}</RouterLink>
                  <RouterLink
                    v-if="cheque.type !== 'payroll'"
                    :to="{ name: 'cheques-create', params: { company: slug }, query: { from: cheque.id } }"
                    class="inline-flex size-7 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-muted hover:text-primary"
                    :title="`Duplicate ${cheque.cheque_no}`"
                    :aria-label="`Duplicate check ${cheque.cheque_no}`"
                    :data-testid="`duplicate-cheque-${cheque.id}`"
                  >
                    <UiIcon name="document-duplicate" />
                  </RouterLink>
                  <span v-if="cheque.type === 'payroll'" class="rounded-full bg-muted px-2 py-0.5 text-xs">{{ t('chequesPayrollBadge') }}</span>
                </div>
              </td>
              <td class="px-4 py-2 wrap-break-word">{{ cheque.payee_name }}</td>
              <td v-if="companyFeatures.enabled('features_payroll')" class="px-4 py-2 text-muted-foreground wrap-break-word">
                <RouterLink v-if="cheque.pay_run_id" :to="{ name: 'pay-runs-show', params: { company: slug, id: String(cheque.pay_run_id) } }" class="text-primary hover:underline whitespace-nowrap">{{ cheque.pay_run_no }}</RouterLink>
              </td>
              <td class="px-4 py-2 text-muted-foreground wrap-break-word">{{ cheque.bank_account_name }}</td>
              <td class="px-4 py-2 text-right font-mono whitespace-nowrap tabular-nums">{{ formatCents(cheque.amount_cents) }}</td>
              <td class="px-4 py-2 wrap-break-word">
                <UiBadge :tone="statusTone(cheque.status)" :data-testid="`cheque-status-${cheque.id}`">{{ statusLabel(cheque.status) }}</UiBadge>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <div v-if="listMeta && listMeta.total_pages > 1" class="mt-4 flex items-center justify-between gap-3 text-sm" data-testid="cheque-pagination">
        <button type="button" class="ui-button ui-button-outline" :disabled="listMeta.page <= 1" data-testid="cheque-previous" @click="changeChequePage(listMeta.page - 1)">{{ t('chequesPrevious') }}</button>
        <span class="text-muted-foreground">{{ t('chequesPageOf', { page: listMeta.page, pages: listMeta.total_pages }) }}</span>
        <button type="button" class="ui-button ui-button-outline" :disabled="listMeta.page >= listMeta.total_pages" data-testid="cheque-next" @click="changeChequePage(listMeta.page + 1)">{{ t('chequesNext') }}</button>
      </div>
    </section>

    <ChequeRecordDrawer
      :open="drawerOpen"
      :slug="slug"
      :mode="drawerMode"
      :cheque-id="routeID"
      :from-id="fromID"
      route-links
      :api="props.api"
      :accounts="props.accounts"
      :contacts="props.contacts"
      :tax-codes-api="props.taxCodesApi"
      :locks="props.locks"
      @close="closeDrawer"
      @navigate="handleDrawerNavigate"
      @saved="refreshList"
      @updated="refreshList"
      @deleted="refreshList"
    />
  </AppShell>
</template>
