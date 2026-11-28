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
import { assessCreditMemoForm, type CreditMemoMoneyLine } from '@/documents/creditMemoLines'
import { applyCatalogItem, type CatalogSalesItem } from '@/documents/salesLineDefaults'
import { inventoryApi, type InventoryApi } from '@/inventory/api'
import {
  referenceListsApi,
  type ClassificationRow,
  type FundRow,
  type LocationRow,
  type ReferenceListsApi,
  type TaxCodeRow,
} from '@/reference/api'
import {
  DocumentsApiError,
  documentsApi,
  type CreditMemoSummary,
  type CreditMemoWritePayload,
  type DocumentLineInput,
  type DocumentsApi,
} from '@/documents/api'

const props = defineProps<{
  locks?: EditLocksApi
  api?: DocumentsApi
  contacts?: Pick<ContactsApi, 'listContacts'>
  accounts?: Pick<AccountingApi, 'listAllAccounts'>
  catalog?: Pick<InventoryApi, 'listAllItems'>
  taxCodesApi?: Pick<ReferenceListsApi, 'get'>
}>()

const api = props.api ?? documentsApi
const directory = props.contacts ?? contactsApi
const catalog = props.catalog ?? inventoryApi
const taxCodeLists = props.taxCodesApi ?? referenceListsApi
const ledger = props.accounts ?? accountingApi
const { t } = useI18n()
const route = useRoute()

const slug = computed(() => (typeof route.params.company === 'string' ? route.params.company : ''))
const me = computed(() => cachedMe('staff'))
const company = computed(() => (me.value ? companyBySlug(me.value, slug.value) : undefined))

interface LineDraft extends CreditMemoMoneyLine {
  key: number
  account_id: number | null
  item_id: number | null
  tax_code_id: number | null
  secondary_tax_code_id: number | null
  class_id: number | null
  location_id: number | null
  fund_id: number | null
  description: string
  unitPrice: string
  discountPct: string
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
    unitPrice: '',
    tax: '',
    taxRate: '',
    secondaryTaxRate: '',
    discountPct: '',
  }
}

const memos = ref<CreditMemoSummary[]>([])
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
const formOpen = ref(false)
const formCustomer = ref<number | null>(null)
const formNumber = ref('')
const formDate = ref(todayDateString())
const formMemo = ref('')
const formLines = ref<LineDraft[]>([blankLine()])
const formError = ref('')

const selectableAccounts = computed(() =>
  [...accounts.value].sort(
    (a, b) =>
      a.code.localeCompare(b.code, undefined, { numeric: true }) ||
      a.name.localeCompare(b.name) ||
      a.id - b.id,
  ),
)

const formAssessment = computed(() => assessCreditMemoForm(formLines.value))

function accountOptionLabel(account: AccountSummary): string {
  return `${account.code} — ${account.name}`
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
    case 'voided':
      return t('documentStatusVoided')
    default:
      return status
  }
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
  const page = await api.listCreditMemos(slug.value)
  memos.value = page.items
}

async function loadInitial(): Promise<void> {
  loading.value = true
  loadError.value = ''
  try {
    const [page, contactList, accountList] = await Promise.all([
      api.listCreditMemos(slug.value),
      loadCustomers(),
      ledger.listAllAccounts(slug.value),
    ])
    memos.value = page.items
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

function openCreate(): void {
  formCustomer.value = null
  formNumber.value = ''
  formDate.value = todayDateString()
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

function syncTaxRates(line: LineDraft): void {
  line.taxRate = salesTaxCodes.value.find((code) => code.id === line.tax_code_id)?.rate ?? ''
  line.secondaryTaxRate = salesTaxCodes.value.find((code) => code.id === line.secondary_tax_code_id)?.rate ?? ''
}

function onAccount(line: LineDraft): void {
  if (!line.tax_code_id) {
    const account = accounts.value.find((row) => row.id === line.account_id)
    if (account?.default_tax_code_id) {
      line.tax_code_id = account.default_tax_code_id
    }
  }
  syncTaxRates(line)
}

function onItem(line: LineDraft): void {
  const item = catalogItems.value.find((row) => row.id === line.item_id)
  if (!item) {
    return
  }
  const next = applyCatalogItem(
    {
      account_id: line.account_id,
      description: line.description,
      unit_price: line.unitPrice,
      tax_code_id: line.tax_code_id,
      secondary_tax_code_id: line.secondary_tax_code_id,
    },
    item,
    centsToDecimalString,
  )
  formError.value = ''
  line.account_id = next.account_id
  line.description = next.description
  line.unitPrice = next.unit_price
  line.tax_code_id = next.tax_code_id
  line.secondary_tax_code_id = next.secondary_tax_code_id
  syncTaxRates(line)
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

function buildPayload(): CreditMemoWritePayload | null {
  formError.value = ''
  if (!formCustomer.value) {
    formError.value = t('creditMemosRequiredCustomer')
    return null
  }
  const date = formDate.value.trim()
  if (!/^\d{4}-\d{2}-\d{2}$/.test(date)) {
    formError.value = t('creditMemosRequiredDate')
    return null
  }
  const assessment = formAssessment.value
  if (assessment.totalError) {
    formError.value = assessment.totalError
    return null
  }
  const lines: DocumentLineInput[] = []
  for (const line of formLines.value) {
    if (!line.account_id || !line.description.trim()) {
      formError.value = t('creditMemosRequiredLines')
      return null
    }
    const amount = assessCreditMemoForm([line])
    const unit = parseDecimalToCents(line.unitPrice)
    const coded = Boolean(line.tax_code_id || line.secondary_tax_code_id)
    const tax = coded ? amount.tax : line.tax.trim() === '' ? 0 : parseDecimalToCents(line.tax)
    if (unit === null || tax === null) {
      formError.value = t('creditMemosInvalidAmount')
      return null
    }
    if (!amount.linesValid) {
      formError.value = unit < 0 ? t('creditMemosInvalidAmount') : t('creditMemosInvalidQuantity')
      return null
    }
    const row: DocumentLineInput = {
      account_id: line.account_id,
      description: line.description.trim(),
      quantity: line.quantity.trim(),
      unit_price_cents: unit,
      line_tax_cents: coded ? 0 : amount.tax,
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
    if (line.class_id) row.class_id = line.class_id
    if (line.location_id) row.location_id = line.location_id
    if (line.fund_id) row.fund_id = line.fund_id
    if (line.discountPct.trim()) row.line_discount_pct = line.discountPct.trim()
    lines.push(row)
  }
  if (!lines.length) {
    formError.value = t('creditMemosRequiredLines')
    return null
  }
  const payload: CreditMemoWritePayload = {
    contact_id: formCustomer.value,
    credit_memo_date: date,
    memo: formMemo.value.trim(),
    lines,
  }
  if (formNumber.value.trim()) {
    payload.credit_memo_no = formNumber.value.trim()
  }
  return payload
}

async function saveDraft(): Promise<void> {
  const payload = buildPayload()
  if (!payload) {
    return
  }
  await perform(async () => {
    const result = await api.createCreditMemo(slug.value, payload)
    statusText.value = t('creditMemosCreated', { no: result.credit_memo_no })
    closeForm()
    await refreshList()
  })
}

async function postForm(): Promise<void> {
  const payload = buildPayload()
  if (!payload) {
    return
  }
  await perform(async () => {
    const created = await api.createCreditMemo(slug.value, payload)
    const posted = await api.runCreditMemoAction(slug.value, created.id, 'post')
    statusText.value = t('creditMemosPosted', { no: posted.credit_memo_no })
    closeForm()
    await refreshList()
  })
}

async function postMemo(memo: CreditMemoSummary): Promise<void> {
  await withLease(slug.value, 'credit_memos', memo.record_id, async () => {
    await perform(async () => {
      const posted = await api.runCreditMemoAction(slug.value, memo.id, 'post')
      statusText.value = t('creditMemosPosted', { no: posted.credit_memo_no })
      await refreshList()
    })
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
        <h1 class="mt-1 text-2xl font-semibold">{{ t('creditMemosTitle') }}</h1>
        <p class="mt-2 max-w-2xl text-sm text-muted-foreground">{{ t('creditMemosIntro') }}</p>
      </div>
      <button
        type="button"
        data-testid="new-credit-memo"
        class="inline-flex h-10 items-center justify-center rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground disabled:opacity-60"
        :disabled="busy"
        @click="openCreate"
      >
        {{ t('creditMemosNew') }}
      </button>
    </div>

    <div class="mt-4 space-y-3">
      <Notice v-if="loadError" kind="error" :message="loadError" />
      <Notice v-if="errorText" kind="error" :message="errorText" />
      <Notice v-if="statusText" kind="status" :message="statusText" />
    </div>

    <form
      v-if="formOpen"
      class="mt-6 rounded-lg border border-border bg-card p-5"
      data-testid="credit-memo-form"
      @submit.prevent="saveDraft"
    >
      <h2 class="text-lg font-semibold">{{ t('creditMemosFormHeading') }}</h2>
      <p class="mt-1 text-sm text-muted-foreground">{{ t('creditMemosQuantityHint') }}</p>
      <Notice v-if="formError" kind="error" :message="formError" class="mt-3" />
      <div class="mt-4 grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        <div class="sm:col-span-2">
          <label class="text-sm font-medium" for="credit-memo-customer">{{ t('creditMemosCustomer') }}</label>
          <select
            id="credit-memo-customer"
            v-model.number="formCustomer"
            data-testid="credit-memo-customer"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
          >
            <option :value="null">{{ t('creditMemosCustomerPlaceholder') }}</option>
            <option v-for="customer in customers" :key="customer.id" :value="customer.id">
              {{ customer.display_name }}
            </option>
          </select>
        </div>
        <div>
          <label class="text-sm font-medium" for="credit-memo-number">{{ t('creditMemosNumber') }}</label>
          <input
            id="credit-memo-number"
            v-model="formNumber"
            data-testid="credit-memo-number"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            type="text"
            autocomplete="off"
            :placeholder="t('creditMemosNumberHint')"
          />
        </div>
        <div>
          <label class="text-sm font-medium" for="credit-memo-date">{{ t('creditMemosDate') }}</label>
          <input
            id="credit-memo-date"
            v-model="formDate"
            data-testid="credit-memo-date"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            type="date"
          />
        </div>
        <div class="sm:col-span-2">
          <label class="text-sm font-medium" for="credit-memo-memo">{{ t('creditMemosMemo') }}</label>
          <input
            id="credit-memo-memo"
            v-model="formMemo"
            data-testid="credit-memo-memo"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            type="text"
            autocomplete="off"
          />
        </div>
      </div>

      <h3 class="mt-5 text-sm font-semibold">{{ t('documentLinesHeading') }}</h3>
      <div class="mt-2 space-y-2">
        <div
          v-for="(line, index) in formLines"
          :key="line.key"
          class="grid gap-2 rounded-md border border-border p-2 lg:grid-cols-[minmax(0,1.3fr)_minmax(0,1.4fr)_5rem_7rem_6rem_auto]"
          data-testid="credit-memo-line"
        >
          <div class="grid gap-2 sm:grid-cols-3 lg:col-span-full">
            <select
              v-model.number="line.item_id"
              data-testid="credit-memo-line-item"
              class="w-full rounded-md border border-border bg-card px-2 py-2 text-sm"
              :aria-label="t('salesLineItem')"
              @change="onItem(line)"
            >
              <option :value="null">{{ t('salesLineItemPlaceholder') }}</option>
              <option v-for="item in catalogItems" :key="item.id" :value="item.id">{{ item.name }}</option>
            </select>
            <select
              v-model.number="line.tax_code_id"
              data-testid="credit-memo-line-tax-code"
              class="w-full rounded-md border border-border bg-card px-2 py-2 text-sm"
              :aria-label="t('salesLineTaxCode')"
              @change="syncTaxRates(line)"
            >
              <option :value="null">{{ t('salesLineTaxPlaceholder') }}</option>
              <option v-for="code in salesTaxCodes" :key="code.id" :value="code.id">{{ code.code }}</option>
            </select>
            <select
              v-model.number="line.secondary_tax_code_id"
              data-testid="credit-memo-line-secondary-tax"
              class="w-full rounded-md border border-border bg-card px-2 py-2 text-sm"
              :aria-label="t('salesLineSecondaryTax')"
              @change="syncTaxRates(line)"
            >
              <option :value="null">{{ t('salesLineSecondaryTaxPlaceholder') }}</option>
              <option v-for="code in salesTaxCodes" :key="code.id" :value="code.id">{{ code.code }}</option>
            </select>
          </div>
          <div class="grid gap-2 sm:grid-cols-4 lg:col-span-full">
            <select
              v-model.number="line.class_id"
              data-testid="credit-memo-line-class"
              class="w-full rounded-md border border-border bg-card px-2 py-2 text-sm"
              :aria-label="t('documentLineClass')"
            >
              <option :value="null">{{ t('documentLineClass') }}: {{ t('documentLineNone') }}</option>
              <option v-for="option in classOptions" :key="option.id" :value="option.id">{{ option.name }}</option>
            </select>
            <select
              v-model.number="line.location_id"
              data-testid="credit-memo-line-location"
              class="w-full rounded-md border border-border bg-card px-2 py-2 text-sm"
              :aria-label="t('documentLineLocation')"
            >
              <option :value="null">{{ t('documentLineLocation') }}: {{ t('documentLineNone') }}</option>
              <option v-for="option in locationOptions" :key="option.id" :value="option.id">{{ option.name }}</option>
            </select>
            <select
              v-model.number="line.fund_id"
              data-testid="credit-memo-line-fund"
              class="w-full rounded-md border border-border bg-card px-2 py-2 text-sm"
              :aria-label="t('documentLineFund')"
            >
              <option :value="null">{{ t('documentLineFund') }}: {{ t('documentLineNone') }}</option>
              <option v-for="option in fundOptions" :key="option.id" :value="option.id">{{ option.name }}</option>
            </select>
            <input
              v-model="line.discountPct"
              data-testid="credit-memo-line-discount-pct"
              class="w-full rounded-md border border-border bg-card px-2 py-2 text-right font-mono text-sm"
              type="text"
              inputmode="decimal"
              :aria-label="t('documentLineDiscountPct')"
              :placeholder="t('documentLineDiscountPct')"
            />
          </div>
          <select
            v-model.number="line.account_id"
            data-testid="credit-memo-line-account"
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
            data-testid="credit-memo-line-description"
            class="w-full rounded-md border border-border bg-card px-2 py-2 text-sm"
            type="text"
            :aria-label="t('documentLineDescription')"
            :placeholder="t('documentLineDescription')"
          />
          <input
            v-model="line.quantity"
            data-testid="credit-memo-line-quantity"
            class="w-full rounded-md border border-border bg-card px-2 py-2 text-right font-mono text-sm"
            type="text"
            inputmode="decimal"
            :aria-label="t('documentLineQuantity')"
          />
          <input
            v-model="line.unitPrice"
            data-testid="credit-memo-line-unit-price"
            class="w-full rounded-md border border-border bg-card px-2 py-2 text-right font-mono text-sm"
            type="text"
            inputmode="decimal"
            :aria-label="t('documentLineUnitPrice')"
          />
          <input
            v-model="line.tax"
            data-testid="credit-memo-line-tax"
            class="w-full rounded-md border border-border bg-card px-2 py-2 text-right font-mono text-sm"
            type="text"
            inputmode="decimal"
            :aria-label="t('documentLineTax')"
          />
          <button
            type="button"
            data-testid="remove-credit-memo-line"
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
        data-testid="add-credit-memo-line"
        class="mt-3 inline-flex h-9 items-center justify-center rounded-md border border-border px-3 text-sm font-medium hover:bg-muted"
        @click="addLine"
      >
        {{ t('documentAddLine') }}
      </button>

      <div
        class="mt-4 flex flex-wrap items-center justify-between gap-3 rounded-md border border-border bg-muted px-3 py-2 text-sm"
        data-testid="credit-memo-totals"
      >
        <span>
          {{ t('documentSubtotal') }}:
          <span class="font-mono tabular-nums" data-testid="credit-memo-subtotal">{{ formatCents(formAssessment.subtotal) }}</span>
        </span>
        <span>
          {{ t('documentTax') }}:
          <span class="font-mono tabular-nums" data-testid="credit-memo-tax">{{ formatCents(formAssessment.tax) }}</span>
        </span>
        <span>
          {{ t('documentTotal') }}:
          <span class="font-mono tabular-nums font-semibold" data-testid="credit-memo-total">{{ formatCents(formAssessment.total) }}</span>
        </span>
      </div>

      <div class="mt-5 flex flex-wrap gap-2">
        <button
          type="submit"
          data-testid="save-credit-memo"
          class="inline-flex h-10 items-center justify-center rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground disabled:opacity-60"
          :disabled="busy"
        >
          {{ t('creditMemosSaveDraft') }}
        </button>
        <button
          type="button"
          data-testid="post-credit-memo"
          class="inline-flex h-10 items-center justify-center rounded-md border border-border bg-card px-4 text-sm font-medium disabled:opacity-60"
          :disabled="busy"
          @click="postForm"
        >
          {{ t('creditMemosPostNow') }}
        </button>
        <button
          type="button"
          data-testid="cancel-credit-memo"
          class="inline-flex h-10 items-center justify-center rounded-md border border-border bg-card px-4 text-sm font-medium"
          @click="closeForm"
        >
          {{ t('creditMemosCancel') }}
        </button>
      </div>
    </form>

    <p v-if="loading" class="mt-6 text-sm text-muted-foreground">{{ t('creditMemosLoading') }}</p>
    <p v-else-if="!memos.length" class="mt-6 text-sm text-muted-foreground">{{ t('creditMemosEmpty') }}</p>
    <div v-else class="mt-6 overflow-x-auto rounded-lg border border-border" data-testid="credit-memo-table">
      <table class="min-w-full text-sm">
        <thead class="bg-muted text-left">
          <tr>
            <th class="px-3 py-2 font-medium">{{ t('creditMemosColNumber') }}</th>
            <th class="px-3 py-2 font-medium">{{ t('creditMemosColDate') }}</th>
            <th class="px-3 py-2 font-medium">{{ t('creditMemosColStatus') }}</th>
            <th class="px-3 py-2 text-right font-medium">{{ t('creditMemosColTotal') }}</th>
            <th class="px-3 py-2 font-medium">{{ t('creditMemosColActions') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="memo in memos" :key="memo.id" class="border-t border-border">
            <td class="px-3 py-2 font-mono">{{ memo.credit_memo_no }}</td>
            <td class="px-3 py-2">{{ memo.credit_memo_date }}</td>
            <td class="px-3 py-2">
              <span :data-testid="`credit-memo-status-${memo.id}`">{{ statusLabel(memo.status) }}</span>
            </td>
            <td class="px-3 py-2 text-right font-mono tabular-nums">{{ formatCents(memo.total_cents) }}</td>
            <td class="px-3 py-2">
              <DocumentPrintButton :company="slug" :path="`credit-memos/${memo.id}/print`" />
              <AttachmentsPanel compact :slug="slug" document-type="credit_memo" :document-id="memo.id" />
              <button
                v-if="memo.status === 'draft'"
                type="button"
                :data-testid="`post-credit-memo-${memo.id}`"
                class="text-sm font-medium text-primary underline-offset-2 hover:underline"
                :disabled="busy"
                @click="postMemo(memo)"
              >
                {{ t('creditMemosPost') }}
              </button>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </AppShell>
</template>
