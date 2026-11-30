<script setup lang="ts">
import { documentStatusLabel } from '@/format'
import { usableDefaultTaxCodeId } from '@/documents/taxDefaults'
import DocumentPrintButton from '@/components/DocumentPrintButton.vue'
import NewContactField from '@/components/NewContactField.vue'
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  centsToDecimalString,
  formatCents,
  parseDecimalToCents,
} from '@/accounting/api'
import { invoiceSettingsApi, type InvoiceSettings } from '@/companies/invoiceSettings'
import AppShell from '@/components/AppShell.vue'
import { useCompanyFeatures } from '@/companies/features'
import AttachmentsPanel from '@/components/AttachmentsPanel.vue'
import Notice from '@/components/Notice.vue'
import {
  documentsApi,
  DocumentsApiError,
  lineSubtotalCents,
  parseQuantityToScaledUnits,
  type CreditMemoResult,
  type CreditMemoSummary,
  type DocumentsApi,
  type SalesDocumentOptions,
} from '@/documents/api'
import { CREDIT_MEMO_TOTAL_ERROR, creditMemoQuantityScaled } from '@/documents/creditMemoLines'
import { applyCatalogItem, type CatalogSalesItem } from '@/documents/salesLineDefaults'
import { lineAdjustmentCents, taxCentsFromPercent } from '@/documents/salesTax'
import type { EditLocksApi } from '@/editlock/api'
import { useServerEditLock } from '@/editlock/useEditLock'

const props = defineProps<{ api?: DocumentsApi; locks?: EditLocksApi }>()
const api = props.api ?? documentsApi
const route = useRoute()
const router = useRouter()
const slug = computed(() => String(route.params.company ?? ''))
const companyFeatures = useCompanyFeatures(slug)
void companyFeatures.load()
const params = computed(() => ({ company: slug.value }))
const mode = computed(() => String(route.name))
const editing = computed(() => mode.value === 'credit-memos-edit')
const form = computed(() => editing.value || mode.value === 'credit-memos-create')
const listing = computed(() => mode.value === 'credit-memos')
const lock = useServerEditLock({ locks: props.locks })

interface Line {
  key: number
  item_id: number | null
  account_id: number | null
  description: string
  service_date: string
  quantity: string
  unit_price: string
  tax: string
  tax_code_id: number | null
  secondary_tax_code_id: number | null
  class_id: number | null
  location_id: number | null
  discount_pct: string
}

let nextKey = 0
function newLine(): Line {
  return {
    key: ++nextKey,
    item_id: null,
    account_id: null,
    description: '',
    service_date: '',
    quantity: '1',
    unit_price: '',
    tax: '',
    tax_code_id: null,
    secondary_tax_code_id: null,
    class_id: null,
    location_id: null,
    discount_pct: '',
  }
}

const rows = ref<CreditMemoSummary[]>([])
const memoRecord = ref<CreditMemoResult | null>(null)
const options = ref<SalesDocumentOptions | null>(null)
const loading = ref(true)
const busy = ref(false)
const error = ref('')
const notice = ref('')
const search = ref(typeof route.query.q === 'string' ? route.query.q : '')
const status = ref(typeof route.query.status === 'string' ? route.query.status : '')
const listPage = ref(
  typeof route.query.page === 'string' && Number.isInteger(Number(route.query.page)) && Number(route.query.page) > 0
    ? Number(route.query.page)
    : 1,
)
const listMeta = ref<{ page: number; per_page: number; total: number; total_pages: number } | null>(null)
const confirming = ref<'void' | null>(null)
const customer = ref<number | null>(null)
const newCustomerName = ref('')
const number = ref('')
const date = ref('')
const salesRep = ref<number | null>(null)
const memo = ref('')
const customerMessage = ref('')
const visibility = ref<Partial<InvoiceSettings> | null>(null)
const lines = ref<Line[]>([newLine()])
const refunding = ref(false)
const refundError = ref('')
const refundMethod = ref<'card' | 'cheque'>('card')
const refundAmount = ref('')
const refundDate = ref('')
const refundDeposit = ref<number | null>(null)
const refundBank = ref<number | null>(null)
const refundMethodID = ref<number | null>(null)
const refundReference = ref('')

const field = 'w-full rounded-md border border-border bg-background px-3 py-2 text-sm'
const button = 'rounded-md border border-border px-3 py-2 text-sm font-medium hover:bg-muted disabled:opacity-50'
const primary = 'rounded-md bg-primary px-3 py-2 text-sm font-medium text-primary-foreground disabled:opacity-50'

const visibleRows = computed(() => rows.value)

function creditMemoQuery(): Record<string, string> {
  return {
    ...(search.value.trim() ? { q: search.value.trim() } : {}),
    ...(status.value ? { status: status.value } : {}),
    ...(listPage.value > 1 ? { page: String(listPage.value) } : {}),
  }
}

async function loadCreditMemoList(): Promise<void> {
  const page = await api.listCreditMemos(slug.value, {
    q: search.value.trim() || undefined,
    status: status.value || undefined,
    page: listPage.value,
    per_page: 25,
  })
  rows.value = page.items
  listMeta.value = page.meta ?? null
  void router.replace({ query: creditMemoQuery() })
}

function applyCreditMemoFilters(): void {
  listPage.value = 1
  void loadCreditMemoList()
}

function changeCreditMemoPage(page: number): void {
  listPage.value = Math.max(1, page)
  void loadCreditMemoList()
}
const incomeAccounts = computed(() => options.value?.accounts.filter((account) =>
  (account.active && account.type === 'income') || lines.value.some((line) => line.account_id === account.id)) ?? [])
const depositAccounts = computed(() => options.value?.deposit_accounts ?? [])
const bankAccounts = computed(() => options.value?.accounts.filter((account) =>
  account.active && account.subtype === 'bank') ?? [])
const catalogItems = computed<CatalogSalesItem[]>(() => (options.value?.items ?? []).filter((item) =>
  item.active || lines.value.some((line) => line.item_id === item.id)))

function describe(err: unknown): string {
  if (err instanceof DocumentsApiError) {
    if (err.payload && typeof err.payload === 'object' && 'errors' in err.payload) {
      const fields = (err.payload as { errors?: Record<string, string[]> }).errors ?? {}
      const text = Object.values(fields).flat().join(' ')
      if (text) return text
    }
    return err.message || 'The credit memo request failed.'
  }
  return err instanceof Error ? err.message : 'The credit memo request failed.'
}

function accountName(id: number | null): string {
  if (!id) return ''
  return options.value?.accounts.find((account) => account.id === id)?.name ?? String(id)
}

function codeRate(id: number | null): string {
  if (!id) return '0'
  return options.value?.tax_codes.find((code) => code.id === id)?.rate ?? '0'
}

function lineAmounts(line: Line) {
  const unit = line.unit_price.trim() === '' ? null : parseDecimalToCents(line.unit_price)
  const quantity = parseQuantityToScaledUnits(line.quantity)
  const gross = unit !== null && quantity !== null ? lineSubtotalCents(unit, line.quantity) : null
  const adjusted = gross === null ? null : lineAdjustmentCents(gross, line.discount_pct, '')
  const subtotal = adjusted?.subtotal ?? null
  let tax: number | null
  if (line.tax_code_id || line.secondary_tax_code_id) {
    const primary = line.tax_code_id && subtotal !== null ? taxCentsFromPercent(subtotal, codeRate(line.tax_code_id)) : 0
    const secondary = line.secondary_tax_code_id && subtotal !== null ? taxCentsFromPercent(subtotal, codeRate(line.secondary_tax_code_id)) : 0
    tax = primary === null || secondary === null ? null : primary + secondary
  } else {
    tax = line.tax.trim() === '' ? 0 : parseDecimalToCents(line.tax)
  }
  return { subtotal: subtotal ?? 0, tax: tax ?? 0, total: (subtotal ?? 0) + (tax ?? 0) }
}

const totals = computed(() => {
  let subtotal = 0
  let tax = 0
  for (const line of lines.value) {
    const amounts = lineAmounts(line)
    subtotal += amounts.subtotal
    tax += amounts.tax
  }
  return { subtotal, tax, total: subtotal + tax }
})

function chooseCustomer(): void {
  const selected = options.value?.customers?.find((row) => row.id === customer.value)
  const defaultTax = usableDefaultTaxCodeId(selected?.default_tax_code_id, options.value?.tax_codes ?? [], 'sale_only')
  if (!defaultTax) return
  for (const line of lines.value) {
    if (!line.tax_code_id) line.tax_code_id = defaultTax
  }
}

function chooseItem(line: Line): void {
  const item = catalogItems.value.find((row) => row.id === line.item_id)
  if (item) Object.assign(line, applyCatalogItem(line, item, centsToDecimalString, options.value?.tax_codes ?? []))
}

function chooseAccount(line: Line): void {
  if (line.tax_code_id) return
  const account = options.value?.accounts.find((row) => row.id === line.account_id)
  line.tax_code_id = usableDefaultTaxCodeId(account?.default_tax_code_id, options.value?.tax_codes ?? [], 'sale_only')
}

function addLine(): void {
  lines.value = [...lines.value, newLine()]
}

function removeLine(index: number): void {
  if (lines.value.length <= 1) return
  lines.value = lines.value.filter((_, position) => position !== index)
}

function loadForm(value: CreditMemoResult | null, opts: SalesDocumentOptions): void {
  customer.value = value?.contact_id ?? null
  newCustomerName.value = ''
  number.value = value?.credit_memo_no ?? opts.next_credit_memo_number ?? ''
  date.value = value?.credit_memo_date ?? opts.today
  salesRep.value = value?.sales_rep_id || null
  memo.value = value?.memo ?? ''
  customerMessage.value = value?.customer_message ?? ''
  lines.value = value?.lines?.map((line) => ({
    key: ++nextKey,
    item_id: line.item_id || null,
    account_id: line.account_id || null,
    description: line.description,
    service_date: line.service_date ?? '',
    quantity: line.quantity,
    unit_price: centsToDecimalString(line.unit_price_cents),
    tax: line.tax_code_id || line.secondary_tax_code_id ? '' : centsToDecimalString(line.line_tax_cents),
    tax_code_id: line.tax_code_id || null,
    secondary_tax_code_id: line.secondary_tax_code_id || null,
    class_id: line.class_id || null,
    location_id: line.location_id || null,
    discount_pct: line.line_discount_pct ?? '',
  })) ?? [newLine()]
  if (!lines.value.length) lines.value = [newLine()]
}

watch(() => route.fullPath, async (_, __, onCleanup) => {
  let cancelled = false
  onCleanup(() => { cancelled = true })
  const company = slug.value
  await lock.release()
  if (cancelled || !mode.value.startsWith('credit-memos')) return
  loading.value = true
  error.value = ''
  notice.value = ''
  confirming.value = null
  refunding.value = false
  memoRecord.value = null
  try {
    if (listing.value) {
      const page = await api.listCreditMemos(company, {
        q: search.value.trim() || undefined,
        status: status.value || undefined,
        page: listPage.value,
        per_page: 25,
      })
      if (!cancelled) {
        rows.value = page.items
        listMeta.value = page.meta ?? null
      }
      return
    }
    const id = Number(route.params.id)
    const current = Number.isSafeInteger(id) && id > 0 ? await api.getCreditMemo(company, id) : null
    if (cancelled) return
    memoRecord.value = current
    const loaded = await api.getSalesDocumentOptions(company, 'credit-memos')
    if (cancelled) return
    options.value = loaded
    void invoiceSettingsApi.forDocuments(slug.value).then((value) => {
      visibility.value = value
    }).catch(() => {
      visibility.value = null
    })
    if (!form.value) {
      if (!current) error.value = 'Credit memo not found.'
      return
    }
    if (editing.value) {
      if (!current || current.status === 'voided') {
        error.value = 'This credit memo cannot be edited.'
        return
      }
      await lock.begin(company, 'credit_memos', current.record_id ?? '')
      if (cancelled) return
    }
    loadForm(current, loaded)
    const invoiceID = Number(route.query.invoice)
    if (!current && Number.isSafeInteger(invoiceID) && invoiceID > 0) {
      const invoice = await api.getInvoice(company, invoiceID)
      if (cancelled) return
      customer.value = invoice.contact_id
      memo.value = `Credit for invoice ${invoice.invoice_no}`
      lines.value = invoice.lines.map((line) => ({
        key: ++nextKey,
        item_id: line.item_id || null,
        account_id: line.account_id || null,
        description: line.description,
        service_date: line.service_date ?? '',
        quantity: line.quantity,
        unit_price: centsToDecimalString(line.unit_price_cents),
        tax: line.tax_code_id || line.secondary_tax_code_id ? '' : centsToDecimalString(line.line_tax_cents),
        tax_code_id: line.tax_code_id || null,
        secondary_tax_code_id: line.secondary_tax_code_id || null,
        class_id: line.class_id || null,
        location_id: line.location_id || null,
        discount_pct: line.line_discount_pct ?? '',
      }))
    }
  } catch (err) {
    if (!cancelled) error.value = describe(err)
  } finally {
    if (!cancelled) loading.value = false
  }
}, { immediate: true })

type VisibilityKey = keyof Pick<InvoiceSettings,
  'show_sales_rep' | 'show_memo' | 'show_customer_message' | 'show_item_column' |
  'show_qty_column' | 'show_tax_column' | 'show_service_date_column' | 'show_account_column'>

function showField(key: VisibilityKey, fallback = true): boolean {
  const value = visibility.value ? visibility.value[key] : undefined
  return typeof value === 'boolean' ? value : fallback
}

async function toggleField(key: VisibilityKey, event: Event): Promise<void> {
  const checked = (event.target as HTMLInputElement).checked
  const previous = visibility.value
  if (previous) {
    visibility.value = { ...previous, [key]: checked }
  }
  try {
    visibility.value = await invoiceSettingsApi.update(slug.value, { [key]: checked } as never)
  } catch {
    visibility.value = previous
  }
}

const fieldOptions = computed(() => {
  const rows = [
    ['show_sales_rep', 'Sales rep'], ['show_memo', 'Memo'],
    ['show_customer_message', 'Customer message'], ['show_item_column', 'Item column'],
    ['show_qty_column', 'Qty column'], ['show_tax_column', 'Tax column'],
    ['show_service_date_column', 'Service date column'], ['show_account_column', 'Account column'],
  ] as const
  return companyFeatures.enabled('features_employees')
    ? rows
    : rows.filter((row) => row[0] !== 'show_sales_rep')
})

function payload() {
  if (!customer.value && !newCustomerName.value.trim()) {
    error.value = 'Select a customer or type a new one.'
    return null
  }
  const bodyLines = []
  for (const [index, line] of lines.value.entries()) {
    const unit = parseDecimalToCents(line.unit_price)
    const quantity = creditMemoQuantityScaled(line.quantity)
    if (!line.account_id || unit === null || unit < 0 || quantity === null) {
      error.value = `Check the account, quantity and price on line ${index + 1}.`
      return null
    }
    const amounts = lineAmounts(line)
    bodyLines.push({
      account_id: line.account_id,
      description: line.description.trim(),
      ...(line.service_date.trim() ? { service_date: line.service_date.trim() } : {}),
      quantity: line.quantity.trim(),
      unit_price_cents: unit,
      line_tax_cents: line.tax_code_id || line.secondary_tax_code_id ? 0 : amounts.tax,
      ...(line.item_id ? { item_id: line.item_id } : {}),
      ...(line.tax_code_id ? { tax_code_id: line.tax_code_id } : {}),
      ...(line.secondary_tax_code_id ? { secondary_tax_code_id: line.secondary_tax_code_id } : {}),
      ...(line.class_id ? { class_id: line.class_id } : {}),
      ...(line.location_id ? { location_id: line.location_id } : {}),
      ...(line.discount_pct.trim() ? { line_discount_pct: line.discount_pct.trim() } : {}),
    })
  }
  if (totals.value.total <= 0) {
    error.value = CREDIT_MEMO_TOTAL_ERROR
    return null
  }
  return {
    contact_id: customer.value ?? 0,
    ...(newCustomerName.value.trim() ? { new_contact_name: newCustomerName.value.trim() } : {}),
    ...(number.value.trim() ? { credit_memo_no: number.value.trim() } : {}),
    credit_memo_date: date.value,
    ...(salesRep.value ? { sales_rep_id: salesRep.value } : {}),
    memo: memo.value.trim(),
    ...(customerMessage.value.trim() ? { customer_message: customerMessage.value.trim() } : {}),
    lines: bodyLines,
  }
}

async function save(post: boolean): Promise<void> {
  if (busy.value || (editing.value && lock.blocked.value)) return
  error.value = ''
  notice.value = ''
  const body = payload()
  if (!body) return
  busy.value = true
  try {
    const current = memoRecord.value
    const saved = editing.value && current
      ? await api.updateCreditMemo(slug.value, current.id, body, lock.credentials.value)
      : await api.createCreditMemo(slug.value, body)
    if (post && !saved.journal_entry_id) {
      const posted = await api.runCreditMemoAction(slug.value, saved.id, 'post', editing.value ? lock.credentials.value : undefined)
      await router.push({ name: 'credit-memos-show', params: { ...params.value, id: posted.id } })
    } else {
      await router.push(post
        ? { name: 'credit-memos-show', params: { ...params.value, id: saved.id } }
        : { name: 'credit-memos-edit', params: { ...params.value, id: saved.id } })
    }
  } catch (err) {
    error.value = describe(err)
  } finally {
    busy.value = false
  }
}

async function act(action: 'post' | 'void'): Promise<void> {
  const current = memoRecord.value
  if (busy.value || !current) return
  busy.value = true
  error.value = ''
  try {
    if (!await lock.begin(slug.value, 'credit_memos', current.record_id ?? '')) {
      error.value = lock.message.value
      return
    }
    memoRecord.value = await api.runCreditMemoAction(slug.value, current.id, action, lock.credentials.value)
    confirming.value = null
    if (action === 'void') {
      await router.push({ name: 'credit-memos', params: params.value })
    }
  } catch (err) {
    error.value = describe(err)
  } finally {
    await lock.release()
    busy.value = false
  }
}

function openRefund(): void {
  const current = memoRecord.value
  if (!current || !options.value) return
  refunding.value = true
  refundError.value = ''
  refundMethod.value = 'card'
  refundAmount.value = centsToDecimalString(Math.max(0, current.total_cents - (current.refunded_cents ?? 0)))
  refundDate.value = options.value.today
  refundDeposit.value = options.value.deposit_accounts[0]?.id ?? null
  refundBank.value = bankAccounts.value[0]?.id ?? null
  refundMethodID.value = null
  refundReference.value = ''
}

async function submitRefund(): Promise<void> {
  const current = memoRecord.value
  if (!current || !options.value) return
  const cents = parseDecimalToCents(refundAmount.value)
  if (cents === null || cents <= 0) {
    refundError.value = 'Enter a refund amount greater than zero.'
    return
  }
  busy.value = true
  refundError.value = ''
  try {
    if (!await lock.begin(slug.value, 'credit_memos', current.record_id ?? '')) {
      refundError.value = lock.message.value
      return
    }
    await api.refundCreditMemo(slug.value, current.id, {
      method: refundMethod.value,
      amount_cents: cents,
      refund_date: refundDate.value,
      ...(refundMethod.value === 'card' && refundDeposit.value ? { deposit_to_account_id: refundDeposit.value } : {}),
      ...(refundMethod.value === 'cheque' && refundBank.value ? { bank_account_id: refundBank.value } : {}),
      ...(refundMethodID.value ? { payment_method_id: refundMethodID.value } : {}),
      ...(refundReference.value.trim() ? { reference: refundReference.value.trim() } : {}),
    }, lock.credentials.value)
    memoRecord.value = await api.getCreditMemo(slug.value, current.id)
    notice.value = refundMethod.value === 'cheque' ? 'Draft refund cheque recorded.' : 'Card refund recorded.'
    refunding.value = false
  } catch (err) {
    refundError.value = describe(err)
  } finally {
    await lock.release()
    busy.value = false
  }
}
</script>

<template>
  <AppShell>
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <RouterLink v-if="!listing" :to="{ name: 'credit-memos', params }" class="text-sm text-primary hover:underline">
          Credit memos
        </RouterLink>
        <h1 class="text-2xl font-semibold">
          {{ listing ? 'Credit memos' : editing ? 'Edit credit memo' : form ? 'New credit memo' : memoRecord?.credit_memo_no || 'Credit memo' }}
        </h1>
      </div>
      <div class="flex flex-wrap items-center gap-2">
        <RouterLink v-if="listing" :to="{ name: 'credit-memos-create', params }" :class="primary" data-testid="new-credit-memo">New credit memo</RouterLink>
        <DocumentPrintButton :company="slug" :path="`credit-memos/${memoRecord.id}/print`" v-if="memoRecord && !form" />
        <button v-if="memoRecord && !form && memoRecord.status !== 'voided'" type="button" :class="button"
          @click="router.push({ name: 'credit-memos-edit', params: { ...params, id: memoRecord.id } })">
          Edit
        </button>
      </div>
    </div>
    <Notice kind="error" class="mt-4" :message="error" />
    <Notice kind="status" class="mt-4" :message="notice" />
    <p v-if="loading" class="mt-5 text-sm text-muted-foreground" role="status">Loading credit memos…</p>

    <section v-else-if="listing" class="mt-5">
      <div class="mb-4 flex flex-wrap gap-3">
        <input v-model="search" type="search" aria-label="Search credit memos" placeholder="Search credit memo # or customer…" :class="field" class="max-w-sm" @change="applyCreditMemoFilters">
        <select v-model="status" aria-label="Filter by status" :class="field" class="max-w-40" @change="applyCreditMemoFilters">
          <option value="">All statuses</option>
          <option value="draft">Draft</option>
          <option value="posted">Posted</option>
          <option value="void">Void</option>
        </select>
      </div>
      <div v-if="visibleRows.length" class="overflow-x-auto rounded-lg border border-border">
        <table class="w-full text-left text-sm">
          <thead class="bg-muted"><tr>
            <th class="p-3">Date</th><th class="p-3">Credit memo #</th><th class="p-3">Customer</th>
            <th class="p-3 text-right">Total</th><th class="p-3">Status</th>
          </tr></thead>
          <tbody>
            <tr v-for="row in visibleRows" :key="row.id" class="border-t border-border">
              <td class="p-3">{{ row.credit_memo_date }}</td>
              <td class="p-3 font-mono">
                <RouterLink class="text-primary hover:underline" :to="{ name: 'credit-memos-show', params: { ...params, id: row.id } }">
                  {{ row.credit_memo_no }}
                </RouterLink>
              </td>
              <td class="p-3">{{ row.contact_name || row.contact_id }}</td>
              <td class="p-3 text-right tabular-nums">{{ formatCents(row.total_cents) }}</td>
              <td class="p-3 capitalize">{{ documentStatusLabel(row.status) }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <p v-else class="text-sm text-muted-foreground">No credit memos found.</p>

      <div v-if="listMeta && listMeta.total_pages > 1" class="mt-4 flex items-center justify-between gap-3 text-sm">
        <button type="button" :class="button" :disabled="listMeta.page <= 1 || loading" @click="changeCreditMemoPage(listMeta.page - 1)">Previous</button>
        <span class="text-muted-foreground">Page {{ listMeta.page }} of {{ listMeta.total_pages }}</span>
        <button type="button" :class="button" :disabled="listMeta.page >= listMeta.total_pages || loading" @click="changeCreditMemoPage(listMeta.page + 1)">Next</button>
      </div>
    </section>

    <form v-else-if="form && options" class="mt-5 space-y-5" data-testid="credit-memo-form" @submit.prevent="save(false)">
      <Notice kind="status" :message="lock.message.value" />
      <fieldset :disabled="busy || lock.blocked.value" class="space-y-5">
        <details class="rounded-md border border-border p-3" data-testid="credit-memo-field-visibility">
          <summary class="cursor-pointer text-sm font-medium">Fields</summary>
          <div class="mt-3 grid gap-2 text-sm sm:grid-cols-3 lg:grid-cols-4">
            <label v-for="option in fieldOptions" :key="option[0]" class="flex items-center gap-2">
              <input
                type="checkbox"
                :checked="showField(option[0])"
                :data-testid="`credit-memo-field-${option[0]}`"
                @change="toggleField(option[0], $event)"
              />
              <span>{{ option[1] }}</span>
            </label>
          </div>
        </details>
        <div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
          <label class="space-y-1 text-sm sm:col-span-2">Customer
            <select v-model="customer" @change="chooseCustomer" data-testid="credit-memo-customer" :required="!newCustomerName.trim()" :class="field">
              <option :value="null">Select a customer</option>
              <option v-for="row in options.customers" :key="row.id" :value="row.id">{{ row.display_name }}</option>
            </select>
          </label>
          <NewContactField v-model="newCustomerName" :selected="customer" label="Or create a new customer" testid="credit-memo-new-customer" placeholder="Type a new customer name" />
          <label class="space-y-1 text-sm">Credit memo #
            <input v-model="number" maxlength="40" :class="field">
          </label>
          <label class="space-y-1 text-sm">Date
            <input v-model="date" type="date" required :class="field">
          </label>
          <label v-if="companyFeatures.enabled('features_employees') && showField('show_sales_rep')" class="space-y-1 text-sm">Sales rep
            <select v-model.number="salesRep" :class="field">
              <option :value="null">None</option>
              <option v-for="row in options.sales_reps" :key="row.id" :value="row.id">{{ row.name }}</option>
            </select>
          </label>
          <label v-if="showField('show_memo')" class="space-y-1 text-sm sm:col-span-3">Memo
            <input v-model="memo" :class="field">
          </label>
          <label v-if="showField('show_customer_message')" class="space-y-1 text-sm sm:col-span-3">Customer message
            <input v-model="customerMessage" :class="field">
          </label>
        </div>

        <div class="space-y-3">
          <div v-for="(line, index) in lines" :key="line.key" class="grid gap-3 rounded-lg border border-border p-3 sm:grid-cols-2 lg:grid-cols-4" data-testid="credit-memo-line">
            <label v-if="showField('show_item_column')" class="text-sm">Item
              <select v-model.number="line.item_id" data-testid="credit-memo-line-item" :class="field" @change="chooseItem(line)">
                <option :value="null">No item</option>
                <option v-for="item in catalogItems" :key="item.id" :value="item.id">{{ item.name }}</option>
              </select>
            </label>
            <label v-if="showField('show_account_column')" class="text-sm">Account
              <select v-model.number="line.account_id" data-testid="credit-memo-line-account" :class="field" @change="chooseAccount(line)">
                <option :value="null" disabled>Select an account</option>
                <option v-for="account in incomeAccounts" :key="account.id" :value="account.id">{{ account.code }} · {{ account.name }}</option>
              </select>
            </label>
            <label class="text-sm sm:col-span-2">Description
              <input v-model="line.description" data-testid="credit-memo-line-description" :class="field">
            </label>
            <label v-if="showField('show_service_date_column')" class="text-sm">Service date
              <input v-model="line.service_date" type="date" :class="field">
            </label>
            <label v-if="showField('show_qty_column')" class="text-sm">Quantity
              <input v-model="line.quantity" data-testid="credit-memo-line-quantity" inputmode="decimal" :class="field">
            </label>
            <label class="text-sm">Unit price
              <input v-model="line.unit_price" data-testid="credit-memo-line-unit-price" inputmode="decimal" :class="field">
            </label>
            <label v-if="showField('show_tax_column')" class="text-sm">Tax
              <select v-model.number="line.tax_code_id" data-testid="credit-memo-line-tax-code" :class="field">
                <option :value="null">None</option>
                <option v-for="code in options.tax_codes" :key="code.id" :value="code.id">{{ code.code }} · {{ code.rate }}%</option>
              </select>
            </label>
            <label v-if="showField('show_tax_column')" class="text-sm">Second tax
              <select v-model.number="line.secondary_tax_code_id" data-testid="credit-memo-line-secondary-tax" :class="field">
                <option :value="null">None</option>
                <option v-for="code in options.tax_codes" :key="code.id" :value="code.id">{{ code.code }} · {{ code.rate }}%</option>
              </select>
            </label>
            <label class="text-sm">Discount %
              <input v-model="line.discount_pct" inputmode="decimal" :class="field">
            </label>
            <label class="text-sm">Tax amount (uncoded)
              <input v-model="line.tax" data-testid="credit-memo-line-tax" inputmode="decimal" :class="field">
            </label>
            <label v-if="companyFeatures.enabled('features_classes')" class="text-sm">Class
              <select v-model.number="line.class_id" :class="field">
                <option :value="null">None</option>
                <option v-for="row in options.classes" :key="row.id" :value="row.id">{{ row.name }}</option>
              </select>
            </label>
            <label v-if="companyFeatures.enabled('features_locations')" class="text-sm">Location
              <select v-model.number="line.location_id" :class="field">
                <option :value="null">None</option>
                <option v-for="row in options.locations" :key="row.id" :value="row.id">{{ row.name }}</option>
              </select>
            </label>
            <div class="flex items-end justify-end gap-4 lg:col-span-2">
              <output class="py-2 text-sm tabular-nums">{{ formatCents(lineAmounts(line).total) }}</output>
              <button v-if="lines.length > 1" type="button" :class="button" @click="removeLine(index)">Remove</button>
            </div>
          </div>
          <div class="flex items-center justify-between">
            <button type="button" data-testid="add-credit-memo-line" :class="button" @click="addLine">Add line</button>
            <div class="flex gap-4 text-sm">
              <span>Subtotal: <span class="font-mono tabular-nums" data-testid="credit-memo-subtotal">{{ formatCents(totals.subtotal) }}</span></span>
              <span>Tax: <span class="font-mono tabular-nums" data-testid="credit-memo-tax">{{ formatCents(totals.tax) }}</span></span>
              <span>Total: <span class="font-mono font-semibold tabular-nums" data-testid="credit-memo-total">{{ formatCents(totals.total) }}</span></span>
            </div>
          </div>
        </div>

        <div class="flex flex-wrap gap-2">
          <button v-if="!memoRecord?.journal_entry_id" type="submit" :class="button">Save draft</button>
          <button type="button" data-testid="post-credit-memo" :class="primary" :disabled="busy" @click="save(true)">
            {{ memoRecord?.journal_entry_id ? 'Save changes' : 'Post credit memo' }}
          </button>
          <RouterLink :to="memoRecord ? { name: 'credit-memos-show', params: { ...params, id: memoRecord.id } } : { name: 'credit-memos', params }" :class="button">
            Cancel
          </RouterLink>
        </div>
      </fieldset>
    </form>

    <section v-else-if="memoRecord" class="mt-5 space-y-4">
      <dl class="grid grid-cols-2 gap-3 rounded-lg border border-border p-4 text-sm sm:grid-cols-4">
        <div><dt class="text-muted-foreground">Customer</dt><dd>{{ memoRecord.contact_name || memoRecord.contact_id }}</dd></div>
        <div><dt class="text-muted-foreground">Date</dt><dd>{{ memoRecord.credit_memo_date }}</dd></div>
        <div><dt class="text-muted-foreground">Status</dt><dd class="capitalize">{{ documentStatusLabel(memoRecord.status) }}</dd></div>
        <div v-if="memoRecord.refunded_cents"><dt class="text-muted-foreground">Refunded</dt><dd class="tabular-nums">{{ formatCents(memoRecord.refunded_cents) }}</dd></div>
        <div v-if="memoRecord.sales_rep_id"><dt class="text-muted-foreground">Sales rep</dt><dd>{{ memoRecord.sales_rep_name || memoRecord.sales_rep_id }}</dd></div>
      </dl>
      <p v-if="memoRecord.memo" class="whitespace-pre-wrap text-sm text-muted-foreground">{{ memoRecord.memo }}</p>
      <div class="overflow-x-auto rounded-lg border border-border">
        <table class="w-full text-left text-sm">
          <thead class="bg-muted"><tr>
            <th class="p-3">Description</th><th class="p-3">Account</th>
            <th class="p-3 text-right">Qty</th><th class="p-3 text-right">Unit</th>
            <th class="p-3 text-right">Tax</th><th class="p-3 text-right">Total</th>
          </tr></thead>
          <tbody>
            <tr v-for="line in memoRecord.lines" :key="line.id" class="border-t border-border">
              <td class="p-3">{{ line.description }}</td>
              <td class="p-3">{{ accountName(line.account_id) }}</td>
              <td class="p-3 text-right">{{ line.quantity }}</td>
              <td class="p-3 text-right tabular-nums">{{ formatCents(line.unit_price_cents) }}</td>
              <td class="p-3 text-right tabular-nums">{{ formatCents(line.line_tax_cents + (line.secondary_tax_cents ?? 0)) }}</td>
              <td class="p-3 text-right tabular-nums">{{ formatCents(line.line_total_cents) }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <dl class="ml-auto grid max-w-xs grid-cols-2 gap-2 text-sm tabular-nums">
        <dt>Subtotal</dt><dd class="text-right">{{ formatCents(memoRecord.subtotal_cents) }}</dd>
        <dt>Tax</dt><dd class="text-right">{{ formatCents(memoRecord.tax_cents) }}</dd>
        <dt class="font-semibold">Total</dt><dd class="text-right font-semibold">{{ formatCents(memoRecord.total_cents) }}</dd>
      </dl>

      <div v-if="memoRecord.refunds?.length" class="rounded-lg border border-border p-4 text-sm">
        <h2 class="font-semibold">Refunds</h2>
        <ul class="mt-2 space-y-1">
          <li v-for="refund in memoRecord.refunds" :key="`${refund.kind}-${refund.id}`" class="flex justify-between">
            <span>{{ refund.kind === 'cheque' ? 'Cheque' : 'Card' }} {{ refund.number }} · {{ refund.date }}</span>
            <span class="tabular-nums">{{ formatCents(refund.amount_cents) }}</span>
          </li>
        </ul>
      </div>

      <div class="flex flex-wrap gap-2">
        <button v-if="memoRecord.status === 'posted' && memoRecord.total_cents - (memoRecord.refunded_cents ?? 0) > 0"
          type="button" data-testid="refund-credit-memo" :class="primary" :disabled="busy" @click="openRefund">Refund to client</button>
        <button v-if="memoRecord.status === 'draft'" type="button" :class="button" :disabled="busy" @click="act('post')">Post</button>
        <button v-if="memoRecord.status !== 'voided' && memoRecord.status !== 'draft'" type="button" :class="button"
          :disabled="busy" @click="confirming = 'void'">Void</button>
      </div>

      <form v-if="refunding && options" data-testid="refund-form" class="space-y-3 rounded-lg border border-border p-4" @submit.prevent="submitRefund">
        <h2 class="font-semibold">Refund to client</h2>
        <Notice v-if="refundError" kind="error" :message="refundError" />
        <div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          <label class="text-sm">Method
            <select v-model="refundMethod" :class="field">
              <option value="card">Card</option>
              <option value="cheque">Cheque</option>
            </select>
          </label>
          <label class="text-sm">Amount
            <input v-model="refundAmount" inputmode="decimal" required :class="field">
          </label>
          <label class="text-sm">Date
            <input v-model="refundDate" type="date" required :class="field">
          </label>
          <label v-if="refundMethod === 'card'" class="text-sm">Refund from
            <select v-model.number="refundDeposit" required :class="field">
              <option v-for="account in depositAccounts" :key="account.id" :value="account.id">{{ account.code }} · {{ account.name }}</option>
            </select>
          </label>
          <label v-if="refundMethod === 'cheque'" class="text-sm">Bank account
            <select v-model.number="refundBank" required :class="field">
              <option v-for="account in bankAccounts" :key="account.id" :value="account.id">{{ account.code }} · {{ account.name }}</option>
            </select>
          </label>
          <label class="text-sm">Payment method
            <select v-model.number="refundMethodID" :class="field">
              <option :value="null">None</option>
              <option v-for="row in options.payment_methods" :key="row.id" :value="row.id">{{ row.name }}</option>
            </select>
          </label>
        </div>
        <div class="flex gap-2">
          <button type="submit" :class="primary" :disabled="busy">Record refund</button>
          <button type="button" :class="button" @click="refunding = false">Cancel</button>
        </div>
      </form>

      <div v-if="confirming" class="space-y-3 rounded-lg border border-border p-4 text-sm">
        <p>Void this credit memo and reverse its posting?</p>
        <div class="flex gap-2">
          <button type="button" :class="button" :disabled="busy" @click="act('void')">Confirm void</button>
          <button type="button" :class="button" :disabled="busy" @click="confirming = null">Cancel</button>
        </div>
      </div>

      <AttachmentsPanel :slug="slug" document-type="credit_memo" :document-id="memoRecord.id" />
    </section>
  </AppShell>
</template>
