<script setup lang="ts">
import { documentStatusLabel } from '@/format'
import { usableDefaultTaxCodeId } from '@/documents/taxDefaults'
import DocumentPrintButton from '@/components/DocumentPrintButton.vue'
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { centsToDecimalString, formatCents, parseDecimalToCents, todayDateString } from '@/accounting/api'
import AppShell from '@/components/AppShell.vue'
import NewContactField from '@/components/NewContactField.vue'
import { useCompanyFeatures } from '@/companies/features'
import AttachmentsPanel from '@/components/AttachmentsPanel.vue'
import Notice from '@/components/Notice.vue'
import {
  documentsApi, DocumentsApiError, lineSubtotalCents, parseQuantityToScaledUnits,
  type SalesReceipt, type SalesReceiptLineInput, type SalesReceiptOptions, type SalesReceiptsApi,
} from '@/documents/api'
import { applyCatalogItem, type SalesLineDefaults } from '@/documents/salesLineDefaults'
import { taxCentsFromPercent } from '@/documents/salesTax'
import type { EditLocksApi } from '@/editlock/api'
import { useServerEditLock } from '@/editlock/useEditLock'

const props = defineProps<{ api?: SalesReceiptsApi; locks?: EditLocksApi }>()
const api = props.api ?? documentsApi
const route = useRoute()
const router = useRouter()
const slug = computed(() => String(route.params.company ?? ''))
const companyFeatures = useCompanyFeatures(slug)
void companyFeatures.load()
const params = computed(() => ({ company: slug.value }))
const mode = computed(() => String(route.name))
const editing = computed(() => mode.value === 'sales-receipts-edit')
const form = computed(() => editing.value || mode.value === 'sales-receipts-create')
const listing = computed(() => mode.value === 'sales-receipts')
const lock = useServerEditLock({ locks: props.locks })

interface Line extends SalesLineDefaults {
  key: number
  item_id: number | null
  quantity: string
  discount: string
  fixedDiscount: number
  serviceDate: string
  class_id: number | null
  location_id: number | null
  fund_id: number | null
}

let nextKey = 0
function newLine(): Line {
  return { key: ++nextKey, item_id: null, account_id: null, description: '', quantity: '1',
    unit_price: '', discount: '', fixedDiscount: 0, serviceDate: '', tax_code_id: null, secondary_tax_code_id: null,
    class_id: null, location_id: null, fund_id: null }
}

const receipts = ref<SalesReceipt[]>([])
const receipt = ref<SalesReceipt | null>(null)
const customers = ref<SalesReceiptOptions['customers']>([])
const accounts = ref<SalesReceiptOptions['accounts']>([])
const items = ref<SalesReceiptOptions['items']>([])
const bundleComponents = ref<SalesReceiptOptions['bundle_components']>([])
const taxes = ref<SalesReceiptOptions['tax_codes']>([])
const methods = ref<SalesReceiptOptions['payment_methods']>([])
const classes = ref<NonNullable<SalesReceiptOptions['classes']>>([])
const locations = ref<NonNullable<SalesReceiptOptions['locations']>>([])
const funds = ref<NonNullable<SalesReceiptOptions['funds']>>([])
const loading = ref(true)
const busy = ref(false)
const error = ref('')
const search = ref(typeof route.query.q === 'string' ? route.query.q : '')
const confirming = ref<'void' | 'delete' | null>(null)
const listMeta = ref<{ page: number; per_page: number; total: number; total_pages: number } | null>(null)
const listPage = ref(
  typeof route.query.page === 'string' && Number.isInteger(Number(route.query.page)) && Number(route.query.page) > 0
    ? Number(route.query.page)
    : 1,
)
const customer = ref<number | null>(null)
const newCustomerName = ref('')
const number = ref('')
const date = ref(todayDateString())
const deposit = ref<number | null>(null)
const method = ref<number | null>(null)
const reference = ref('')
const memo = ref('')
const lines = ref<Line[]>([])

const bankAccounts = computed(() => accounts.value.filter((a) =>
  (a.active || a.id === deposit.value) && ['bank', 'undeposited_funds'].includes(a.subtype)))
const selectableItems = computed(() => items.value.filter((row) =>
  row.active || lines.value.some((line) => line.item_id === row.id)))
const incomeAccounts = computed(() => accounts.value.filter((a) =>
  (a.active && a.type === 'income') || lines.value.some((line) => line.account_id === a.id)))
const visibleReceipts = computed(() => receipts.value)

function salesReceiptQuery(): Record<string, string> {
  return {
    ...(search.value.trim() ? { q: search.value.trim() } : {}),
    ...(listPage.value > 1 ? { page: String(listPage.value) } : {}),
  }
}

async function loadSalesReceiptList(): Promise<void> {
  const page = await api.listSalesReceipts(slug.value, {
    q: search.value.trim() || undefined,
    page: listPage.value,
    per_page: 25,
  })
  receipts.value = page.items
  listMeta.value = page.meta ?? null
  void router.replace({ query: salesReceiptQuery() })
}

function applySalesReceiptSearch(): void {
  listPage.value = 1
  void loadSalesReceiptList()
}

function changeSalesReceiptPage(page: number): void {
  listPage.value = Math.max(1, page)
  void loadSalesReceiptList()
}
const field = 'w-full rounded-md border border-border bg-background px-3 py-2 text-sm'
const button = 'rounded-md border border-border px-3 py-2 text-sm font-medium hover:bg-muted disabled:opacity-50'

function describe(err: unknown): string {
  if (err instanceof DocumentsApiError && err.payload && typeof err.payload === 'object' && 'errors' in err.payload) {
    const fields = err.payload.errors as Record<string, string[]>
    return Object.values(fields).flat().join(' ') || err.message
  }
  return err instanceof Error ? err.message : 'The sales receipt request failed.'
}

function loadForm(value: SalesReceipt | null, options: SalesReceiptOptions): void {
  customer.value = value?.contact_id ?? null
  newCustomerName.value = ''
  number.value = value?.sales_receipt_no ?? options.next_number
  date.value = value?.receipt_date ?? options.today
  deposit.value = value?.deposit_to_account_id ??
    bankAccounts.value.find((a) => a.subtype === 'undeposited_funds')?.id ?? bankAccounts.value[0]?.id ?? null
  method.value = value?.payment_method_id ?? null
  reference.value = value?.reference ?? ''
  memo.value = value?.memo ?? ''
  lines.value = value?.lines?.map((line) => ({
    key: ++nextKey, item_id: line.item_id ?? null, account_id: line.account_id, description: line.description,
    quantity: line.quantity, unit_price: centsToDecimalString(line.unit_price_cents),
    discount: line.line_discount_pct ?? '', fixedDiscount: line.line_discount_cents ?? 0,
    serviceDate: line.service_date ?? '', tax_code_id: line.tax_code_id ?? null,
    secondary_tax_code_id: line.secondary_tax_code_id ?? null,
    class_id: line.class_id ?? null, location_id: line.location_id ?? null, fund_id: line.fund_id ?? null,
  })) ?? [newLine()]
}

watch(() => route.fullPath, async (_, __, onCleanup) => {
  let cancelled = false
  onCleanup(() => { cancelled = true })
  const company = slug.value
  await lock.release()
  if (cancelled || !mode.value.startsWith('sales-receipts')) return
  loading.value = true
  error.value = ''
  confirming.value = null
  receipt.value = null
  try {
    if (listing.value) {
      const page = await api.listSalesReceipts(company, {
        q: search.value.trim() || undefined,
        page: listPage.value,
        per_page: 25,
      })
      if (!cancelled) {
        receipts.value = page.items
        listMeta.value = page.meta ?? null
      }
      return
    }
    const id = Number(route.params.id)
    const current = Number.isSafeInteger(id) && id > 0 ? await api.getSalesReceipt(company, id) : null
    if (cancelled) return
    receipt.value = current
    if (!form.value) {
      if (!current) error.value = 'Sales receipt not found.'
      return
    }
    if (editing.value) {
      if (!current || current.status === 'voided') {
        error.value = 'This sales receipt cannot be edited.'
        return
      }
      await lock.begin(company, 'sales_receipts', current.record_id)
      if (cancelled) return
    }
    const options = await api.getSalesReceiptOptions(company)
    if (cancelled) return
    accounts.value = options.accounts
    customers.value = options.customers.filter((row) => row.active || row.id === current?.contact_id)
    items.value = options.items
    bundleComponents.value = options.bundle_components
    taxes.value = options.tax_codes.filter((row) => row.is_active ||
      current?.lines?.some((line) => row.id === line.tax_code_id || row.id === line.secondary_tax_code_id))
    methods.value = options.payment_methods.filter((row) => row.is_active || row.id === current?.payment_method_id)
    classes.value = options.classes ?? []
    locations.value = options.locations ?? []
    funds.value = options.funds ?? []
    loadForm(current, options)
  } catch (err) {
    if (!cancelled) error.value = describe(err)
  } finally {
    if (!cancelled) loading.value = false
  }
}, { immediate: true })

function chooseItem(line: Line, index: number): void {
  const components = bundleComponents.value.filter((component) => component.bundle_id === line.item_id)
  if (components.length) {
    const expanded = components.flatMap((component) => {
      const item = items.value.find((row) => row.id === component.item_id)
      if (!item) return []
      const child = { ...newLine(), item_id: item.id, quantity: component.quantity }
      return [applyCatalogItem(child, item, centsToDecimalString, taxes.value)]
    })
    if (expanded.length) {
      lines.value.splice(index, 1, ...expanded)
      return
    }
  }
  const item = items.value.find((row) => row.id === line.item_id)
  if (item) {
    const fresh = { ...line, account_id: null, description: '', unit_price: '', tax_code_id: null, secondary_tax_code_id: null }
    Object.assign(line, applyCatalogItem(fresh, item, centsToDecimalString, taxes.value))
  }
}

function chooseCustomer(): void {
  const selected = customers.value.find((row) => row.id === customer.value)
  const code = usableDefaultTaxCodeId(selected?.default_tax_code_id, taxes.value, 'sale_only')
  if (!code) return
  for (const line of lines.value) {
    if (!line.tax_code_id) line.tax_code_id = code
  }
}

function estimate(line: Line): number | null {
  const unit = parseDecimalToCents(line.unit_price)
  if (unit === null) return null
  const gross = lineSubtotalCents(unit, line.quantity)
  if (gross === null) return null
  const discount = line.discount.trim() ? taxCentsFromPercent(gross, line.discount) : line.fixedDiscount
  if (discount === null) return null
  const net = gross - Math.max(0, Math.min(gross, discount))
  const rate = (id: number | null) => taxes.value.find((tax) => tax.id === id)?.rate ?? '0'
  return net + (taxCentsFromPercent(net, rate(line.tax_code_id)) ?? 0) +
    (taxCentsFromPercent(net, rate(line.secondary_tax_code_id)) ?? 0)
}

const total = computed(() => lines.value.reduce((sum, line) => sum + (estimate(line) ?? 0), 0))

async function save(post: boolean): Promise<void> {
  if (busy.value || (editing.value && lock.blocked.value)) return
  error.value = ''
  if (!deposit.value || !date.value) {
    error.value = 'Select a deposit account and receipt date.'
    return
  }
  const payloadLines: SalesReceiptLineInput[] = []
  for (const [index, line] of lines.value.entries()) {
    const price = parseDecimalToCents(line.unit_price)
    const quantity = parseQuantityToScaledUnits(line.quantity)
    if (!line.account_id || price === null || quantity === null || quantity < 0 ||
        (line.discount.trim() && (!/^\d+(?:\.\d+)?$/.test(line.discount.trim()) || Number(line.discount) > 100))) {
      error.value = `Check the account, quantity, price and discount on line ${index + 1}.`
      return
    }
    payloadLines.push({
      account_id: line.account_id, item_id: line.item_id ?? undefined, description: line.description.trim(),
      quantity: line.quantity, unit_price_cents: price, line_tax_cents: 0,
      tax_code_id: line.tax_code_id ?? undefined, secondary_tax_code_id: line.secondary_tax_code_id ?? undefined,
      line_discount_pct: line.discount.trim() || undefined,
      line_discount_cents: line.discount.trim() ? undefined : line.fixedDiscount,
      service_date: line.serviceDate || undefined,
      class_id: line.class_id ?? undefined,
      location_id: line.location_id ?? undefined,
      fund_id: line.fund_id ?? undefined,
    })
  }
  busy.value = true
  try {
    const value = {
      contact_id: customer.value ?? undefined,
      ...(newCustomerName.value.trim() ? { new_contact_name: newCustomerName.value.trim() } : {}),
      sales_receipt_no: number.value.trim(), receipt_date: date.value,
      deposit_to_account_id: deposit.value, payment_method_id: method.value ?? undefined,
      reference: reference.value.trim(), memo: memo.value.trim(), lines: payloadLines, post,
    }
    const current = receipt.value
    const saved = editing.value && current
      ? await api.updateSalesReceipt(slug.value, current.id, { ...value, expected_updated: current.updated }, lock.credentials.value)
      : await api.createSalesReceipt(slug.value, value)
    await router.push({ name: 'sales-receipts-show', params: { ...params.value, id: saved.id } })
  } catch (err) {
    error.value = describe(err)
  } finally {
    busy.value = false
  }
}

async function act(action: 'post' | 'void' | 'delete'): Promise<void> {
  const current = receipt.value
  if (busy.value || !current) return
  busy.value = true
  error.value = ''
  try {
    if (!await lock.begin(slug.value, 'sales_receipts', current.record_id)) {
      error.value = lock.message.value
      return
    }
    if (action === 'delete') {
      await api.deleteSalesReceipt(slug.value, current.id, lock.credentials.value)
      await router.push({ name: 'sales-receipts', params: params.value })
    } else {
      receipt.value = await api.runSalesReceiptAction(slug.value, current.id, action, lock.credentials.value)
    }
    confirming.value = null
  } catch (err) {
    error.value = describe(err)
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
        <RouterLink v-if="!listing" :to="{ name: 'sales-receipts', params }" class="text-sm text-primary hover:underline">
          Sales receipts
        </RouterLink>
        <h1 class="text-2xl font-semibold">
          {{ listing ? 'Sales receipts' : editing ? 'Edit sales receipt' : form ? 'New sales receipt' : receipt?.sales_receipt_no || 'Sales receipt' }}
        </h1>
      </div>
      <RouterLink v-if="listing" :to="{ name: 'sales-receipts-create', params }" :class="button">New sales receipt</RouterLink>
      <DocumentPrintButton :company="slug" :path="`sales-receipts/${receipt.id}/print`" v-if="receipt && !form" />
      <RouterLink v-if="receipt && !form && receipt.status !== 'voided'"
        :to="{ name: 'sales-receipts-edit', params: { ...params, id: receipt.id } }" :class="button">Edit</RouterLink>
    </div>
    <Notice kind="error" class="mt-4" :message="error" />
    <p v-if="loading" class="mt-5 text-sm text-muted-foreground" role="status">Loading sales receipts…</p>
    <section v-else-if="listing" class="mt-5">
      <div class="mb-4 flex flex-wrap gap-3">
        <input v-model="search" type="search" aria-label="Search sales receipts" placeholder="Search receipts" :class="field" class="max-w-sm" @change="applySalesReceiptSearch">
        <button type="button" :class="button" @click="applySalesReceiptSearch">Search</button>
      </div>
      <div v-if="visibleReceipts.length" class="overflow-x-auto rounded-lg border border-border">
        <table class="w-full text-left text-sm">
          <thead class="bg-muted"><tr>
            <th class="p-3">Receipt #</th><th class="p-3">Date</th><th class="p-3">Customer</th><th class="p-3">Deposited to</th><th class="p-3">Status</th><th class="p-3 text-right">Total</th>
          </tr></thead>
          <tbody>
            <tr v-for="row in visibleReceipts" :key="row.id" class="border-t border-border">
              <td class="p-3"><RouterLink class="text-primary hover:underline" :to="{ name: 'sales-receipts-show', params: { ...params, id: row.id } }">{{ row.sales_receipt_no }}</RouterLink></td>
              <td class="p-3">{{ row.receipt_date }}</td><td class="p-3">{{ row.contact_name || 'Cash sale' }}</td>
              <td class="p-3">{{ row.deposit_account_name }}</td>
              <td class="p-3 capitalize">{{ documentStatusLabel(row.status) }}</td>
              <td class="p-3 text-right tabular-nums">{{ formatCents(row.total_cents) }} {{ row.currency_code }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <p v-else class="text-sm text-muted-foreground">No sales receipts found.</p>

      <div v-if="listMeta && listMeta.total_pages > 1" class="mt-4 flex items-center justify-between gap-3 text-sm">
        <button type="button" :class="button" :disabled="listMeta.page <= 1 || busy" @click="changeSalesReceiptPage(listMeta.page - 1)">Previous</button>
        <span class="text-muted-foreground">Page {{ listMeta.page }} of {{ listMeta.total_pages }}</span>
        <button type="button" :class="button" :disabled="listMeta.page >= listMeta.total_pages || busy" @click="changeSalesReceiptPage(listMeta.page + 1)">Next</button>
      </div>
    </section>

    <form v-else-if="form && (!editing || (receipt && receipt.status !== 'voided'))" class="mt-5 space-y-5" @submit.prevent="save(false)">
      <Notice kind="status" :message="lock.message.value" />
      <fieldset :disabled="busy || lock.blocked.value" class="space-y-5">
        <div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          <label class="space-y-1 text-sm">Customer
            <select v-model="customer" data-testid="sales-receipt-customer" :class="field" @change="chooseCustomer"><option :value="null">Cash sale</option>
              <option v-for="row in customers" :key="row.id" :value="row.id">{{ row.display_name }}</option>
            </select>
          </label>
          <NewContactField v-model="newCustomerName" :selected="customer" label="Or create a new customer" testid="sales-receipt-new-customer" placeholder="Type a new customer name" />
          <label class="space-y-1 text-sm">Receipt #
            <input v-model="number" maxlength="40" placeholder="Assigned on save" :class="field">
          </label>
          <label class="space-y-1 text-sm">Date
            <input v-model="date" type="date" required :class="field">
          </label>
          <label class="space-y-1 text-sm">Deposit to
            <select v-model="deposit" required :class="field"><option :value="null" disabled>Select an account</option>
              <option v-for="row in bankAccounts" :key="row.id" :value="row.id">{{ row.code }} · {{ row.name }}</option>
            </select>
          </label>
          <label class="space-y-1 text-sm">Payment method
            <select v-model="method" :class="field"><option :value="null">None</option>
              <option v-for="row in methods" :key="row.id" :value="row.id">{{ row.name }}</option>
            </select>
          </label>
          <label class="space-y-1 text-sm">Reference
            <input v-model="reference" maxlength="100" :class="field">
          </label>
        </div>
        <label class="block space-y-1 text-sm">Memo<textarea v-model="memo" rows="2" :class="field" /></label>
        <div class="space-y-3">
          <div v-for="(line, index) in lines" :key="line.key" class="grid gap-3 rounded-lg border border-border p-3 sm:grid-cols-2 lg:grid-cols-4">
            <label class="text-sm">Item<select v-model="line.item_id" data-testid="sales-receipt-line-item" :class="field" @change="chooseItem(line, index)">
              <option :value="null">No item</option>
              <option v-for="item in selectableItems" :key="item.id" :value="item.id">{{ item.name }}</option>
            </select></label>
            <label class="text-sm">Income account<select v-model="line.account_id" :class="field">
              <option :value="null" disabled>Select an account</option>
              <option v-for="account in incomeAccounts" :key="account.id" :value="account.id">{{ account.code }} · {{ account.name }}</option>
            </select></label>
            <label class="text-sm sm:col-span-2">Description<input v-model="line.description" :class="field"></label>
            <label class="text-sm">Quantity<input v-model="line.quantity" inputmode="decimal" :class="field"></label>
            <label class="text-sm">Unit price<input v-model="line.unit_price" inputmode="decimal" :class="field"></label>
            <label class="text-sm">Discount %<input v-model="line.discount" inputmode="decimal" :class="field" @input="line.fixedDiscount = 0"></label>
            <label v-if="companyFeatures.enabled('features_classes')" class="text-sm">Class<select v-model.number="line.class_id" :class="field">
              <option :value="null">None</option><option v-for="option in classes" :key="option.id" :value="option.id">{{ option.name }}</option>
            </select></label>
            <label v-if="companyFeatures.enabled('features_locations')" class="text-sm">Location<select v-model.number="line.location_id" :class="field">
              <option :value="null">None</option><option v-for="option in locations" :key="option.id" :value="option.id">{{ option.name }}</option>
            </select></label>
            <label class="text-sm">Fund<select v-model.number="line.fund_id" :class="field">
              <option :value="null">None</option><option v-for="option in funds" :key="option.id" :value="option.id">{{ option.name }}</option>
            </select></label>
            <label class="text-sm">Tax<select v-model="line.tax_code_id" data-testid="sales-receipt-line-tax" :class="field">
              <option :value="null">None</option><option v-for="tax in taxes" :key="tax.id" :value="tax.id">{{ tax.code }} · {{ tax.rate }}%</option>
            </select></label>
            <label v-if="taxes.length > 1 || line.secondary_tax_code_id" class="text-sm">Secondary tax<select v-model="line.secondary_tax_code_id" data-testid="sales-receipt-line-secondary-tax" :class="field">
              <option :value="null">None</option><option v-for="tax in taxes" :key="tax.id" :value="tax.id">{{ tax.code }} · {{ tax.rate }}%</option>
            </select></label>
            <div class="flex items-end justify-end gap-4 lg:col-start-4">
              <output class="py-2 text-sm tabular-nums" aria-label="Line total">{{ formatCents(estimate(line) ?? 0) }}</output>
              <button v-if="lines.length > 1" type="button" :class="button" @click="lines.splice(index, 1)">Remove</button>
            </div>
          </div>
          <div class="flex items-center justify-between">
            <button type="button" :class="button" @click="lines.push(newLine())">Add line</button>
            <p class="font-semibold tabular-nums">Total {{ formatCents(total) }}</p>
          </div>
        </div>
        <div class="flex flex-wrap gap-2">
          <button type="submit" :class="button">{{ receipt?.status === 'posted' ? 'Save changes' : 'Save draft' }}</button>
          <button v-if="receipt?.status !== 'posted'" type="button" class="rounded-md bg-primary px-3 py-2 text-sm font-medium text-primary-foreground" @click="save(true)">Save and post</button>
          <RouterLink :to="receipt ? { name: 'sales-receipts-show', params: { ...params, id: receipt.id } } : { name: 'sales-receipts', params }" :class="button">Cancel</RouterLink>
        </div>
      </fieldset>
    </form>

    <section v-else-if="receipt" class="mt-5 space-y-4">
      <dl class="grid grid-cols-2 gap-3 rounded-lg border border-border p-4 text-sm sm:grid-cols-4">
        <div><dt class="text-muted-foreground">Customer</dt><dd>{{ receipt.contact_name || 'Cash sale' }}</dd></div>
        <div><dt class="text-muted-foreground">Date</dt><dd>{{ receipt.receipt_date }}</dd></div>
        <div><dt class="text-muted-foreground">Status</dt><dd class="capitalize">{{ documentStatusLabel(receipt.status) }}</dd></div>
        <div><dt class="text-muted-foreground">Reference</dt><dd>{{ receipt.reference || '—' }}</dd></div>
      </dl>
      <p v-if="receipt.memo" class="whitespace-pre-wrap text-sm">{{ receipt.memo }}</p>
      <div class="overflow-x-auto rounded-lg border border-border">
        <table class="w-full text-left text-sm">
          <thead class="bg-muted"><tr><th class="p-3">Description</th><th class="p-3 text-right">Quantity</th><th class="p-3 text-right">Amount</th></tr></thead>
          <tbody><tr v-for="line in receipt.lines" :key="line.id" class="border-t border-border">
            <td class="p-3">{{ line.description || 'Sale' }}</td><td class="p-3 text-right">{{ line.quantity }}</td>
            <td class="p-3 text-right tabular-nums">{{ formatCents(line.line_subtotal_cents) }}</td>
          </tr></tbody>
        </table>
      </div>
      <dl class="ml-auto grid max-w-xs grid-cols-2 gap-2 text-sm tabular-nums">
        <dt>Subtotal</dt><dd class="text-right">{{ formatCents(receipt.subtotal_cents) }}</dd>
        <dt>Tax</dt><dd class="text-right">{{ formatCents(receipt.tax_cents) }}</dd>
        <dt class="font-semibold">Total</dt><dd class="text-right font-semibold">{{ formatCents(receipt.total_cents) }} {{ receipt.currency_code }}</dd>
      </dl>
      <div class="flex flex-wrap gap-2">
        <button v-if="receipt.status === 'draft'" type="button" :class="button" :disabled="busy" @click="act('post')">Post</button>
        <button v-if="receipt.status === 'draft'" type="button" :class="button" :disabled="busy" @click="confirming = 'delete'">Delete draft</button>
        <button v-if="receipt.status === 'posted'" type="button" :class="button" :disabled="busy" @click="confirming = 'void'">Void</button>
      </div>
      <div v-if="confirming" class="space-y-3 rounded-lg border border-border p-4 text-sm">
        <p>{{ confirming === 'void' ? 'Void this sales receipt and reverse its posting?' : 'Delete this draft sales receipt?' }}</p>
        <div class="flex gap-2">
          <button type="button" :class="button" :disabled="busy" @click="act(confirming)">{{ confirming === 'void' ? 'Confirm void' : 'Confirm delete' }}</button>
          <button type="button" :class="button" :disabled="busy" @click="confirming = null">Cancel</button>
        </div>
      </div>
      <AttachmentsPanel :slug="slug" document-type="sales_receipt" :document-id="receipt.id" />
    </section>
  </AppShell>
</template>
