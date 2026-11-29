<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { accountingApi, formatCents, type AccountSummary } from '@/accounting/api'
import { companyBySlug } from '@/auth/me'
import { cachedMe } from '@/auth/session'
import {
  bankRulesApi,
  isBankRuleCategory,
  type BankRuleAccountOption,
  type BankRuleContactOption,
  type BankRulesApi,
} from '@/banking/bankRulesApi'
import {
  bankingReviewApi,
  type BankingReviewApi,
  type BankStatementReviewLine,
  type BankStatementTransferPair,
} from '@/banking/reviewApi'
import { bankStatementImportApi, type BankStatementImportApi } from '@/banking/statementImportApi'
import AppShell from '@/components/AppShell.vue'
import Notice from '@/components/Notice.vue'

const props = defineProps<{
  api?: BankingReviewApi
  rules?: Pick<BankRulesApi, 'listOptions' | 'createFromStatementLine'>
  statement?: Pick<BankStatementImportApi, 'recordLine'>
  accounts?: Pick<typeof accountingApi, 'listAllAccounts'>
}>()

const api = props.api ?? bankingReviewApi
const rules = props.rules ?? bankRulesApi
const statement = props.statement ?? bankStatementImportApi
const ledger = props.accounts ?? accountingApi
const { t } = useI18n()
const route = useRoute()

const slug = computed(() => (typeof route.params.company === 'string' ? route.params.company : ''))
const me = computed(() => cachedMe('staff'))
const company = computed(() => (me.value ? companyBySlug(me.value, slug.value) : undefined))

const lines = ref<BankStatementReviewLine[]>([])
const pairs = ref<BankStatementTransferPair[]>([])
const accounts = ref<AccountSummary[]>([])
const categories = ref<BankRuleAccountOption[]>([])
const contacts = ref<BankRuleContactOption[]>([])
const accountFilter = ref<number | null>(null)
const showExcluded = ref(false)
const loading = ref(true)
const busy = ref(false)
const loadError = ref('')
const errorText = ref('')
const statusText = ref('')
const drafts = ref<Record<number, { account: number | null; contact: number | null }>>({})

const bankAccounts = computed(() =>
  accounts.value.filter((account) => account.active && (account.subtype === 'bank' || account.subtype === 'credit_card')),
)

const usableCategories = computed(() =>
  categories.value
    .filter((account) => isBankRuleCategory(account))
    .sort((left, right) => left.code.localeCompare(right.code, undefined, { numeric: true })),
)

function describe(err: unknown): string {
  if (err instanceof Error && err.message) return err.message
  return t('reviewEmpty')
}

async function perform(fn: () => Promise<void>): Promise<void> {
  if (busy.value) return
  busy.value = true
  errorText.value = ''
  statusText.value = ''
  try {
    await fn()
  } catch (err) {
    errorText.value = describe(err)
  } finally {
    busy.value = false
  }
}

function draft(line: BankStatementReviewLine) {
  if (!drafts.value[line.id]) {
    drafts.value = {
      ...drafts.value,
      [line.id]: {
        account: line.suggested_account_id ?? null,
        contact: line.suggested_contact_id ?? null,
      },
    }
  }
  return drafts.value[line.id]
}

async function load(): Promise<void> {
  loading.value = true
  loadError.value = ''
  try {
    const [reviewLines, transferPairs, accountList, options] = await Promise.all([
      api.list(slug.value, {
        ...(accountFilter.value ? { accountId: accountFilter.value } : {}),
        showExcluded: showExcluded.value,
      }),
      showExcluded.value ? Promise.resolve([]) : api.transferPairs(slug.value),
      ledger.listAllAccounts(slug.value),
      rules.listOptions(slug.value),
    ])
    lines.value = reviewLines
    pairs.value = transferPairs
    accounts.value = accountList
    categories.value = options.accounts
    contacts.value = options.contacts
  } catch (err) {
    loadError.value = describe(err)
  } finally {
    loading.value = false
  }
}

async function add(line: BankStatementReviewLine): Promise<void> {
  const selected = draft(line)
  if (!selected.account) {
    errorText.value = t('reviewNoCategory')
    return
  }
  await perform(async () => {
    await statement.recordLine(slug.value, line.id, {
      account_id: selected.account as number,
      ...(selected.contact ? { contact_id: selected.contact } : {}),
    })
    statusText.value = t('reviewRecorded')
    await load()
  })
}

async function setExcluded(line: BankStatementReviewLine, excluded: boolean): Promise<void> {
  await perform(async () => {
    await api.setExcluded(slug.value, line.id, excluded)
    statusText.value = excluded ? t('reviewExcluded') : t('reviewIncluded')
    await load()
  })
}

async function recordTransfer(pair: BankStatementTransferPair): Promise<void> {
  await perform(async () => {
    await api.recordTransfer(slug.value, pair.out_id, pair.in_id)
    statusText.value = t('reviewTransferRecorded')
    await load()
  })
}

async function createRule(line: BankStatementReviewLine): Promise<void> {
  const selected = draft(line)
  if (!selected.account) {
    errorText.value = t('reviewNoCategory')
    return
  }
  await perform(async () => {
    await rules.createFromStatementLine(slug.value, {
      statement_line_id: line.id,
      action_account_id: selected.account as number,
      action_contact_id: selected.contact ?? 0,
    })
    await load()
  })
}

function statusLabel(status: string): string {
  return status
}

onMounted(load)
</script>

<template>
  <AppShell>
    <p v-if="company" class="text-sm text-muted-foreground">{{ company.name }}</p>
    <h1 class="mt-1 text-2xl font-semibold">{{ t('reviewTitle') }}</h1>
    <p class="mt-2 max-w-2xl text-sm text-muted-foreground">{{ t('reviewIntro') }}</p>

    <div class="mt-4 space-y-3">
      <Notice v-if="loadError" kind="error" :message="loadError" />
      <Notice v-if="errorText" kind="error" :message="errorText" />
      <Notice v-if="statusText" kind="status" :message="statusText" />
    </div>

    <div class="mt-4 flex flex-wrap items-end gap-3">
      <label class="text-sm font-medium">
        {{ t('reviewAccount') }}
        <select v-model.number="accountFilter" data-testid="review-account" class="mt-1 rounded-md border border-border bg-card px-3 py-2" @change="load">
          <option :value="null">{{ t('reviewAllAccounts') }}</option>
          <option v-for="account in bankAccounts" :key="account.id" :value="account.id">{{ account.code }} — {{ account.name }}</option>
        </select>
      </label>
      <label class="flex items-center gap-2 text-sm font-medium">
        <input v-model="showExcluded" type="checkbox" data-testid="review-show-excluded" @change="load" />
        {{ t('reviewShowExcluded') }}
      </label>
    </div>

    <section v-if="pairs.length && !showExcluded" class="mt-6 rounded-lg border border-border p-4" data-testid="review-transfer-pairs">
      <h2 class="text-lg font-semibold">{{ t('reviewTransferPairs') }}</h2>
      <table class="mt-3 w-full text-left text-sm">
        <thead class="bg-muted">
          <tr>
            <th class="px-3 py-2">{{ t('reviewAccount') }}</th>
            <th class="px-3 py-2">{{ t('reviewDate') }}</th>
            <th class="px-3 py-2 text-right">{{ t('reviewAmount') }}</th>
            <th></th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="pair in pairs" :key="`${pair.out_id}-${pair.in_id}`" class="border-t border-border">
            <td class="px-3 py-2">{{ pair.out_account_name }} → {{ pair.in_account_name }}</td>
            <td class="px-3 py-2">{{ pair.txn_date }}</td>
            <td class="px-3 py-2 text-right font-mono">{{ formatCents(pair.amount_cents) }}</td>
            <td class="px-3 py-2 text-right">
              <button type="button" class="text-sm underline" :data-testid="`record-transfer-${pair.out_id}`" @click="recordTransfer(pair)">
                {{ t('reviewRecordTransfer') }}
              </button>
            </td>
          </tr>
        </tbody>
      </table>
    </section>

    <p v-if="loading" class="mt-6 text-sm text-muted-foreground">{{ t('billPaymentsLoading') }}</p>
    <div v-else class="mt-6 overflow-x-auto rounded-lg border border-border" data-testid="review-table">
      <table class="w-full text-left text-sm">
        <thead class="bg-muted">
          <tr>
            <th class="px-3 py-2">{{ t('reviewDate') }}</th>
            <th class="px-3 py-2">{{ t('reviewAccount') }}</th>
            <th class="px-3 py-2">{{ t('reviewDescription') }}</th>
            <th class="px-3 py-2 text-right">{{ t('reviewAmount') }}</th>
            <th class="px-3 py-2">{{ t('reviewCategory') }}</th>
            <th class="px-3 py-2">{{ t('reviewContact') }}</th>
            <th class="px-3 py-2">{{ t('reviewStatus') }}</th>
            <th></th>
          </tr>
        </thead>
        <tbody>
          <tr v-if="!lines.length">
            <td colspan="8" class="px-3 py-6 text-center text-muted-foreground">{{ t('reviewEmpty') }}</td>
          </tr>
          <tr v-for="line in lines" :key="line.id" class="border-t border-border" :data-testid="`review-line-${line.id}`">
            <td class="px-3 py-2 whitespace-nowrap">{{ line.txn_date }}</td>
            <td class="px-3 py-2">{{ line.account_code }} — {{ line.account_name }}</td>
            <td class="px-3 py-2">{{ line.description }}</td>
            <td class="px-3 py-2 text-right font-mono">{{ formatCents(line.amount_cents) }}</td>
            <td class="px-3 py-2">
              <select v-model.number="draft(line).account" class="w-52 rounded-md border border-border bg-card px-2 py-1" :data-testid="`review-category-${line.id}`">
                <option :value="null">{{ t('reviewCategory') }}</option>
                <option v-for="category in usableCategories" :key="category.id" :value="category.id">{{ category.code }} — {{ category.name }}</option>
              </select>
            </td>
            <td class="px-3 py-2">
              <select v-model.number="draft(line).contact" class="w-44 rounded-md border border-border bg-card px-2 py-1">
                <option :value="null">—</option>
                <option v-for="contact in contacts" :key="contact.id" :value="contact.id">{{ contact.display_name }}</option>
              </select>
            </td>
            <td class="px-3 py-2">{{ statusLabel(line.match_status) }}</td>
            <td class="px-3 py-2 text-right">
              <button v-if="line.match_status !== 'ignored'" type="button" class="text-sm underline" :data-testid="`add-line-${line.id}`" @click="add(line)">
                {{ t('reviewAdd') }}
              </button>
              <button type="button" class="ml-2 text-sm underline" :data-testid="`rule-line-${line.id}`" @click="createRule(line)">
                {{ t('reviewRule') }}
              </button>
              <button v-if="line.match_status !== 'ignored'" type="button" class="ml-2 text-sm underline" @click="setExcluded(line, true)">
                {{ t('reviewExclude') }}
              </button>
              <button v-else type="button" class="ml-2 text-sm underline" @click="setExcluded(line, false)">
                {{ t('reviewInclude') }}
              </button>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </AppShell>
</template>
