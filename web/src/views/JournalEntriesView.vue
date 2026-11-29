<script setup lang="ts">
import NewContactField from '@/components/NewContactField.vue'
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import {
  AccountingApiError,
  accountingApi,
  centsToDecimalString,
  formatCents,
  parseDecimalToCents,
  todayDateString,
  type AccountSummary,
  type AccountingApi,
  type JournalAction,
  type JournalActionPayload,
  type JournalCommandResult,
  type JournalDetail,
  type JournalLineInput,
  type JournalSummary,
  type JournalWritePayload,
} from '@/accounting/api'
import { companyBySlug } from '@/auth/me'
import { cachedMe } from '@/auth/session'
import AppShell from '@/components/AppShell.vue'
import { useCompanyFeatures } from '@/companies/features'
import AttachmentsPanel from '@/components/AttachmentsPanel.vue'
import Notice from '@/components/Notice.vue'
import type { EditLocksApi } from '@/editlock/api'
import { useServerEditLock } from '@/editlock/useEditLock'
import {
  referenceListsApi,
  type ClassificationRow,
  type FundRow,
  type LocationRow,
  type ReferenceListsApi,
  type TaxCodeRow,
} from '@/reference/api'
import { contactsApi, listAllContacts, type ContactRecord } from '@/contacts/api'
import { purchaseDefaultTaxCodeId } from '@/documents/purchaseDocumentForm'
import {
  journalTemplatesApi,
  type JournalTemplateDetail,
  type JournalTemplateSummary,
} from '@/journalTemplates/api'

const props = defineProps<{
  api?: AccountingApi
  locks?: EditLocksApi
  references?: Pick<ReferenceListsApi, 'get'>
}>()

const api = props.api ?? accountingApi
const references = props.references ?? referenceListsApi
const { t } = useI18n()
const route = useRoute()
const router = useRouter()

const slug = computed(() => (typeof route.params.company === 'string' ? route.params.company : ''))
const companyFeatures = useCompanyFeatures(slug)
void companyFeatures.load()
const me = computed(() => cachedMe('staff'))
const company = computed(() => (me.value ? companyBySlug(me.value, slug.value) : undefined))

interface LineDraft {
  key: number
  account_id: number | null
  contact_id: number | null
  newContactName: string
  tax_code_id: number | null
  debit: string
  credit: string
  memo: string
  class_id: number | null
  location_id: number | null
  fund_id: number | null
  fx_currency: string
  fx_rate: string
  foreign_debit: string
  foreign_credit: string
}

let nextLineKey = 0

function blankLine(): LineDraft {
  nextLineKey += 1
  return {
    key: nextLineKey, account_id: null, contact_id: null, newContactName: '', tax_code_id: null, debit: '', credit: '', memo: '',
    class_id: null, location_id: null, fund_id: null,
    fx_currency: '', fx_rate: '', foreign_debit: '', foreign_credit: '',
  }
}

const accounts = ref<AccountSummary[]>([])
const classOptions = ref<ClassificationRow[]>([])
const locationOptions = ref<LocationRow[]>([])
const fundOptions = ref<FundRow[]>([])
const taxCodeOptions = ref<TaxCodeRow[]>([])
const contacts = ref<ContactRecord[]>([])
const templates = ref<JournalTemplateSummary[]>([])
const templateId = ref<number | null>(null)
const templateName = ref('')
const templateNotice = ref('')
const journals = ref<JournalSummary[]>([])
const listMeta = ref<{ page: number; per_page: number; total: number; total_pages: number } | null>(null)
const search = ref(typeof route.query.q === 'string' ? route.query.q : '')
const statusFilter = ref(typeof route.query.status === 'string' ? route.query.status : '')
const listPage = ref(
  typeof route.query.page === 'string' && Number.isInteger(Number(route.query.page)) && Number(route.query.page) > 0
    ? Number(route.query.page)
    : 1,
)
const loading = ref(true)
const listLoading = ref(false)
const busy = ref(false)
const loadError = ref('')
const errorText = ref('')
const statusText = ref('')

const detail = ref<JournalDetail | null>(null)
const detailLoading = ref(false)
const selectedId = ref<number | null>(null)

const editorOpen = ref(false)
const editingId = ref<number | null>(null)
const editorRevision = ref(0)
const editorDate = ref(todayDateString())
const editorMemo = ref('')
const editorEntryNo = ref('')
const lines = ref<LineDraft[]>([blankLine(), blankLine()])
const editorError = ref('')

const lock = useServerEditLock({
  locks: props.locks,
  onError: (err) => {
    errorText.value = err instanceof Error ? err.message : t('journalUnexpectedError')
  },
})
const pendingEntry = ref<JournalDetail | null>(null)

const pendingAction = ref<{ action: JournalAction } | null>(null)
const pendingWarning = ref<{ kind: 'save' } | { kind: 'action'; action: JournalAction } | null>(null)

const accountById = computed(() => new Map(accounts.value.map((account) => [account.id, account])))

const selectableAccounts = computed(() =>
  [...accounts.value].sort(
    (a, b) =>
      a.code.localeCompare(b.code, undefined, { numeric: true }) ||
      a.name.localeCompare(b.name) ||
      a.id - b.id,
  ),
)

const editorHeading = computed(() =>
  editingId.value
    ? t('journalEditTitle', { no: detail.value?.entry_no ?? '' })
    : t('journalNewTitle'),
)

function accountOptionLabel(account: AccountSummary): string {
  return `${account.code} — ${account.name}`
}

function accountLabel(id: number): string {
  const account = accountById.value.get(id)
  return account ? accountOptionLabel(account) : `#${id}`
}

function describe(err: unknown): string {
  if (err instanceof AccountingApiError) {
    if (err.status === 0) {
      return t('journalNetworkError')
    }
    if (err.status === 409 && !warningRequired(err)) {
      return t('journalConflict')
    }
    return err.message || t('journalUnexpectedError')
  }
  if (err instanceof Error && err.message) {
    return err.message
  }
  return t('journalUnexpectedError')
}

function warningRequired(err: unknown): boolean {
  if (typeof err !== 'object' || err === null || !('status' in err)) {
    return false
  }
  if ((err as { status?: unknown }).status !== 409) {
    return false
  }
  const message = err instanceof Error ? err.message : ''
  return /warn|backdat/i.test(message)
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

function statusOf(entry: JournalSummary): string {
  if (entry.voided) {
    return t('journalStatusVoided')
  }
  if (entry.posted) {
    return t('journalStatusPosted')
  }
  return t('journalStatusDraft')
}

function statusClass(entry: JournalSummary): string {
  if (entry.voided) {
    return 'bg-muted text-muted-foreground'
  }
  if (entry.posted) {
    return 'bg-positive-bg text-positive'
  }
  return 'border border-border bg-card'
}

function entryStatusClass(entry: JournalDetail): string {
  return statusClass(entry)
}

async function refreshList(): Promise<void> {
  const page = await api.listJournals(slug.value, {
    q: search.value.trim() || undefined,
    status: statusFilter.value || undefined,
    page: listPage.value,
    per_page: 25,
  })
  journals.value = page.items
  listMeta.value = page.meta ?? null
}

function journalQuery(): Record<string, string> {
  return {
    ...(search.value.trim() ? { q: search.value.trim() } : {}),
    ...(statusFilter.value ? { status: statusFilter.value } : {}),
    ...(listPage.value > 1 ? { page: String(listPage.value) } : {}),
  }
}

function applyJournalFilters(): void {
  listPage.value = 1
  void router.replace({ query: journalQuery() })
  void refreshList()
}

function changeJournalPage(page: number): void {
  listPage.value = Math.max(1, page)
  void router.replace({ query: journalQuery() })
  void refreshList()
}

async function loadInitial(): Promise<void> {
  loading.value = true
  loadError.value = ''
  try {
    accounts.value = await api.listAllAccounts(slug.value)
    void loadDimensions()
    await refreshList()
    const entry = route.params.entry
    if (typeof entry === 'string' && /^\d+$/.test(entry)) await selectEntry(Number(entry))
  } catch (err) {
    loadError.value = describe(err)
  } finally {
    loading.value = false
  }
}

async function loadDimensions(): Promise<void> {
  try {
    const classes = await references.get<ClassificationRow>(slug.value, 'classifications')
    classOptions.value = classes.items.filter((row) => row.is_active)
  } catch {
    classOptions.value = []
  }
  try {
    const locations = await references.get<LocationRow>(slug.value, 'locations')
    locationOptions.value = locations.items.filter((row) => row.is_active)
  } catch {
    locationOptions.value = []
  }
  try {
    const funds = await references.get<FundRow>(slug.value, 'funds')
    fundOptions.value = funds.items.filter((row) => row.is_active)
  } catch {
    fundOptions.value = []
  }
  try {
    const codes = await references.get<TaxCodeRow>(slug.value, 'tax-codes')
    taxCodeOptions.value = codes.items.filter((row) => row.is_active)
  } catch {
    taxCodeOptions.value = []
  }
  try {
    contacts.value = await listAllContacts(contactsApi, slug.value, { active: true })
  } catch {
    contacts.value = []
  }
  try {
    const page = await journalTemplatesApi.list(slug.value)
    templates.value = page.items.filter((row) => row.is_active)
  } catch {
    templates.value = []
  }
}



async function selectEntry(id: number): Promise<void> {
  const companySlug = slug.value
  const stillSelected = () => slug.value === companySlug && selectedId.value === id
  selectedId.value = id
  detailLoading.value = true
  errorText.value = ''
  pendingAction.value = null
  try {
    const entry = await api.getJournal(companySlug, id)
    if (stillSelected()) detail.value = entry
  } catch (err) {
    if (stillSelected()) {
      errorText.value = describe(err)
      detail.value = null
    }
  } finally {
    if (stillSelected()) detailLoading.value = false
  }
}

async function openCreate(): Promise<void> {
  await lock.release()
  editingId.value = null
  editorRevision.value = 0
  editorDate.value = todayDateString()
  editorMemo.value = ''
  editorEntryNo.value = ''
  lines.value = [blankLine(), blankLine()]
  editorError.value = ''
  errorText.value = ''
  templateId.value = null
  templateName.value = ''
  templateNotice.value = ''
  templateId.value = null
  templateName.value = ''
  templateNotice.value = ''
  editorOpen.value = true
}

async function openEdit(): Promise<void> {
  const entry = detail.value
  if (!entry) {
    return
  }
  pendingEntry.value = entry
  const claimed = await lock.begin(slug.value, 'journal_entries', entry.record_id ?? '')
  if (!claimed) {
    return
  }
  pendingEntry.value = null
  editingId.value = entry.id
  editorRevision.value = entry.revision
  editorDate.value = entry.date
  editorMemo.value = entry.memo
  editorEntryNo.value = entry.entry_no
  lines.value = entry.lines.map((line) => {
    nextLineKey += 1
    return {
      key: nextLineKey,
      account_id: line.account_id,
      contact_id: line.contact_id ?? null,
      newContactName: '',
      tax_code_id: line.tax_code_id ?? null,
      debit: line.debit_cents ? centsToDecimalString(line.debit_cents) : '',
      credit: line.credit_cents ? centsToDecimalString(line.credit_cents) : '',
      memo: line.memo,
      class_id: line.class_id || null,
      location_id: line.location_id || null,
      fund_id: line.fund_id || null,
      fx_currency: line.currency_code ?? '',
      fx_rate: line.fx_rate ?? '',
      foreign_debit: line.foreign_debit_cents ? centsToDecimalString(line.foreign_debit_cents) : '',
      foreign_credit: line.foreign_credit_cents ? centsToDecimalString(line.foreign_credit_cents) : '',
    }
  })
  if (lines.value.length < 2) {
    lines.value = [...lines.value, blankLine()]
  }
  editorError.value = ''
  errorText.value = ''
  editorOpen.value = true
}

function closeEditor(): void {
  editorOpen.value = false
  editingId.value = null
  editorError.value = ''
  void lock.release()
}

async function takeOverJournalLock(): Promise<void> {
  const entry = pendingEntry.value
  if (!entry) {
    return
  }
  const claimed = await lock.takeOver(slug.value, 'journal_entries', entry.record_id ?? '')
  if (!claimed) {
    return
  }
  pendingEntry.value = null
  detail.value = entry
  editingId.value = entry.id
  editorRevision.value = entry.revision
  editorDate.value = entry.date
  editorMemo.value = entry.memo
  editorEntryNo.value = entry.entry_no
  lines.value = entry.lines.map((line) => {
    nextLineKey += 1
    return {
      key: nextLineKey,
      account_id: line.account_id,
      contact_id: line.contact_id ?? null,
      newContactName: '',
      tax_code_id: line.tax_code_id ?? null,
      debit: line.debit_cents ? centsToDecimalString(line.debit_cents) : '',
      credit: line.credit_cents ? centsToDecimalString(line.credit_cents) : '',
      memo: line.memo,
      class_id: line.class_id || null,
      location_id: line.location_id || null,
      fund_id: line.fund_id || null,
      fx_currency: line.currency_code ?? '',
      fx_rate: line.fx_rate ?? '',
      foreign_debit: line.foreign_debit_cents ? centsToDecimalString(line.foreign_debit_cents) : '',
      foreign_credit: line.foreign_credit_cents ? centsToDecimalString(line.foreign_credit_cents) : '',
    }
  })
  editorOpen.value = true
}

function lineContactRole(line: LineDraft): 'customer' | 'vendor' | null {
  const subtype = accounts.value.find((account) => account.id === line.account_id)?.subtype
  if (subtype === 'accounts_receivable') return 'customer'
  if (subtype === 'accounts_payable') return 'vendor'
  return null
}

function lineCurrency(line: LineDraft): string {
  if (!line.account_id) return ''
  return (accounts.value.find((account) => account.id === line.account_id)?.currency_code ?? '').trim().toUpperCase()
}

function chooseLineAccount(line: LineDraft): void {
  // Mirrors Laravel's lineAccountChanged: a blank tax code follows the
  // account's payment default, filtered to active purchase-usable codes.
  if (line.account_id && !line.tax_code_id) {
    const account = accounts.value.find((row) => row.id === line.account_id)
    line.tax_code_id = purchaseDefaultTaxCodeId(account?.default_tax_code_id, taxCodeOptions.value)
  }
  line.contact_id = null
  line.newContactName = ''
  const currency = lineCurrency(line)
  line.fx_currency = currency
  if (!currency) {
    line.fx_rate = ''
    line.foreign_debit = ''
    line.foreign_credit = ''
  }
}

function templateLine(detail: JournalTemplateDetail, index: number): LineDraft {
  const line = detail.lines[index]
  return {
    ...blankLine(),
    account_id: line.account_id,
    debit: line.debit_cents ? centsToDecimalString(line.debit_cents) : '',
    credit: line.credit_cents ? centsToDecimalString(line.credit_cents) : '',
    memo: line.memo,
    class_id: line.class_id ?? null,
    location_id: line.location_id ?? null,
    fund_id: line.fund_id ?? null,
  }
}

async function applyTemplate(): Promise<void> {
  if (editingId.value !== null || !templateId.value) {
    return
  }
  editorError.value = ''
  try {
    const detail = await journalTemplatesApi.get(slug.value, templateId.value)
    const mapped = detail.lines.map((_, index) => templateLine(detail, index))
    if (!mapped.length) {
      return
    }
    const empty = lines.value.every((line) =>
      !line.account_id && !line.debit && !line.credit && !line.memo)
    lines.value = empty ? mapped : [...lines.value, ...mapped]
    templateNotice.value = detail.name
  } catch (err) {
    editorError.value = err instanceof Error ? err.message : t('journalUnexpectedError')
  }
}

async function saveAsTemplate(): Promise<void> {
  const name = templateName.value.trim()
  if (!name) {
    return
  }
  const payloadLines = lines.value
    .filter((line) => line.account_id && (line.debit.trim() || line.credit.trim() || line.memo.trim()))
    .map((line) => ({
      account_id: line.account_id as number,
      debit: line.debit.trim(),
      credit: line.credit.trim(),
      memo: line.memo.trim(),
      ...(line.class_id ? { class_id: line.class_id } : {}),
      ...(line.location_id ? { location_id: line.location_id } : {}),
      ...(line.fund_id ? { fund_id: line.fund_id } : {}),
    }))
  if (!payloadLines.length) {
    return
  }
  try {
    const saved = await journalTemplatesApi.create(slug.value, { name, is_active: true, lines: payloadLines })
    templates.value = [...templates.value, saved]
    templateName.value = ''
    templateNotice.value = saved.name
  } catch (err) {
    editorError.value = err instanceof Error ? err.message : t('journalUnexpectedError')
  }
}

function addLine(): void {
  lines.value = [...lines.value, blankLine()]
}

function removeLine(index: number): void {
  if (lines.value.length <= 1) {
    return
  }
  lines.value = lines.value.filter((_, position) => position !== index)
}

interface LineAmounts {
  debit: number
  credit: number
  valid: boolean
}

function lineAmounts(line: LineDraft): LineAmounts {
  const debit = line.debit.trim() === '' ? 0 : parseDecimalToCents(line.debit)
  const credit = line.credit.trim() === '' ? 0 : parseDecimalToCents(line.credit)
  const valid =
    debit !== null &&
    credit !== null &&
    debit >= 0 &&
    credit >= 0 &&
    !(debit > 0 && credit > 0)
  return { debit: debit ?? 0, credit: credit ?? 0, valid }
}

const totals = computed(() => {
  let debit = 0
  let credit = 0
  let valid = true
  let filled = 0
  for (const line of lines.value) {
    const amount = lineAmounts(line)
    if (!amount.valid) {
      valid = false
      continue
    }
    if (line.debit.trim() !== '' || line.credit.trim() !== '') {
      filled += 1
    }
    debit += amount.debit
    credit += amount.credit
  }
  return {
    debit,
    credit,
    valid,
    filled,
    balanced: valid && filled > 0 && debit > 0 && debit === credit,
  }
})

const detailTotals = computed(() => {
  let debit = 0
  let credit = 0
  for (const line of detail.value?.lines ?? []) {
    debit += line.debit_cents
    credit += line.credit_cents
  }
  return { debit, credit, balanced: debit === credit }
})

function buildPayload(confirmWarnings: boolean): JournalWritePayload | null {
  editorError.value = ''
  const date = editorDate.value.trim()
  if (!/^\d{4}-\d{2}-\d{2}$/.test(date)) {
    editorError.value = t('journalDateRequired')
    return null
  }
  const inputs: JournalLineInput[] = []
  for (const line of lines.value) {
    const hasDebit = line.debit.trim() !== ''
    const hasCredit = line.credit.trim() !== ''
    const hasMemo = line.memo.trim() !== ''
    if (!hasDebit && !hasCredit && !hasMemo) {
      continue
    }
    if (!line.account_id) {
      editorError.value = t('journalRequiredAccount')
      return null
    }
    const amount = lineAmounts(line)
    if (!amount.valid) {
      editorError.value = t('journalInvalidAmount')
      return null
    }
    if ((amount.debit > 0) === (amount.credit > 0)) {
      editorError.value = t('journalSingleSide')
      return null
    }
    const input: JournalLineInput = {
      account_id: line.account_id,
      debit_cents: amount.debit,
      credit_cents: amount.credit,
      memo: line.memo.trim(),
    }
    if (line.contact_id) input.contact_id = line.contact_id
    if (lineContactRole(line) && line.newContactName.trim()) input.new_contact_name = line.newContactName
    if (line.tax_code_id) input.tax_code_id = line.tax_code_id
    if (line.class_id) input.class_id = line.class_id
    if (line.location_id) input.location_id = line.location_id
    if (line.fund_id) input.fund_id = line.fund_id
    if (line.fx_currency.trim()) {
      const rate = line.fx_rate.trim()
      if (!/^\d+(?:\.\d+)?$/.test(rate) || Number(rate) <= 0) {
        editorError.value = t('journalInvalidRate')
        return null
      }
      const foreignDebit = line.foreign_debit.trim() === '' ? 0 : parseDecimalToCents(line.foreign_debit)
      const foreignCredit = line.foreign_credit.trim() === '' ? 0 : parseDecimalToCents(line.foreign_credit)
      if (foreignDebit === null || foreignCredit === null) {
        editorError.value = t('journalInvalidAmount')
        return null
      }
      input.currency_code = line.fx_currency.trim().toUpperCase()
      input.fx_rate = rate
      input.foreign_debit_cents = foreignDebit
      input.foreign_credit_cents = foreignCredit
    }
    inputs.push(input)
  }
  if (inputs.length < 2) {
    editorError.value = t('journalMinimumLines')
    return null
  }
  const debitTotal = inputs.reduce((sum, line) => sum + line.debit_cents, 0)
  const creditTotal = inputs.reduce((sum, line) => sum + line.credit_cents, 0)
  if (debitTotal === 0 || debitTotal !== creditTotal) {
    editorError.value = t('journalUnbalanced')
    return null
  }
  const payload: JournalWritePayload = {
    date,
    memo: editorMemo.value.trim(),
    lines: inputs,
  }
  if (editorEntryNo.value.trim()) {
    payload.entry_no = editorEntryNo.value.trim()
  }
  if (confirmWarnings) {
    payload.confirm_warnings = true
  }
  return payload
}

async function saveEntry(confirmWarnings = false): Promise<void> {
  const payload = buildPayload(confirmWarnings)
  if (!payload) {
    return
  }
  const updating = editingId.value !== null
  await perform(async () => {
    try {
      const result = updating
        ? await api.updateJournal(slug.value, editingId.value as number, {
            ...payload,
            revision: editorRevision.value,
          })
        : await api.createJournal(slug.value, payload)
      statusText.value = updating
        ? t('journalUpdated', { no: result.entry_no })
        : t('journalCreated', { no: result.entry_no })
      closeEditor()
      await refreshList()
      await selectEntry(result.entry_id)
    } catch (err) {
      if (warningRequired(err)) {
        pendingWarning.value = { kind: 'save' }
        return
      }
      throw err
    }
  })
}

function requestAction(action: JournalAction): void {
  if (action === 'post') {
    void runAction('post')
    return
  }
  errorText.value = ''
  pendingAction.value = { action }
}

function actionStatusText(action: JournalAction, result: JournalCommandResult): string {
  switch (action) {
    case 'post':
      return t('journalPosted', { no: result.entry_no })
    case 'void':
      return t('journalVoidedDone', { no: result.entry_no })
    case 'reverse':
      return t('journalReversed', { no: result.entry_no })
  }
}

async function runAction(action: JournalAction, confirmWarnings = false): Promise<void> {
  const entry = detail.value
  if (!entry) {
    return
  }
  const payload: JournalActionPayload = { revision: entry.revision }
  if (confirmWarnings) {
    payload.confirm_warnings = true
  }
  if (action === 'reverse') {
    payload.date = todayDateString()
  }
  await perform(async () => {
    try {
      const result = await api.runJournalAction(slug.value, entry.id, action, payload)
      statusText.value = actionStatusText(action, result)
      pendingAction.value = null
      await refreshList()
      const target = action === 'reverse' ? result.reversal_id : result.entry_id
      if (target) {
        await selectEntry(target)
      } else {
        detail.value = null
        selectedId.value = null
      }
    } catch (err) {
      if (warningRequired(err)) {
        pendingAction.value = null
        pendingWarning.value = { kind: 'action', action }
        return
      }
      throw err
    }
  })
}

async function confirmWarning(): Promise<void> {
  const pending = pendingWarning.value
  pendingWarning.value = null
  if (!pending) {
    return
  }
  if (pending.kind === 'save') {
    await saveEntry(true)
    return
  }
  await runAction(pending.action, true)
}

watch(
  () => [route.params.company, route.params.entry],
  () => {
    closeEditor()
    pendingAction.value = null
    pendingWarning.value = null
    selectedId.value = null
    detail.value = null
    detailLoading.value = false
    void loadInitial()
  },
)

onMounted(loadInitial)
</script>

<template>
  <AppShell>
    <div class="flex flex-wrap items-start justify-between gap-4">
      <div>
        <p v-if="company" class="text-sm text-muted-foreground">{{ company.name }}</p>
        <h1 class="mt-1 text-2xl font-semibold">{{ t('journalsTitle') }}</h1>
        <p class="mt-2 max-w-2xl text-sm text-muted-foreground">{{ t('journalsIntro') }}</p>
      </div>
      <button
        type="button"
        data-testid="new-journal"
        class="inline-flex h-10 items-center justify-center rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground disabled:opacity-60"
        :disabled="busy"
        @click="openCreate"
      >
        {{ t('journalsNew') }}
      </button>
    </div>

    <div class="mt-4 space-y-3">
      <Notice v-if="loadError" kind="error" :message="loadError" />
      <Notice v-if="errorText" kind="error" :message="errorText" />
      <Notice v-if="statusText" kind="status" :message="statusText" />
      <div
        v-if="lock.blocked.value || lock.state.value === 'lost'"
        class="rounded-lg border border-amber-300 bg-amber-50 px-4 py-3 text-sm text-amber-900"
        data-testid="journal-lock-banner"
      >
        <p class="font-medium">{{ t('editLockHeldTitle') }}</p>
        <p class="mt-1">{{ lock.message.value || t('editLockExpired') }}</p>
        <button
          v-if="lock.blocked.value"
          type="button"
          class="mt-3 inline-flex h-9 items-center rounded-md border border-amber-400 px-3 text-sm font-medium"
          data-testid="journal-take-over"
          @click="takeOverJournalLock"
        >
          {{ t('editLockTakeOver') }}
        </button>
      </div>
    </div>

    <section
      v-if="pendingWarning"
      class="mt-4 rounded-md border border-destructive bg-danger-bg p-4"
      data-testid="warning-confirm"
    >
      <h2 class="text-sm font-semibold">{{ t('journalWarningTitle') }}</h2>
      <p class="mt-1 text-sm">{{ t('journalWarningBody') }}</p>
      <div class="mt-3 flex flex-wrap gap-2">
        <button
          type="button"
          data-testid="warning-confirm-yes"
          class="inline-flex h-10 items-center justify-center rounded-md bg-destructive px-4 text-sm font-medium text-primary-foreground disabled:opacity-60"
          :disabled="busy"
          @click="confirmWarning"
        >
          {{ t('journalWarningConfirm') }}
        </button>
        <button
          type="button"
          data-testid="warning-confirm-no"
          class="inline-flex h-10 items-center justify-center rounded-md border border-border bg-card px-4 text-sm font-medium"
          @click="pendingWarning = null"
        >
          {{ t('journalConfirmNo') }}
        </button>
      </div>
    </section>

    <form
      v-if="editorOpen"
      class="mt-6 rounded-lg border border-border bg-card p-5"
      data-testid="journal-editor"
      @submit.prevent="saveEntry(false)"
    >
      <h2 class="text-lg font-semibold">{{ editorHeading }}</h2>
      <Notice v-if="editorError" kind="error" :message="editorError" class="mt-3" />
      <Notice v-if="templateNotice" kind="status" :message="t('journalTemplateApplied', { name: templateNotice })" class="mt-3" />
      <div v-if="editingId === null" class="mt-4 grid gap-3 sm:grid-cols-3">
        <label class="text-sm">
          <span class="font-medium">{{ t('journalTemplate') }}</span>
          <select
            v-model.number="templateId"
            data-testid="journal-template-picker"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            @change="applyTemplate"
          >
            <option :value="null">{{ t('journalTemplateNone') }}</option>
            <option v-for="template in templates" :key="template.id" :value="template.id">{{ template.name }}</option>
          </select>
        </label>
        <label class="text-sm">
          <span class="font-medium">{{ t('journalTemplateName') }}</span>
          <input
            v-model="templateName"
            data-testid="journal-template-name"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            type="text"
            maxlength="255"
          />
        </label>
        <div class="flex items-end">
          <button
            type="button"
            data-testid="journal-save-template"
            class="rounded-md border border-border px-3 py-2 text-sm font-medium disabled:opacity-50"
            :disabled="!templateName.trim()"
            @click="saveAsTemplate"
          >
            {{ t('journalSaveTemplate') }}
          </button>
        </div>
      </div>
      <div class="mt-4 grid gap-4 sm:grid-cols-3">
        <div>
          <label class="text-sm font-medium" for="journal-date">{{ t('journalDate') }}</label>
          <input
            id="journal-date"
            v-model="editorDate"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            type="date"
          />
        </div>
        <div>
          <label class="text-sm font-medium" for="journal-entry-no">{{ t('journalEntryNo') }}</label>
          <input
            id="journal-entry-no"
            v-model="editorEntryNo"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            type="text"
            autocomplete="off"
            :placeholder="t('journalEntryNoHint')"
          />
        </div>
        <div>
          <label class="text-sm font-medium" for="journal-memo">{{ t('journalMemo') }}</label>
          <input
            id="journal-memo"
            v-model="editorMemo"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            type="text"
            autocomplete="off"
          />
        </div>
      </div>

      <h3 class="mt-5 text-sm font-semibold">{{ t('journalLinesHeading') }}</h3>
      <div class="mt-2 space-y-2" data-testid="journal-line-list">
        <div
          v-for="(line, index) in lines"
          :key="line.key"
          class="grid gap-2 rounded-md border border-border p-2 sm:grid-cols-[minmax(0,1.6fr)_7rem_7rem_minmax(0,1fr)_auto]"
          data-testid="journal-line"
        >
          <div class="grid gap-2 sm:grid-cols-3 lg:col-span-full">
            <select v-if="lineContactRole(line)" v-model.number="line.contact_id" class="w-full rounded-md border border-border bg-card px-2 py-1.5 text-sm" :aria-label="t('journalLineContact')" data-testid="journal-line-contact">
              <option :value="null">{{ t('journalLineContactNone') }}</option>
              <option v-for="contact in contacts.filter((entry) => lineContactRole(line) === 'customer' ? entry.is_customer : entry.is_vendor)" :key="contact.id" :value="contact.id">{{ contact.display_name }}</option>
            </select>
            <NewContactField
              v-if="lineContactRole(line)"
              v-model="line.newContactName"
              :selected="line.contact_id"
              :label="t('newContactInline')"
              testid="journal-line-new-contact"
            />
            <select v-model.number="line.tax_code_id" class="w-full rounded-md border border-border bg-card px-2 py-1.5 text-sm" :aria-label="t('documentLineTax')" data-testid="journal-line-tax">
              <option :value="null">{{ t('documentLineTaxPlaceholder') }}</option>
              <option v-for="code in taxCodeOptions" :key="code.id" :value="code.id">{{ code.code }} · {{ code.rate }}%</option>
            </select>
            <select v-if="companyFeatures.enabled('features_classes')" v-model.number="line.class_id" class="w-full rounded-md border border-border bg-card px-2 py-1.5 text-sm" :aria-label="t('documentLineClass')" data-testid="journal-line-class">
              <option :value="null">{{ t('documentLineClass') }}: {{ t('documentLineNone') }}</option>
              <option v-for="option in classOptions" :key="option.id" :value="option.id">{{ option.name }}</option>
            </select>
            <select v-if="companyFeatures.enabled('features_locations')" v-model.number="line.location_id" class="w-full rounded-md border border-border bg-card px-2 py-1.5 text-sm" :aria-label="t('documentLineLocation')" data-testid="journal-line-location">
              <option :value="null">{{ t('documentLineLocation') }}: {{ t('documentLineNone') }}</option>
              <option v-for="option in locationOptions" :key="option.id" :value="option.id">{{ option.name }}</option>
            </select>
            <select v-model.number="line.fund_id" class="w-full rounded-md border border-border bg-card px-2 py-1.5 text-sm" :aria-label="t('documentLineFund')" data-testid="journal-line-fund">
              <option :value="null">{{ t('documentLineFund') }}: {{ t('documentLineNone') }}</option>
              <option v-for="option in fundOptions" :key="option.id" :value="option.id">{{ option.name }}</option>
            </select>
          </div>
          <div v-if="lineCurrency(line)" class="grid gap-2 sm:grid-cols-4 lg:col-span-full">
            <label class="text-xs">{{ t('journalForeignCurrency') }}
              <input v-model="line.fx_currency" maxlength="3" class="mt-1 w-full rounded-md border border-border bg-card px-2 py-1.5 text-sm" data-testid="journal-line-currency">
            </label>
            <label class="text-xs">{{ t('journalForeignRate') }}
              <input v-model="line.fx_rate" inputmode="decimal" class="mt-1 w-full rounded-md border border-border bg-card px-2 py-1.5 text-sm" data-testid="journal-line-fx-rate">
            </label>
            <label class="text-xs">{{ t('journalForeignDebit') }}
              <input v-model="line.foreign_debit" inputmode="decimal" class="mt-1 w-full rounded-md border border-border bg-card px-2 py-1.5 text-right font-mono text-sm" data-testid="journal-line-foreign-debit">
            </label>
            <label class="text-xs">{{ t('journalForeignCredit') }}
              <input v-model="line.foreign_credit" inputmode="decimal" class="mt-1 w-full rounded-md border border-border bg-card px-2 py-1.5 text-right font-mono text-sm" data-testid="journal-line-foreign-credit">
            </label>
          </div>
          <select
            v-model.number="line.account_id"
            data-testid="journal-line-account"
            class="w-full rounded-md border border-border bg-card px-2 py-2 text-sm"
            :aria-label="t('journalLineAccount')"
            @change="chooseLineAccount(line)"
          >
            <option :value="null">{{ t('journalLineAccountPlaceholder') }}</option>
            <option v-for="account in selectableAccounts" :key="account.id" :value="account.id">
              {{ accountOptionLabel(account) }}
            </option>
          </select>
          <input
            v-model="line.debit"
            data-testid="journal-line-debit"
            class="w-full rounded-md border border-border bg-card px-2 py-2 text-right font-mono text-sm"
            type="text"
            inputmode="decimal"
            :aria-label="t('journalLineDebit')"
            :placeholder="t('journalLineDebit')"
          />
          <input
            v-model="line.credit"
            data-testid="journal-line-credit"
            class="w-full rounded-md border border-border bg-card px-2 py-2 text-right font-mono text-sm"
            type="text"
            inputmode="decimal"
            :aria-label="t('journalLineCredit')"
            :placeholder="t('journalLineCredit')"
          />
          <input
            v-model="line.memo"
            data-testid="journal-line-memo"
            class="w-full rounded-md border border-border bg-card px-2 py-2 text-sm"
            type="text"
            :aria-label="t('journalLineMemo')"
            :placeholder="t('journalLineMemo')"
          />
          <button
            type="button"
            data-testid="remove-line"
            class="inline-flex h-9 items-center justify-center rounded-md border border-border px-2 text-xs font-medium disabled:opacity-40"
            :disabled="lines.length <= 1"
            @click="removeLine(index)"
          >
            {{ t('journalRemoveLine') }}
          </button>
        </div>
      </div>

      <button
        type="button"
        data-testid="add-line"
        class="mt-3 inline-flex h-9 items-center justify-center rounded-md border border-border px-3 text-sm font-medium hover:bg-muted"
        @click="addLine"
      >
        {{ t('journalAddLine') }}
      </button>

      <div
        class="mt-4 flex flex-wrap items-center justify-between gap-3 rounded-md border border-border bg-muted px-3 py-2 text-sm"
        data-testid="journal-totals"
      >
        <span>
          {{ t('journalDebitTotal') }}:
          <span class="font-mono tabular-nums">{{ formatCents(totals.debit) }}</span>
        </span>
        <span>
          {{ t('journalCreditTotal') }}:
          <span class="font-mono tabular-nums">{{ formatCents(totals.credit) }}</span>
        </span>
        <span
          data-testid="journal-balance-status"
          class="rounded-full px-2 py-0.5 text-xs font-medium"
          :class="totals.balanced ? 'bg-positive-bg text-positive' : 'bg-danger-bg text-destructive'"
        >
          {{ totals.balanced ? t('journalBalanced') : t('journalNotBalanced') }}
        </span>
      </div>

      <div class="mt-5 flex flex-wrap gap-2">
        <button
          type="submit"
          data-testid="save-journal"
          class="inline-flex h-10 items-center justify-center rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground disabled:opacity-60"
          :disabled="busy"
        >
          {{ t('journalSave') }}
        </button>
        <button
          type="button"
          data-testid="cancel-journal"
          class="inline-flex h-10 items-center justify-center rounded-md border border-border bg-card px-4 text-sm font-medium"
          @click="closeEditor"
        >
          {{ t('journalCancel') }}
        </button>
      </div>
    </form>

    <p v-if="loading" class="mt-6 text-sm text-muted-foreground">{{ t('journalsLoading') }}</p>

    <div v-else class="mt-6 grid gap-6 lg:grid-cols-[22rem_minmax(0,1fr)]">
      <section class="rounded-lg border border-border bg-card" :aria-labelledby="'journal-list-heading'">
        <h2 id="journal-list-heading" class="border-b border-border px-4 py-3 text-lg font-semibold">
          {{ t('journalsListHeading') }}
        </h2>
        <form class="space-y-2 border-b border-border px-4 py-3" @submit.prevent="applyJournalFilters">
          <input
            v-model="search"
            type="search"
            data-testid="journal-search"
            :placeholder="t('journalsSearchPlaceholder')"
            class="w-full rounded-md border border-border bg-card px-3 py-2 text-sm"
          />
          <div class="flex gap-2">
            <select v-model="statusFilter" data-testid="journal-status-filter" class="min-w-0 flex-1 rounded-md border border-border bg-card px-3 py-2 text-sm">
              <option value="">{{ t('journalsAllStatuses') }}</option>
              <option value="draft">{{ t('journalStatusDraft') }}</option>
              <option value="posted">{{ t('journalStatusPosted') }}</option>
              <option value="voided">{{ t('journalStatusVoided') }}</option>
            </select>
            <button type="submit" class="rounded-md border border-border px-3 py-2 text-sm">{{ t('submit') }}</button>
          </div>
        </form>
        <p v-if="!journals.length" class="px-4 py-6 text-sm text-muted-foreground">
          {{ t('journalsEmpty') }}
        </p>
        <ul v-else class="divide-y divide-border" data-testid="journal-list">
          <li v-for="entry in journals" :key="entry.id">
            <button
              type="button"
              data-testid="journal-row"
              class="flex w-full flex-col gap-1 px-4 py-3 text-left text-sm hover:bg-muted"
              :class="selectedId === entry.id ? 'bg-muted' : ''"
              @click="selectEntry(entry.id)"
            >
              <span class="flex items-center justify-between gap-2">
                <span class="font-medium">{{ entry.entry_no }}</span>
                <span class="rounded-full px-2 py-0.5 text-xs" :class="statusClass(entry)">
                  {{ statusOf(entry) }}
                </span>
              </span>
              <span class="text-xs text-muted-foreground">
                {{ entry.date }}<template v-if="entry.memo"> · {{ entry.memo }}</template>
              </span>
            </button>
          </li>
        </ul>
        <div v-if="listMeta && listMeta.total_pages > 1" class="flex items-center justify-between gap-2 border-t border-border px-4 py-3 text-sm" data-testid="journal-pagination">
          <button
            type="button"
            data-testid="journal-previous"
            class="inline-flex h-9 items-center justify-center rounded-md border border-border px-3 text-sm font-medium disabled:opacity-60"
            :disabled="listMeta.page <= 1 || listLoading"
            @click="changeJournalPage(listMeta.page - 1)"
          >
            {{ t('journalsPrevious') }}
          </button>
          <span class="text-xs text-muted-foreground">{{ t('journalsPageOf', { page: listMeta.page, pages: listMeta.total_pages }) }}</span>
          <button
            type="button"
            data-testid="journal-next"
            class="inline-flex h-9 items-center justify-center rounded-md border border-border px-3 text-sm font-medium disabled:opacity-60"
            :disabled="listMeta.page >= listMeta.total_pages || listLoading"
            @click="changeJournalPage(listMeta.page + 1)"
          >
            {{ t('journalsNext') }}
          </button>
        </div>
      </section>

      <section class="rounded-lg border border-border bg-card p-5" :aria-labelledby="'journal-detail-heading'">
        <h2 id="journal-detail-heading" class="text-lg font-semibold">{{ t('journalDetailHeading') }}</h2>
        <p v-if="detailLoading" class="mt-3 text-sm text-muted-foreground">
          {{ t('journalDetailLoading') }}
        </p>
        <div v-else-if="detail" class="mt-3" data-testid="journal-detail">
          <div class="flex flex-wrap items-start justify-between gap-3">
            <div>
              <p class="text-base font-semibold">{{ detail.entry_no }}</p>
              <p class="mt-1 text-sm text-muted-foreground">
                {{ detail.date }} · {{ t('journalDetailRevision', { revision: detail.revision }) }}
              </p>
            </div>
            <span class="rounded-full px-2 py-0.5 text-xs" :class="entryStatusClass(detail)">
              {{ statusOf(detail) }}
            </span>
          </div>
          <p v-if="detail.memo" class="mt-3 text-sm">{{ detail.memo }}</p>

          <div class="mt-4 overflow-x-auto rounded-md border border-border">
            <table class="w-full text-left text-sm" data-testid="journal-lines">
              <thead class="bg-muted">
                <tr>
                  <th class="px-3 py-2 font-medium">{{ t('journalLineAccount') }}</th>
                  <th class="px-3 py-2 font-medium">{{ t('journalLineMemo') }}</th>
                  <th class="px-3 py-2 text-right font-medium">{{ t('journalLineDebit') }}</th>
                  <th class="px-3 py-2 text-right font-medium">{{ t('journalLineCredit') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="line in detail.lines" :key="line.id" class="border-t border-border">
                  <td class="px-3 py-2">{{ accountLabel(line.account_id) }}</td>
                  <td class="px-3 py-2">{{ line.memo }} <RouterLink v-if="line.debit_cents > 0 && accounts.some((account) => account.id === line.account_id && account.subtype === 'fixed_asset')" :to="{ name: 'accounting-assets-create', params: { company: slug }, query: { source_type: 'journal_line', source_id: line.id } }" class="ml-2 text-primary underline">Create asset record</RouterLink></td>
                  <td class="px-3 py-2 text-right font-mono tabular-nums">
                    {{ line.debit_cents ? formatCents(line.debit_cents) : '—' }}
                  </td>
                  <td class="px-3 py-2 text-right font-mono tabular-nums">
                    {{ line.credit_cents ? formatCents(line.credit_cents) : '—' }}
                  </td>
                </tr>
              </tbody>
              <tfoot class="border-t border-border bg-muted">
                <tr>
                  <th class="px-3 py-2 text-left font-medium" colspan="2">
                    {{ t('journalTotals') }}
                  </th>
                  <th class="px-3 py-2 text-right font-mono tabular-nums">
                    {{ formatCents(detailTotals.debit) }}
                  </th>
                  <th class="px-3 py-2 text-right font-mono tabular-nums">
                    {{ formatCents(detailTotals.credit) }}
                  </th>
                </tr>
              </tfoot>
            </table>
          </div>

          <section v-if="detail.audit_trail" class="mt-6 rounded-lg border border-border p-4">
            <h3 class="text-lg font-semibold">Audit trail</h3>
            <p v-if="detail.audit_trail.length === 0" class="mt-2 text-sm text-muted-foreground">No audit events recorded yet.</p>
            <ol v-else class="mt-2 space-y-3">
              <li v-for="event in detail.audit_trail" :key="event.sequence" class="border-l-2 border-border pl-3">
                <p class="text-sm font-medium">#{{ event.sequence }} {{ event.action }} <time class="text-muted-foreground">{{ event.occurred_at }}</time></p>
                <p class="text-sm text-muted-foreground">{{ event.actor || 'System' }}<template v-if="event.actor_ip"> · {{ event.actor_ip }}</template></p>
                <details>
                  <summary class="cursor-pointer text-sm">Payload</summary>
                  <pre class="max-h-64 overflow-auto text-xs">{{ JSON.stringify(event.payload, null, 2) }}</pre>
                </details>
              </li>
            </ol>
          </section>

          <div class="mt-4 flex flex-wrap gap-2">
            <RouterLink
              :to="{ name: 'recurring-journal-create', params: { company: slug }, query: { from: String(detail.id) } }"
              data-testid="memorize-journal"
              class="inline-flex h-10 items-center justify-center rounded-md border border-border bg-card px-4 text-sm font-medium"
            >
              {{ t('journalMemorize') }}
            </RouterLink>
            <button
              v-if="!detail.posted && !detail.voided"
              type="button"
              data-testid="edit-journal"
              class="inline-flex h-10 items-center justify-center rounded-md border border-border bg-card px-4 text-sm font-medium"
              @click="openEdit"
            >
              {{ t('journalEdit') }}
            </button>
            <button
              v-if="!detail.posted && !detail.voided"
              type="button"
              data-testid="post-journal"
              class="inline-flex h-10 items-center justify-center rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground disabled:opacity-60"
              :disabled="busy"
              @click="requestAction('post')"
            >
              {{ t('journalPost') }}
            </button>
            <button
              v-if="detail.posted && !detail.voided"
              type="button"
              data-testid="void-journal"
              class="inline-flex h-10 items-center justify-center rounded-md border border-destructive px-4 text-sm font-medium text-destructive disabled:opacity-60"
              :disabled="busy"
              @click="requestAction('void')"
            >
              {{ t('journalVoid') }}
            </button>
            <button
              v-if="detail.posted && !detail.voided"
              type="button"
              data-testid="reverse-journal"
              class="inline-flex h-10 items-center justify-center rounded-md border border-border bg-card px-4 text-sm font-medium disabled:opacity-60"
              :disabled="busy"
              @click="requestAction('reverse')"
            >
              {{ t('journalReverse') }}
            </button>
          </div>

          <div
            v-if="pendingAction"
            class="mt-4 rounded-md border border-destructive bg-danger-bg p-4"
            data-testid="action-confirm"
          >
            <p class="text-sm font-medium">
              {{ pendingAction.action === 'void' ? t('journalConfirmVoid') : t('journalConfirmReverse') }}
            </p>
            <div class="mt-3 flex flex-wrap gap-2">
              <button
                type="button"
                data-testid="action-confirm-yes"
                class="inline-flex h-10 items-center justify-center rounded-md bg-destructive px-4 text-sm font-medium text-primary-foreground disabled:opacity-60"
                :disabled="busy"
                @click="runAction(pendingAction.action)"
              >
                {{ t('journalConfirmYes') }}
              </button>
              <button
                type="button"
                data-testid="action-confirm-no"
                class="inline-flex h-10 items-center justify-center rounded-md border border-border bg-card px-4 text-sm font-medium"
                @click="pendingAction = null"
              >
                {{ t('journalConfirmNo') }}
              </button>
            </div>
          </div>
          <AttachmentsPanel class="mt-4" :slug="slug" document-type="journal_entry" :document-id="detail.id" />
        </div>
        <p v-else class="mt-3 text-sm text-muted-foreground">{{ t('journalsSelectHint') }}</p>
      </section>
    </div>
  </AppShell>
</template>
