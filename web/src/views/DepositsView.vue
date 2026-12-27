<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { formatCents, type AccountingApi } from '@/accounting/api'
import { BankingApiError, bankingApi, type BankingApi, type DepositSummary } from '@/banking/api'
import type { ContactsApi } from '@/contacts/api'
import type { EditLocksApi } from '@/editlock/api'
import type { ReferenceListsApi } from '@/reference/api'
import UiBadge from '@/components/ui/UiBadge.vue'
import UiIcon from '@/components/ui/UiIcon.vue'
import AppShell from '@/components/AppShell.vue'
import DepositRecordDrawer from '@/components/DepositRecordDrawer.vue'
import Notice from '@/components/Notice.vue'
import { formatDate } from '@/format'

const props = defineProps<{
  api?: BankingApi
  accounts?: Pick<AccountingApi, 'listAllAccounts'>
  contacts?: Pick<ContactsApi, 'listContacts'>
  lists?: Pick<ReferenceListsApi, 'get'>
  locks?: EditLocksApi
}>()

const api = props.api ?? bankingApi
const { t } = useI18n()
const route = useRoute()
const router = useRouter()

const slug = computed(() => String(route.params.company ?? ''))
const routeID = computed(() => {
  const parsed = Number.parseInt(String(route.params.id ?? ''), 10)
  return Number.isFinite(parsed) && parsed > 0 ? parsed : undefined
})
const fromID = computed(() => {
  const parsed = Number(route.query.from)
  return Number.isSafeInteger(parsed) && parsed > 0 ? parsed : undefined
})

const isCreate = computed(() => route.name === 'deposits-create')
const isEdit = computed(() => route.name === 'deposits-edit')
const isShow = computed(() => route.name === 'deposits-show')
const drawerOpen = computed(() => isCreate.value || isEdit.value || isShow.value)
const drawerMode = computed<'show' | 'create' | 'edit'>(() => (isCreate.value ? 'create' : isEdit.value ? 'edit' : 'show'))

const deposits = ref<DepositSummary[]>([])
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

function depositQuery(): Record<string, string> {
  return {
    ...(search.value.trim() ? { q: search.value.trim() } : {}),
    ...(listPage.value > 1 ? { page: String(listPage.value) } : {}),
  }
}

async function refreshList(): Promise<void> {
  const generation = ++listGeneration
  errorText.value = ''
  try {
    const page = await api.listDeposits(slug.value, { search: search.value, page: listPage.value, per_page: 25 })
    if (generation !== listGeneration) return
    deposits.value = page.items
    listMeta.value = page.meta ?? null
    loadedSlug = slug.value
  } catch (err) {
    if (generation === listGeneration) errorText.value = describe(err)
  } finally {
    if (generation === listGeneration) loading.value = false
  }
}

function applyDepositSearch(): void {
  listPage.value = 1
  void router.replace({ name: 'deposits', params: { company: slug.value }, query: depositQuery() })
  void refreshList()
}

function changeDepositPage(page: number): void {
  listPage.value = Math.max(1, page)
  void router.replace({ name: 'deposits', params: { company: slug.value }, query: depositQuery() })
  void refreshList()
}

watch(
  () => [slug.value, route.name, route.query.q, route.query.page] as const,
  ([nextSlug, nextName, q, page]) => {
    if (nextName === 'deposits') {
      search.value = typeof q === 'string' ? q : ''
      listPage.value = typeof page === 'string' && Number.isInteger(Number(page)) && Number(page) > 0 ? Number(page) : 1
      loading.value = deposits.value.length === 0 || loadedSlug !== nextSlug
      void refreshList()
    } else {
      loading.value = false
    }
  },
  { immediate: true },
)

function closeDrawer(): void {
  void router.push({ name: 'deposits', params: { company: slug.value }, query: depositQuery() })
}

function handleDrawerNavigate(target: { mode: 'show' | 'create' | 'edit'; id?: number; fromId?: number }): void {
  if (target.mode === 'create') {
    void router.push({
      name: 'deposits-create',
      params: { company: slug.value },
      query: target.fromId ? { from: String(target.fromId) } : undefined,
    })
  } else if (target.mode === 'edit' && target.id) {
    void router.push({ name: 'deposits-edit', params: { company: slug.value, id: target.id } })
  } else if (target.mode === 'show' && target.id) {
    void router.push({ name: 'deposits-show', params: { company: slug.value, id: target.id } })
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
        <h1 class="text-2xl leading-tight font-semibold tracking-tight">{{ t('depositsTitle') }}</h1>
        <p class="text-sm text-muted-foreground">{{ t('depositsIntro') }}</p>
      </div>
      <RouterLink
        :to="{ name: 'deposits-create', params: { company: slug } }"
        class="ui-button ui-button-primary"
        data-testid="new-deposit"
      >
        <UiIcon name="plus" class="size-4" />
        {{ t('depositsNew') }}
      </RouterLink>
    </div>

    <Notice v-if="errorText && !drawerOpen" kind="error" :message="errorText" class="mt-4" />
    <p v-if="loading && !deposits.length" class="mt-5 text-sm text-muted-foreground" role="status">{{ t('depositsLoading') }}</p>

    <section v-else class="mt-5">
      <form class="mt-4 flex flex-col gap-3 sm:flex-row" @submit.prevent="applyDepositSearch">
        <input v-model="search" type="search" :placeholder="t('depositsSearch')" class="ui-field px-3 py-2 text-sm sm:max-w-md" data-testid="deposit-search">
        <button type="submit" class="ui-button ui-button-outline">Search</button>
      </form>

      <p v-if="deposits.length === 0" class="mt-6 text-sm text-muted-foreground">{{ t('depositsEmpty') }}</p>
      <div v-if="deposits.length" class="mt-4 space-y-3 lg:hidden">
        <RouterLink
          v-for="deposit in deposits"
          :key="deposit.id"
          :to="{ name: 'deposits-show', params: { company: slug, id: deposit.id } }"
          class="ui-card block p-4 hover:bg-muted"
        >
          <div class="flex items-start justify-between gap-3">
            <span class="min-w-0 truncate font-mono font-semibold" :title="deposit.deposit_no">{{ deposit.deposit_no }}</span>
            <UiBadge :tone="statusTone(deposit.status)">{{ statusLabel(deposit.status) }}</UiBadge>
          </div>
          <p class="mt-1 text-sm wrap-anywhere">{{ deposit.memo }}</p>
          <p class="mt-1 text-sm text-muted-foreground wrap-anywhere">{{ deposit.bank_account_name }}</p>
          <div class="mt-3 flex flex-wrap items-end justify-between gap-2">
            <span class="text-xs text-muted-foreground">{{ formatDate(deposit.deposit_date) }}</span>
            <span class="font-mono font-semibold tabular-nums">{{ formatCents(deposit.amount_cents) }}</span>
          </div>
        </RouterLink>
      </div>
      <div v-if="deposits.length" class="ui-card mt-4 hidden min-w-0 overflow-x-auto lg:block">
        <table class="ui-table" data-testid="deposit-table">
          <thead class="bg-muted"><tr>
            <th class="px-4 py-2 text-left">{{ t('depositsColDate') }}</th>
            <th class="px-4 py-2 text-left">{{ t('depositsColNumber') }}</th>
            <th class="px-4 py-2 text-left">{{ t('depositsColBank') }}</th>
            <th class="px-4 py-2 text-left">{{ t('depositsColMemo') }}</th>
            <th class="px-4 py-2 text-right">{{ t('depositsColAmount') }}</th>
            <th class="px-4 py-2 text-left">{{ t('depositsColStatus') }}</th>
          </tr></thead>
          <tbody class="divide-y divide-border">
            <tr
              v-for="deposit in deposits"
              :key="deposit.id"
              :class="{ 'bg-muted/60': drawerOpen && routeID === deposit.id }"
              :data-testid="`deposit-row-${deposit.id}`"
            >
              <td class="px-4 py-2 whitespace-nowrap">{{ formatDate(deposit.deposit_date) }}</td>
              <td class="px-4 py-2 font-mono wrap-break-word">
                <RouterLink :to="{ name: 'deposits-show', params: { company: slug, id: deposit.id } }" class="text-primary hover:underline inline-block max-w-40 truncate align-bottom" :title="deposit.deposit_no">{{ deposit.deposit_no }}</RouterLink>
              </td>
              <td class="px-4 py-2 text-muted-foreground wrap-break-word">{{ deposit.bank_account_name }}</td>
              <td class="px-4 py-2 wrap-break-word">{{ deposit.memo || '—' }}</td>
              <td class="px-4 py-2 text-right font-mono whitespace-nowrap tabular-nums">{{ formatCents(deposit.amount_cents) }}</td>
              <td class="px-4 py-2 wrap-break-word">
                <UiBadge :tone="statusTone(deposit.status)" :data-testid="`deposit-status-${deposit.id}`">{{ statusLabel(deposit.status) }}</UiBadge>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <div v-if="listMeta && listMeta.total_pages > 1" class="mt-4 flex items-center justify-between gap-3 text-sm" data-testid="deposit-pagination">
        <button type="button" class="ui-button ui-button-outline" :disabled="listMeta.page <= 1" data-testid="deposit-previous" @click="changeDepositPage(listMeta.page - 1)">{{ t('depositsPrevious') }}</button>
        <span class="text-muted-foreground">{{ t('depositsPageOf', { page: listMeta.page, pages: listMeta.total_pages }) }}</span>
        <button type="button" class="ui-button ui-button-outline" :disabled="listMeta.page >= listMeta.total_pages" data-testid="deposit-next" @click="changeDepositPage(listMeta.page + 1)">{{ t('depositsNext') }}</button>
      </div>
    </section>

    <DepositRecordDrawer
      :open="drawerOpen"
      :slug="slug"
      :mode="drawerMode"
      :deposit-id="routeID"
      :from-id="fromID"
      route-links
      :api="props.api"
      :accounts="props.accounts"
      :contacts="props.contacts"
      :lists="props.lists"
      :locks="props.locks"
      @close="closeDrawer"
      @navigate="handleDrawerNavigate"
      @saved="refreshList"
      @updated="refreshList"
      @deleted="refreshList"
    />
  </AppShell>
</template>
