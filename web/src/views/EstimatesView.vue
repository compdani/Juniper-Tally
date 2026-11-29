<script setup lang="ts">
import DocumentPrintButton from '@/components/DocumentPrintButton.vue'
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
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
import NewContactField from '@/components/NewContactField.vue'
import { useCompanyFeatures } from '@/companies/features'
import AttachmentsPanel from '@/components/AttachmentsPanel.vue'
import Notice from '@/components/Notice.vue'
import type { EditLocksApi } from '@/editlock/api'
import { useRecordActionLease } from '@/editlock/useRecordActionLease'
import { contactsApi, type ContactRecord, type ContactsApi } from '@/contacts/api'
import { inventoryApi, type InventoryApi } from '@/inventory/api'
import type { CatalogSalesItem } from '@/documents/salesLineDefaults'
import {
  referenceListsApi,
  type ClassificationRow,
  type FundRow,
  type LocationRow,
  type PaymentTermRow,
  type ReferenceListsApi,
  type TaxCodeRow,
} from '@/reference/api'
import {
  EstimatesApiError,
  estimatesApi,
  type EstimateDetail,
  type EstimateLine,
  type EstimateLineInput,
  type EstimateStatus,
  type EstimateSummary,
  type EstimateWritePayload,
  type EstimatesApi,
} from '@/estimates/api'
import { lineSubtotalCents, parseQuantityToScaledUnits } from '@/documents/api'
import { taxCentsFromPercent } from '@/documents/salesTax'

const props = defineProps<{
  locks?: EditLocksApi
  api?: EstimatesApi
  contacts?: Pick<ContactsApi, 'listContacts'>
  accounts?: Pick<AccountingApi, 'listAllAccounts'>
  catalog?: Pick<InventoryApi, 'listAllItems'>
  taxCodesApi?: Pick<ReferenceListsApi, 'get'>
}>()

const api = props.api ?? estimatesApi
const directory = props.contacts ?? contactsApi
const ledger = props.accounts ?? accountingApi
const catalog = props.catalog ?? inventoryApi
const taxCodeLists = props.taxCodesApi ?? referenceListsApi
const { t } = useI18n()
const route = useRoute()
const router = useRouter()

const slug = computed(() => (typeof route.params.company === 'string' ? route.params.company : ''))
const companyFeatures = useCompanyFeatures(slug)
void companyFeatures.load()
const me = computed(() => cachedMe('staff'))
const company = computed(() => (me.value ? companyBySlug(me.value, slug.value) : undefined))
const routeID = computed(() => {
  const raw = route.params.id
  const parsed = typeof raw === 'string' ? Number.parseInt(raw, 10) : Number.NaN
  return Number.isFinite(parsed) ? parsed : 0
})
const isCreate = computed(() => route.name === 'estimates-create')
const isEdit = computed(() => route.name === 'estimates-edit')
const isShow = computed(() => route.name === 'estimates-show')
const isForm = computed(() => isCreate.value || isEdit.value)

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
  service_date: string
  quantity: string
  unit_price: string
  discount_pct: string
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
    service_date: '',
    quantity: '1',
    unit_price: '',
    discount_pct: '',
  }
}

const estimates = ref<EstimateSummary[]>([])
const current = ref<EstimateDetail | null>(null)
const customers = ref<ContactRecord[]>([])
const accounts = ref<AccountSummary[]>([])
const catalogItems = ref<CatalogSalesItem[]>([])
const salesTaxCodes = ref<TaxCodeRow[]>([])
const classOptions = ref<ClassificationRow[]>([])
const locationOptions = ref<LocationRow[]>([])
const fundOptions = ref<FundRow[]>([])
const termOptions = ref<PaymentTermRow[]>([])

const loading = ref(false)
const detailLoading = ref(false)
const busy = ref(false)
const loadError = ref('')
const errorText = ref('')
const statusText = ref('')
const search = ref(typeof route.query.q === 'string' ? route.query.q : '')
const statusFilter = ref(typeof route.query.status === 'string' ? route.query.status : 'all')
const listPage = ref(
  typeof route.query.page === 'string' && Number.isInteger(Number(route.query.page)) && Number(route.query.page) > 0
    ? Number(route.query.page)
    : 1,
)
const listMeta = ref<{ page: number; per_page: number; total: number; total_pages: number } | null>(null)

const { withLease } = useRecordActionLease({
  locks: props.locks,
  onBlocked: (message) => {
    errorText.value = message
  },
})

const formCustomer = ref<number | null>(null)
const formNewCustomer = ref('')
const formNumber = ref('')
const formDate = ref(todayDateString())
const formExpiry = ref('')
const formPO = ref('')
const formTerms = ref<number | null>(null)
const formMemo = ref('')
const formMessage = ref('')
const formLines = ref<LineDraft[]>([blankLine()])
const formError = ref('')

function describe(err: unknown): string {
  if (err instanceof EstimatesApiError) {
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

function statusLabel(status: EstimateStatus): string {
  switch (status) {
    case 'pending':
      return t('estimatesStatusPending')
    case 'accepted':
      return t('estimatesStatusAccepted')
    case 'rejected':
      return t('estimatesStatusRejected')
    case 'converted':
      return t('estimatesStatusConverted')
    case 'expired':
      return t('estimatesStatusExpired')
    default:
      return status
  }
}

function statusClass(status: EstimateStatus): string {
  switch (status) {
    case 'accepted':
      return 'bg-positive-bg text-positive'
    case 'rejected':
      return 'bg-danger-bg text-destructive'
    case 'converted':
      return 'bg-muted text-foreground'
    case 'expired':
      return 'border border-border bg-card text-muted-foreground'
    default:
      return 'bg-muted text-muted-foreground'
  }
}

function canConvert(estimate: EstimateSummary | null): boolean {
  return estimate?.effective_status === 'pending' || estimate?.effective_status === 'accepted'
}

function canEdit(estimate: EstimateSummary | null): boolean {
  return Boolean(estimate && estimate.status !== 'converted')
}

function canDelete(estimate: EstimateSummary | null): boolean {
  return Boolean(estimate && estimate.status !== 'converted')
}

function estimatePath(id: number, suffix = ''): string {
  return `/${slug.value}/estimates/${id}${suffix}`
}

const selectableAccounts = computed(() =>
  [...accounts.value].sort(
    (a, b) =>
      a.code.localeCompare(b.code, undefined, { numeric: true }) ||
      a.name.localeCompare(b.name) ||
      a.id - b.id,
  ),
)

function accountOptionLabel(account: AccountSummary): string {
  return `${account.code} — ${account.name}`
}

function codeRate(id: number | null): string {
  if (!id) {
    return ''
  }
  return salesTaxCodes.value.find((code) => code.id === id)?.rate ?? ''
}

interface LineAmounts {
  gross: number
  discount: number
  subtotal: number
  tax: number
  total: number
  valid: boolean
}

function lineAmounts(line: LineDraft): LineAmounts {
  const unit = line.unit_price.trim() === '' ? null : parseDecimalToCents(line.unit_price)
  const quantity = parseQuantityToScaledUnits(line.quantity)
  const gross = unit !== null && quantity !== null ? lineSubtotalCents(unit, line.quantity) : null
  if (gross === null) {
    return { gross: 0, discount: 0, subtotal: 0, tax: 0, total: 0, valid: false }
  }
  const pct = line.discount_pct.trim()
  let discount = 0
  if (pct !== '' && gross > 0) {
    const parsed = Number(pct)
    if (!Number.isFinite(parsed) || parsed < 0 || parsed > 100) {
      return { gross, discount: 0, subtotal: 0, tax: 0, total: 0, valid: false }
    }
    discount = Math.round((gross * parsed) / 100)
    discount = Math.max(0, Math.min(discount, gross))
  }
  const subtotal = gross - discount
  const primary = line.tax_code_id ? taxCentsFromPercent(subtotal, codeRate(line.tax_code_id)) : 0
  const secondary = line.secondary_tax_code_id
    ? taxCentsFromPercent(subtotal, codeRate(line.secondary_tax_code_id))
    : 0
  if (primary === null || secondary === null) {
    return { gross, discount, subtotal, tax: 0, total: subtotal, valid: false }
  }
  return {
    gross,
    discount,
    subtotal,
    tax: primary + secondary,
    total: subtotal + primary + secondary,
    valid: quantity !== null && quantity >= 0 && unit !== null,
  }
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

async function loadDirectory(): Promise<void> {
  try {
    const [customerList, accountList, itemList, taxList, termList] = await Promise.all([
      loadCustomers(),
      ledger.listAllAccounts(slug.value),
      catalog.listAllItems(slug.value),
      taxCodeLists.get<TaxCodeRow>(slug.value, 'tax-codes'),
      taxCodeLists.get<PaymentTermRow>(slug.value, 'payment-terms').catch(() => ({ kind: 'payment-terms' as const, items: [] })),
    ])
    customers.value = customerList
    accounts.value = accountList
    void loadDimensionOptions()
    catalogItems.value = itemList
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
    termOptions.value = termList.items.filter((row) => row.is_active)
    salesTaxCodes.value = taxList.items.filter(
      (code) => code.is_active && (code.applies_to === '' || code.applies_to === 'both' || code.applies_to === 'sale_only'),
    )
  } catch {
    salesTaxCodes.value = []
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

function estimateQuery(): Record<string, string> {
  return {
    ...(search.value.trim() ? { q: search.value.trim() } : {}),
    ...(statusFilter.value !== 'all' ? { status: statusFilter.value } : {}),
    ...(listPage.value > 1 ? { page: String(listPage.value) } : {}),
  }
}

function applyEstimateFilters(): void {
  listPage.value = 1
  void router.replace({ query: estimateQuery() })
  void refreshList()
}

function changeEstimatePage(page: number): void {
  listPage.value = Math.max(1, page)
  void router.replace({ query: estimateQuery() })
  void refreshList()
}

async function refreshList(): Promise<void> {
  loading.value = true
  loadError.value = ''
  try {
    const page = await api.listEstimates(slug.value, {
      search: search.value,
      status: statusFilter.value,
      page: listPage.value,
      per_page: 25,
    })
    estimates.value = page.items
    listMeta.value = page.meta ?? null
  } catch (err) {
    loadError.value = describe(err)
  } finally {
    loading.value = false
  }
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

function populateForm(estimate: EstimateDetail): void {
  formCustomer.value = estimate.contact_id
  formNewCustomer.value = ''
  formNumber.value = estimate.estimate_no
  formDate.value = estimate.estimate_date
  formExpiry.value = estimate.expires_on ?? ''
  formPO.value = estimate.customer_po ?? ''
  formTerms.value = estimate.terms_id ?? null
  formMemo.value = estimate.memo
  formMessage.value = estimate.customer_message
  formLines.value = estimate.lines.length
    ? estimate.lines.map((line) => lineToDraft(line))
    : [blankLine()]
  formError.value = ''
}

function lineToDraft(line: EstimateLine): LineDraft {
  nextLineKey += 1
  return {
    key: nextLineKey,
    account_id: line.account_id || null,
    item_id: line.item_id || null,
    tax_code_id: line.tax_code_id || null,
    secondary_tax_code_id: line.secondary_tax_code_id || null,
    class_id: line.class_id || null,
    location_id: line.location_id || null,
    fund_id: line.fund_id || null,
    description: line.description,
    service_date: line.service_date ?? '',
    quantity: line.quantity,
    unit_price: centsToDecimalString(line.unit_price_cents),
    discount_pct: line.line_discount_pct ?? '',
  }
}

function resetForm(): void {
  formCustomer.value = null
  formNewCustomer.value = ''
  formNumber.value = ''
  formDate.value = todayDateString()
  formExpiry.value = ''
  formPO.value = ''
  formTerms.value = null
  formMemo.value = ''
  formMessage.value = ''
  formLines.value = [blankLine()]
  formError.value = ''
  current.value = null
}

async function loadDetail(): Promise<void> {
  if (!routeID.value) {
    return
  }
  detailLoading.value = true
  loadError.value = ''
  try {
    const estimate = await api.getEstimate(slug.value, routeID.value)
    current.value = estimate
    if (isEdit.value) {
      populateForm(estimate)
    }
  } catch (err) {
    loadError.value = describe(err)
  } finally {
    detailLoading.value = false
  }
}

async function loadRoute(): Promise<void> {
  errorText.value = ''
  statusText.value = ''
  if (isCreate.value) {
    resetForm()
    return
  }
  if (isEdit.value || isShow.value) {
    await loadDetail()
    return
  }
  await refreshList()
}

onMounted(async () => {
  await loadDirectory()
  await loadRoute()
})

watch(
  () => route.fullPath,
  async () => {
    await loadRoute()
  },
)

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
  if (item.income_account_id) {
    line.account_id = item.income_account_id
  }
  if (item.description && !line.description.trim()) {
    line.description = item.description
  } else if (!line.description.trim()) {
    line.description = item.name
  }
  if (line.unit_price.trim() === '') {
    line.unit_price = centsToDecimalString(item.default_price_cents)
  }
  if (!line.tax_code_id && item.default_tax_code_id) {
    line.tax_code_id = item.default_tax_code_id
  }
  if (!line.secondary_tax_code_id && item.default_secondary_tax_code_id) {
    line.secondary_tax_code_id = item.default_secondary_tax_code_id
  }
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

function buildPayload(): EstimateWritePayload | null {
  formError.value = ''
  if (!formCustomer.value && !formNewCustomer.value.trim()) {
    formError.value = t('estimatesRequiredCustomer')
    return null
  }
  const date = formDate.value.trim()
  if (!/^\d{4}-\d{2}-\d{2}$/.test(date)) {
    formError.value = t('estimatesRequiredDate')
    return null
  }
  const expiry = formExpiry.value.trim()
  if (expiry !== '' && !/^\d{4}-\d{2}-\d{2}$/.test(expiry)) {
    formError.value = t('estimatesRequiredDate')
    return null
  }
  for (const line of formLines.value) {
    if (!line.account_id) {
      formError.value = t('estimatesRequiredLines')
      return null
    }
    if (parseDecimalToCents(line.unit_price) === null) {
      formError.value = t('estimatesInvalidAmount')
      return null
    }
    if (!lineAmounts(line).valid) {
      formError.value = t('estimatesInvalidQuantity')
      return null
    }
  }
  const lines: EstimateLineInput[] = formLines.value.map((line) => {
    const row: EstimateLineInput = {
      account_id: line.account_id as number,
      description: line.description.trim(),
      quantity: line.quantity.trim() || '1',
      unit_price_cents: parseDecimalToCents(line.unit_price) as number,
    }
    if (line.service_date.trim()) {
      row.service_date = line.service_date.trim()
    }
    if (line.discount_pct.trim()) {
      row.line_discount_pct = line.discount_pct.trim()
    }
    if (line.item_id) {
      row.item_id = line.item_id
    }
    if (line.tax_code_id) {
      row.tax_code_id = line.tax_code_id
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
    if (line.secondary_tax_code_id) {
      row.secondary_tax_code_id = line.secondary_tax_code_id
    }
    return row
  })
  const payload: EstimateWritePayload = {
    contact_id: formCustomer.value ?? 0,
    ...(formNewCustomer.value.trim() ? { new_contact_name: formNewCustomer.value.trim() } : {}),
    estimate_date: date,
    customer_po: formPO.value.trim(),
    ...(formTerms.value ? { terms_id: formTerms.value } : {}),
    memo: formMemo.value.trim(),
    customer_message: formMessage.value.trim(),
    lines,
  }
  if (formNumber.value.trim()) {
    payload.estimate_no = formNumber.value.trim()
  }
  if (expiry) {
    payload.expires_on = expiry
  }
  if (routeID.value) {
    payload.estimate_no = formNumber.value.trim() || undefined
  }
  return payload
}

async function saveEstimate(): Promise<void> {
  if (isEdit.value && !current.value) {
    formError.value = t('estimatesLoading')
    return
  }
  const payload = buildPayload()
  if (!payload) {
    return
  }
  const editing = current.value
  const run = async (): Promise<void> => {
    await perform(async () => {
      const saved = editing
        ? await api.updateEstimate(slug.value, editing.id, payload)
        : await api.createEstimate(slug.value, payload)
      await router.push({ name: 'estimates-show', params: { company: slug.value, id: saved.id } })
    })
  }
  if (editing && editing.record_id) {
    await withLease(slug.value, 'estimates', editing.record_id, run)
  } else {
    await run()
  }
}

async function runAction(action: 'accept' | 'reject' | 'convert' | 'convert-to-sales-order'): Promise<void> {
  const estimate = current.value
  if (!estimate) {
    return
  }
  const run = async (): Promise<void> => {
    await perform(async () => {
      await api.runEstimateAction(slug.value, estimate.id, action)
      await loadDetail()
      if (action === 'accept') {
        statusText.value = t('estimatesAccepted')
      } else if (action === 'reject') {
        statusText.value = t('estimatesRejected')
      } else if (action === 'convert') {
        statusText.value = t('estimatesConvertedInvoice')
      } else {
        statusText.value = t('estimatesConvertedOrder')
      }
    })
  }
  if (estimate.record_id) {
    await withLease(slug.value, 'estimates', estimate.record_id, run)
  } else {
    await run()
  }
}

async function deleteEstimate(): Promise<void> {
  const estimate = current.value
  if (!estimate || !canDelete(estimate)) {
    return
  }
  if (!window.confirm(t('estimatesConfirmDelete', { no: estimate.estimate_no }))) {
    return
  }
  const run = async (): Promise<void> => {
    await perform(async () => {
      await api.deleteEstimate(slug.value, estimate.id)
      await router.push({ name: 'estimates', params: { company: slug.value } })
    })
  }
  if (estimate.record_id) {
    await withLease(slug.value, 'estimates', estimate.record_id, run)
  } else {
    await run()
  }
}
</script>

<template>
  <AppShell>
    <p v-if="me" class="text-sm text-muted-foreground">{{ t('signedInAs', { email: me.email }) }}</p>
    <h1 class="mt-2 text-2xl font-semibold">{{ company?.name }}</h1>

    <section v-if="!isForm && !isShow" class="mt-8">
      <div class="flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <h2 class="text-xl font-semibold">{{ t('estimatesTitle') }}</h2>
          <p class="mt-1 text-sm text-muted-foreground">{{ t('estimatesIntro') }}</p>
        </div>
        <RouterLink
          :to="{ name: 'estimates-create', params: { company: slug } }"
          class="inline-flex items-center rounded-md bg-primary px-4 py-2 text-sm font-medium text-primary-foreground"
          data-testid="new-estimate"
        >
          {{ t('estimatesNew') }}
        </RouterLink>
      </div>

      <form class="mt-4 flex flex-col gap-3 sm:flex-row" @submit.prevent="refreshList">
        <input
          v-model="search"
          type="search"
          class="w-full rounded-md border border-border bg-card px-3 py-2 text-sm sm:max-w-md"
          :placeholder="t('estimatesSearch')"
          data-testid="estimate-search"
        />
        <select
          v-model="statusFilter"
          class="rounded-md border border-border bg-card px-3 py-2 text-sm"
          data-testid="estimate-status-filter"
          @change="applyEstimateFilters"
        >
          <option value="all">{{ t('estimatesAllStatuses') }}</option>
          <option value="pending">{{ t('estimatesStatusPending') }}</option>
          <option value="accepted">{{ t('estimatesStatusAccepted') }}</option>
          <option value="rejected">{{ t('estimatesStatusRejected') }}</option>
          <option value="converted">{{ t('estimatesStatusConverted') }}</option>
          <option value="expired">{{ t('estimatesStatusExpired') }}</option>
        </select>
        <button type="submit" class="rounded-md border border-border px-4 py-2 text-sm">{{ t('submit') }}</button>
      </form>

      <Notice v-if="loadError" kind="error" :message="loadError" class="mt-3" />
      <Notice v-if="statusText" kind="status" :message="statusText" class="mt-3" />

      <p v-if="loading" class="mt-6 text-sm text-muted-foreground">{{ t('estimatesLoading') }}</p>
      <p v-else-if="estimates.length === 0" class="mt-6 text-sm text-muted-foreground">{{ t('estimatesEmpty') }}</p>
      <div v-else class="mt-4 overflow-x-auto rounded-lg border border-border">
        <table class="w-full text-sm" data-testid="estimate-table">
          <thead class="bg-muted">
            <tr>
              <th class="px-4 py-2 text-left">{{ t('estimatesColNumber') }}</th>
              <th class="px-4 py-2 text-left">{{ t('estimatesColCustomer') }}</th>
              <th class="px-4 py-2 text-left">{{ t('estimatesColDate') }}</th>
              <th class="px-4 py-2 text-left">{{ t('estimatesColExpires') }}</th>
              <th class="px-4 py-2 text-right">{{ t('estimatesColTotal') }}</th>
              <th class="px-4 py-2 text-left">{{ t('estimatesColStatus') }}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-border">
            <tr v-for="estimate in estimates" :key="estimate.id" :data-testid="`estimate-row-${estimate.id}`">
              <td class="px-4 py-2 font-mono">
                <RouterLink :to="estimatePath(estimate.id)" class="underline">{{ estimate.estimate_no }}</RouterLink>
              </td>
              <td class="px-4 py-2">{{ estimate.contact_name }}</td>
              <td class="px-4 py-2 whitespace-nowrap">{{ estimate.estimate_date }}</td>
              <td class="px-4 py-2 whitespace-nowrap">{{ estimate.expires_on || '—' }}</td>
              <td class="px-4 py-2 text-right font-mono">{{ formatCents(estimate.total_cents) }}</td>
              <td class="px-4 py-2">
                <span
                  class="inline-flex rounded-full px-2 py-0.5 text-xs"
                  :class="statusClass(estimate.effective_status)"
                  :data-testid="`estimate-status-${estimate.id}`"
                >{{ statusLabel(estimate.effective_status) }}</span>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <div v-if="listMeta && listMeta.total_pages > 1" class="mt-4 flex items-center justify-between gap-3 text-sm" data-testid="estimate-pagination">
        <button type="button" class="rounded-md border border-border px-3 py-2 disabled:opacity-60" :disabled="listMeta.page <= 1 || loading" data-testid="estimate-previous" @click="changeEstimatePage(listMeta.page - 1)">{{ t('estimatesPrevious') }}</button>
        <span class="text-muted-foreground">{{ t('estimatesPageOf', { page: listMeta.page, pages: listMeta.total_pages }) }}</span>
        <button type="button" class="rounded-md border border-border px-3 py-2 disabled:opacity-60" :disabled="listMeta.page >= listMeta.total_pages || loading" data-testid="estimate-next" @click="changeEstimatePage(listMeta.page + 1)">{{ t('estimatesNext') }}</button>
      </div>
    </section>

    <section v-else-if="isForm" class="mt-8">
      <h2 class="text-xl font-semibold">{{ isCreate ? t('estimatesCreateHeading') : t('estimatesEditHeading') }}</h2>
      <Notice v-if="formError" kind="error" :message="formError" class="mt-3" />
      <Notice v-if="errorText" kind="error" :message="errorText" class="mt-3" />
      <Notice v-if="loadError" kind="error" :message="loadError" class="mt-3" />
      <form class="mt-4 space-y-4" data-testid="estimate-form" @submit.prevent="saveEstimate">
        <div class="grid gap-4 sm:grid-cols-2">
          <label class="block text-sm">
            <span class="font-medium">{{ t('estimatesCustomer') }}</span>
            <select v-model="formCustomer" class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2" data-testid="estimate-customer">
              <option :value="null">{{ t('estimatesCustomerPlaceholder') }}</option>
              <option v-for="customer in customers" :key="customer.id" :value="customer.id">{{ customer.display_name }}</option>
            </select>
          </label>
          <NewContactField v-model="formNewCustomer" :selected="formCustomer" :label="t('newCustomerName')" testid="estimate-new-customer" :placeholder="t('newCustomerPlaceholder')" />
          <label class="block text-sm">
            <span class="font-medium">{{ t('estimatesNumber') }}</span>
            <input v-model="formNumber" class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2" data-testid="estimate-number" />
            <span class="mt-1 block text-xs text-muted-foreground">{{ t('estimatesNumberHint') }}</span>
          </label>
          <label class="block text-sm">
            <span class="font-medium">{{ t('estimatesDate') }}</span>
            <input v-model="formDate" type="date" class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2" data-testid="estimate-date" />
          </label>
          <label class="block text-sm">
            <span class="font-medium">{{ t('estimatesExpiresOn') }}</span>
            <input v-model="formExpiry" type="date" class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2" data-testid="estimate-expiry" />
          </label>
          <label class="block text-sm">
            <span class="font-medium">{{ t('salesOrdersTerms') }}</span>
            <select v-model.number="formTerms" class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2" data-testid="estimate-terms">
              <option :value="null">{{ t('salesOrdersTermsNone') }}</option>
              <option v-for="term in termOptions" :key="term.id" :value="term.id">{{ term.name }}</option>
            </select>
          </label>
          <label class="block text-sm">
            <span class="font-medium">{{ t('estimatesCustomerPO') }}</span>
            <input v-model="formPO" class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2" data-testid="estimate-po" />
          </label>
          <label class="block text-sm">
            <span class="font-medium">{{ t('estimatesMemo') }}</span>
            <input v-model="formMemo" class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2" data-testid="estimate-memo" />
          </label>
        </div>
        <label class="block text-sm">
          <span class="font-medium">{{ t('estimatesCustomerMessage') }}</span>
          <textarea v-model="formMessage" rows="2" class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2" data-testid="estimate-message" />
        </label>

        <div class="space-y-3">
          <div v-for="(line, index) in formLines" :key="line.key" class="rounded-lg border border-border p-3">
            <div class="grid gap-3 sm:grid-cols-6">
              <label class="block text-xs sm:col-span-2">
                <span>{{ t('estimatesLineItem') }}</span>
                <select v-model="line.item_id" class="mt-1 w-full rounded-md border border-border bg-card px-2 py-1.5" @change="onItem(line)">
                  <option :value="null">{{ t('estimatesLineNoItem') }}</option>
                  <option v-for="item in catalogItems" :key="item.id" :value="item.id">{{ item.name }}</option>
                </select>
              </label>
              <label class="block text-xs sm:col-span-2">
                <span>{{ t('estimatesLineAccount') }}</span>
                <select v-model="line.account_id" class="mt-1 w-full rounded-md border border-border bg-card px-2 py-1.5" :data-testid="index === 0 ? 'estimate-line-account' : undefined" @change="onAccount(line)">
                  <option :value="null">{{ t('estimatesLineChooseAccount') }}</option>
                  <option v-for="account in selectableAccounts" :key="account.id" :value="account.id">{{ accountOptionLabel(account) }}</option>
                </select>
              </label>
              <label class="block text-xs">
                <span>{{ t('estimatesLineServiceDate') }}</span>
                <input v-model="line.service_date" type="date" class="mt-1 w-full rounded-md border border-border bg-card px-2 py-1.5" />
              </label>
              <label class="block text-xs sm:col-span-2">
                <span>{{ t('estimatesLineDescription') }}</span>
                <input v-model="line.description" class="mt-1 w-full rounded-md border border-border bg-card px-2 py-1.5" :data-testid="index === 0 ? 'estimate-line-description' : undefined" />
              </label>
              <label class="block text-xs">
                <span>{{ t('estimatesLineQuantity') }}</span>
                <input v-model="line.quantity" inputmode="decimal" class="mt-1 w-full rounded-md border border-border bg-card px-2 py-1.5" :data-testid="index === 0 ? 'estimate-line-quantity' : undefined" />
              </label>
              <label class="block text-xs">
                <span>{{ t('estimatesLineUnitPrice') }}</span>
                <input v-model="line.unit_price" inputmode="decimal" class="mt-1 w-full rounded-md border border-border bg-card px-2 py-1.5" :data-testid="index === 0 ? 'estimate-line-unit-price' : undefined" />
              </label>
              <label class="block text-xs">
                <span>{{ t('estimatesLineDiscount') }}</span>
                <input v-model="line.discount_pct" inputmode="decimal" class="mt-1 w-full rounded-md border border-border bg-card px-2 py-1.5" :data-testid="index === 0 ? 'estimate-line-discount' : undefined" />
              </label>
              <label v-if="companyFeatures.enabled('features_classes')" class="block text-xs">
                <span>{{ t('documentLineClass') }}</span>
                <select v-model.number="line.class_id" class="mt-1 w-full rounded-md border border-border bg-card px-2 py-1.5" :data-testid="index === 0 ? 'estimate-line-class' : undefined">
                  <option :value="null">{{ t('documentLineNone') }}</option>
                  <option v-for="option in classOptions" :key="option.id" :value="option.id">{{ option.name }}</option>
                </select>
              </label>
              <label v-if="companyFeatures.enabled('features_locations')" class="block text-xs">
                <span>{{ t('documentLineLocation') }}</span>
                <select v-model.number="line.location_id" class="mt-1 w-full rounded-md border border-border bg-card px-2 py-1.5" :data-testid="index === 0 ? 'estimate-line-location' : undefined">
                  <option :value="null">{{ t('documentLineNone') }}</option>
                  <option v-for="option in locationOptions" :key="option.id" :value="option.id">{{ option.name }}</option>
                </select>
              </label>
              <label class="block text-xs">
                <span>{{ t('documentLineFund') }}</span>
                <select v-model.number="line.fund_id" class="mt-1 w-full rounded-md border border-border bg-card px-2 py-1.5" :data-testid="index === 0 ? 'estimate-line-fund' : undefined">
                  <option :value="null">{{ t('documentLineNone') }}</option>
                  <option v-for="option in fundOptions" :key="option.id" :value="option.id">{{ option.name }}</option>
                </select>
              </label>
              <label class="block text-xs">
                <span>{{ t('estimatesLineTax') }}</span>
                <select v-model="line.tax_code_id" class="mt-1 w-full rounded-md border border-border bg-card px-2 py-1.5" :data-testid="index === 0 ? 'estimate-line-tax' : undefined">
                  <option :value="null">{{ t('estimatesLineNoTax') }}</option>
                  <option v-for="code in salesTaxCodes" :key="code.id" :value="code.id">{{ code.code }} {{ code.rate }}%</option>
                </select>
              </label>
              <label class="block text-xs">
                <span>{{ t('estimatesLineSecondaryTax') }}</span>
                <select v-model="line.secondary_tax_code_id" class="mt-1 w-full rounded-md border border-border bg-card px-2 py-1.5" :data-testid="index === 0 ? 'estimate-line-secondary-tax' : undefined">
                  <option :value="null">{{ t('estimatesLineNoTax') }}</option>
                  <option v-for="code in salesTaxCodes" :key="code.id" :value="code.id">{{ code.code }} {{ code.rate }}%</option>
                </select>
              </label>
              <div class="flex items-end justify-between gap-2 text-xs sm:col-span-2">
                <span class="text-muted-foreground">
                  {{ t('estimatesLineTotal') }}:
                  <span class="font-mono">{{ formatCents(lineAmounts(line).total) }}</span>
                </span>
                <button type="button" class="rounded-md border border-border px-2 py-1" @click="removeLine(index)">
                  {{ t('estimatesRemoveLine') }}
                </button>
              </div>
            </div>
          </div>
        </div>

        <div class="flex flex-wrap items-center justify-between gap-3">
          <button type="button" class="rounded-md border border-border px-4 py-2 text-sm" @click="addLine">{{ t('estimatesAddLine') }}</button>
          <div class="flex gap-6 text-sm">
            <span>{{ t('estimatesSubtotal') }}: <span class="font-mono" data-testid="estimate-subtotal">{{ formatCents(formTotals.subtotal) }}</span></span>
            <span>{{ t('estimatesTax') }}: <span class="font-mono" data-testid="estimate-tax">{{ formatCents(formTotals.tax) }}</span></span>
            <span class="font-semibold">{{ t('estimatesTotal') }}: <span class="font-mono" data-testid="estimate-total">{{ formatCents(formTotals.total) }}</span></span>
          </div>
        </div>

        <div class="flex gap-3">
          <button type="submit" class="rounded-md bg-primary px-4 py-2 text-sm font-medium text-primary-foreground" data-testid="estimate-save">
            {{ t('estimatesSave') }}
          </button>
          <RouterLink :to="{ name: 'estimates', params: { company: slug } }" class="rounded-md border border-border px-4 py-2 text-sm">
            {{ t('estimatesCancel') }}
          </RouterLink>
        </div>
      </form>
    </section>

    <section v-else class="mt-8" data-testid="estimate-show">
      <p v-if="detailLoading" class="text-sm text-muted-foreground">{{ t('estimatesLoading') }}</p>
      <p v-else-if="!current && loadError" class="text-sm text-destructive">{{ loadError }}</p>
      <template v-if="current">
        <div class="flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between">
          <div>
            <h2 class="font-mono text-xl font-semibold">{{ current.estimate_no }}</h2>
            <p class="mt-1 text-sm text-muted-foreground">{{ current.contact_name }}</p>
          </div>
          <div class="flex flex-wrap gap-2">
            <DocumentPrintButton :company="slug" :path="`estimates/${current.id}/print`" />
            <button
              v-if="canConvert(current)"
              type="button"
              class="rounded-md bg-primary px-4 py-2 text-sm font-medium text-primary-foreground"
              data-testid="convert-estimate"
              @click="runAction('convert')"
            >{{ t('estimatesConvertInvoice') }}</button>
            <button
              v-if="canConvert(current)"
              type="button"
              class="rounded-md border border-border px-4 py-2 text-sm"
              data-testid="convert-estimate-to-order"
              @click="runAction('convert-to-sales-order')"
            >{{ t('estimatesConvertOrder') }}</button>
            <button
              v-if="current.status === 'pending'"
              type="button"
              class="rounded-md border border-border px-4 py-2 text-sm"
              data-testid="accept-estimate"
              @click="runAction('accept')"
            >{{ t('estimatesAccept') }}</button>
            <button
              v-if="current.status === 'pending' || current.status === 'accepted'"
              type="button"
              class="rounded-md border border-border px-4 py-2 text-sm"
              data-testid="reject-estimate"
              @click="runAction('reject')"
            >{{ t('estimatesReject') }}</button>
            <RouterLink
              v-if="canEdit(current)"
              :to="estimatePath(current.id, '/edit')"
              class="rounded-md border border-border px-4 py-2 text-sm"
              data-testid="edit-estimate"
            >{{ t('estimatesEdit') }}</RouterLink>
            <button
              v-if="canDelete(current)"
              type="button"
              class="rounded-md border border-destructive px-4 py-2 text-sm text-destructive"
              data-testid="delete-estimate"
              @click="deleteEstimate"
            >{{ t('estimatesDelete') }}</button>
          </div>
        </div>

        <Notice v-if="errorText" kind="error" :message="errorText" class="mt-3" />
        <Notice v-if="statusText" kind="status" :message="statusText" class="mt-3" />

        <div class="mt-4 grid gap-4 sm:grid-cols-3">
          <p class="text-sm"><span class="text-muted-foreground">{{ t('estimatesColStatus') }}:</span>
            <span class="ml-2 inline-flex rounded-full px-2 py-0.5 text-xs" :class="statusClass(current.effective_status)">
              {{ statusLabel(current.effective_status) }}
            </span>
          </p>
          <p class="text-sm"><span class="text-muted-foreground">{{ t('estimatesDate') }}:</span> {{ current.estimate_date }}</p>
          <p class="text-sm"><span class="text-muted-foreground">{{ t('estimatesExpiresOn') }}:</span> {{ current.expires_on || '—' }}</p>
          <p v-if="current.customer_po" class="text-sm"><span class="text-muted-foreground">{{ t('estimatesCustomerPO') }}:</span> {{ current.customer_po }}</p>
          <p v-if="current.converted_invoice_id" class="text-sm">{{ t('estimatesLinkedInvoice') }} #{{ current.converted_invoice_id }}</p>
          <DocumentPrintButton :company="slug" :path="`sales-orders/${current.converted_sales_order_id}/print`" v-if="current.converted_sales_order_id" label="Print sales order" />
          <p v-if="current.converted_sales_order_id" class="text-sm">{{ t('estimatesLinkedOrder') }} #{{ current.converted_sales_order_id }}</p>
        </div>

        <p v-if="current.memo" class="mt-3 text-sm">{{ current.memo }}</p>
        <p v-if="current.customer_message" class="mt-1 text-sm text-muted-foreground">{{ current.customer_message }}</p>

        <div class="mt-4 overflow-x-auto rounded-lg border border-border">
          <table class="w-full text-sm">
            <thead class="bg-muted">
              <tr>
                <th class="px-4 py-2 text-left">{{ t('estimatesLineDescription') }}</th>
                <th class="px-4 py-2 text-left">{{ t('estimatesLineServiceDate') }}</th>
                <th class="px-4 py-2 text-right">{{ t('estimatesLineQuantity') }}</th>
                <th class="px-4 py-2 text-right">{{ t('estimatesLineUnitPrice') }}</th>
                <th class="px-4 py-2 text-right">{{ t('estimatesLineDiscount') }}</th>
                <th class="px-4 py-2 text-right">{{ t('estimatesTax') }}</th>
                <th class="px-4 py-2 text-right">{{ t('estimatesLineTotal') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-border">
              <tr v-for="line in current.lines" :key="line.id">
                <td class="px-4 py-2">{{ line.description || '—' }}</td>
                <td class="px-4 py-2">{{ line.service_date || '—' }}</td>
                <td class="px-4 py-2 text-right font-mono">{{ line.quantity }}</td>
                <td class="px-4 py-2 text-right font-mono">{{ formatCents(line.unit_price_cents) }}</td>
                <td class="px-4 py-2 text-right font-mono">{{ formatCents(line.line_discount_cents) }}</td>
                <td class="px-4 py-2 text-right font-mono">{{ formatCents(line.line_tax_cents + line.secondary_tax_cents) }}</td>
                <td class="px-4 py-2 text-right font-mono">{{ formatCents(line.line_total_cents) }}</td>
              </tr>
            </tbody>
          </table>
        </div>

        <div class="mt-4 flex justify-end gap-6 text-sm">
          <span>{{ t('estimatesSubtotal') }}: <span class="font-mono">{{ formatCents(current.subtotal_cents) }}</span></span>
          <span>{{ t('estimatesTax') }}: <span class="font-mono">{{ formatCents(current.tax_cents) }}</span></span>
          <span class="font-semibold">{{ t('estimatesTotal') }}: <span class="font-mono">{{ formatCents(current.total_cents) }}</span></span>
        </div>

        <AttachmentsPanel class="mt-4" :slug="slug" document-type="estimate" :document-id="current.id" />
      </template>
    </section>
  </AppShell>
</template>
