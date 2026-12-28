<script setup lang="ts">
import UiAccountCombo from '@/components/ui/UiAccountCombo'
import {
  formAccountOptions,
  type FormAccountOption,
  formReferenceOptions,
  formContactOptions,
  type FormContactOption,
  type ClassificationRow,
  type LocationRow,
  type ReferenceListsApi,
} from '@/reference/api'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  centsToDecimalString,
  formatCents,
  parseDecimalToCents,
  todayDateString,
  type AccountingApi,
} from '@/accounting/api'
import {
  BankingApiError,
  bankingApi,
  type BankingApi,
  type DepositAccountLineInput,
  type DepositDetail,
  type DepositLine,
  type DepositWritePayload,
  type DepositReceiptOption,
  type DepositReceiptExportFormat,
} from '@/banking/api'
import { contactsApi, type ContactRecord, type ContactsApi } from '@/contacts/api'
import type { EditLocksApi } from '@/editlock/api'
import { useServerEditLock } from '@/editlock/useEditLock'
import UiBadge from '@/components/ui/UiBadge.vue'
import UiActionMenu from '@/components/ui/UiActionMenu.vue'
import UiIcon from '@/components/ui/UiIcon.vue'
import UiRecordDrawer from '@/components/ui/UiRecordDrawer.vue'
import { useCompanyFeatures } from '@/companies/features'
import AttachmentsPanel from '@/components/AttachmentsPanel.vue'
import Notice from '@/components/Notice.vue'
import ClassSelect from '@/reference/ClassSelect.vue'
import { vAmount } from '@/components/ui/amountInput'
import { formatDate } from '@/format'

const props = withDefaults(defineProps<{
  open: boolean
  slug: string
  mode: 'show' | 'create' | 'edit'
  depositId?: number
  fromId?: number
  routeLinks?: boolean
  api?: BankingApi
  accounts?: Pick<AccountingApi, 'listAllAccounts'>
  contacts?: Pick<ContactsApi, 'listContacts'>
  lists?: Pick<ReferenceListsApi, 'get'>
  locks?: EditLocksApi
}>(), {
  routeLinks: false,
})

const emit = defineEmits<{
  close: []
  navigate: [target: { mode: 'show' | 'create' | 'edit'; id?: number; fromId?: number }]
  saved: [deposit: DepositDetail]
  updated: [deposit: DepositDetail]
  deleted: [id: number]
}>()

const api = props.api ?? bankingApi
const directory = props.contacts ?? contactsApi
const reference = props.lists ?? formReferenceOptions('deposits', () => (props.depositId ? String(props.depositId) : undefined))
const { t } = useI18n()

const slugRef = computed(() => props.slug)
const companyFeatures = useCompanyFeatures(slugRef)
void companyFeatures.load()

const isCreate = computed(() => props.mode === 'create')
const isEdit = computed(() => props.mode === 'edit')
const isShow = computed(() => props.mode === 'show')
const isForm = computed(() => isCreate.value || isEdit.value)

const lock = useServerEditLock({
  locks: props.locks,
  onError: (err) => {
    errorText.value = err instanceof Error ? err.message : t('documentUnexpectedError')
  },
})

interface ManualLine {
  key: number
  account_id: number | null
  contact_id: number | null
  description: string
  amount: string
  class_id: number | null
  location_id: number | null
  fund_id: number | null
}

interface ReceiptRow {
  source: 'sales' | 'customer'
  id: number
  number: string
  date: string
  contact: string
  payment: string
  reference: string
  amountCents: number
  selected: boolean
}

let nextLineKey = 0

function blankLine(): ManualLine {
  nextLineKey += 1
  return { key: nextLineKey, account_id: null, contact_id: null, description: '', amount: '', class_id: null, location_id: null, fund_id: null }
}

const current = ref<DepositDetail | null>(null)
const accounts = ref<FormAccountOption[]>([])
const contacts = ref<FormContactOption[]>([])
const classes = ref<ClassificationRow[]>([])
const locations = ref<LocationRow[]>([])
const loading = ref(false)
const busy = ref(false)
const errorText = ref('')
const loadError = ref('')
const statusText = ref('')

const formBank = ref<number | null>(null)
const formNumber = ref('')
const formDate = ref(todayDateString())
const formMemo = ref('')
const formManualLines = ref<ManualLine[]>([])
const receiptRows = ref<ReceiptRow[]>([])
const receiptsLoading = ref(false)
const receiptsError = ref('')
const formError = ref('')
const homeCurrency = ref('')

const selectableAccounts = computed(() =>
  [...accounts.value].sort((a, b) =>
    a.code.localeCompare(b.code, undefined, { numeric: true }) || a.name.localeCompare(b.name)),
)
const bankAccounts = computed(() =>
  selectableAccounts.value.filter((account) => account.active && account.subtype === 'bank'),
)
const bankOptions = computed(() =>
  selectableAccounts.value.filter((account) =>
    account.subtype === 'bank' && (account.active || account.id === formBank.value)),
)
const foreignBank = computed(() => {
  const currency = accounts.value.find((row) => row.id === formBank.value)?.currency_code
  return Boolean(currency && homeCurrency.value && currency !== homeCurrency.value)
})

const drawerTitle = computed(() => {
  if (isCreate.value) return t('depositsCreateHeading')
  if (isEdit.value) return current.value ? `${t('depositsEditHeading')} ${current.value.deposit_no}` : t('depositsEditHeading')
  return current.value ? `Deposit ${current.value.deposit_no}` : t('depositsTitle')
})

const drawerSubtitle = computed(() => {
  if (isShow.value && current.value) {
    return [formatDate(current.value.deposit_date), current.value.bank_account_name].filter(Boolean).join(' · ')
  }
  if (isCreate.value && props.fromId) return 'Duplicated deposit'
  return t('depositsTitle')
})

const receiptColumns = [
  { key: 'date', label: 'depositsReceiptsColDate' },
  { key: 'number', label: 'depositsReceiptsColNumber' },
  { key: 'contact', label: 'depositsReceiptsColFrom' },
  { key: 'payment', label: 'depositsReceiptsColPayment' },
  { key: 'reference', label: 'depositsReceiptsColRef' },
  { key: 'amountCents', label: 'depositsReceiptsColAmount' },
] as const
type ReceiptSort = (typeof receiptColumns)[number]['key']
const receiptSort = ref<ReceiptSort>('date')
const receiptDescending = ref(false)
const exportingReceipts = ref(false)
const receiptExportFormats = [{ value: 'pdf', label: 'PDF' }, { value: 'csv', label: 'CSV' }, { value: 'xlsx', label: 'Excel' }] as const

const sortedReceipts = computed(() => [...receiptRows.value].sort((a, b) => {
  const left = a[receiptSort.value]
  const right = b[receiptSort.value]
  const order = typeof left === 'number' && typeof right === 'number'
    ? left - right
    : String(left).toLowerCase().localeCompare(String(right).toLowerCase())
  return receiptDescending.value ? -order : order
}))

function sortReceipts(key: ReceiptSort) {
  receiptDescending.value = receiptSort.value === key && !receiptDescending.value
  receiptSort.value = key
}

async function downloadReceiptExport(format: DepositReceiptExportFormat) {
  if (!api.exportDepositReceipts) return
  exportingReceipts.value = true
  receiptsError.value = ''
  try {
    const file = await api.exportDepositReceipts(props.slug, format, {
      deposit_id: current.value?.id,
      bank_account_id: formBank.value ?? undefined,
      date: formDate.value,
      rows: sortedReceipts.value.map(({ source, id, selected }) => ({ source, id, selected })),
    })
    const url = URL.createObjectURL(file.blob)
    const anchor = document.createElement('a')
    anchor.href = url
    anchor.download = file.filename
    anchor.click()
    setTimeout(() => URL.revokeObjectURL(url), 0)
  } catch (err) {
    receiptsError.value = describe(err)
  } finally {
    exportingReceipts.value = false
  }
}

const selectedReceipts = computed(() => receiptRows.value.filter((row) => row.selected))
const allReceiptsSelected = computed(() => receiptRows.value.length > 0 && selectedReceipts.value.length === receiptRows.value.length)

function toggleAllReceipts() {
  const selected = !allReceiptsSelected.value
  for (const row of receiptRows.value) row.selected = selected
}

const manualTotal = computed(() => {
  let total = 0
  for (const line of formManualLines.value) {
    if (!line.account_id && !line.description.trim() && !line.amount.trim()) continue
    const cents = parseDecimalToCents(line.amount)
    total += cents ?? 0
  }
  return total
})

const formTotal = computed(() =>
  selectedReceipts.value.reduce((sum, row) => sum + row.amountCents, 0) + manualTotal.value,
)

function describe(err: unknown): string {
  if (err instanceof BankingApiError) {
    if (err.status === 0) return t('documentNetworkError')
    return err.message || t('documentUnexpectedError')
  }
  if (err instanceof Error && err.message) return err.message
  return t('documentUnexpectedError')
}

async function perform(fn: () => Promise<void>): Promise<boolean> {
  if (busy.value) return false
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

function accountLabel(id: number | null | undefined): string {
  const account = accounts.value.find((row) => row.id === id)
  return account ? `${account.code} — ${account.name}` : '—'
}

async function loadContacts(): Promise<FormContactOption[]> {
  if (!props.contacts) return formContactOptions(props.slug, 'deposits', props.depositId ? String(props.depositId) : undefined)
  const items: ContactRecord[] = []
  const seen = new Set<number>()
  let after: number | undefined
  for (let page = 0; page < 100; page += 1) {
    const result = await directory.listContacts(props.slug, {
      active: true,
      limit: 100,
      ...(after === undefined ? {} : { after }),
    })
    for (const contact of result.items) {
      if (!seen.has(contact.id)) {
        seen.add(contact.id)
        items.push(contact)
      }
    }
    if (result.next_after === null || result.next_after === undefined) break
    after = result.next_after
  }
  return items
}

async function loadDirectory(): Promise<void> {
  const idArg = props.depositId ? String(props.depositId) : undefined
  const [accountList, contactList, classList, locationList] = await Promise.all([
    props.accounts?.listAllAccounts(props.slug) ?? formAccountOptions(props.slug, 'deposits', idArg),
    loadContacts(),
    reference.get<ClassificationRow>(props.slug, 'classifications'),
    reference.get<LocationRow>(props.slug, 'locations'),
  ])
  accounts.value = accountList
  contacts.value = contactList
  classes.value = classList.items.filter((row) => !props.lists || row.is_active)
  locations.value = locationList.items.filter((row) => !props.lists || row.is_active)
}

function receiptRowFromPicker(item: DepositReceiptOption): ReceiptRow {
  return {
    source: item.source,
    id: item.id,
    number: item.receipt_no,
    date: item.receipt_date,
    contact: item.contact_name,
    payment: item.payment_method,
    amountCents: item.amount_cents,
    reference: item.reference,
    selected: item.included,
  }
}

function receiptRowFromLine(line: DepositLine, source: 'sales' | 'customer'): ReceiptRow {
  return {
    source,
    id: (source === 'sales' ? line.sales_receipt_id : line.customer_receipt_id) ?? 0,
    number: (source === 'sales' ? line.sales_receipt_no : line.receipt_no) || line.description,
    date: '',
    contact: contacts.value.find((row) => row.id === line.contact_id)?.display_name ?? '',
    payment: '',
    reference: '',
    amountCents: line.amount_cents,
    selected: true,
  }
}

async function loadReceipts(detail: DepositDetail | null): Promise<void> {
  receiptsLoading.value = true
  receiptsError.value = ''
  const rows = new Map<string, ReceiptRow>()
  try {
    const page = await api.listDepositReceipts(props.slug, detail?.id)
    homeCurrency.value = page.company_currency_code
    if (!detail) formDate.value = page.today
    for (const item of page.items) {
      rows.set(`${item.source}:${item.id}`, receiptRowFromPicker(item))
    }
  } catch (err) {
    receiptsError.value = describe(err)
  }
  for (const line of detail?.lines ?? []) {
    const source = line.sales_receipt_id ? 'sales' : line.customer_receipt_id ? 'customer' : ''
    const id = line.sales_receipt_id || line.customer_receipt_id || 0
    if (!source || !id) continue
    const key = `${source}:${id}`
    if (!rows.has(key)) rows.set(key, receiptRowFromLine(line, source))
    const row = rows.get(key)
    if (row) row.selected = true
  }
  receiptRows.value = [...rows.values()].sort((a, b) => a.date.localeCompare(b.date) || a.id - b.id)
  receiptsLoading.value = false
}

function resetForm(): void {
  formBank.value = bankAccounts.value.find((account) => account.active)?.id ?? null
  formNumber.value = ''
  formDate.value = todayDateString()
  formMemo.value = ''
  formManualLines.value = [blankLine()]
  formError.value = ''
}

function lineToDraft(line: DepositLine): ManualLine {
  nextLineKey += 1
  return {
    key: nextLineKey,
    account_id: line.account_id || null,
    contact_id: line.contact_id || null,
    description: line.description,
    amount: centsToDecimalString(line.amount_cents),
    class_id: line.class_id || null,
    location_id: line.location_id || null,
    fund_id: line.fund_id || null,
  }
}

function copyDeposit(detail: DepositDetail): void {
  formBank.value = detail.bank_account_id || null
  formMemo.value = detail.memo
  const manual = detail.lines.filter((line) => !line.sales_receipt_id && !line.customer_receipt_id)
  formManualLines.value = manual.length ? manual.map(lineToDraft) : [blankLine()]
}

function populateForm(detail: DepositDetail): void {
  copyDeposit(detail)
  formNumber.value = detail.deposit_no
  formDate.value = detail.deposit_date
  formError.value = ''
  void loadReceipts(detail)
}

let loadGeneration = 0

async function loadState(): Promise<void> {
  const generation = ++loadGeneration
  const stale = () => generation !== loadGeneration
  errorText.value = ''
  statusText.value = ''
  loadError.value = ''
  formError.value = ''
  await lock.release()
  if (stale()) return
  current.value = null
  receiptSort.value = 'date'
  receiptDescending.value = false
  receiptRows.value = []
  receiptsError.value = ''
  if (!props.open) {
    loading.value = false
    return
  }
  loading.value = true
  if (isCreate.value) {
    try {
      await loadDirectory()
      if (stale()) return
      resetForm()
      if (props.fromId && Number.isSafeInteger(props.fromId) && props.fromId > 0) {
        try {
          copyDeposit(await api.getDeposit(props.slug, props.fromId))
        } catch (err) {
          if (!(err instanceof BankingApiError && err.status === 404)) throw err
        }
      }
      await loadReceipts(null)
    } catch (err) {
      if (stale()) return
      loadError.value = describe(err)
    }
    if (!stale()) loading.value = false
    return
  }
  if (!props.depositId) {
    loadError.value = t('depositsLoadFailed')
    loading.value = false
    return
  }
  try {
    const [detail] = await Promise.all([
      api.getDeposit(props.slug, props.depositId),
      loadDirectory().catch((err) => {
        if (isEdit.value) throw err
      }),
    ])
    if (stale()) return
    current.value = detail
    if (isEdit.value) {
      if (detail.status === 'voided') {
        errorText.value = t('depositsActionFailed')
      } else {
        populateForm(detail)
        await lock.begin(props.slug, 'deposits', detail.record_id)
      }
    }
  } catch (err) {
    if (stale()) return
    loadError.value = describe(err)
  }
  if (!stale()) loading.value = false
}

watch(
  () => [props.open, props.slug, props.mode, props.depositId, props.fromId] as const,
  () => { void loadState() },
  { immediate: true },
)

function addManualLine(): void {
  formManualLines.value = [...formManualLines.value, blankLine()]
}

function removeManualLine(index: number): void {
  formManualLines.value = formManualLines.value.filter((_, position) => position !== index)
}

function buildPayload(post: boolean): DepositWritePayload | null {
  formError.value = ''
  if (!formBank.value) {
    formError.value = t('depositsRequiredBank')
    return null
  }
  if (!/^\d{4}-\d{2}-\d{2}$/.test(formDate.value.trim())) {
    formError.value = t('depositsRequiredDate')
    return null
  }
  if (foreignBank.value && selectedReceipts.value.length) {
    formError.value = 'A foreign-currency deposit cannot batch Undeposited Funds receipts.'
    return null
  }
  const lines: DepositWritePayload['lines'] = selectedReceipts.value.map((row) =>
    row.source === 'sales' ? { sales_receipt_id: row.id } : { customer_receipt_id: row.id })
  for (const line of formManualLines.value) {
    if (!line.account_id && !line.description.trim() && !line.amount.trim()) continue
    if (!line.account_id) {
      formError.value = t('depositsRequiredLines')
      return null
    }
    const cents = parseDecimalToCents(line.amount)
    if (cents === null || cents === 0) {
      formError.value = t('depositsInvalidAmount')
      return null
    }
    const row: DepositAccountLineInput = {
      account_id: line.account_id,
      description: line.description.trim(),
      amount_cents: cents,
    }
    if (line.contact_id) row.contact_id = line.contact_id
    if (line.class_id) row.class_id = line.class_id
    if (line.location_id) row.location_id = line.location_id
    if (line.fund_id) row.fund_id = line.fund_id
    lines.push(row)
  }
  if (lines.length === 0) {
    formError.value = t('depositsRequiredLines')
    return null
  }
  if (formTotal.value === 0) {
    formError.value = t('depositsZeroTotal')
    return null
  }
  const payload: DepositWritePayload = {
    bank_account_id: formBank.value,
    deposit_date: formDate.value.trim(),
    memo: formMemo.value.trim(),
    lines,
  }
  if (formNumber.value.trim()) payload.deposit_no = formNumber.value.trim()
  if (post) payload.post = true
  return payload
}

async function save(post: boolean): Promise<void> {
  if (loading.value || loadError.value) return
  if (busy.value || lock.blocked.value) return
  const payload = isEdit.value && current.value ? buildPayload(false) : buildPayload(post)
  if (!payload) return
  const editing = current.value
  await perform(async () => {
    const saved = isEdit.value && editing
      ? await api.updateDeposit(props.slug, editing.id, payload, lock.credentials.value)
      : await api.createDeposit(props.slug, payload)
    statusText.value = t(isEdit.value ? 'depositsUpdated' : 'depositsDraftSaved', { no: saved.deposit_no })
    emit('saved', saved)
    emit('navigate', { mode: 'show', id: saved.id })
  })
}

async function withActionLease(recordId: string | undefined, run: () => Promise<void>): Promise<void> {
  if (recordId) {
    const claimed = await lock.begin(props.slug, 'deposits', recordId)
    if (!claimed) {
      errorText.value = lock.message.value
      return
    }
  }
  try {
    await run()
  } finally {
    await lock.release()
  }
}

async function runAction(action: 'post' | 'void' | 'delete'): Promise<void> {
  const deposit = current.value
  if (!deposit) return
  if (action === 'void' && !window.confirm(t('depositsConfirmVoid', { no: deposit.deposit_no }))) return
  if (action === 'delete' && !window.confirm(t('depositsConfirmDelete', { no: deposit.deposit_no }))) return
  await withActionLease(deposit.record_id, async () => {
    await perform(async () => {
      if (action === 'delete') {
        await api.deleteDeposit(props.slug, deposit.id, lock.credentials.value)
        emit('deleted', deposit.id)
        emit('close')
        return
      }
      const saved = await api.runDepositAction(props.slug, deposit.id, action, lock.credentials.value)
      current.value = saved
      statusText.value = t(action === 'post' ? 'depositsPosted' : 'depositsVoided', { no: saved.deposit_no })
      emit('updated', saved)
    })
  })
}

async function handleClose(): Promise<void> {
  await lock.release()
  emit('close')
}
</script>

<template>
  <UiRecordDrawer
    :open="open"
    :label="drawerTitle"
    :title="drawerTitle"
    :subtitle="drawerSubtitle"
    test-id="deposit-drawer"
    @close="handleClose"
  >
    <template v-if="isShow && current" #status>
      <UiBadge :tone="statusTone(current.status)" data-testid="deposit-show-status">{{ statusLabel(current.status) }}</UiBadge>
    </template>

    <template v-if="isShow && current && !loading" #toolbar>
      <div class="flex flex-wrap items-center gap-2">
        <RouterLink
          v-if="routeLinks && current.status !== 'voided'"
          :to="{ name: 'deposits-edit', params: { company: slug, id: current.id } }"
          class="ui-button ui-button-primary ui-button-sm"
          data-testid="deposit-edit"
        >{{ t('depositsEdit') }}</RouterLink>
        <button
          v-else-if="current.status !== 'voided'"
          type="button"
          class="ui-button ui-button-primary ui-button-sm"
          data-testid="deposit-edit"
          @click="emit('navigate', { mode: 'edit', id: current.id })"
        >{{ t('depositsEdit') }}</button>
        <button
          v-if="current.status === 'draft'"
          type="button"
          class="ui-button ui-button-outline ui-button-sm"
          data-testid="deposit-post"
          :disabled="busy"
          @click="runAction('post')"
        >{{ t('depositsPost') }}</button>
        <RouterLink
          v-if="routeLinks"
          :to="{ name: 'deposits-create', params: { company: slug }, query: { from: current.id } }"
          class="ui-button ui-button-outline ui-button-sm"
          data-testid="deposit-duplicate"
        ><UiIcon name="document-duplicate" /> Duplicate</RouterLink>
        <button
          v-else
          type="button"
          class="ui-button ui-button-outline ui-button-sm"
          data-testid="deposit-duplicate"
          @click="emit('navigate', { mode: 'create', fromId: current.id })"
        ><UiIcon name="document-duplicate" /> Duplicate</button>
        <button
          v-if="current.status === 'posted'"
          type="button"
          class="inline-flex min-h-8 items-center justify-center rounded-md border border-destructive px-3 text-sm font-medium text-destructive hover:bg-danger-bg disabled:opacity-60"
          data-testid="deposit-void"
          :disabled="busy"
          @click="runAction('void')"
        >{{ t('depositsVoid') }}</button>
        <button
          v-if="current.status === 'draft'"
          type="button"
          class="inline-flex min-h-8 items-center justify-center rounded-md border border-destructive px-3 text-sm font-medium text-destructive hover:bg-danger-bg disabled:opacity-60"
          data-testid="deposit-delete"
          :disabled="busy"
          @click="runAction('delete')"
        >{{ t('depositsDelete') }}</button>
      </div>
      <span v-if="current.journal_entry_id" class="text-xs text-muted-foreground">{{ t('depositsJournalEntry') }} #{{ current.journal_entry_id }}</span>
    </template>

    <Notice v-if="loadError" kind="error" :message="loadError" class="mb-4" />
    <Notice v-if="errorText" kind="error" :message="errorText" class="mb-4" />
    <Notice v-if="statusText" kind="status" :message="statusText" class="mb-4" />
    <p v-if="loading" class="text-sm text-muted-foreground" role="status">{{ t('depositsLoading') }}</p>

    <section v-else-if="isForm">
      <Notice v-if="formError" kind="error" :message="formError" class="mb-3" />
      <Notice v-if="lock.message.value" kind="error" :message="lock.message.value" class="mb-3" />
      <form class="space-y-5" data-testid="deposit-form" @submit.prevent="save(false)">
        <fieldset :disabled="busy || lock.blocked.value" class="space-y-5">
          <div class="grid gap-4 sm:grid-cols-2">
            <label class="block text-sm">
              <span class="font-medium">{{ t('depositsBankAccount') }}</span>
              <select v-model="formBank" class="ui-field mt-1 px-3 py-2" data-testid="deposit-bank">
                <option :value="null">{{ t('depositsBankPlaceholder') }}</option>
                <option v-for="account in bankOptions" :key="account.id" :value="account.id">{{ account.code }} — {{ account.name }}</option>
              </select>
            </label>
            <label class="block text-sm">
              <span class="font-medium">{{ t('depositsNumber') }}</span>
              <input v-model="formNumber" class="ui-field mt-1 px-3 py-2" data-testid="deposit-number">
            </label>
            <label class="block text-sm">
              <span class="font-medium">{{ t('depositsDate') }}</span>
              <input v-model="formDate" type="date" min="1900-01-01" max="9999-12-31" class="ui-field mt-1 px-3 py-2" data-testid="deposit-date">
            </label>
            <label class="block text-sm">
              <span class="font-medium">{{ t('depositsMemo') }}</span>
              <input v-model="formMemo" class="ui-field mt-1 px-3 py-2" data-testid="deposit-memo">
            </label>
          </div>

          <div>
            <div class="flex flex-wrap items-center justify-between gap-2">
              <h3 class="text-base font-semibold">{{ t('depositsReceiptsHeading') }}</h3>
              <UiActionMenu v-if="!receiptsLoading && sortedReceipts.length && api.exportDepositReceipts"
                :label="t('depositsReceiptsExport')" :caption="t('depositsReceiptsExport')" v-slot="{ close }">
                <button v-for="format in receiptExportFormats" :key="format.value" type="button" class="ui-menu-item"
                  :disabled="exportingReceipts" @click="close(); downloadReceiptExport(format.value)">{{ format.label }}</button>
              </UiActionMenu>
            </div>
            <p class="mt-1 text-sm text-muted-foreground">{{ t('depositsReceiptsIntro') }}</p>
            <Notice v-if="receiptsError" kind="error" :message="receiptsError" class="mt-3" />
            <p v-if="receiptsLoading" class="mt-3 text-sm text-muted-foreground" role="status">{{ t('depositsLoading') }}</p>
            <p v-else-if="receiptRows.length === 0" class="mt-3 text-sm text-muted-foreground">{{ t('depositsReceiptsNone') }}</p>
            <div v-else class="ui-card mt-3 overflow-x-auto min-w-0">
              <table class="ui-table" data-testid="deposit-receipts">
                <thead class="bg-muted"><tr>
                  <th class="px-3 py-2 text-left" scope="col">
                    <input type="checkbox" :checked="allReceiptsSelected" :disabled="foreignBank && !allReceiptsSelected"
                      :aria-label="t('depositsReceiptsSelectAll')" @change="toggleAllReceipts">
                  </th>
                  <th v-for="column in receiptColumns" :key="column.key" scope="col"
                    class="px-3 py-2" :class="column.key === 'amountCents' ? 'text-right' : 'text-left'"
                    :aria-sort="receiptSort === column.key ? (receiptDescending ? 'descending' : 'ascending') : undefined">
                    <button type="button" @click="sortReceipts(column.key)">
                      {{ t(column.label) }}
                      <span v-if="receiptSort === column.key" aria-hidden="true">{{ receiptDescending ? '↓' : '↑' }}</span>
                    </button>
                  </th>
                </tr></thead>
                <tbody class="divide-y divide-border">
                  <tr v-for="row in sortedReceipts" :key="`${row.source}:${row.id}`" :data-testid="`deposit-receipt-${row.id}`">
                    <td class="px-3 py-2 wrap-break-word"><input v-model="row.selected" type="checkbox" :disabled="foreignBank && !row.selected" :aria-label="row.number"></td>
                    <td class="px-3 py-2 wrap-break-word">{{ formatDate(row.date) || '—' }}</td>
                    <td class="px-3 py-2 font-mono wrap-break-word">{{ row.number }}</td>
                    <td class="px-3 py-2 wrap-break-word">{{ row.contact || '—' }}</td>
                    <td class="px-3 py-2 wrap-break-word">{{ row.payment || '—' }}</td>
                    <td class="px-3 py-2 wrap-break-word">{{ row.reference || '—' }}</td>
                    <td class="px-3 py-2 text-right font-mono whitespace-nowrap tabular-nums">{{ formatCents(row.amountCents) }}</td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>

          <div class="space-y-3">
            <div class="flex items-center justify-between">
              <div>
                <h3 class="text-base font-semibold">{{ t('depositsOtherHeading') }}</h3>
                <p class="text-sm text-muted-foreground">{{ t('depositsOtherIntro') }}</p>
              </div>
              <button type="button" class="ui-button ui-button-outline ui-button-sm" data-testid="deposit-add-line" @click="addManualLine">{{ t('depositsAddLine') }}</button>
            </div>
            <div v-for="(line, index) in formManualLines" :key="line.key" class="ui-card p-3">
              <div class="grid gap-3 sm:grid-cols-2">
                <label class="block text-xs min-w-0">
                  <span>{{ t('depositsLineAccount') }}</span>
                  <UiAccountCombo
                    v-model="line.account_id"
                    :options="selectableAccounts.map((account) => ({ value: account.id, label: `${account.code} — ${account.name}` }))"
                    :placeholder="t('depositsLineAccountPlaceholder')"
                    :aria-label="t('depositsLineAccountPlaceholder')"
                    :data-testid="index === 0 ? 'deposit-line-account' : undefined"
                    clearable
                  />
                </label>
                <label class="block text-xs min-w-0">
                  <span>{{ t('depositsLineDescription') }}</span>
                  <input v-model="line.description" class="ui-field mt-1 px-2 py-1.5" :data-testid="index === 0 ? 'deposit-line-description' : undefined">
                </label>
                <label class="block text-xs">
                  <span>{{ t('depositsLineAmount') }}</span>
                  <input v-amount v-model="line.amount" inputmode="decimal" class="ui-field mt-1 px-2 py-1.5" :data-testid="index === 0 ? 'deposit-line-amount' : undefined">
                </label>
                <label class="block text-xs">
                  <span>{{ t('depositsLineContact') }}</span>
                  <select v-model="line.contact_id" class="ui-field mt-1 px-2 py-1.5">
                    <option :value="null">{{ t('depositsLineContactPlaceholder') }}</option>
                    <option v-for="contact in contacts" :key="contact.id" :value="contact.id">{{ contact.display_name }}</option>
                  </select>
                </label>
                <label v-if="companyFeatures.enabled('features_classes')" class="block text-xs">
                  <span>{{ t('documentLineClass') }}</span>
                  <ClassSelect :slug="props.slug" v-model="line.class_id" class="ui-field mt-1 px-2 py-1.5" :data-testid="index === 0 ? 'deposit-line-class' : undefined" @created="classes.push($event)">
                    <option :value="null">{{ t('documentLineNone') }}</option>
                    <option v-for="option in classes" :key="option.id" :value="option.id">{{ option.name }}</option>
                  </ClassSelect>
                </label>
                <label v-if="companyFeatures.enabled('features_locations')" class="block text-xs">
                  <span>{{ t('documentLineLocation') }}</span>
                  <select v-model="line.location_id" class="ui-field mt-1 px-2 py-1.5" :data-testid="index === 0 ? 'deposit-line-location' : undefined">
                    <option :value="null">{{ t('documentLineNone') }}</option>
                    <option v-for="option in locations" :key="option.id" :value="option.id">{{ option.name }}</option>
                  </select>
                </label>
                <div class="flex items-end justify-end text-xs sm:col-span-2">
                  <button type="button" class="ui-button ui-button-outline ui-button-sm" @click="removeManualLine(index)">{{ t('depositsRemoveLine') }}</button>
                </div>
              </div>
            </div>
          </div>

          <div class="flex justify-end text-sm font-semibold">
            {{ t('depositsTotal') }}: <span class="ml-2 font-mono" data-testid="deposit-total">{{ formatCents(formTotal) }}</span>
          </div>

          <div class="flex flex-wrap gap-3">
            <button type="submit" class="ui-button ui-button-primary" data-testid="deposit-save">
              {{ isEdit ? t('depositsSave') : t('depositsSaveDraft') }}
            </button>
            <button v-if="!isEdit" type="button" class="ui-button ui-button-outline" data-testid="deposit-save-post" @click="save(true)">
              {{ t('depositsSaveAndPost') }}
            </button>
            <button
              type="button"
              class="ui-button ui-button-outline"
              @click="isEdit && current ? emit('navigate', { mode: 'show', id: current.id }) : handleClose()"
            >
              {{ t('depositsCancel') }}
            </button>
          </div>
        </fieldset>
      </form>
    </section>

    <section v-else-if="current" class="space-y-4" data-testid="deposit-show">
      <dl class="grid gap-3 rounded-xl border border-border bg-muted/40 p-4 text-sm sm:grid-cols-2">
        <div>
          <dt class="text-xs text-muted-foreground">{{ t('depositsColDate') }}</dt>
          <dd class="mt-0.5 font-medium">{{ formatDate(current.deposit_date) }}</dd>
        </div>
        <div class="min-w-0">
          <dt class="text-xs text-muted-foreground">{{ t('depositsColBank') }}</dt>
          <dd class="mt-0.5 font-medium break-words">{{ current.bank_account_name }}</dd>
        </div>
        <div v-if="current.memo" class="min-w-0 sm:col-span-2">
          <dt class="text-xs text-muted-foreground">{{ t('depositsColMemo') }}</dt>
          <dd class="mt-0.5 break-words">{{ current.memo }}</dd>
        </div>
      </dl>

      <div class="ui-card overflow-x-auto min-w-0">
        <table class="ui-table">
          <thead class="bg-muted"><tr>
            <th class="px-4 py-2 text-left">{{ t('depositsLineAccount') }}</th>
            <th class="px-4 py-2 text-left">{{ t('depositsLineDescription') }}</th>
            <th class="px-4 py-2 text-right">{{ t('depositsLineAmount') }}</th>
            <th v-if="companyFeatures.enabled('features_classes')" class="px-4 py-2 text-left">{{ t('documentLineClass') }}</th>
            <th v-if="companyFeatures.enabled('features_locations')" class="px-4 py-2 text-left">{{ t('documentLineLocation') }}</th>
          </tr></thead>
          <tbody class="divide-y divide-border">
            <tr v-for="line in current.lines" :key="line.id">
              <td class="px-4 py-2 wrap-break-word">{{ line.sales_receipt_id ? `${t('depositsReceiptsColNumber')} ${line.sales_receipt_no || ''}` : line.customer_receipt_id ? `${t('depositsReceiptsColNumber')} ${line.receipt_no || ''}` : accountLabel(line.account_id) }}</td>
              <td class="px-4 py-2 wrap-break-word">{{ line.description || '—' }}</td>
              <td class="px-4 py-2 text-right font-mono whitespace-nowrap tabular-nums">{{ formatCents(line.amount_cents) }}</td>
              <td v-if="companyFeatures.enabled('features_classes')" class="px-4 py-2 wrap-break-word">{{ classes.find((row) => row.id === line.class_id)?.name || '—' }}</td>
              <td v-if="companyFeatures.enabled('features_locations')" class="px-4 py-2 wrap-break-word">{{ locations.find((row) => row.id === line.location_id)?.name || '—' }}</td>
            </tr>
          </tbody>
        </table>
      </div>

      <AttachmentsPanel :slug="slug" document-type="deposit" :document-id="current.id" />
    </section>

    <template v-if="isShow && current && !loading" #footer>
      <span class="text-xs text-muted-foreground">{{ (current.lines ?? []).length }} {{ (current.lines ?? []).length === 1 ? 'line' : 'lines' }}</span>
      <p class="text-sm font-semibold">{{ t('depositsTotal') }}: <span class="ml-2 font-mono tabular-nums">{{ formatCents(current.amount_cents) }}</span></p>
    </template>
  </UiRecordDrawer>
</template>
