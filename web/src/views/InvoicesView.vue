<script setup lang="ts">
import DocumentPrintButton from '@/components/DocumentPrintButton.vue'
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import {
  accountingApi,
  centsToDecimalString,
  formatCents,
  parseDecimalToCents,
  todayDateString,
  type AccountingApi,
  type AccountSummary,
} from '@/accounting/api'
import { companyBySlug } from '@/auth/me'
import { cachedMe } from '@/auth/session'
import AppShell from '@/components/AppShell.vue'
import AttachmentsPanel from '@/components/AttachmentsPanel.vue'
import type { EditLocksApi } from '@/editlock/api'
import { useRecordActionLease } from '@/editlock/useRecordActionLease'
import Notice from '@/components/Notice.vue'
import { contactsApi, type ContactRecord, type ContactsApi } from '@/contacts/api'
import {
  createPortalStaffApi,
  PortalStaffApiError,
  type PortalStaffApi,
} from '@/portal/staffApi'
import {
  DocumentsApiError,
  documentsApi,
  lineSubtotalCents,
  parseQuantityToScaledUnits,
  type DocumentLineInput,
  type DocumentsApi,
  type InvoiceSummary,
  type InvoiceWritePayload,
} from '@/documents/api'
import { applyCatalogItem, type CatalogSalesItem } from '@/documents/salesLineDefaults'
import { lineAdjustmentCents, taxCentsFromPercent } from '@/documents/salesTax'
import { inventoryApi, type InventoryApi } from '@/inventory/api'
import {
  referenceListsApi,
  type ClassificationRow,
  type FundRow,
  type LocationRow,
  type ReferenceListsApi,
  type TaxCodeRow,
} from '@/reference/api'

const props = defineProps<{
  locks?: EditLocksApi
  api?: DocumentsApi
  contacts?: Pick<ContactsApi, 'listContacts'>
  accounts?: Pick<AccountingApi, 'listAllAccounts'>
  catalog?: Pick<InventoryApi, 'listAllItems'>
  taxCodesApi?: Pick<ReferenceListsApi, 'get'>
  portalEmail?: PortalStaffApi
}>()

const api = props.api ?? documentsApi
const directory = props.contacts ?? contactsApi
const ledger = props.accounts ?? accountingApi
const catalog = props.catalog ?? inventoryApi
const taxCodeLists = props.taxCodesApi ?? referenceListsApi
const portalEmailApi = props.portalEmail ?? createPortalStaffApi()
const { t } = useI18n()
const route = useRoute()

const slug = computed(() => (typeof route.params.company === 'string' ? route.params.company : ''))
const me = computed(() => cachedMe('staff'))
const company = computed(() => (me.value ? companyBySlug(me.value, slug.value) : undefined))

interface LineDraft {
  key: number
  account_id: number | null
  item_id: number | null
  tax_code_id: number | null
  secondary_tax_code_id: number | null
  class_id: number | null
  location_id: number | null
  fund_id: number | null
  description: string
  quantity: string
  unit_price: string
  tax: string
  discount_pct: string
  markup_pct: string
}

let nextLineKey = 0

function blankLine(): LineDraft {
  nextLineKey += 1
  return {
    key: nextLineKey,
    account_id: null,
    item_id: null,
    tax_code_id: null,
    secondary_tax_code_id: null,
    class_id: null,
    location_id: null,
    fund_id: null,
    description: '',
    quantity: '1',
    unit_price: '',
    tax: '',
    discount_pct: '',
    markup_pct: '',
  }
}

const invoices = ref<InvoiceSummary[]>([])
const customers = ref<ContactRecord[]>([])
const accounts = ref<AccountSummary[]>([])
const catalogItems = ref<CatalogSalesItem[]>([])
const salesTaxCodes = ref<TaxCodeRow[]>([])
const classOptions = ref<ClassificationRow[]>([])
const locationOptions = ref<LocationRow[]>([])
const fundOptions = ref<FundRow[]>([])
const loading = ref(true)
const busy = ref(false)
const loadError = ref('')
const errorText = ref('')
const { withLease } = useRecordActionLease({
  locks: props.locks,
  onBlocked: (message) => {
    errorText.value = message
  },
})
const statusText = ref('')
const lastReceipt = ref<{ company: string; id: number }>()

const formOpen = ref(false)
const formCustomer = ref<number | null>(null)
const formNumber = ref('')
const formDate = ref(todayDateString())
const formDueDate = ref(todayDateString())
const formMemo = ref('')
const formLines = ref<LineDraft[]>([blankLine()])
const formError = ref('')

const pendingVoid = ref<InvoiceSummary | null>(null)

const paymentFor = ref<InvoiceSummary | null>(null)
const receiptContact = ref<number | null>(null)
const receiptDate = ref(todayDateString())
const receiptAmount = ref('')
const receiptAccount = ref<number | null>(null)
const receiptReference = ref('')
const receiptMemo = ref('')
const receiptError = ref('')
const emailInvoice = ref<InvoiceSummary | null>(null)
const emailTo = ref('')
const emailCc = ref('')
const emailMessage = ref('')
const emailBusy = ref(false)
const emailError = ref('')
const emailNotice = ref('')

const selectableAccounts = computed(() =>
  [...accounts.value].sort(
    (a, b) =>
      a.code.localeCompare(b.code, undefined, { numeric: true }) ||
      a.name.localeCompare(b.name) ||
      a.id - b.id,
  ),
)

const depositAccounts = computed(() => {
  const assets = selectableAccounts.value.filter((account) => account.type === 'asset')
  return assets.length ? assets : selectableAccounts.value
})

function accountOptionLabel(account: AccountSummary): string {
  return `${account.code} — ${account.name}`
}

function preferredAccountId(): number | null {
  const assets = selectableAccounts.value.filter(
    (account) => account.type === 'asset' && account.active,
  )
  const bank = assets.find((account) => account.subtype === 'bank')
  return (bank ?? assets[0] ?? selectableAccounts.value[0])?.id ?? null
}

function describe(err: unknown): string {
  if (err instanceof DocumentsApiError) {
    if (err.status === 0) {
      return t('documentNetworkError')
    }
    return err.message || t('documentUnexpectedError')
  }
  if (err instanceof Error && err.message) {
    return err.message
  }
  return t('documentUnexpectedError')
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

function statusLabel(status: string): string {
  switch (status) {
    case 'draft':
      return t('documentStatusDraft')
    case 'posted':
      return t('documentStatusPosted')
    case 'partial':
      return t('documentStatusPartial')
    case 'paid':
      return t('documentStatusPaid')
    case 'voided':
      return t('documentStatusVoided')
    default:
      return status
  }
}

function statusClass(status: string): string {
  switch (status) {
    case 'posted':
    case 'paid':
      return 'bg-positive-bg text-positive'
    case 'partial':
      return 'bg-muted text-muted-foreground'
    case 'voided':
      return 'bg-danger-bg text-destructive'
    default:
      return 'border border-border bg-card'
  }
}

function balanceOf(invoice: InvoiceSummary): number {
  return invoice.total_cents - invoice.amount_paid_cents - (invoice.reconciled_cents ?? 0)
}

async function loadCustomers(): Promise<ContactRecord[]> {
  const items: ContactRecord[] = []
  const seen = new Set<number>()
  let after: number | undefined
  for (let page = 0; page < 100; page += 1) {
    const result = await directory.listContacts(slug.value, {
      role: 'customer',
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
    if (result.next_after === null || result.next_after === undefined) {
      break
    }
    after = result.next_after
  }
  return items
}

async function refreshList(): Promise<void> {
  const page = await api.listInvoices(slug.value)
  invoices.value = page.items
}

async function loadInitial(): Promise<void> {
  loading.value = true
  loadError.value = ''
  try {
    const [page, contactList, accountList] = await Promise.all([
      api.listInvoices(slug.value),
      loadCustomers(),
      ledger.listAllAccounts(slug.value),
    ])
    invoices.value = page.items
    customers.value = contactList
    accounts.value = accountList
    void loadCatalog().catch(() => {
      catalogItems.value = []
      salesTaxCodes.value = []
    })
  } catch (err) {
    loadError.value = describe(err)
  } finally {
    loading.value = false
  }
}

interface LineAmounts {
  subtotal: number
  tax: number
  total: number
  valid: boolean
}

function codeRate(id: number | null): string {
  if (!id) {
    return ''
  }
  return salesTaxCodes.value.find((code) => code.id === id)?.rate ?? ''
}

function lineAmounts(line: LineDraft): LineAmounts {
  const unit = line.unit_price.trim() === '' ? null : parseDecimalToCents(line.unit_price)
  const quantity = parseQuantityToScaledUnits(line.quantity)
  const gross = unit !== null && quantity !== null ? lineSubtotalCents(unit, line.quantity) : null
  const adjusted = gross === null ? null : lineAdjustmentCents(gross, line.discount_pct, line.markup_pct)
  const subtotal = adjusted?.subtotal ?? null
  const coded = Boolean(line.tax_code_id || line.secondary_tax_code_id)
  let tax: number | null
  if (coded) {
    if (subtotal === null) {
      tax = null
    } else {
      const primary = line.tax_code_id ? taxCentsFromPercent(subtotal, codeRate(line.tax_code_id)) : 0
      const secondary = line.secondary_tax_code_id
        ? taxCentsFromPercent(subtotal, codeRate(line.secondary_tax_code_id))
        : 0
      tax = primary === null || secondary === null ? null : primary + secondary
    }
  } else {
    tax = line.tax.trim() === '' ? 0 : parseDecimalToCents(line.tax)
  }
  const valid =
    subtotal !== null &&
    adjusted !== null &&
    tax !== null &&
    unit !== null &&
    quantity !== null &&
    quantity > 0 &&
    validPercent(line.discount_pct, 100) &&
    validPercent(line.markup_pct, Number.POSITIVE_INFINITY)
  return {
    subtotal: subtotal ?? 0,
    tax: tax ?? 0,
    total: (subtotal ?? 0) + (tax ?? 0),
    valid,
  }
}

function validPercent(text: string, max: number): boolean {
  const trimmed = text.trim()
  if (trimmed === '') {
    return true
  }
  if (!/^\d+(?:\.\d+)?$/.test(trimmed)) {
    return false
  }
  return Number(trimmed) <= max
}

const formTotals = computed(() => {
  let subtotal = 0
  let tax = 0
  let valid = true
  for (const line of formLines.value) {
    const amount = lineAmounts(line)
    if (!amount.valid) {
      valid = false
      continue
    }
    subtotal += amount.subtotal
    tax += amount.tax
  }
  return { subtotal, tax, total: subtotal + tax, valid }
})

function openCreate(): void {
  formCustomer.value = null
  formNumber.value = ''
  formDate.value = todayDateString()
  formDueDate.value = todayDateString()
  formMemo.value = ''
  formLines.value = [blankLine()]
  formError.value = ''
  errorText.value = ''
  statusText.value = ''
  formOpen.value = true
}

function closeForm(): void {
  formOpen.value = false
  formError.value = ''
}

async function loadCatalog(): Promise<void> {
  try {
    const items = await catalog.listAllItems(slug.value)
    catalogItems.value = items
      .filter((item) => item.active)
      .map((item) => ({
        id: item.id,
        name: item.name,
        description: item.description,
        income_account_id: item.income_account_id,
        default_price_cents: item.default_price_cents,
        default_tax_code_id: item.default_tax_code_id,
        default_secondary_tax_code_id: item.default_secondary_tax_code_id,
        track_inventory: item.track_inventory,
      }))
  } catch {
    catalogItems.value = []
  }
  try {
    const codes = await taxCodeLists.get<TaxCodeRow>(slug.value, 'tax-codes')
    salesTaxCodes.value = codes.items.filter(
      (code) => code.is_active && (code.applies_to === '' || code.applies_to === 'both' || code.applies_to === 'sale_only'),
    )
  } catch {
    salesTaxCodes.value = []
  }
  await loadDimensionOptions()
}

async function loadDimensionOptions(): Promise<void> {
  try {
    const classes = await taxCodeLists.get<ClassificationRow>(slug.value, 'classifications')
    classOptions.value = classes.items.filter((row) => row.is_active)
  } catch {
    classOptions.value = []
  }
  try {
    const locations = await taxCodeLists.get<LocationRow>(slug.value, 'locations')
    locationOptions.value = locations.items.filter((row) => row.is_active)
  } catch {
    locationOptions.value = []
  }
  try {
    const funds = await taxCodeLists.get<FundRow>(slug.value, 'funds')
    fundOptions.value = funds.items.filter((row) => row.is_active)
  } catch {
    fundOptions.value = []
  }
}

function onAccount(line: LineDraft): void {
  if (line.tax_code_id) {
    return
  }
  const account = accounts.value.find((row) => row.id === line.account_id)
  if (account?.default_tax_code_id) {
    line.tax_code_id = account.default_tax_code_id
  }
}

function onItem(line: LineDraft): void {
  const item = catalogItems.value.find((row) => row.id === line.item_id)
  if (!item) {
    return
  }
  const next = applyCatalogItem(line, item, centsToDecimalString)
  formError.value = ''
  line.account_id = next.account_id
  line.description = next.description
  line.unit_price = next.unit_price
  line.tax_code_id = next.tax_code_id
  line.secondary_tax_code_id = next.secondary_tax_code_id
}

function addLine(): void {
  formLines.value = [...formLines.value, blankLine()]
}

function removeLine(index: number): void {
  if (formLines.value.length <= 1) {
    return
  }
  formLines.value = formLines.value.filter((_, position) => position !== index)
}

function buildPayload(): InvoiceWritePayload | null {
  formError.value = ''
  if (!formCustomer.value) {
    formError.value = t('invoicesRequiredCustomer')
    return null
  }
  const date = formDate.value.trim()
  const due = formDueDate.value.trim()
  if (!/^\d{4}-\d{2}-\d{2}$/.test(date) || !/^\d{4}-\d{2}-\d{2}$/.test(due) || due < date) {
    formError.value = t('invoicesRequiredDate')
    return null
  }
  const lines: DocumentLineInput[] = []
  for (const line of formLines.value) {
    if (!line.account_id || !line.description.trim()) {
      formError.value = t('invoicesRequiredLines')
      return null
    }
    const amount = lineAmounts(line)
    if (parseDecimalToCents(line.unit_price) === null) {
      formError.value = t('invoicesInvalidAmount')
      return null
    }
    if (!amount.valid) {
      formError.value = t('invoicesInvalidQuantity')
      return null
    }
    const row: DocumentLineInput = {
      account_id: line.account_id,
      description: line.description.trim(),
      quantity: line.quantity.trim(),
      unit_price_cents: parseDecimalToCents(line.unit_price) as number,
      line_tax_cents: line.tax_code_id || line.secondary_tax_code_id ? 0 : amount.tax,
    }
    if (line.item_id) {
      row.item_id = line.item_id
    }
    if (line.tax_code_id) {
      row.tax_code_id = line.tax_code_id
    }
    if (line.secondary_tax_code_id) {
      row.secondary_tax_code_id = line.secondary_tax_code_id
    }
    if (line.class_id) {
      row.class_id = line.class_id
    }
    if (line.location_id) {
      row.location_id = line.location_id
    }
    if (line.fund_id) {
      row.fund_id = line.fund_id
    }
    if (line.discount_pct.trim()) {
      row.line_discount_pct = line.discount_pct.trim()
    }
    if (line.markup_pct.trim()) {
      row.line_markup_pct = line.markup_pct.trim()
    }
    lines.push(row)
  }
  if (!lines.length) {
    formError.value = t('invoicesRequiredLines')
    return null
  }
  const payload: InvoiceWritePayload = {
    contact_id: formCustomer.value,
    invoice_date: date,
    due_date: due,
    memo: formMemo.value.trim(),
    lines,
  }
  if (formNumber.value.trim()) {
    payload.invoice_no = formNumber.value.trim()
  }
  return payload
}

async function saveDraft(): Promise<void> {
  const payload = buildPayload()
  if (!payload) {
    return
  }
  await perform(async () => {
    const result = await api.createInvoice(slug.value, payload)
    statusText.value = t('invoicesCreated', { no: result.invoice_no })
    closeForm()
    await refreshList()
  })
}

async function postInvoice(invoice: InvoiceSummary): Promise<void> {
  await withLease(slug.value, 'invoices', invoice.record_id, async () => {
    await perform(async () => {
      const result = await api.runInvoiceAction(slug.value, invoice.id, 'post')
      statusText.value = t('invoicesPosted', { no: result.invoice_no || invoice.invoice_no })
      pendingVoid.value = null
      await refreshList()
    })
  })
}

function requestVoid(invoice: InvoiceSummary): void {
  errorText.value = ''
  pendingVoid.value = invoice
}

async function confirmVoid(): Promise<void> {
  const invoice = pendingVoid.value
  if (!invoice) {
    return
  }
  await withLease(slug.value, 'invoices', invoice.record_id, async () => {
    await perform(async () => {
      const result = await api.runInvoiceAction(slug.value, invoice.id, 'void')
      statusText.value = t('invoicesVoided', { no: result.invoice_no || invoice.invoice_no })
      pendingVoid.value = null
      await refreshList()
    })
  })
}

function openReceipt(invoice: InvoiceSummary): void {
  pendingVoid.value = null
  errorText.value = ''
  statusText.value = ''
  receiptError.value = ''
  paymentFor.value = invoice
  receiptContact.value = invoice.contact_id ?? null
  receiptDate.value = todayDateString()
  receiptAmount.value = centsToDecimalString(balanceOf(invoice))
  receiptAccount.value = preferredAccountId()
  receiptReference.value = ''
  receiptMemo.value = ''
}

function closeReceipt(): void {
  paymentFor.value = null
  receiptError.value = ''
}

function openInvoiceEmail(invoice: InvoiceSummary): void {
  errorText.value = ''
  statusText.value = ''
  emailError.value = ''
  emailNotice.value = ''
  emailTo.value = ''
  emailCc.value = ''
  emailMessage.value = ''
  emailInvoice.value = invoice
}

function closeInvoiceEmail(): void {
  emailInvoice.value = null
  emailError.value = ''
}

async function sendInvoiceEmail(): Promise<void> {
  const invoice = emailInvoice.value
  if (!invoice) {
    return
  }
  emailBusy.value = true
  emailError.value = ''
  emailNotice.value = ''
  try {
    const result = await portalEmailApi.sendInvoice(slug.value, invoice.id, {
      to: emailTo.value,
      cc: emailCc.value,
      message: emailMessage.value,
    })
    emailNotice.value = result.sent ? t('invoicesEmailSent') : t('invoicesEmailSkipped')
  } catch (err) {
    emailError.value = err instanceof PortalStaffApiError ? err.message : t('invoicesEmailError')
  } finally {
    emailBusy.value = false
  }
}

async function submitReceipt(): Promise<void> {
  const invoice = paymentFor.value
  if (!invoice) {
    return
  }
  receiptError.value = ''
  if (!receiptContact.value) {
    receiptError.value = t('receiptRequiredCustomer')
    return
  }
  if (!receiptAccount.value) {
    receiptError.value = t('receiptRequiredAccount')
    return
  }
  const amount = parseDecimalToCents(receiptAmount.value)
  const balance = balanceOf(invoice)
  if (amount === null || amount <= 0 || amount > balance) {
    receiptError.value = t('receiptInvalidAmount')
    return
  }
  await perform(async () => {
    const created = await api.createCustomerReceipt(slug.value, {
      contact_id: receiptContact.value as number,
      receipt_date: receiptDate.value.trim(),
      deposit_to_account_id: receiptAccount.value as number,
      ...(receiptReference.value.trim() ? { reference: receiptReference.value.trim() } : {}),
      amount_cents: amount,
      ...(receiptMemo.value.trim() ? { memo: receiptMemo.value.trim() } : {}),
      applications: [{ invoice_id: invoice.id, amount_cents: amount }],
    })
    await api.runCustomerReceiptAction(slug.value, created.id, 'post')
    lastReceipt.value = { company: slug.value, id: created.id }
    statusText.value = t('receiptRecorded', { no: invoice.invoice_no })
    closeReceipt()
    await refreshList()
  })
}

async function reconcile(id: number): Promise<void> {
  await perform(async () => {
    const result = await api.reconcileSettled(slug.value, 'invoices', id)
    statusText.value = result.cents > 0
      ? `Closed ${formatCents(result.cents)} in settled balance.`
      : 'No ledger-settled balance to close.'
    await refreshList()
  })
}

watch(
  () => route.params.company,
  () => {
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
        <h1 class="mt-1 text-2xl font-semibold">{{ t('invoicesTitle') }}</h1>
        <p class="mt-2 max-w-2xl text-sm text-muted-foreground">{{ t('invoicesIntro') }}</p>
      </div>
      <button
        type="button"
        data-testid="new-invoice"
        class="inline-flex h-10 items-center justify-center rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground disabled:opacity-60"
        :disabled="busy"
        @click="openCreate"
      >
        {{ t('invoicesNew') }}
      </button>
    </div>

    <div class="mt-4 space-y-3">
      <Notice v-if="loadError" kind="error" :message="loadError" />
      <Notice v-if="errorText" kind="error" :message="errorText" />
      <Notice v-if="statusText" kind="status" :message="statusText" />
      <DocumentPrintButton v-if="lastReceipt?.company === slug" :company="slug" :path="`receipts/${lastReceipt.id}/print`" label="Print receipt" />
    </div>

    <form
      v-if="formOpen"
      class="mt-6 rounded-lg border border-border bg-card p-5"
      data-testid="invoice-form"
      @submit.prevent="saveDraft"
    >
      <h2 class="text-lg font-semibold">{{ t('invoicesFormHeading') }}</h2>
      <Notice v-if="formError" kind="error" :message="formError" class="mt-3" />
      <div class="mt-4 grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        <div class="sm:col-span-2">
          <label class="text-sm font-medium" for="invoice-customer">{{ t('invoicesCustomer') }}</label>
          <select
            id="invoice-customer"
            v-model.number="formCustomer"
            data-testid="invoice-customer"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
          >
            <option :value="null">{{ t('invoicesCustomerPlaceholder') }}</option>
            <option v-for="customer in customers" :key="customer.id" :value="customer.id">
              {{ customer.display_name }}
            </option>
          </select>
        </div>
        <div>
          <label class="text-sm font-medium" for="invoice-number">{{ t('invoicesNumber') }}</label>
          <input
            id="invoice-number"
            v-model="formNumber"
            data-testid="invoice-number"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            type="text"
            autocomplete="off"
            :placeholder="t('invoicesNumberHint')"
          />
        </div>
        <div>
          <label class="text-sm font-medium" for="invoice-memo">{{ t('invoicesMemo') }}</label>
          <input
            id="invoice-memo"
            v-model="formMemo"
            data-testid="invoice-memo"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            type="text"
            autocomplete="off"
          />
        </div>
        <div>
          <label class="text-sm font-medium" for="invoice-date">{{ t('invoicesDate') }}</label>
          <input
            id="invoice-date"
            v-model="formDate"
            data-testid="invoice-date"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            type="date"
          />
        </div>
        <div>
          <label class="text-sm font-medium" for="invoice-due">{{ t('invoicesDueDate') }}</label>
          <input
            id="invoice-due"
            v-model="formDueDate"
            data-testid="invoice-due"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            type="date"
          />
        </div>
      </div>

      <h3 class="mt-5 text-sm font-semibold">{{ t('documentLinesHeading') }}</h3>
      <div class="mt-2 space-y-2">
        <div
          v-for="(line, index) in formLines"
          :key="line.key"
          class="grid gap-2 rounded-md border border-border p-2 lg:grid-cols-[minmax(0,1.3fr)_minmax(0,1.4fr)_5rem_7rem_6rem_auto]"
          data-testid="invoice-line"
        >
          <div class="grid gap-2 sm:grid-cols-3 lg:col-span-full">
            <select
              v-model.number="line.item_id"
              data-testid="invoice-line-item"
              class="w-full rounded-md border border-border bg-card px-2 py-2 text-sm"
              :aria-label="t('salesLineItem')"
              @change="onItem(line)"
            >
              <option :value="null">{{ t('salesLineItemPlaceholder') }}</option>
              <option v-for="item in catalogItems" :key="item.id" :value="item.id">
                {{ item.name }}
              </option>
            </select>
            <select
              v-model.number="line.tax_code_id"
              data-testid="invoice-line-tax-code"
              class="w-full rounded-md border border-border bg-card px-2 py-2 text-sm"
              :aria-label="t('salesLineTaxCode')"
            >
              <option :value="null">{{ t('salesLineTaxPlaceholder') }}</option>
              <option v-for="code in salesTaxCodes" :key="code.id" :value="code.id">
                {{ code.code }}
              </option>
            </select>
            <select
              v-model.number="line.secondary_tax_code_id"
              data-testid="invoice-line-secondary-tax"
              class="w-full rounded-md border border-border bg-card px-2 py-2 text-sm"
              :aria-label="t('salesLineSecondaryTax')"
            >
              <option :value="null">{{ t('salesLineSecondaryTaxPlaceholder') }}</option>
              <option v-for="code in salesTaxCodes" :key="code.id" :value="code.id">
                {{ code.code }}
              </option>
            </select>
          </div>
          <div class="grid gap-2 sm:grid-cols-5 lg:col-span-full">
            <select
              v-model.number="line.class_id"
              data-testid="invoice-line-class"
              class="w-full rounded-md border border-border bg-card px-2 py-2 text-sm"
              :aria-label="t('documentLineClass')"
            >
              <option :value="null">{{ t('documentLineClass') }}: {{ t('documentLineNone') }}</option>
              <option v-for="option in classOptions" :key="option.id" :value="option.id">
                {{ option.name }}
              </option>
            </select>
            <select
              v-model.number="line.location_id"
              data-testid="invoice-line-location"
              class="w-full rounded-md border border-border bg-card px-2 py-2 text-sm"
              :aria-label="t('documentLineLocation')"
            >
              <option :value="null">{{ t('documentLineLocation') }}: {{ t('documentLineNone') }}</option>
              <option v-for="option in locationOptions" :key="option.id" :value="option.id">
                {{ option.name }}
              </option>
            </select>
            <select
              v-model.number="line.fund_id"
              data-testid="invoice-line-fund"
              class="w-full rounded-md border border-border bg-card px-2 py-2 text-sm"
              :aria-label="t('documentLineFund')"
            >
              <option :value="null">{{ t('documentLineFund') }}: {{ t('documentLineNone') }}</option>
              <option v-for="option in fundOptions" :key="option.id" :value="option.id">
                {{ option.name }}
              </option>
            </select>
            <input
              v-model="line.discount_pct"
              data-testid="invoice-line-discount-pct"
              class="w-full rounded-md border border-border bg-card px-2 py-2 text-right font-mono text-sm"
              type="text"
              inputmode="decimal"
              :aria-label="t('documentLineDiscountPct')"
              :placeholder="t('documentLineDiscountPct')"
            />
            <input
              v-model="line.markup_pct"
              data-testid="invoice-line-markup-pct"
              class="w-full rounded-md border border-border bg-card px-2 py-2 text-right font-mono text-sm"
              type="text"
              inputmode="decimal"
              :aria-label="t('documentLineMarkupPct')"
              :placeholder="t('documentLineMarkupPct')"
            />
          </div>
          <select
            v-model.number="line.account_id"
            data-testid="invoice-line-account"
            @change="onAccount(line)"
            class="w-full rounded-md border border-border bg-card px-2 py-2 text-sm"
            :aria-label="t('documentLineAccount')"
          >
            <option :value="null">{{ t('documentLineAccountPlaceholder') }}</option>
            <option v-for="account in selectableAccounts" :key="account.id" :value="account.id">
              {{ accountOptionLabel(account) }}
            </option>
          </select>
          <input
            v-model="line.description"
            data-testid="invoice-line-description"
            class="w-full rounded-md border border-border bg-card px-2 py-2 text-sm"
            type="text"
            :aria-label="t('documentLineDescription')"
            :placeholder="t('documentLineDescription')"
          />
          <input
            v-model="line.quantity"
            data-testid="invoice-line-quantity"
            class="w-full rounded-md border border-border bg-card px-2 py-2 text-right font-mono text-sm"
            type="text"
            inputmode="decimal"
            :aria-label="t('documentLineQuantity')"
            :placeholder="t('documentLineQuantity')"
          />
          <input
            v-model="line.unit_price"
            data-testid="invoice-line-unit-price"
            class="w-full rounded-md border border-border bg-card px-2 py-2 text-right font-mono text-sm"
            type="text"
            inputmode="decimal"
            :aria-label="t('documentLineUnitPrice')"
            :placeholder="t('documentLineUnitPrice')"
          />
          <input
            v-model="line.tax"
            data-testid="invoice-line-tax"
            class="w-full rounded-md border border-border bg-card px-2 py-2 text-right font-mono text-sm"
            type="text"
            inputmode="decimal"
            :aria-label="t('documentLineTax')"
            :placeholder="t('documentLineTax')"
          />
          <button
            type="button"
            data-testid="remove-invoice-line"
            class="inline-flex h-9 items-center justify-center rounded-md border border-border px-2 text-xs font-medium disabled:opacity-40"
            :disabled="formLines.length <= 1"
            @click="removeLine(index)"
          >
            {{ t('documentRemoveLine') }}
          </button>
        </div>
      </div>

      <button
        type="button"
        data-testid="add-invoice-line"
        class="mt-3 inline-flex h-9 items-center justify-center rounded-md border border-border px-3 text-sm font-medium hover:bg-muted"
        @click="addLine"
      >
        {{ t('documentAddLine') }}
      </button>

      <div
        class="mt-4 flex flex-wrap items-center justify-between gap-3 rounded-md border border-border bg-muted px-3 py-2 text-sm"
        data-testid="invoice-totals"
      >
        <span>
          {{ t('documentSubtotal') }}:
          <span class="font-mono tabular-nums" data-testid="invoice-subtotal">{{ formatCents(formTotals.subtotal) }}</span>
        </span>
        <span>
          {{ t('documentTax') }}:
          <span class="font-mono tabular-nums" data-testid="invoice-tax">{{ formatCents(formTotals.tax) }}</span>
        </span>
        <span>
          {{ t('documentTotal') }}:
          <span class="font-mono tabular-nums font-semibold" data-testid="invoice-total">{{ formatCents(formTotals.total) }}</span>
        </span>
      </div>

      <div class="mt-5 flex flex-wrap gap-2">
        <button
          type="submit"
          data-testid="save-invoice"
          class="inline-flex h-10 items-center justify-center rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground disabled:opacity-60"
          :disabled="busy"
        >
          {{ t('invoicesSaveDraft') }}
        </button>
        <button
          type="button"
          data-testid="cancel-invoice"
          class="inline-flex h-10 items-center justify-center rounded-md border border-border bg-card px-4 text-sm font-medium"
          @click="closeForm"
        >
          {{ t('invoicesCancel') }}
        </button>
      </div>
    </form>

    <div v-if="pendingVoid" class="mt-6 rounded-md border border-destructive bg-danger-bg p-4" data-testid="invoice-void-confirm">
      <p class="text-sm font-medium">
        {{ t('invoicesConfirmVoid', { no: pendingVoid.invoice_no }) }}
      </p>
      <div class="mt-3 flex flex-wrap gap-2">
        <button
          type="button"
          data-testid="invoice-void-yes"
          class="inline-flex h-10 items-center justify-center rounded-md bg-destructive px-4 text-sm font-medium text-primary-foreground disabled:opacity-60"
          :disabled="busy"
          @click="confirmVoid"
        >
          {{ t('invoicesVoid') }}
        </button>
        <button
          type="button"
          data-testid="invoice-void-no"
          class="inline-flex h-10 items-center justify-center rounded-md border border-border bg-card px-4 text-sm font-medium"
          @click="pendingVoid = null"
        >
          {{ t('invoicesCancel') }}
        </button>
      </div>
    </div>

    <form
      v-if="paymentFor"
      class="mt-6 rounded-lg border border-border bg-card p-5"
      data-testid="receipt-form"
      @submit.prevent="submitReceipt"
    >
      <h2 class="text-lg font-semibold">
        {{ t('receiptHeading', { no: paymentFor.invoice_no }) }}
      </h2>
      <p class="mt-1 text-sm text-muted-foreground">
        {{ t('documentTotal') }}: <span class="font-mono tabular-nums">{{ formatCents(paymentFor.total_cents) }}</span>
        · {{ t('invoicesColBalance') }}:
        <span class="font-mono tabular-nums">{{ formatCents(balanceOf(paymentFor)) }}</span>
      </p>
      <Notice v-if="receiptError" kind="error" :message="receiptError" class="mt-3" />
      <div class="mt-4 grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
        <div>
          <label class="text-sm font-medium" for="receipt-contact">{{ t('receiptCustomer') }}</label>
          <select
            id="receipt-contact"
            v-model.number="receiptContact"
            data-testid="receipt-contact"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
          >
            <option :value="null">{{ t('invoicesCustomerPlaceholder') }}</option>
            <option v-for="customer in customers" :key="customer.id" :value="customer.id">
              {{ customer.display_name }}
            </option>
          </select>
        </div>
        <div>
          <label class="text-sm font-medium" for="receipt-date">{{ t('receiptDate') }}</label>
          <input
            id="receipt-date"
            v-model="receiptDate"
            data-testid="receipt-date"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            type="date"
          />
        </div>
        <div>
          <label class="text-sm font-medium" for="receipt-amount">{{ t('receiptAmount') }}</label>
          <input
            id="receipt-amount"
            v-model="receiptAmount"
            data-testid="receipt-amount"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2 text-right font-mono"
            type="text"
            inputmode="decimal"
          />
        </div>
        <div>
          <label class="text-sm font-medium" for="receipt-account">{{ t('receiptDepositAccount') }}</label>
          <select
            id="receipt-account"
            v-model.number="receiptAccount"
            data-testid="receipt-account"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
          >
            <option :value="null">{{ t('receiptDepositPlaceholder') }}</option>
            <option v-for="account in depositAccounts" :key="account.id" :value="account.id">
              {{ accountOptionLabel(account) }}
            </option>
          </select>
        </div>
        <div>
          <label class="text-sm font-medium" for="receipt-reference">{{ t('receiptReference') }}</label>
          <input
            id="receipt-reference"
            v-model="receiptReference"
            data-testid="receipt-reference"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            type="text"
            autocomplete="off"
          />
        </div>
        <div>
          <label class="text-sm font-medium" for="receipt-memo">{{ t('receiptMemo') }}</label>
          <input
            id="receipt-memo"
            v-model="receiptMemo"
            data-testid="receipt-memo"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            type="text"
            autocomplete="off"
          />
        </div>
      </div>
      <div class="mt-5 flex flex-wrap gap-2">
        <button
          type="submit"
          data-testid="save-receipt"
          class="inline-flex h-10 items-center justify-center rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground disabled:opacity-60"
          :disabled="busy"
        >
          {{ t('receiptSave') }}
        </button>
        <button
          type="button"
          data-testid="cancel-receipt"
          class="inline-flex h-10 items-center justify-center rounded-md border border-border bg-card px-4 text-sm font-medium"
          @click="closeReceipt"
        >
          {{ t('receiptCancel') }}
        </button>
      </div>
    </form>

    <form
      v-if="emailInvoice"
      class="mt-6 rounded-lg border border-border bg-card p-5"
      data-testid="invoice-email-form"
      @submit.prevent="sendInvoiceEmail"
    >
      <h2 class="text-lg font-semibold">{{ t('invoicesEmailTitle') }}</h2>
      <Notice v-if="emailError" kind="error" :message="emailError" class="mt-3" />
      <Notice v-if="emailNotice" kind="status" :message="emailNotice" class="mt-3" />
      <div class="mt-4 grid gap-4 sm:grid-cols-2">
        <div>
          <label class="text-sm font-medium" for="invoice-email-to">{{ t('invoicesEmailTo') }}</label>
          <input
            id="invoice-email-to"
            v-model="emailTo"
            data-testid="invoice-email-to"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            type="text"
            autocomplete="off"
            :placeholder="emailInvoice.invoice_no"
          />
          <p class="mt-1 text-xs text-muted-foreground">{{ t('invoicesEmailToHint') }}</p>
        </div>
        <div>
          <label class="text-sm font-medium" for="invoice-email-cc">{{ t('invoicesEmailCc') }}</label>
          <input
            id="invoice-email-cc"
            v-model="emailCc"
            data-testid="invoice-email-cc"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            type="text"
            autocomplete="off"
          />
        </div>
        <div class="sm:col-span-2">
          <label class="text-sm font-medium" for="invoice-email-message">{{ t('invoicesEmailMessage') }}</label>
          <textarea
            id="invoice-email-message"
            v-model="emailMessage"
            data-testid="invoice-email-message"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            rows="3"
          />
        </div>
      </div>
      <div class="mt-5 flex flex-wrap gap-2">
        <button
          type="submit"
          data-testid="send-invoice-email"
          class="inline-flex h-10 items-center justify-center rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground disabled:opacity-60"
          :disabled="emailBusy"
        >
          {{ t('invoicesEmailSend') }}
        </button>
        <button
          type="button"
          data-testid="cancel-invoice-email"
          class="inline-flex h-10 items-center justify-center rounded-md border border-border bg-card px-4 text-sm font-medium"
          @click="closeInvoiceEmail"
        >
          {{ t('invoicesEmailCancel') }}
        </button>
      </div>
    </form>

    <p v-if="loading" class="mt-6 text-sm text-muted-foreground">{{ t('invoicesLoading') }}</p>

    <template v-else>
      <p
        v-if="!invoices.length"
        class="mt-6 rounded-lg border border-border bg-card px-4 py-6 text-sm text-muted-foreground"
      >
        {{ t('invoicesEmpty') }}
      </p>

      <div v-else class="mt-6 overflow-x-auto rounded-lg border border-border bg-card">
        <table class="w-full text-left text-sm" data-testid="invoice-table">
          <thead class="bg-muted">
            <tr>
              <th class="px-3 py-2 font-medium">{{ t('invoicesColNumber') }}</th>
              <th class="px-3 py-2 font-medium">{{ t('invoicesColDate') }}</th>
              <th class="px-3 py-2 font-medium">{{ t('invoicesColDueDate') }}</th>
              <th class="px-3 py-2 font-medium">{{ t('invoicesColStatus') }}</th>
              <th class="px-3 py-2 text-right font-medium">{{ t('invoicesColTotal') }}</th>
              <th class="px-3 py-2 text-right font-medium">{{ t('invoicesColPaid') }}</th>
              <th class="px-3 py-2 text-right font-medium">{{ t('invoicesColBalance') }}</th>
              <th class="px-3 py-2 font-medium">{{ t('invoicesColActions') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="invoice in invoices"
              :key="invoice.id"
              class="border-t border-border align-top"
              :data-testid="`invoice-row-${invoice.id}`"
            >
              <td class="px-3 py-2 font-medium">{{ invoice.invoice_no }}</td>
              <td class="px-3 py-2">{{ invoice.invoice_date }}</td>
              <td class="px-3 py-2">{{ invoice.due_date }}</td>
              <td class="px-3 py-2">
                <span
                  :data-testid="`invoice-status-${invoice.id}`"
                  class="rounded-full px-2 py-0.5 text-xs font-medium"
                  :class="statusClass(invoice.status)"
                >
                  {{ statusLabel(invoice.status) }}
                </span>
              </td>
              <td class="px-3 py-2 text-right font-mono tabular-nums">
                {{ formatCents(invoice.total_cents) }}
              </td>
              <td class="px-3 py-2 text-right font-mono tabular-nums">
                {{ formatCents(invoice.amount_paid_cents) }}
              </td>
              <td class="px-3 py-2 text-right font-mono tabular-nums">
                {{ formatCents(balanceOf(invoice)) }}
              </td>
              <td class="px-3 py-2">
                <div class="flex flex-wrap gap-2">
                  <DocumentPrintButton :company="slug" :path="`invoices/${invoice.id}/print`" />
                  <AttachmentsPanel compact :slug="slug" document-type="invoice" :document-id="invoice.id" />
                  <button
                    v-if="(invoice.status === 'posted' || invoice.status === 'partial')"
                    type="button"
                    class="rounded-md border border-border bg-card px-3 text-xs font-medium disabled:opacity-60"
                    :disabled="busy"
                    @click="reconcile(invoice.id)"
                  >Close settled balance</button>
                  <button
                    v-if="invoice.status === 'draft'"
                    type="button"
                    :data-testid="`post-invoice-${invoice.id}`"
                    class="inline-flex h-8 items-center justify-center rounded-md bg-primary px-3 text-xs font-medium text-primary-foreground disabled:opacity-60"
                    :disabled="busy"
                    @click="postInvoice(invoice)"
                  >
                    {{ t('invoicesPost') }}
                  </button>
                  <button
                    v-if="invoice.status === 'posted' || invoice.status === 'partial'"
                    type="button"
                    :data-testid="`receive-invoice-${invoice.id}`"
                    class="inline-flex h-8 items-center justify-center rounded-md border border-border bg-card px-3 text-xs font-medium disabled:opacity-60"
                    :disabled="busy"
                    @click="openReceipt(invoice)"
                  >
                    {{ t('invoicesReceive') }}
                  </button>
                  <button
                    v-if="invoice.status === 'posted' || invoice.status === 'partial' || invoice.status === 'paid'"
                    type="button"
                    :data-testid="`email-invoice-${invoice.id}`"
                    class="inline-flex h-8 items-center justify-center rounded-md border border-border bg-card px-3 text-xs font-medium disabled:opacity-60"
                    :disabled="busy"
                    @click="openInvoiceEmail(invoice)"
                  >
                    {{ t('invoicesEmail') }}
                  </button>
                  <button
                    v-if="invoice.status === 'posted' || invoice.status === 'partial'"
                    type="button"
                    :data-testid="`void-invoice-${invoice.id}`"
                    class="inline-flex h-8 items-center justify-center rounded-md border border-destructive px-3 text-xs font-medium text-destructive disabled:opacity-60"
                    :disabled="busy"
                    @click="requestVoid(invoice)"
                  >
                    {{ t('invoicesVoid') }}
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </template>
  </AppShell>
</template>
