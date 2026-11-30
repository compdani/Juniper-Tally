<script setup lang="ts">
import type { FormAccountOption } from '@/reference/api'
import { computed, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { type AccountingApi } from '@/accounting/api'
import AppShell from '@/components/AppShell.vue'
import Notice from '@/components/Notice.vue'
import {
  reportSectionsApi,
  sectionsMessage,
  type ReportSectionsApi,
  type StatementKind,
  type StatementSection,
} from '@/reports/sections'

const props = defineProps<{
  statement: StatementKind
  api?: ReportSectionsApi
  accountsApi?: Pick<AccountingApi, 'listAllAccounts'>
}>()
const api = props.api ?? reportSectionsApi
const route = useRoute()
const company = computed(() => String(route.params.company ?? ''))

const sections = ref<StatementSection[]>([])
type ReportAccountOption = Omit<FormAccountOption, 'active'>
const accounts = ref<ReportAccountOption[]>([])
const loading = ref(true)
const optionsLoaded = ref(false)
const busy = ref(false)
const error = ref('')
const status = ref('')
const newNames = ref<Record<string, string>>({})
const renamingIndex = ref<number | null>(null)
const renameValue = ref('')

const statementLabel = computed(() => {
  switch (props.statement) {
    case 'income-statement': return 'Income Statement sections'
    case 'balance-sheet': return 'Balance Sheet sections'
    default: return 'Cash Flow sections'
  }
})

const anchorLabels: Record<string, string> = {
  income: 'Income',
  cogs: 'Cost of Goods Sold',
  expense: 'Expenses',
  operating: 'Operating Activities',
  investing: 'Investing Activities',
  financing: 'Financing Activities',
  bank: 'Bank',
  accounts_receivable: 'Accounts Receivable',
  undeposited_funds: 'Undeposited Funds',
  inventory: 'Inventory',
  current_asset: 'Current Assets',
  fixed_asset: 'Fixed Assets',
  other_asset: 'Other Assets',
  accounts_payable: 'Accounts Payable',
  credit_card: 'Credit Cards',
  tax_payable: 'Tax Payable',
  current_liability: 'Current Liabilities',
  long_term_liability: 'Long Term Liabilities',
  other_liability: 'Other Liabilities',
  equity: 'Equity',
  retained_earnings: 'Retained Earnings',
  unrestricted_net_assets: 'Unrestricted Net Assets',
  restricted_net_assets: 'Restricted Net Assets',
  endowment_net_assets: 'Endowment Net Assets',
}

const anchorOrder: Record<StatementKind, string[]> = {
  'income-statement': ['income', 'cogs', 'expense'],
  'balance-sheet': [
    'bank', 'accounts_receivable', 'undeposited_funds', 'inventory', 'current_asset', 'fixed_asset', 'other_asset',
    'accounts_payable', 'credit_card', 'tax_payable', 'current_liability', 'long_term_liability', 'other_liability',
    'equity', 'retained_earnings', 'unrestricted_net_assets', 'restricted_net_assets', 'endowment_net_assets',
  ],
  'cash-flow': ['operating', 'investing', 'financing'],
}

function defaultActivity(account: ReportAccountOption): string {
  if (account.subtype === 'bank' || account.type === 'income' || account.type === 'expense') return ''
  if (account.subtype === 'fixed_asset' || account.subtype === 'other_asset') return 'investing'
  if ([
    'long_term_liability', 'other_liability', 'equity', 'retained_earnings',
    'unrestricted_net_assets', 'restricted_net_assets', 'endowment_net_assets',
  ].includes(account.subtype)) return 'financing'
  if (account.type === 'asset' || account.type === 'liability') return 'operating'
  if (account.type === 'equity') return 'financing'
  return ''
}

function anchorFor(account: ReportAccountOption): string {
  if (props.statement === 'income-statement') {
    if (account.type === 'income') return 'income'
    if (account.subtype === 'cost_of_goods_sold') return 'cogs'
    if (account.type === 'expense') return 'expense'
    return ''
  }
  if (props.statement === 'balance-sheet') {
    return ['asset', 'liability', 'equity'].includes(account.type) ? account.subtype : ''
  }
  return account.cash_flow_activity || defaultActivity(account)
}

const statementAccounts = computed(() =>
  accounts.value
    .filter((account) => anchorFor(account) !== '')
    .slice()
    .sort((left, right) => left.code.localeCompare(right.code)),
)

const anchors = computed(() => {
  const present = new Set(statementAccounts.value.map(anchorFor))
  const ordered = anchorOrder[props.statement].filter((anchor) => present.has(anchor))
  const extra = [...present].filter((anchor) => !ordered.includes(anchor)).sort()
  return [...ordered, ...extra]
})

function sectionsFor(anchor: string): StatementSection[] {
  return sections.value.filter((section) => section.group_key === anchor)
}

function accountsFor(anchor: string): ReportAccountOption[] {
  return statementAccounts.value.filter((account) => anchorFor(account) === anchor)
}

function assignedIds(): Set<number> {
  const ids = new Set<number>()
  for (const section of sections.value) {
    for (const id of section.accounts) ids.add(id)
  }
  return ids
}

function unassignedFor(anchor: string): ReportAccountOption[] {
  const assigned = assignedIds()
  return accountsFor(anchor).filter((account) => !assigned.has(account.id))
}

function accountOfSection(section: StatementSection): ReportAccountOption[] {
  return section.accounts
    .map((id) => accounts.value.find((account) => account.id === id))
    .filter((account): account is ReportAccountOption => Boolean(account))
}

function createSection(anchor: string): void {
  const name = (newNames.value[anchor] ?? '').trim()
  if (!name) {
    error.value = 'Enter a section name.'
    return
  }
  if (sectionsFor(anchor).some((section) => section.name === name)) {
    error.value = 'This group already has a section with that name.'
    return
  }
  sections.value.push({ name, group_key: anchor, accounts: [] })
  newNames.value[anchor] = ''
  error.value = ''
  status.value = 'Section added. Save to keep it.'
}

function removeSection(index: number): void {
  sections.value.splice(index, 1)
  renamingIndex.value = null
  status.value = 'Section removed; its accounts are unassigned until you save.'
}

// Mirrors ManagesReportSections::openEditSection/saveSection: the name is
// required, at most 255 characters, and the group is fixed once created.
function startRename(section: StatementSection): void {
  renamingIndex.value = sections.value.indexOf(section)
  renameValue.value = section.name
  error.value = ''
}

function cancelRename(): void {
  renamingIndex.value = null
  renameValue.value = ''
}

function commitRename(section: StatementSection): void {
  const name = renameValue.value.trim()
  if (!name) {
    error.value = 'Enter a section name.'
    return
  }
  if (name.length > 255) {
    error.value = 'Section names must be 255 characters or fewer.'
    return
  }
  const duplicate = sectionsFor(section.group_key).some(
    (candidate) => candidate !== section && candidate.name === name,
  )
  if (duplicate) {
    error.value = 'This group already has a section with that name.'
    return
  }
  section.name = name
  renamingIndex.value = null
  renameValue.value = ''
  error.value = ''
  status.value = 'Section renamed. Save to keep it.'
}

// Mirrors ManagesReportSections::moveSectionUp/moveSectionDown: swap with the
// neighbouring section inside the same anchor group.
function moveSection(section: StatementSection, direction: -1 | 1): void {
  const siblings = sectionsFor(section.group_key)
  const position = siblings.indexOf(section)
  const neighbour = siblings[position + direction]
  if (!neighbour) return
  const from = sections.value.indexOf(section)
  const to = sections.value.indexOf(neighbour)
  const next = [...sections.value]
  next[from] = neighbour
  next[to] = section
  sections.value = next
  renamingIndex.value = null
  status.value = 'Section order changed. Save to keep it.'
}

function canMove(section: StatementSection, direction: -1 | 1): boolean {
  const siblings = sectionsFor(section.group_key)
  const position = siblings.indexOf(section)
  return position + direction >= 0 && position + direction < siblings.length
}

function moveAccount(account: ReportAccountOption, target: string): void {
  for (const section of sections.value) {
    section.accounts = section.accounts.filter((id) => id !== account.id)
  }
  if (target) {
    const section = sections.value.find((entry) => entry.name === target && entry.group_key === anchorFor(account))
    section?.accounts.push(account.id)
  }
  status.value = 'Assignment changed. Save to keep it.'
}

function sectionKey(section: StatementSection): string {
  return `${section.group_key}:${section.name}`
}

function targetValue(account: ReportAccountOption, section: StatementSection): string {
  return section.accounts.includes(account.id) ? section.name : ''
}

async function save(): Promise<void> {
  if (loading.value || !optionsLoaded.value) return
  busy.value = true
  error.value = ''
  status.value = ''
  try {
    const response = await api.save(company.value, props.statement, sections.value)
    sections.value = response.items
    status.value = 'Report sections saved.'
  } catch (err) {
    error.value = sectionsMessage(err)
  } finally {
    busy.value = false
  }
}

async function moveActivity(account: ReportAccountOption, activity: string): Promise<void> {
  if (activity === '' || activity === account.cash_flow_activity) return
  busy.value = true
  error.value = ''
  status.value = ''
  try {
    await api.moveActivity(company.value, account.id, activity as 'operating' | 'investing' | 'financing')
    for (const section of sections.value) {
      section.accounts = section.accounts.filter((id) => id !== account.id)
    }
    const response = await api.get(company.value, props.statement)
    sections.value = response.items
    account.cash_flow_activity = activity
    status.value = 'Account moved; its section assignment was cleared.'
  } catch (err) {
    error.value = sectionsMessage(err)
  } finally {
    busy.value = false
  }
}

watch([company, () => props.statement], async ([slug], _, onCleanup) => {
  const request = new AbortController()
  onCleanup(() => request.abort())
  if (!slug) return
  optionsLoaded.value = false
  loading.value = true
  error.value = ''
  try {
    const [accountRows, sectionRows] = await Promise.all([
      props.accountsApi?.listAllAccounts(slug) ?? reportSectionsApi.accounts!(slug, props.statement, request.signal).then((rows) => rows.items),
      api.get(slug, props.statement, request.signal),
    ])
    if (request.signal.aborted) return
    accounts.value = accountRows
    optionsLoaded.value = true
    sections.value = sectionRows.items
  } catch (err) {
    if (!request.signal.aborted) error.value = sectionsMessage(err)
  } finally {
    if (!request.signal.aborted) loading.value = false
  }
}, { immediate: true })
</script>

<template>
  <AppShell>
    <div class="flex flex-wrap items-end justify-between gap-4">
      <div>
        <h1 class="text-2xl font-semibold">{{ statementLabel }}</h1>
        <p class="mt-1 text-sm text-muted-foreground">Group accounts into custom sections with their own subtotal.</p>
      </div>
      <div class="flex gap-2">
        <RouterLink :to="`/${company}/reports/` + (statement === 'cash-flow' ? 'cash-flow' : statement)" class="text-sm font-medium text-primary hover:underline">
          Back to report
        </RouterLink>
        <button type="button" :disabled="busy" class="rounded-md bg-primary px-4 py-2 text-sm font-medium text-primary-foreground disabled:opacity-60" data-testid="sections-save" @click="save">
          Save sections
        </button>
      </div>
    </div>

    <Notice v-if="error" class="mt-4" kind="error" :message="error" />
    <Notice v-else-if="status" class="mt-4" kind="status" :message="status" />
    <p v-if="loading" class="mt-4 text-sm text-muted-foreground" role="status">Loading sections…</p>

    <template v-else>
      <section v-for="anchor in anchors" :key="anchor" class="mt-8" :data-testid="`anchor-${anchor}`">
        <div class="flex flex-wrap items-end justify-between gap-3">
          <h2 class="text-lg font-semibold">{{ anchorLabels[anchor] ?? anchor }}</h2>
          <form class="flex items-end gap-2" :data-testid="`section-form-${anchor}`" @submit.prevent="createSection(anchor)">
            <label class="grid gap-1 text-sm font-medium">
              New section
              <input v-model="newNames[anchor]" maxlength="255" class="rounded-md border border-border bg-card px-3 py-1.5"
                :data-testid="`new-section-${anchor}`" />
            </label>
            <button type="submit" class="rounded-md border border-border bg-card px-3 py-1.5 text-sm" :data-testid="`add-section-${anchor}`">
              Add
            </button>
          </form>
        </div>

        <div v-for="section in sectionsFor(anchor)" :key="sectionKey(section)" class="mt-3 rounded-lg border border-border bg-card p-3" :data-testid="`section-${anchor}-${section.name}`">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <form
              v-if="renamingIndex === sections.indexOf(section)"
              class="flex flex-1 flex-wrap items-end gap-2"
              :data-testid="`rename-form-${section.name}`"
              @submit.prevent="commitRename(section)"
            >
              <input
                v-model="renameValue"
                maxlength="255"
                class="rounded-md border border-border bg-card px-3 py-1.5 text-sm"
                :data-testid="`rename-input-${section.name}`"
                aria-label="Section name"
              />
              <button type="submit" class="rounded-md border border-border bg-card px-3 py-1.5 text-sm" :data-testid="`rename-save-${section.name}`">
                Save name
              </button>
              <button type="button" class="text-sm text-muted-foreground hover:underline" :data-testid="`rename-cancel-${section.name}`" @click="cancelRename">
                Cancel
              </button>
            </form>
            <span v-else class="font-medium">{{ section.name }}</span>
            <div class="flex items-center gap-2">
              <button type="button" class="rounded-md border border-border px-2 py-1 text-sm disabled:opacity-40" :disabled="!canMove(section, -1)" :data-testid="`move-section-up-${section.name}`" aria-label="Move section up" @click="moveSection(section, -1)">
                ↑
              </button>
              <button type="button" class="rounded-md border border-border px-2 py-1 text-sm disabled:opacity-40" :disabled="!canMove(section, 1)" :data-testid="`move-section-down-${section.name}`" aria-label="Move section down" @click="moveSection(section, 1)">
                ↓
              </button>
              <button v-if="renamingIndex !== sections.indexOf(section)" type="button" class="text-sm hover:underline" :data-testid="`edit-section-${section.name}`" @click="startRename(section)">
                Edit
              </button>
              <button type="button" class="text-sm text-destructive hover:underline" :data-testid="`remove-section-${section.name}`" @click="removeSection(sections.indexOf(section))">
                Remove
              </button>
            </div>
          </div>
          <p v-if="accountOfSection(section).length === 0" class="mt-1 text-sm text-muted-foreground">No accounts yet; move one below.</p>
          <ul v-else class="mt-2 divide-y divide-border">
            <li v-for="account in accountOfSection(section)" :key="account.id" class="flex flex-wrap items-center gap-3 py-1 text-sm" :data-testid="`assigned-${account.id}`">
              <span class="min-w-40">{{ account.code }} · {{ account.name }}</span>
              <select class="rounded-md border border-border bg-background px-2 py-1" :value="targetValue(account, section)"
                :data-testid="`move-${account.id}`" @change="moveAccount(account, ($event.target as HTMLSelectElement).value)">
                <option :value="section.name">{{ section.name }}</option>
                <option value="">Unassigned</option>
                <option v-for="candidate in sectionsFor(anchor).filter((entry) => entry.name !== section.name)" :key="candidate.name" :value="candidate.name">
                  {{ candidate.name }}
                </option>
              </select>
              <select v-if="statement === 'cash-flow'" class="rounded-md border border-border bg-background px-2 py-1"
                :value="account.cash_flow_activity ?? ''" :data-testid="`activity-${account.id}`"
                @change="moveActivity(account, ($event.target as HTMLSelectElement).value)">
                <option value="">Default ({{ defaultActivity(account) }})</option>
                <option value="operating">Operating</option>
                <option value="investing">Investing</option>
                <option value="financing">Financing</option>
              </select>
            </li>
          </ul>
        </div>

        <div class="mt-3 rounded-lg border border-dashed border-border p-3" :data-testid="`unassigned-${anchor}`">
          <p class="text-sm font-medium">Unassigned</p>
          <p v-if="unassignedFor(anchor).length === 0" class="mt-1 text-sm text-muted-foreground">Every account has a section.</p>
          <ul v-else class="mt-2 divide-y divide-border">
            <li v-for="account in unassignedFor(anchor)" :key="account.id" class="flex flex-wrap items-center gap-3 py-1 text-sm" :data-testid="`unassigned-account-${account.id}`">
              <span class="min-w-40">{{ account.code }} · {{ account.name }}</span>
              <select class="rounded-md border border-border bg-background px-2 py-1" value=""
                :data-testid="`assign-${account.id}`" @change="moveAccount(account, ($event.target as HTMLSelectElement).value)">
                <option value="">Unassigned</option>
                <option v-for="section in sectionsFor(anchor)" :key="section.name" :value="section.name">{{ section.name }}</option>
              </select>
              <select v-if="statement === 'cash-flow'" class="rounded-md border border-border bg-background px-2 py-1"
                :value="account.cash_flow_activity ?? ''" :data-testid="`unassigned-activity-${account.id}`"
                @change="moveActivity(account, ($event.target as HTMLSelectElement).value)">
                <option value="">Default ({{ defaultActivity(account) }})</option>
                <option value="operating">Operating</option>
                <option value="investing">Investing</option>
                <option value="financing">Financing</option>
              </select>
            </li>
          </ul>
        </div>
      </section>
      <p v-if="anchors.length === 0" class="mt-6 text-sm text-muted-foreground">This statement has no accounts to group yet.</p>
    </template>
  </AppShell>
</template>
