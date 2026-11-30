<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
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
import Notice from '@/components/Notice.vue'
import { contactsApi, type ContactRecord, type ContactsApi } from '@/contacts/api'
import { useServerEditLock } from '@/editlock/useEditLock'
import type { EditLocksApi } from '@/editlock/api'
import { type InventoryApi, type ItemResult } from '@/inventory/api'
import {
  referenceListsApi,
  type PaymentTermRow,
  type ReferenceListsApi,
  type TaxCodeRow,
} from '@/reference/api'
import {
  recurringApi,
  RecurringApiError,
  type RecurringApi,
  type RecurringAutomationMode,
  type RecurringDocument,
  type RecurringDocumentInput,
  type RecurringDocumentKind,
  type RecurringGeneratedDocument,
  type RecurrenceDayAnchor,
  type RecurrenceEndType,
  type RecurrenceFrequency,
} from '@/recurring/api'

const props = defineProps<{
  api?: RecurringApi
  accountsApi?: Pick<AccountingApi, 'listAllAccounts'>
  contactsApi?: Pick<ContactsApi, 'listContacts'>
  inventoryApi?: Pick<InventoryApi, 'listAllItems'>
  referenceApi?: Pick<ReferenceListsApi, 'get'>
  locks?: EditLocksApi
}>()

const api = props.api ?? recurringApi
const accountsApi = props.accountsApi ?? accountingApi
const contactsApiImpl = props.contactsApi ?? contactsApi
const referenceApi = props.referenceApi ?? referenceListsApi
const { t } = useI18n()
const route = useRoute()
const router = useRouter()

const slug = computed(() => (typeof route.params.company === 'string' ? route.params.company : ''))
const companyFeatures = useCompanyFeatures(slug)
void companyFeatures.load()
const me = computed(() => cachedMe('staff'))
const company = computed(() => (me.value ? companyBySlug(me.value, slug.value) : undefined))

const mode = computed<'list' | 'create' | 'edit' | 'show'>(() => {
  if (route.name === 'recurring-create') return 'create'
  if (route.name === 'recurring-edit') return 'edit'
  if (route.name === 'recurring-show') return 'show'
  return 'list'
})

const documents = ref<RecurringDocument[]>([])
const detail = ref<RecurringDocument | null>(null)
const generated = ref<RecurringGeneratedDocument[]>([])
type AccountChoice = Pick<
  AccountSummary,
  'id' | 'code' | 'name' | 'type' | 'subtype' | 'active' | 'default_tax_code_id'
>
type ContactChoice = Pick<ContactRecord, 'id' | 'display_name' | 'is_customer' | 'is_vendor'>
type ItemChoice = Pick<
  ItemResult,
  | 'id'
  | 'name'
  | 'sku'
  | 'description'
  | 'income_account_id'
  | 'expense_account_id'
  | 'default_price_cents'
  | 'default_tax_code_id'
  | 'default_secondary_tax_code_id'
>
type TaxCodeChoice = Pick<
  TaxCodeRow,
  'id' | 'code' | 'name' | 'rate' | 'applies_to' | 'is_active' | 'is_recoverable'
>
type TermChoice = Pick<PaymentTermRow, 'id' | 'name' | 'days' | 'is_active'>

const accounts = ref<AccountChoice[]>([])
const contacts = ref<ContactChoice[]>([])
const loadedRoles = new Set<string>()
const items = ref<ItemChoice[]>([])
const taxCodes = ref<TaxCodeChoice[]>([])
const terms = ref<TermChoice[]>([])
let optionsLoadedFor = ''
const loading = ref(true)
const busy = ref(false)
const loadError = ref('')
const errorText = ref('')
const statusText = ref('')

const lock = useServerEditLock({
  locks: props.locks,
  onError: (err) => {
    errorText.value = err instanceof Error ? err.message : t('recurringUnexpectedError')
  },
})

const validFilters = ['all', 'invoice', 'bill'] as const
type TypeFilter = (typeof validFilters)[number]

function initialFilter(): TypeFilter {
  const raw = typeof route.query.type === 'string' ? route.query.type : ''
  return raw === 'invoice' || raw === 'bill' ? raw : 'all'
}

const filter = ref<string>(initialFilter())
const listPage = ref(
  typeof route.query.page === 'string' && Number.isInteger(Number(route.query.page)) && Number(route.query.page) > 0
    ? Number(route.query.page)
    : 1,
)
const listMeta = ref<{ page: number; per_page: number; total: number; total_pages: number } | null>(null)

interface LineState {
  key: number
  itemId: number
  accountId: number
  description: string
  quantity: string
  unitPrice: string
  taxCodeId: number
  secondaryTaxCodeId: number
  classId: number
  locationId: number
  fundId: number
}

const form = reactive({
  contactId: 0,
  newContactName: '',
  name: '',
  memo: '',
  vendorReference: '',
  termsId: 0,
  automationMode: 'draft' as RecurringAutomationMode,
  frequency: 'monthly' as RecurrenceFrequency,
  startDate: todayDateString(),
  dayAnchor: 'day_of_month' as RecurrenceDayAnchor,
  dayOfMonth: 1,
  endType: 'never' as RecurrenceEndType,
  endDate: '',
  maxOccurrences: 1,
  lines: [] as LineState[],
})

let lineKey = 1

const kind = computed<RecurringDocumentKind>(() => {
  if (detail.value) return detail.value.document_type
  return route.query.type === 'bill' ? 'bill' : 'invoice'
})

function todayDay(): number {
  const day = Number(todayDateString().slice(8, 10))
  return Number.isFinite(day) && day > 0 ? day : 1
}

function emptyLine(): LineState {
  return {
    key: lineKey++,
    itemId: 0,
    accountId: 0,
    description: '',
    quantity: '1',
    unitPrice: '0.00',
    taxCodeId: 0,
    secondaryTaxCodeId: 0,
    classId: 0,
    locationId: 0,
    fundId: 0,
  }
}

function resetForm(): void {
  form.contactId = 0
  form.newContactName = ''
  form.name = ''
  form.memo = ''
  form.vendorReference = ''
  form.termsId = 0
  form.automationMode = 'draft'
  form.frequency = 'monthly'
  form.startDate = todayDateString()
  form.dayAnchor = 'day_of_month'
  form.dayOfMonth = todayDay()
  form.endType = 'never'
  form.endDate = ''
  form.maxOccurrences = 1
  form.lines = [emptyLine()]
}

function fillForm(record: RecurringDocument): void {
  form.contactId = record.contact_id
  form.newContactName = ''
  form.name = record.name
  form.memo = record.memo
  form.vendorReference = record.vendor_reference ?? ''
  form.termsId = record.terms_id ?? 0
  form.automationMode = record.automation_mode
  form.frequency = record.frequency
  form.startDate = record.start_date
  form.dayAnchor = record.day_anchor
  form.dayOfMonth = record.day_of_month || todayDay()
  form.endType = record.end_type
  form.endDate = record.end_date
  form.maxOccurrences = record.max_occurrences || 1
  form.lines = record.lines.length
    ? record.lines.map((line) => ({
        key: lineKey++,
        itemId: line.item_id ?? 0,
        accountId: line.account_id,
        description: line.description ?? '',
        quantity: line.quantity,
        unitPrice: centsToDecimalString(line.unit_price_cents),
        taxCodeId: line.tax_code_id ?? 0,
        secondaryTaxCodeId: line.secondary_tax_code_id ?? 0,
        classId: line.class_id ?? 0,
        locationId: line.location_id ?? 0,
        fundId: line.fund_id ?? 0,
      }))
    : [emptyLine()]
}

function describe(err: unknown): string {
  if (err instanceof RecurringApiError) {
    return err.message || t('recurringUnexpectedError')
  }
  if (err instanceof Error && err.message) {
    return err.message
  }
  return t('recurringUnexpectedError')
}

const frequencyOptions: RecurrenceFrequency[] = [
  'weekly',
  'monthly',
  'quarterly',
  'semi_annual',
  'annual',
]

function frequencyLabel(frequency: RecurrenceFrequency): string {
  switch (frequency) {
    case 'weekly':
      return t('recurrenceWeekly')
    case 'quarterly':
      return t('recurrenceQuarterly')
    case 'semi_annual':
      return t('recurrenceSemiAnnual')
    case 'annual':
      return t('recurrenceAnnual')
    default:
      return t('recurrenceMonthly')
  }
}

const dayAnchorOptions: RecurrenceDayAnchor[] = ['day_of_month', 'last_day', 'last_business_day']

function dayAnchorLabel(anchor: RecurrenceDayAnchor): string {
  switch (anchor) {
    case 'last_day':
      return t('recurrenceLastDay')
    case 'last_business_day':
      return t('recurrenceLastBusinessDay')
    default:
      return t('recurrenceDayOfMonth')
  }
}

const endTypeOptions: RecurrenceEndType[] = ['never', 'on_date', 'after_occurrences']

function endTypeLabel(endType: RecurrenceEndType): string {
  switch (endType) {
    case 'on_date':
      return t('recurrenceEndOnDate')
    case 'after_occurrences':
      return t('recurrenceEndAfterOccurrences')
    default:
      return t('recurrenceEndNever')
  }
}

const automationOptions: RecurringAutomationMode[] = ['draft', 'post', 'post_and_email']

function automationLabel(option: RecurringAutomationMode): string {
  switch (option) {
    case 'post':
      return t('recurringAutomationPost')
    case 'post_and_email':
      return t('recurringAutomationPostAndEmail')
    default:
      return t('recurringAutomationDraft')
  }
}

function statusLabel(record: RecurringDocument): string {
  if (record.paused_reason) return t('recurringJournalsNeedsAttention')
  if (!record.is_active) {
    return record.next_run_date ? t('recurringJournalsPaused') : t('recurringJournalsEnded')
  }
  return t('recurringJournalsActive')
}

function statusClass(record: RecurringDocument): string {
  if (record.paused_reason) return 'bg-destructive/10 text-destructive'
  if (!record.is_active) return 'bg-muted text-muted-foreground'
  return 'bg-emerald-500/10 text-emerald-700'
}

function generatedStatusLabel(status: string): string {
  if (status === 'voided') return t('recurringGeneratedVoided')
  if (status === 'posted' || status === 'partial' || status === 'paid') {
    return t('recurringGeneratedPosted')
  }
  return t('recurringGeneratedDraft')
}

function contactLabel(id: number): string {
  return contacts.value.find((row) => row.id === id)?.display_name ?? `#${id}`
}

function accountLabel(id: number): string {
  const account = accounts.value.find((row) => row.id === id)
  return account ? `${account.code} — ${account.name}` : `#${id}`
}

function itemLabel(id: number): string {
  const item = items.value.find((row) => row.id === id)
  return item ? `${item.sku ? `${item.sku} — ` : ''}${item.name}` : ''
}

function taxLabel(id: number): string {
  const code = taxCodes.value.find((row) => row.id === id)
  return code ? `${code.code} — ${code.name}` : '—'
}

const visibleDocuments = computed(() => documents.value)

const roleContacts = computed(() =>
  contacts.value.filter((contact) =>
    kind.value === 'bill' ? contact.is_vendor : contact.is_customer,
  ),
)

const accountOptions = computed(() => {
  const allowed =
    kind.value === 'bill'
      ? ['asset', 'liability', 'expense']
      : ['asset', 'liability', 'income', 'expense']
  return accounts.value.filter(
    (account) =>
      account.active &&
      allowed.includes(account.type) &&
      !['accounts_receivable', 'accounts_payable', 'undeposited_funds'].includes(account.subtype),
  )
})

const classOptions = ref<{ id: number; name: string }[]>([])
const locationOptions = ref<{ id: number; name: string }[]>([])
const fundOptions = ref<{ id: number; name: string }[]>([])

const taxOptions = computed(() =>
  taxCodes.value.filter(
    (code) =>
      code.is_active &&
      (code.applies_to === 'both' ||
        (kind.value === 'bill' ? code.applies_to === 'purchase_only' : code.applies_to === 'sale_only')),
  ),
)

function quantityValue(text: string): number {
  const trimmed = text.trim()
  if (!/^\d+(\.\d{1,4})?$/.test(trimmed)) return 0
  return Number(trimmed)
}

function lineSubtotal(line: LineState): number {
  const price = parseDecimalToCents(line.unitPrice) ?? 0
  return Math.round(price * quantityValue(line.quantity))
}

function taxCents(id: number, subtotal: number): number {
  const code = taxCodes.value.find((row) => row.id === id)
  const rate = code ? Number(code.rate) : 0
  if (!Number.isFinite(rate) || rate <= 0) return 0
  return Math.round((subtotal * rate) / 100)
}

function lineTax(line: LineState): number {
  const subtotal = lineSubtotal(line)
  return taxCents(line.taxCodeId, subtotal) + taxCents(line.secondaryTaxCodeId, subtotal)
}

const totals = computed(() => {
  const subtotal = form.lines.reduce((sum, line) => sum + lineSubtotal(line), 0)
  const tax = form.lines.reduce((sum, line) => sum + lineTax(line), 0)
  return { subtotal, tax, total: subtotal + tax }
})

async function loadDocumentOptions(targetKind: RecurringDocumentKind = kind.value): Promise<boolean> {
  if (!api.documentOptions || optionsLoadedFor === targetKind) {
    return optionsLoadedFor === targetKind
  }
  try {
    const options = await api.documentOptions(slug.value, targetKind)
    accounts.value = options.accounts.map((row) => ({
      id: row.id,
      code: row.code,
      name: row.name,
      type: row.type,
      subtype: row.subtype,
      default_tax_code_id: row.default_tax_code_id,
      active: row.is_active,
    }))
    items.value = options.items.map((row) => ({
      id: row.id,
      name: row.name,
      sku: row.sku,
      description: row.description,
      income_account_id: row.income_account_id,
      expense_account_id: row.expense_account_id,
      default_price_cents: row.default_price_cents,
      default_tax_code_id: row.default_tax_code_id,
      default_secondary_tax_code_id: row.default_secondary_tax_code_id,
    }))
    taxCodes.value = options.tax_codes.map((row) => ({
      id: row.id,
      code: row.code,
      name: row.name,
      rate: row.rate,
      applies_to: row.applies_to as TaxCodeChoice['applies_to'],
      is_active: row.is_active,
      is_recoverable: row.is_recoverable,
    }))
    terms.value = options.payment_terms
    contacts.value = options.contacts.map((row) => ({
      id: row.id,
      display_name: row.display_name,
      is_customer: row.is_customer,
      is_vendor: row.is_vendor,
    }))
    classOptions.value = options.classifications
    locationOptions.value = options.locations
    fundOptions.value = options.funds
    loadedRoles.add('customer')
    loadedRoles.add('vendor')
    optionsLoadedFor = targetKind
    return true
  } catch {
    return false
  }
}

async function loadAccounts(): Promise<void> {
  if (accounts.value.length) return
  try {
    accounts.value = await accountsApi.listAllAccounts(slug.value)
  } catch {
    // The editor still renders; the account picker stays empty.
  }
}

async function loadItems(): Promise<void> {
  if (items.value.length) return
  try {
    items.value = props.inventoryApi
      ? await props.inventoryApi.listAllItems(slug.value)
      : (await referenceApi.get<ItemChoice>(slug.value, 'items')).items
  } catch {
    // Item lines are optional.
  }
}

async function loadContacts(role: 'customer' | 'vendor'): Promise<void> {
  if (loadedRoles.has(role)) return
  try {
    const page = await contactsApiImpl.listContacts(slug.value, {
      role,
      active: true,
      limit: 100,
    })
    for (const contact of page.items) {
      if (!contacts.value.some((row) => row.id === contact.id)) {
        contacts.value.push(contact)
      }
    }
    loadedRoles.add(role)
  } catch {
    // The selector stays empty; the server still validates the chosen id.
  }
}

async function loadReference(): Promise<void> {
  if (!taxCodes.value.length) {
    try {
      const response = await referenceApi.get<TaxCodeRow>(slug.value, 'tax-codes')
      taxCodes.value = response.items
    } catch {
      // Tax codes are optional on a schedule line.
    }
  }
  if (!terms.value.length) {
    try {
      const response = await referenceApi.get<PaymentTermRow>(slug.value, 'payment-terms')
      terms.value = response.items.filter((term) => term.is_active)
    } catch {
      // Terms are optional.
    }
  }
  for (const target of [
    { value: classOptions, kind: 'classifications' as const },
    { value: locationOptions, kind: 'locations' as const },
    { value: fundOptions, kind: 'funds' as const },
  ]) {
    if (target.value.value.length) continue
    try {
      const response = await referenceApi.get<{ id: number; name: string; is_active?: boolean }>(
        slug.value,
        target.kind,
      )
      target.value.value = response.items.filter((row) => row.is_active !== false)
    } catch {
      target.value.value = []
    }
  }
}

async function loadList(): Promise<void> {
  loading.value = true
  loadError.value = ''
  try {
    const response = await api.listAllDocuments(slug.value, { type: filter.value, page: listPage.value })
    documents.value = response.items
    listMeta.value = response.meta ?? null
    if (!(await loadDocumentOptions())) {
      await Promise.all([loadAccounts(), loadContacts('customer'), loadContacts('vendor')])
    }
  } catch (err) {
    loadError.value = describe(err)
  } finally {
    loading.value = false
  }
}

async function loadById(id: string): Promise<RecurringDocument> {
  try {
    return await api.getDocument(slug.value, 'invoice', id)
  } catch (err) {
    if (err instanceof RecurringApiError && err.status === 404) {
      return api.getDocument(slug.value, 'bill', id)
    }
    throw err
  }
}

async function loadGenerated(record: RecurringDocument): Promise<void> {
  generated.value = []
  try {
    const response = await api.listGeneratedDocuments(
      slug.value,
      record.document_type,
      record.id,
    )
    generated.value = response.items
  } catch (err) {
    errorText.value = describe(err)
  }
}

async function loadDetail(id: string): Promise<void> {
  loading.value = true
  loadError.value = ''
  detail.value = null
  try {
    const record = await loadById(id)
    detail.value = record
    if (mode.value === 'edit') {
      fillForm(record)
    }
    const claimed = await lock.begin(
      slug.value,
      'recurring_documents',
      record.record_id || record.id,
    )
    if (!claimed) {
      errorText.value = lock.message.value || t('editLockExpired')
    }
    if (mode.value === 'show') {
      await loadGenerated(record)
    } else {
      generated.value = []
    }
    if (!(await loadDocumentOptions(record.document_type))) {
      await Promise.all([
        loadAccounts(),
        loadItems(),
        loadReference(),
        loadContacts(record.document_type === 'bill' ? 'vendor' : 'customer'),
      ])
    }
  } catch (err) {
    loadError.value = describe(err)
  } finally {
    loading.value = false
  }
}

function addLine(): void {
  form.lines.push(emptyLine())
}

function removeLine(index: number): void {
  if (form.lines.length <= 1) return
  form.lines.splice(index, 1)
}

function applyItem(index: number): void {
  const line = form.lines[index]
  const item = items.value.find((row) => row.id === line.itemId)
  if (!item) return
  line.accountId =
    kind.value === 'bill'
      ? item.expense_account_id || item.income_account_id
      : item.income_account_id
  line.description = item.description || item.name
  line.unitPrice = centsToDecimalString(item.default_price_cents)
  line.taxCodeId = item.default_tax_code_id ?? 0
  line.secondaryTaxCodeId = item.default_secondary_tax_code_id ?? 0
}

function applyAccount(index: number): void {
  const line = form.lines[index]
  if (line.taxCodeId) return
  const account = accounts.value.find((row) => row.id === line.accountId)
  line.taxCodeId = account?.default_tax_code_id ?? 0
}

function validate(): string {
  if (!form.contactId && !form.newContactName.trim()) {
    return t(kind.value === 'bill' ? 'recurringDocumentsVendorRequired' : 'recurringDocumentsCustomerRequired')
  }
  if (!/^\d{4}-\d{2}-\d{2}$/.test(form.startDate)) {
    return t('recurringStartDateRequired')
  }
  if (form.frequency !== 'weekly' && form.dayAnchor === 'day_of_month') {
    if (!Number.isInteger(form.dayOfMonth) || form.dayOfMonth < 1 || form.dayOfMonth > 31) {
      return t('recurringDayOfMonthInvalid')
    }
  }
  if (form.endType === 'on_date') {
    if (!/^\d{4}-\d{2}-\d{2}$/.test(form.endDate) || form.endDate < form.startDate) {
      return t('recurringEndDateInvalid')
    }
  }
  if (form.endType === 'after_occurrences') {
    if (!Number.isInteger(form.maxOccurrences) || form.maxOccurrences < 1) {
      return t('recurringMaxOccurrencesInvalid')
    }
  }
  if (!form.lines.length) {
    return t('recurringDocumentsLinesRequired')
  }
  for (const line of form.lines) {
    if (!line.accountId) return t('recurringDocumentsLineAccountRequired')
    if (quantityValue(line.quantity) <= 0) return t('recurringDocumentsQuantityInvalid')
    const price = parseDecimalToCents(line.unitPrice)
    if (price === null || price < 0) return t('recurringDocumentsPriceInvalid')
  }
  return ''
}

function buildPayload(extra: Partial<RecurringDocumentInput> = {}): RecurringDocumentInput {
  const payload: RecurringDocumentInput = {
    name: form.name.trim(),
    memo: form.memo.trim(),
    contact_id: form.contactId,
    ...(form.newContactName.trim() ? { new_contact_name: form.newContactName.trim() } : {}),
    automation_mode: kind.value === 'bill' ? 'draft' : form.automationMode,
    frequency: form.frequency,
    day_anchor: form.frequency === 'weekly' ? 'day_of_month' : form.dayAnchor,
    day_of_month:
      form.frequency !== 'weekly' && form.dayAnchor === 'day_of_month' ? form.dayOfMonth : 0,
    start_date: form.startDate,
    end_type: form.endType,
    end_date: form.endType === 'on_date' ? form.endDate : '',
    max_occurrences: form.endType === 'after_occurrences' ? form.maxOccurrences : 0,
    lines: form.lines.map((line) => ({
      account_id: line.accountId,
      description: line.description.trim(),
      quantity: line.quantity.trim() || '1',
      unit_price_cents: parseDecimalToCents(line.unitPrice) ?? 0,
      ...(line.itemId ? { item_id: line.itemId } : {}),
      ...(line.taxCodeId ? { tax_code_id: line.taxCodeId } : {}),
      ...(line.secondaryTaxCodeId ? { secondary_tax_code_id: line.secondaryTaxCodeId } : {}),
      ...(line.classId ? { class_id: line.classId } : {}),
      ...(line.locationId ? { location_id: line.locationId } : {}),
      ...(line.fundId ? { fund_id: line.fundId } : {}),
    })),
    ...(form.termsId ? { terms_id: form.termsId } : {}),
    ...(kind.value === 'bill'
      ? { bill_type: 'vendor', vendor_reference: form.vendorReference.trim() }
      : {}),
    ...extra,
  }
  return payload
}

async function save(): Promise<void> {
  errorText.value = ''
  statusText.value = ''
  const message = validate()
  if (message) {
    errorText.value = message
    return
  }
  busy.value = true
  try {
    if (mode.value === 'edit' && detail.value) {
      detail.value = await api.updateDocument(
        slug.value,
        kind.value,
        detail.value.id,
        {
          ...buildPayload(),
          expected_updated: detail.value.updated,
        },
        lock.credentials.value,
      )
      statusText.value = t('recurringDocumentsSaved')
      await router.push({
        name: 'recurring-show',
        params: { company: slug.value, id: detail.value.id },
      })
    } else {
      const created = await api.createDocument(slug.value, kind.value, buildPayload())
      statusText.value = t('recurringDocumentsSaved')
      await router.push({
        name: 'recurring-show',
        params: { company: slug.value, id: created.id },
      })
    }
  } catch (err) {
    errorText.value = describe(err)
  } finally {
    busy.value = false
  }
}

async function setActive(active: boolean): Promise<void> {
  const record = detail.value
  if (!record || busy.value) return
  busy.value = true
  errorText.value = ''
  statusText.value = ''
  try {
    const updated = active
      ? await api.resumeDocument(
          slug.value,
          record.document_type,
          record.id,
          lock.credentials.value,
        )
      : await api.pauseDocument(
          slug.value,
          record.document_type,
          record.id,
          lock.credentials.value,
        )
    detail.value = updated
    statusText.value = active
      ? t('recurringDocumentsResumedToast')
      : t('recurringDocumentsPausedToast')
  } catch (err) {
    errorText.value = describe(err)
  } finally {
    busy.value = false
  }
}

async function generateNow(): Promise<void> {
  const record = detail.value
  if (!record || busy.value) return
  busy.value = true
  errorText.value = ''
  statusText.value = ''
  try {
    const result = await api.generateDocument(
      slug.value,
      record.document_type,
      record.id,
      lock.credentials.value,
    )
    detail.value = result.schedule as RecurringDocument
    await loadGenerated(result.schedule as RecurringDocument)
    statusText.value = t('recurringDocumentsGeneratedToast', {
      number: result.generated.id,
    })
  } catch (err) {
    errorText.value = describe(err)
  } finally {
    busy.value = false
  }
}

async function remove(record: RecurringDocument): Promise<void> {
  if (!globalThis.confirm?.(t('recurringDocumentsDeleteConfirm'))) {
    return
  }
  busy.value = true
  errorText.value = ''
  try {
    await api.removeDocument(
      slug.value,
      record.document_type,
      record.id,
      lock.credentials.value,
    )
    statusText.value = t('recurringDocumentsDeleted')
    await router.push({ name: 'recurring', params: { company: slug.value } })
  } catch (err) {
    errorText.value = describe(err)
  } finally {
    busy.value = false
  }
}

async function openShow(record: RecurringDocument): Promise<void> {
  await router.push({ name: 'recurring-show', params: { company: slug.value, id: record.id } })
}

async function openCreate(type: RecurringDocumentKind): Promise<void> {
  await router.push({
    name: 'recurring-create',
    params: { company: slug.value },
    query: { type },
  })
}

async function openEdit(record: RecurringDocument): Promise<void> {
  await router.push({ name: 'recurring-edit', params: { company: slug.value, id: record.id } })
}

async function cancel(): Promise<void> {
  await router.push({ name: 'recurring', params: { company: slug.value } })
}

function changeFilter(): void {
  listPage.value = 1
  void router.replace({
    name: 'recurring',
    params: { company: slug.value },
    query: {
      ...(filter.value === 'all' ? {} : { type: filter.value }),
      ...(listPage.value > 1 ? { page: String(listPage.value) } : {}),
    },
  })
  void loadList()
}

function changeDocumentPage(page: number): void {
  listPage.value = Math.max(1, page)
  void router.replace({
    name: 'recurring',
    params: { company: slug.value },
    query: {
      ...(filter.value === 'all' ? {} : { type: filter.value }),
      ...(listPage.value > 1 ? { page: String(listPage.value) } : {}),
    },
  })
  void loadList()
}

async function syncFromRoute(): Promise<void> {
  await lock.release()
  errorText.value = ''
  statusText.value = ''
  loadError.value = ''
  generated.value = []
  filter.value = initialFilter()
  if (mode.value === 'create') {
    resetForm()
    detail.value = null
    loading.value = false
    if (!(await loadDocumentOptions())) {
      await Promise.all([
        loadAccounts(),
        loadItems(),
        loadReference(),
        loadContacts(kind.value === 'bill' ? 'vendor' : 'customer'),
      ])
    }
    return
  }
  if (mode.value === 'edit' || mode.value === 'show') {
    const id = typeof route.params.id === 'string' ? route.params.id : ''
    if (!id) {
      loadError.value = t('recurringUnexpectedError')
      loading.value = false
      return
    }
    await loadDetail(id)
    return
  }
  detail.value = null
  await loadList()
}

watch(
  [() => route.name, () => route.params.id, () => route.query.type],
  () => {
    void syncFromRoute()
  },
  { immediate: true },
)
</script>

<template>
  <AppShell>
    <div class="flex flex-wrap items-start justify-between gap-4">
      <div>
        <p v-if="company" class="text-sm text-muted-foreground">{{ company.name }}</p>
        <h1 class="mt-1 text-2xl font-semibold">{{ t('recurringDocumentsTitle') }}</h1>
        <p v-if="mode === 'list'" class="mt-2 max-w-2xl text-sm text-muted-foreground">
          {{ t('recurringDocumentsIntro') }}
        </p>
      </div>
      <div v-if="mode === 'list'" class="flex flex-wrap gap-2">
        <button
          type="button"
          class="inline-flex h-10 items-center justify-center rounded-md border border-border px-4 text-sm font-medium"
          data-testid="new-recurring-invoice"
          @click="openCreate('invoice')"
        >
          {{ t('recurringDocumentsNewInvoice') }}
        </button>
        <button
          type="button"
          class="inline-flex h-10 items-center justify-center rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground"
          data-testid="new-recurring-bill"
          @click="openCreate('bill')"
        >
          {{ t('recurringDocumentsNewBill') }}
        </button>
      </div>
    </div>

    <div class="mt-4 space-y-3">
      <Notice v-if="loadError" kind="error" :message="loadError" />
      <Notice v-if="errorText" kind="error" :message="errorText" />
      <Notice v-if="statusText" kind="status" :message="statusText" />
      <Notice
        v-if="(lock.blocked.value || lock.state.value === 'lost') && lock.message.value"
        kind="error"
        :message="lock.message.value"
      />
    </div>

    <p v-if="loading" class="mt-6 text-sm text-muted-foreground">
      {{ t('recurringDocumentsLoading') }}
    </p>

    <template v-else-if="mode === 'list'">
      <label class="mt-6 block max-w-[220px] text-sm font-medium">
        {{ t('recurringDocumentsType') }}
        <select
          v-model="filter"
          data-testid="recurring-type-filter"
          class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
          @change="changeFilter"
        >
          <option value="all">{{ t('recurringDocumentsAll') }}</option>
          <option value="invoice">{{ t('recurringDocumentsInvoices') }}</option>
          <option value="bill">{{ t('recurringDocumentsBills') }}</option>
        </select>
      </label>

      <p
        v-if="!visibleDocuments.length"
        class="mt-4 rounded-lg border border-border bg-card px-4 py-6 text-sm text-muted-foreground"
        data-testid="recurring-documents-empty"
      >
        {{ t('recurringDocumentsEmpty') }}
      </p>
      <div v-else class="mt-4 overflow-x-auto rounded-lg border border-border bg-card">
        <table class="w-full text-left text-sm" data-testid="recurring-documents-table">
          <thead class="border-b border-border bg-muted/40">
            <tr>
              <th class="px-3 py-2 font-medium">{{ t('recurringJournalsName') }}</th>
              <th class="px-3 py-2 font-medium">{{ t('recurringDocumentsType') }}</th>
              <th class="px-3 py-2 font-medium">{{ t('recurringDocumentsContact') }}</th>
              <th class="px-3 py-2 font-medium">{{ t('recurringJournalsFrequency') }}</th>
              <th class="px-3 py-2 font-medium">{{ t('recurringJournalsNextRun') }}</th>
              <th class="px-3 py-2 text-right font-medium">{{ t('recurringJournalsGenerated') }}</th>
              <th class="px-3 py-2 font-medium">{{ t('recurringJournalsStatus') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="record in visibleDocuments"
              :key="record.id"
              class="border-t border-border"
              data-testid="recurring-document-row"
            >
              <td class="px-3 py-2 font-medium">
                <button type="button" class="underline" @click="openShow(record)">
                  {{ record.name || t('recurringDocumentsUntitled') }}
                </button>
              </td>
              <td class="px-3 py-2">
                <span class="rounded-full bg-muted px-2 py-0.5 text-xs">
                  {{
                    record.document_type === 'invoice'
                      ? t('recurringDocumentsInvoice')
                      : t('recurringDocumentsBill')
                  }}
                </span>
              </td>
              <td class="px-3 py-2">{{ contactLabel(record.contact_id) }}</td>
              <td class="px-3 py-2">{{ frequencyLabel(record.frequency) }}</td>
              <td class="px-3 py-2 whitespace-nowrap">{{ record.next_run_date || '—' }}</td>
              <td class="px-3 py-2 text-right font-mono">{{ record.occurrences_generated }}</td>
              <td class="px-3 py-2">
                <span class="rounded-full px-2 py-0.5 text-xs" :class="statusClass(record)">
                  {{ statusLabel(record) }}
                </span>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <div v-if="listMeta && listMeta.total_pages > 1" class="mt-4 flex items-center justify-between gap-3 text-sm" data-testid="recurring-documents-pagination">
        <button type="button" class="rounded-md border border-border px-3 py-2 disabled:opacity-60" :disabled="listMeta.page <= 1 || loading" data-testid="recurring-documents-previous" @click="changeDocumentPage(listMeta.page - 1)">{{ t('recurringDocumentsPrevious') }}</button>
        <span class="text-muted-foreground">{{ t('recurringDocumentsPageOf', { page: listMeta.page, pages: listMeta.total_pages }) }}</span>
        <button type="button" class="rounded-md border border-border px-3 py-2 disabled:opacity-60" :disabled="listMeta.page >= listMeta.total_pages || loading" data-testid="recurring-documents-next" @click="changeDocumentPage(listMeta.page + 1)">{{ t('recurringDocumentsNext') }}</button>
      </div>
    </template>

    <section
      v-else-if="mode === 'create' || mode === 'edit'"
      class="mt-6 rounded-lg border border-border bg-card p-5"
    >
      <form data-testid="recurring-document-form" @submit.prevent="save">
        <h2 class="text-lg font-semibold">
          {{
            mode === 'edit'
              ? t('recurringDocumentsEditTitle')
              : kind === 'bill'
                ? t('recurringDocumentsNewBillTitle')
                : t('recurringDocumentsNewInvoiceTitle')
          }}
        </h2>

        <div class="mt-4 grid gap-4 sm:grid-cols-2">
          <label class="text-sm font-medium">
            {{ kind === 'bill' ? t('recurringDocumentsVendor') : t('recurringDocumentsCustomer') }}
            <select
              v-model.number="form.contactId"
              data-testid="recurring-contact"
              class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            >
              <option :value="0">{{ t('recurringDocumentsSelectContact') }}</option>
              <option v-for="contact in roleContacts" :key="contact.id" :value="contact.id">
                {{ contact.display_name }}
              </option>
            </select>
          </label>
          <NewContactField
            v-model="form.newContactName" :selected="form.contactId"
            :label="kind === 'bill' ? t('newVendorName') : t('newCustomerName')"
            testid="recurring-new-contact"
            :placeholder="kind === 'bill' ? t('newVendorPlaceholder') : t('newCustomerPlaceholder')"
          />
          <label class="text-sm font-medium">
            {{ t('recurringDocumentsName') }}
            <input
              v-model="form.name"
              data-testid="recurring-name"
              class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
              type="text"
              :placeholder="t('recurringDocumentsNamePlaceholder')"
            />
          </label>
          <label v-if="kind === 'bill'" class="text-sm font-medium">
            {{ t('recurringDocumentsVendorReference') }}
            <input
              v-model="form.vendorReference"
              data-testid="recurring-vendor-reference"
              class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
              type="text"
            />
          </label>
          <label class="text-sm font-medium">
            {{ t('recurringDocumentsTerms') }}
            <select
              v-model.number="form.termsId"
              data-testid="recurring-terms"
              class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            >
              <option :value="0">{{ t('recurringDocumentsNone') }}</option>
              <option v-for="term in terms" :key="term.id" :value="term.id">{{ term.name }}</option>
            </select>
          </label>
          <label v-if="kind === 'invoice'" class="text-sm font-medium sm:col-span-2">
            {{ t('recurringAutomationMode') }}
            <select
              v-model="form.automationMode"
              data-testid="recurring-automation-mode"
              class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            >
              <option v-for="option in automationOptions" :key="option" :value="option">
                {{ automationLabel(option) }}
              </option>
            </select>
            <span class="mt-1 block text-xs font-normal text-muted-foreground">
              {{ t('recurringAutomationHelp') }}
            </span>
          </label>
          <label class="text-sm font-medium sm:col-span-2">
            {{ t('recurringDocumentsMemo') }}
            <input
              v-model="form.memo"
              data-testid="recurring-memo"
              class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
              type="text"
            />
          </label>
        </div>

        <h3 class="mt-6 text-sm font-semibold uppercase tracking-wide text-muted-foreground">
          {{ t('recurringJournalsSchedule') }}
        </h3>
        <div class="mt-3 grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
          <label class="text-sm font-medium">
            {{ t('recurringJournalsFrequency') }}
            <select
              v-model="form.frequency"
              data-testid="recurring-frequency"
              class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            >
              <option v-for="option in frequencyOptions" :key="option" :value="option">
                {{ frequencyLabel(option) }}
              </option>
            </select>
          </label>
          <label class="text-sm font-medium">
            {{ t('recurringStartDate') }}
            <input
              v-model="form.startDate"
              data-testid="recurring-start-date"
              class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
              type="date"
            />
          </label>
          <label v-if="form.frequency !== 'weekly'" class="text-sm font-medium">
            {{ t('recurringJournalsRunsOn') }}
            <select
              v-model="form.dayAnchor"
              data-testid="recurring-day-anchor"
              class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            >
              <option v-for="option in dayAnchorOptions" :key="option" :value="option">
                {{ dayAnchorLabel(option) }}
              </option>
            </select>
          </label>
          <label
            v-if="form.frequency !== 'weekly' && form.dayAnchor === 'day_of_month'"
            class="text-sm font-medium"
          >
            {{ t('recurringJournalsDayOfMonth') }}
            <input
              v-model.number="form.dayOfMonth"
              data-testid="recurring-day-of-month"
              class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
              type="number"
              min="1"
              max="31"
            />
          </label>
        </div>

        <div class="mt-4 grid gap-4 sm:grid-cols-3">
          <label class="text-sm font-medium">
            {{ t('recurringJournalsEnds') }}
            <select
              v-model="form.endType"
              data-testid="recurring-end-type"
              class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            >
              <option v-for="option in endTypeOptions" :key="option" :value="option">
                {{ endTypeLabel(option) }}
              </option>
            </select>
          </label>
          <label v-if="form.endType === 'on_date'" class="text-sm font-medium">
            {{ t('recurringJournalsEndDate') }}
            <input
              v-model="form.endDate"
              data-testid="recurring-end-date"
              class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
              type="date"
            />
          </label>
          <label v-if="form.endType === 'after_occurrences'" class="text-sm font-medium">
            {{ t('recurringJournalsMaxOccurrences') }}
            <input
              v-model.number="form.maxOccurrences"
              data-testid="recurring-max-occurrences"
              class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
              type="number"
              min="1"
            />
          </label>
        </div>

        <h3 class="mt-6 text-sm font-semibold uppercase tracking-wide text-muted-foreground">
          {{ t('recurringDocumentsLineItems') }}
        </h3>
        <div class="mt-3 overflow-x-auto rounded-lg border border-border">
          <table class="w-full text-sm" data-testid="recurring-document-lines">
            <thead class="bg-muted/40">
              <tr>
                <th class="px-2 py-2 text-left font-medium">{{ t('recurringDocumentsItem') }}</th>
                <th class="px-2 py-2 text-left font-medium">{{ t('recurringDocumentsDescription') }}</th>
                <th class="px-2 py-2 text-left font-medium">{{ t('recurringDocumentsAccount') }}</th>
                <th class="px-2 py-2 text-right font-medium">{{ t('recurringDocumentsQty') }}</th>
                <th class="px-2 py-2 text-right font-medium">{{ t('recurringDocumentsUnitPrice') }}</th>
                <th class="px-2 py-2 text-left font-medium">{{ t('recurringDocumentsTax') }}</th>
                <th class="px-2 py-2 text-left font-medium">
                  {{ t('recurringDocumentsSecondaryTax') }}
                </th>
                <th v-if="companyFeatures.enabled('features_classes') || companyFeatures.enabled('features_locations')" class="px-2 py-2 text-left font-medium">{{ t('documentLineClass') }}</th>
                <th class="px-2 py-2 text-right font-medium">{{ t('recurringDocumentsAmount') }}</th>
                <th class="px-2 py-2"></th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="(line, index) in form.lines"
                :key="line.key"
                class="border-t border-border"
                data-testid="recurring-document-line"
              >
                <td class="px-2 py-2">
                  <select
                    v-model.number="line.itemId"
                    class="w-full rounded-md border border-border bg-card px-2 py-1"
                    :data-testid="`recurring-line-item-${index}`"
                    @change="applyItem(index)"
                  >
                    <option :value="0">{{ t('recurringDocumentsSelectItem') }}</option>
                    <option v-for="item in items" :key="item.id" :value="item.id">
                      {{ itemLabel(item.id) }}
                    </option>
                  </select>
                </td>
                <td class="px-2 py-2">
                  <input
                    v-model="line.description"
                    class="w-full rounded-md border border-border bg-card px-2 py-1"
                    type="text"
                    :data-testid="`recurring-line-description-${index}`"
                  />
                </td>
                <td class="px-2 py-2">
                  <select
                    v-model.number="line.accountId"
                    class="w-full rounded-md border border-border bg-card px-2 py-1"
                    :data-testid="`recurring-line-account-${index}`"
                    @change="applyAccount(index)"
                  >
                    <option :value="0">{{ t('recurringDocumentsSelectAccount') }}</option>
                    <option v-for="account in accountOptions" :key="account.id" :value="account.id">
                      {{ account.code }} — {{ account.name }}
                    </option>
                  </select>
                </td>
                <td class="px-2 py-2">
                  <input
                    v-model="line.quantity"
                    class="w-24 rounded-md border border-border bg-card px-2 py-1 text-right font-mono"
                    type="text"
                    inputmode="decimal"
                    :data-testid="`recurring-line-quantity-${index}`"
                  />
                </td>
                <td class="px-2 py-2">
                  <input
                    v-model="line.unitPrice"
                    class="w-28 rounded-md border border-border bg-card px-2 py-1 text-right font-mono"
                    type="text"
                    inputmode="decimal"
                    :data-testid="`recurring-line-price-${index}`"
                  />
                </td>
                <td class="px-2 py-2">
                  <select
                    v-model.number="line.taxCodeId"
                    class="w-full rounded-md border border-border bg-card px-2 py-1"
                    :data-testid="`recurring-line-tax-${index}`"
                  >
                    <option :value="0">{{ t('recurringDocumentsSelectTax') }}</option>
                    <option v-for="code in taxOptions" :key="code.id" :value="code.id">
                      {{ taxLabel(code.id) }}
                    </option>
                  </select>
                </td>
                <td class="px-2 py-2">
                  <select
                    v-model.number="line.secondaryTaxCodeId"
                    class="w-full rounded-md border border-border bg-card px-2 py-1"
                    :data-testid="`recurring-line-secondary-tax-${index}`"
                  >
                    <option :value="0">{{ t('recurringDocumentsSelectTax') }}</option>
                    <option v-for="code in taxOptions" :key="code.id" :value="code.id">
                      {{ taxLabel(code.id) }}
                    </option>
                  </select>
                </td>
                <td v-if="companyFeatures.enabled('features_classes') || companyFeatures.enabled('features_locations')" class="px-2 py-2">
                  <div class="grid gap-1">
                    <select v-if="companyFeatures.enabled('features_classes')" v-model.number="line.classId" class="w-full rounded-md border border-border bg-card px-2 py-1 text-sm" :data-testid="`recurring-line-class-${index}`">
                      <option :value="0">{{ t('documentLineNone') }}</option>
                      <option v-for="option in classOptions" :key="option.id" :value="option.id">{{ option.name }}</option>
                    </select>
                    <select v-if="companyFeatures.enabled('features_locations')" v-model.number="line.locationId" class="w-full rounded-md border border-border bg-card px-2 py-1 text-sm" :data-testid="`recurring-line-location-${index}`">
                      <option :value="0">{{ t('documentLineNone') }}</option>
                      <option v-for="option in locationOptions" :key="option.id" :value="option.id">{{ option.name }}</option>
                    </select>
                    <select v-model.number="line.fundId" class="w-full rounded-md border border-border bg-card px-2 py-1 text-sm" :data-testid="`recurring-line-fund-${index}`">
                      <option :value="0">{{ t('documentLineNone') }}</option>
                      <option v-for="option in fundOptions" :key="option.id" :value="option.id">{{ option.name }}</option>
                    </select>
                  </div>
                </td>
                <td class="px-2 py-2 text-right font-mono" :data-testid="`recurring-line-total-${index}`">
                  {{ formatCents(lineSubtotal(line) + lineTax(line)) }}
                </td>
                <td class="px-2 py-2 text-right">
                  <button
                    type="button"
                    class="rounded-md border border-border px-2 py-1 text-xs disabled:opacity-50"
                    :disabled="form.lines.length <= 1"
                    :data-testid="`recurring-line-remove-${index}`"
                    @click="removeLine(index)"
                  >
                    {{ t('recurringDocumentsRemoveLine') }}
                  </button>
                </td>
              </tr>
            </tbody>
            <tfoot class="border-t border-border bg-muted/30">
              <tr>
                <td colspan="7" class="px-2 py-2 text-right font-medium">
                  {{ t('recurringDocumentsSubtotal') }}
                </td>
                <td class="px-2 py-2 text-right font-mono" data-testid="recurring-document-subtotal">
                  {{ formatCents(totals.subtotal) }}
                </td>
                <td></td>
              </tr>
              <tr>
                <td colspan="7" class="px-2 py-2 text-right font-medium">
                  {{ t('recurringDocumentsTax') }}
                </td>
                <td class="px-2 py-2 text-right font-mono" data-testid="recurring-document-tax">
                  {{ formatCents(totals.tax) }}
                </td>
                <td></td>
              </tr>
              <tr class="font-semibold">
                <td colspan="7" class="px-2 py-2 text-right">
                  {{ t('recurringDocumentsTotal') }}
                </td>
                <td class="px-2 py-2 text-right font-mono" data-testid="recurring-document-total">
                  {{ formatCents(totals.total) }}
                </td>
                <td></td>
              </tr>
            </tfoot>
          </table>
        </div>

        <div class="mt-4 flex flex-wrap items-center justify-between gap-2">
          <button
            type="button"
            class="inline-flex h-9 items-center rounded-md border border-border px-3 text-sm"
            data-testid="recurring-document-add-line"
            @click="addLine"
          >
            {{ t('recurringDocumentsAddLine') }}
          </button>
          <div class="flex gap-2">
            <button
              type="button"
              class="inline-flex h-9 items-center rounded-md border border-border px-3 text-sm"
              data-testid="recurring-document-cancel"
              @click="cancel"
            >
              {{ t('recurringDocumentsCancel') }}
            </button>
            <button
              type="submit"
              class="inline-flex h-9 items-center rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground disabled:opacity-60"
              data-testid="recurring-document-save"
              :disabled="busy"
            >
              {{ t('recurringDocumentsSave') }}
            </button>
          </div>
        </div>
      </form>
    </section>

    <section v-else-if="mode === 'show' && detail" class="mt-6">
      <div class="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h2 class="text-xl font-semibold">
            {{ detail.name || t('recurringDocumentsUntitled') }}
          </h2>
          <p class="mt-1 text-sm text-muted-foreground">
            {{
              detail.document_type === 'invoice'
                ? t('recurringDocumentsShowInvoice')
                : t('recurringDocumentsShowBill')
            }}
            — {{ contactLabel(detail.contact_id) }}
          </p>
        </div>
        <div class="flex flex-wrap gap-2">
          <button
            type="button"
            class="inline-flex h-9 items-center rounded-md border border-border px-3 text-sm"
            data-testid="recurring-document-edit"
            @click="openEdit(detail)"
          >
            {{ t('recurringJournalsEdit') }}
          </button>
          <button
            v-if="detail.is_active"
            type="button"
            class="inline-flex h-9 items-center rounded-md border border-border px-3 text-sm"
            data-testid="recurring-document-generate"
            :disabled="busy || lock.blocked.value"
            @click="generateNow"
          >
            {{ t('recurringJournalsGenerateNow') }}
          </button>
          <button
            v-if="detail.is_active"
            type="button"
            class="inline-flex h-9 items-center rounded-md border border-border px-3 text-sm"
            data-testid="recurring-document-pause"
            :disabled="busy"
            @click="setActive(false)"
          >
            {{ t('recurringJournalsPause') }}
          </button>
          <button
            v-else-if="detail.next_run_date"
            type="button"
            class="inline-flex h-9 items-center rounded-md border border-border px-3 text-sm"
            data-testid="recurring-document-resume"
            :disabled="busy"
            @click="setActive(true)"
          >
            {{ t('recurringJournalsResume') }}
          </button>
          <button
            type="button"
            class="inline-flex h-9 items-center rounded-md border border-destructive px-3 text-sm text-destructive"
            data-testid="recurring-document-delete"
            :disabled="busy"
            @click="remove(detail)"
          >
            {{ t('recurringJournalsDelete') }}
          </button>
        </div>
      </div>

      <p
        v-if="detail.paused_reason"
        class="mt-4 rounded-lg border border-amber-500/40 bg-amber-500/10 px-4 py-3 text-sm"
        data-testid="recurring-document-paused-reason"
      >
        {{ t('recurringJournalsPausedReason') }}: {{ detail.paused_reason }}
      </p>

      <dl class="mt-6 grid grid-cols-2 gap-4 md:grid-cols-4">
        <div>
          <dt class="text-sm text-muted-foreground">{{ t('recurringJournalsFrequency') }}</dt>
          <dd class="text-lg font-semibold">{{ frequencyLabel(detail.frequency) }}</dd>
        </div>
        <div>
          <dt class="text-sm text-muted-foreground">{{ t('recurringJournalsNextRun') }}</dt>
          <dd class="text-lg font-semibold">{{ detail.next_run_date || '—' }}</dd>
        </div>
        <div>
          <dt class="text-sm text-muted-foreground">{{ t('recurringJournalsGenerated') }}</dt>
          <dd class="text-lg font-semibold">{{ detail.occurrences_generated }}</dd>
        </div>
        <div>
          <dt class="text-sm text-muted-foreground">{{ t('recurringJournalsStatus') }}</dt>
          <dd class="text-lg font-semibold">{{ statusLabel(detail) }}</dd>
        </div>
      </dl>

      <h3 class="mt-8 text-sm font-semibold uppercase tracking-wide text-muted-foreground">
        {{ t('recurringDocumentsLineItems') }}
      </h3>
      <div class="mt-3 overflow-x-auto rounded-lg border border-border bg-card">
        <table class="w-full text-sm" data-testid="recurring-document-detail-lines">
          <thead class="border-b border-border bg-muted/40">
            <tr>
              <th class="px-3 py-2 text-left font-medium">
                {{ t('recurringDocumentsDescription') }}
              </th>
              <th class="px-3 py-2 text-left font-medium">{{ t('recurringDocumentsAccount') }}</th>
              <th class="px-3 py-2 text-right font-medium">{{ t('recurringDocumentsQty') }}</th>
              <th class="px-3 py-2 text-right font-medium">
                {{ t('recurringDocumentsUnitPrice') }}
              </th>
              <th class="px-3 py-2 text-left font-medium">{{ t('recurringDocumentsTax') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(line, index) in detail.lines" :key="index" class="border-t border-border">
              <td class="px-3 py-2">{{ line.description }}</td>
              <td class="px-3 py-2">{{ accountLabel(line.account_id) }}</td>
              <td class="px-3 py-2 text-right font-mono">{{ line.quantity }}</td>
              <td class="px-3 py-2 text-right font-mono">
                {{ formatCents(line.unit_price_cents) }}
              </td>
              <td class="px-3 py-2">
                {{ line.tax_code_id ? taxLabel(line.tax_code_id) : '—' }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <h3 class="mt-8 text-sm font-semibold uppercase tracking-wide text-muted-foreground">
        {{ t('recurringDocumentsGeneratedTitle') }}
      </h3>
      <div class="mt-3 overflow-x-auto rounded-lg border border-border bg-card">
        <table class="w-full text-sm" data-testid="recurring-document-generated">
          <thead class="border-b border-border bg-muted/40">
            <tr>
              <th class="px-3 py-2 text-left font-medium">{{ t('recurringGeneratedDate') }}</th>
              <th class="px-3 py-2 text-left font-medium">{{ t('recurringGeneratedNumber') }}</th>
              <th class="px-3 py-2 text-right font-medium">
                {{ t('recurringDocumentsTotal') }}
              </th>
              <th class="px-3 py-2 text-left font-medium">{{ t('recurringJournalsStatus') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="document in generated"
              :key="document.id"
              class="border-t border-border"
              data-testid="recurring-document-generated-row"
            >
              <td class="px-3 py-2 whitespace-nowrap">{{ document.document_date }}</td>
              <td class="px-3 py-2 font-mono">
                <RouterLink v-if="document.path" :to="document.path" class="text-primary hover:underline">
                  {{ document.document_no }}
                </RouterLink>
                <span v-else>{{ document.document_no }}</span>
              </td>
              <td class="px-3 py-2 text-right font-mono">
                {{ formatCents(document.total_cents) }}
              </td>
              <td class="px-3 py-2">
                <span class="rounded-full bg-muted px-2 py-0.5 text-xs text-muted-foreground">
                  {{ generatedStatusLabel(document.status) }}
                </span>
              </td>
            </tr>
            <tr v-if="!generated.length">
              <td colspan="4" class="px-3 py-6 text-center text-muted-foreground">
                {{ t('recurringDocumentsGeneratedEmpty') }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <div class="mt-6">
        <button
          type="button"
          class="text-sm text-muted-foreground underline-offset-2 hover:underline"
          data-testid="recurring-document-back"
          @click="cancel"
        >
          {{ t('recurringDocumentsBack') }}
        </button>
      </div>
    </section>
  </AppShell>
</template>
