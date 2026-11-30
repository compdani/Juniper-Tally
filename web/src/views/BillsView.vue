<script setup lang="ts">
import DocumentPrintButton from '@/components/DocumentPrintButton.vue'
import NewContactField from '@/components/NewContactField.vue'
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
import { useCompanyFeatures } from '@/companies/features'
import AttachmentsPanel from '@/components/AttachmentsPanel.vue'
import { attachmentsApi } from '@/attachments/api'
import type { EditLocksApi } from '@/editlock/api'
import { useRecordActionLease } from '@/editlock/useRecordActionLease'
import Notice from '@/components/Notice.vue'
import { contactsApi, type ContactRecord, type ContactsApi } from '@/contacts/api'
import {
  DocumentsApiError,
  documentsApi,
  type BillResult,
  type BillOptions,
  type BillSummary,
  type BillWritePayload,
  type DocumentsApi,
} from '@/documents/api'
import {
  blankPurchaseLine,
  buildBillPayload,
  purchaseLineAmounts,
  purchaseLineFromResult,
  prunePurchaseOverrides,
  type PurchaseLineForm,
  type PurchaseTaxCode,
  purchaseDefaultTaxCodeId,
} from '@/documents/purchaseDocumentForm'
import {
  referenceListsApi,
  type ClassificationRow,
  type FundRow,
  type ItemRow,
  type LocationRow,
  type PaymentTermRow,
  type ReferenceListsApi,
} from '@/reference/api'

const props = defineProps<{
  locks?: EditLocksApi
  api?: DocumentsApi
  contacts?: Pick<ContactsApi, 'listContacts'>
  accounts?: Pick<AccountingApi, 'listAllAccounts'>
  taxCodesApi?: Pick<ReferenceListsApi, 'get'>
}>()

const api = props.api ?? documentsApi
const directory = props.contacts ?? contactsApi
const ledger = props.accounts ?? accountingApi
const referenceLists = props.taxCodesApi ?? referenceListsApi
const { t } = useI18n()
const route = useRoute()
const router = useRouter()

const slug = computed(() => (typeof route.params.company === 'string' ? route.params.company : ''))
const companyFeatures = useCompanyFeatures(slug)
void companyFeatures.load()
const buttonClass = 'rounded-md border border-border bg-card px-3 py-2 text-sm font-medium disabled:opacity-60'
const me = computed(() => cachedMe('staff'))
const company = computed(() => (me.value ? companyBySlug(me.value, slug.value) : undefined))

type LineDraft = PurchaseLineForm

let nextLineKey = 0

function blankLine(): LineDraft {
  nextLineKey += 1
  return blankPurchaseLine(nextLineKey)
}

const bills = ref<BillSummary[]>([])
const billRecord = ref<BillResult | null>(null)
const billOptions = ref<BillOptions | null>(null)
const mode = computed(() => String(route.name))
const detail = computed(() => mode.value === 'purchases-bills-show')
const formMode = computed(
  () => mode.value === 'purchases-bills-create' || mode.value === 'purchases-bills-edit',
)
const editingBill = ref<BillResult | null>(null)
interface BillItemRow extends ItemRow {
  description?: string
  expense_account_id?: number
  income_account_id?: number
  default_price_cents?: number
  default_tax_code_id?: number
  default_secondary_tax_code_id?: number
}

const vendors = ref<ContactRecord[]>([])
const accounts = ref<AccountSummary[]>([])
const classOptions = ref<ClassificationRow[]>([])
const locationOptions = ref<LocationRow[]>([])
const fundOptions = ref<FundRow[]>([])
const taxCodeOptions = ref<PurchaseTaxCode[]>([])
const itemOptions = ref<BillItemRow[]>([])
const termOptions = ref<PaymentTermRow[]>([])
const loading = ref(true)
const busy = ref(false)
const loadError = ref('')
const errorText = ref('')
const { lock, withLease } = useRecordActionLease({
  locks: props.locks,
  onBlocked: (message) => {
    errorText.value = message
  },
})
const statusText = ref('')
const search = ref(typeof route.query.q === 'string' ? route.query.q : '')
const statusFilter = ref(typeof route.query.status === 'string' ? route.query.status : '')
const listPage = ref(
  typeof route.query.page === 'string' && Number.isInteger(Number(route.query.page)) && Number(route.query.page) > 0
    ? Number(route.query.page)
    : 1,
)
const listMeta = ref<{ page: number; per_page: number; total: number; total_pages: number } | null>(null)
const lastPayment = ref<{ company: string; id: number }>()

const formOpen = ref(false)
const formVendor = ref<number | null>(null)
const formNewVendor = ref('')
const formNumber = ref('')
const formReference = ref('')
const formDate = ref(todayDateString())
const formDueDate = ref(todayDateString())
const formMemo = ref('')
const formTerms = ref<number | null>(null)
const formLines = ref<LineDraft[]>([blankLine()])
const formError = ref('')
const pendingAttachments = ref<File[]>([])
const duplicateWarning = ref(false)
const duplicateAck = ref(false)
const pendingDuplicateAction = ref<'draft' | 'post' | null>(null)

const pendingVoid = ref<BillSummary | null>(null)

const paymentFor = ref<BillSummary | null>(null)
const paymentVendor = ref<number | null>(null)
const homeCurrency = ref('')
const paymentDate = ref(todayDateString())
const paymentAmount = ref('')
const paymentAccount = ref<number | null>(null)
const paymentMethod = ref<number | null>(null)
const paymentReference = ref('')
const paymentMemo = ref('')
const paymentError = ref('')

const selectableAccounts = computed(() =>
  [...accounts.value].sort(
    (a, b) =>
      a.code.localeCompare(b.code, undefined, { numeric: true }) ||
      a.name.localeCompare(b.name) ||
      a.id - b.id,
  ),
)

const paymentAccounts = computed(() => {
  const currency = paymentFor.value?.currency_code || homeCurrency.value
  const eligible = selectableAccounts.value.filter((account) =>
    account.active && account.subtype !== 'accounts_receivable' && account.subtype !== 'accounts_payable' &&
    (!account.currency_code || account.currency_code === homeCurrency.value || account.currency_code === currency),
  )
  const preferred = eligible.filter((account) => account.type === 'asset' || account.subtype === 'credit_card')
  return preferred.length ? preferred : eligible
})

function accountOptionLabel(account: AccountSummary): string {
  return `${account.code} — ${account.name}`
}

function preferredAccountId(): number | null {
  const bank = paymentAccounts.value.find((account) => account.subtype === 'bank')
  return (bank ?? paymentAccounts.value[0])?.id ?? null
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

function billQuery(): Record<string, string> {
  return {
    ...(search.value.trim() ? { q: search.value.trim() } : {}),
    ...(statusFilter.value ? { status: statusFilter.value } : {}),
    ...(listPage.value > 1 ? { page: String(listPage.value) } : {}),
  }
}

function applyBillFilters(): void {
  listPage.value = 1
  void router.replace({ query: billQuery() })
  void refreshList()
}

function changeBillPage(page: number): void {
  listPage.value = Math.max(1, page)
  void router.replace({ query: billQuery() })
  void refreshList()
}

function balanceOf(bill: BillSummary | null): number {
  if (!bill) return 0
  return bill.total_cents - bill.amount_paid_cents - (bill.reconciled_cents ?? 0)
}

function billTitle(bill: BillSummary): string {
  return bill.bill_no || bill.vendor_reference || `#${bill.id}`
}

async function loadVendors(): Promise<ContactRecord[]> {
  const items: ContactRecord[] = []
  const seen = new Set<number>()
  let after: number | undefined
  for (let page = 0; page < 100; page += 1) {
    const result = await directory.listContacts(slug.value, {
      role: 'vendor',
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
  const page = await api.listBills(slug.value, {
    q: search.value.trim() || undefined,
    status: statusFilter.value || undefined,
    page: listPage.value,
    per_page: 25,
  })
  bills.value = page.items
  listMeta.value = page.meta ?? null
  homeCurrency.value = page.home_currency_code ?? ''
}

async function loadInitial(): Promise<void> {
  loading.value = true
  loadError.value = ''
  billRecord.value = null
  try {
    const [contactList, accountList, options] = await Promise.all([
      loadVendors(),
      ledger.listAllAccounts(slug.value),
      api.getBillOptions(slug.value),
    ])
    vendors.value = contactList
    accounts.value = accountList
    billOptions.value = options
    homeCurrency.value = options.company_currency_code
    if (detail.value || formMode.value) {
      const id = Number(route.params.id)
      const record =
        Number.isSafeInteger(id) && id > 0 ? await api.getBill(slug.value, id) : null
      if (!record && !formMode.value) {
        loadError.value = 'Bill not found.'
      }
      if (record) {
        billRecord.value = record
        if (formMode.value && mode.value === 'purchases-bills-edit') {
          populateForm(record)
        }
      }
      if (!record && mode.value === 'purchases-bills-create') {
        openCreate()
      }
    } else {
      const page = await api.listBills(slug.value, {
        q: search.value.trim() || undefined,
        status: statusFilter.value || undefined,
        page: listPage.value,
        per_page: 25,
      })
      bills.value = page.items
      listMeta.value = page.meta ?? null
      if (page.home_currency_code) homeCurrency.value = page.home_currency_code
    }
    void loadDimensionOptions()
  } catch (err) {
    loadError.value = describe(err)
  } finally {
    loading.value = false
  }
}

async function loadDimensionOptions(): Promise<void> {
  try {
    const classes = await referenceLists.get<ClassificationRow>(slug.value, 'classifications')
    classOptions.value = classes.items.filter((row) => row.is_active)
  } catch {
    classOptions.value = []
  }
  try {
    const locations = await referenceLists.get<LocationRow>(slug.value, 'locations')
    locationOptions.value = locations.items.filter((row) => row.is_active)
  } catch {
    locationOptions.value = []
  }
  try {
    const funds = await referenceLists.get<FundRow>(slug.value, 'funds')
    fundOptions.value = funds.items.filter((row) => row.is_active)
  } catch {
    fundOptions.value = []
  }
  try {
    const codes = await referenceLists.get<PurchaseTaxCode>(slug.value, 'tax-codes')
    taxCodeOptions.value = codes.items.filter(
      (row) =>
        row.is_active !== false &&
        (row.applies_to === undefined || row.applies_to === 'both' || row.applies_to === 'purchase_only'),
    )
  } catch {
    taxCodeOptions.value = []
  }
  try {
    const items = await referenceLists.get<BillItemRow>(slug.value, 'items')
    itemOptions.value = items.items.filter((row) => row.is_active !== false)
  } catch {
    itemOptions.value = []
  }
  try {
    const terms = await referenceLists.get<PaymentTermRow>(slug.value, 'payment-terms')
    termOptions.value = terms.items.filter((row) => row.is_active)
  } catch {
    termOptions.value = []
  }
}

function taxCodeLabel(code: PurchaseTaxCode): string {
  const name = code.code || code.name || `#${code.id}`
  return `${name} · ${code.rate}%`
}

const formTotals = computed(() => {
  let subtotal = 0
  let tax = 0
  let valid = true
  for (const line of formLines.value) {
    const amount = purchaseLineAmounts(line, taxCodeOptions.value)
    if (!amount.valid) {
      valid = false
      continue
    }
    subtotal += amount.subtotal
    tax += amount.primaryTax + amount.secondaryTax
  }
  return { subtotal, tax, total: subtotal + tax, valid }
})

function populateForm(bill: BillResult): void {
  editingBill.value = bill
  formVendor.value = bill.contact_id
  formNewVendor.value = ''

  formNumber.value = bill.bill_no ?? ''
  formReference.value = bill.vendor_reference ?? ''
  formDate.value = bill.bill_date
  formDueDate.value = bill.due_date
  formMemo.value = bill.memo ?? ''
  formTerms.value = bill.terms_id ?? null
  formLines.value = bill.lines.map((line) => {
    nextLineKey += 1
    return purchaseLineFromResult(line, nextLineKey)
  })
  if (!formLines.value.length) {
    formLines.value = [blankLine()]
  }
  formError.value = ''
  duplicateAck.value = false
  duplicateWarning.value = false
  pendingDuplicateAction.value = null
  errorText.value = ''
  statusText.value = ''
  formOpen.value = true
}

function openCreate(): void {
  editingBill.value = null
  formVendor.value = null
  formNewVendor.value = ''
  formNumber.value = ''
  formReference.value = ''
  formDate.value = todayDateString()
  formDueDate.value = addDays(todayDateString(), 30)
  formMemo.value = ''
  formTerms.value = null
  formLines.value = [blankLine()]
  formError.value = ''
  pendingAttachments.value = []
  duplicateAck.value = false
  duplicateWarning.value = false
  pendingDuplicateAction.value = null
  errorText.value = ''
  statusText.value = ''
  formOpen.value = true
}

function addDays(date: string, days: number): string {
  const parsed = new Date(`${date}T00:00:00Z`)
  parsed.setUTCDate(parsed.getUTCDate() + days)
  return parsed.toISOString().slice(0, 10)
}

function applyVendorDefaults(): void {
  const vendor = vendors.value.find((row) => row.id === formVendor.value)
  if (!vendor) {
    return
  }
  if (vendor.default_terms_id) {
    formTerms.value = vendor.default_terms_id
    const term = termOptions.value.find((row) => row.id === vendor.default_terms_id)
    if (term) {
      formDueDate.value = addDays(formDate.value, Number(term.days ?? 0))
    }
  }
  if (vendor.default_tax_code_id) {
    for (const line of formLines.value) {
      if (!line.tax_code_id) {
        line.tax_code_id = vendor.default_tax_code_id
      }
    }
  }
}

function applyTerms(): void {
  if (!formTerms.value) {
    return
  }
  const term = termOptions.value.find((row) => row.id === formTerms.value)
  if (term) {
    formDueDate.value = addDays(formDate.value, Number(term.days ?? 0))
  }
}

function selectLineAccount(line: LineDraft): void {
  if (line.tax_code_id) return
  const account = accounts.value.find((row) => row.id === line.account_id)
  line.tax_code_id = purchaseDefaultTaxCodeId(account?.default_tax_code_id, taxCodeOptions.value)
  line.tax_overrides = prunePurchaseOverrides(line).tax_overrides
}

function applyItem(line: LineDraft): void {
  if (!line.item_id) {
    return
  }
  const item = itemOptions.value.find((row) => row.id === line.item_id)
  if (!item) {
    return
  }
  line.account_id = item.expense_account_id ?? item.income_account_id ?? line.account_id
  line.description = item.description?.trim() || item.name
  line.unit_price = centsToDecimalString(item.default_price_cents ?? 0)
  line.tax_code_id = item.default_tax_code_id ?? line.tax_code_id
  line.secondary_tax_code_id = item.default_secondary_tax_code_id ?? line.secondary_tax_code_id
  line.tax_overrides = prunePurchaseOverrides(line).tax_overrides
}

function duplicateBill(): void {
  const source = billRecord.value
  if (!source) {
    return
  }
  openCreate()
  formVendor.value = source.contact_id
  formTerms.value = source.terms_id ?? null
  formMemo.value = source.memo ?? ''
  formLines.value = source.lines.map((line) => {
    nextLineKey += 1
    return purchaseLineFromResult(line, nextLineKey)
  })
  if (!formLines.value.length) {
    formLines.value = [blankLine()]
  }
  if (formTerms.value) {
    applyTerms()
  }
}

async function uploadPendingAttachments(billId: number): Promise<void> {
  if (!pendingAttachments.value.length) {
    return
  }
  await attachmentsApi.upload(slug.value, 'bill', billId, pendingAttachments.value, () => {})
  pendingAttachments.value = []
}

function choosePendingAttachments(event: Event): void {
  const input = event.target as HTMLInputElement
  pendingAttachments.value = Array.from(input.files ?? [])
}

function closeForm(): void {
  formOpen.value = false
  formError.value = ''
  editingBill.value = null
  if (formMode.value) {
    void router.push({ name: 'purchases-bills', params: { company: slug.value } })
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

function buildPayload(): BillWritePayload | null {
  formError.value = ''
  const built = buildBillPayload({
    contact_id: formVendor.value,
    new_contact_name: formNewVendor.value,
    bill_no: formNumber.value,
    vendor_reference: formReference.value,
    bill_date: formDate.value,
    due_date: formDueDate.value,
    terms_id: formTerms.value,
    memo: formMemo.value,
    lines: formLines.value,
  })
  if (!built.ok) {
    formError.value = purchaseError(built.error)
    return null
  }
  return built.payload
}

function purchaseError(error: string): string {
  switch (error) {
    case 'vendor':
      return t('billsRequiredVendor')
    case 'date':
      return t('billsRequiredDate')
    case 'account':
      return t('billsRequiredAccount')
    case 'unit_price':
      return t('billsInvalidAmount')
    case 'quantity':
      return t('billsInvalidQuantity')
    case 'discount':
      return t('billsInvalidDiscount')
    case 'tax':
      return t('billsDuplicateTax')
    case 'override':
      return t('billsInvalidTaxOverride')
    default:
      return t('billsRequiredLines')
  }
}

async function duplicateBillNoExists(): Promise<boolean> {
  if (duplicateAck.value || billOptions.value?.warn_duplicate_bill_no === false) {
    return false
  }
  const reference = formReference.value.trim()
  if (!reference || !formVendor.value) {
    return false
  }
  try {
    return await api.billReferenceExists(slug.value, formVendor.value, reference, editingBill.value?.id)
  } catch {
    // The warning is advice; a failed check does not stop the save.
    return false
  }
}

async function requestDuplicateConfirmation(action: 'draft' | 'post'): Promise<boolean> {
  if (!(await duplicateBillNoExists())) {
    return false
  }
  pendingDuplicateAction.value = action
  duplicateWarning.value = true
  return true
}

function confirmDuplicateBillNo(): void {
  const action = pendingDuplicateAction.value
  duplicateWarning.value = false
  pendingDuplicateAction.value = null
  duplicateAck.value = true
  if (action === 'post') {
    void postBillForm()
  } else {
    void saveDraft()
  }
}

async function saveDraft(): Promise<void> {
  const payload = buildPayload()
  if (!payload) {
    return
  }
  if (await requestDuplicateConfirmation('draft')) {
    return
  }
  await perform(async () => {
    if (editingBill.value) {
      const current = editingBill.value
      await withLease(slug.value, 'bills', current.record_id, async () => {
        const result = await api.updateBill(
          slug.value,
          current.id,
          payload,
          lock.credentials.value,
        )
        statusText.value = t('billsUpdated', { no: billTitle(result) })
        closeForm()
        await refreshList()
      })
      return
    }
    const result = await api.createBill(slug.value, payload)
    await uploadPendingAttachments(result.id)
    statusText.value = t('billsCreated', { no: billTitle(result) })
    closeForm()
    await refreshList()
  })
}

async function postBillForm(): Promise<void> {
  const payload = buildPayload()
  if (!payload) {
    return
  }
  if (await requestDuplicateConfirmation('post')) {
    return
  }
  await perform(async () => {
    let saved: BillResult
    if (editingBill.value) {
      const current = editingBill.value
      let updated: BillResult | null = null
      await withLease(slug.value, 'bills', current.record_id, async () => {
        updated = await api.updateBill(
          slug.value,
          current.id,
          payload,
          lock.credentials.value,
        )
      })
      saved = updated as unknown as BillResult
    } else {
      saved = await api.createBill(slug.value, payload)
      await uploadPendingAttachments(saved.id)
    }
    const posted = await api.runBillAction(slug.value, saved.id, 'post', lock.credentials.value)
    statusText.value = t('billsPosted', { no: billTitle(posted) })
    closeForm()
    await refreshList()
  })
}

async function postBill(bill: BillSummary | null): Promise<void> {
  if (!bill) return
  await withLease(slug.value, 'bills', bill.record_id, async () => {
    await perform(async () => {
      const result = await api.runBillAction(slug.value, bill.id, 'post', lock.credentials.value)
      statusText.value = t('billsPosted', { no: billTitle(result) })
      pendingVoid.value = null
      if (detail.value) {
        billRecord.value = result
      } else {
        await refreshList()
      }
    })
  })
}

function requestVoid(bill: BillSummary | null): void {
  if (!bill) return
  errorText.value = ''
  pendingVoid.value = bill
}

async function confirmVoid(): Promise<void> {
  const bill = pendingVoid.value
  if (!bill) {
    return
  }
  await withLease(slug.value, 'bills', bill.record_id, async () => {
    await perform(async () => {
      const result = await api.runBillAction(slug.value, bill.id, 'void', lock.credentials.value)
      statusText.value = t('billsVoided', { no: billTitle(result) })
      pendingVoid.value = null
      if (detail.value) {
        await router.push({ name: 'purchases-bills', params: { company: slug.value } })
      } else {
        await refreshList()
      }
    })
  })
}

function openPayment(bill: BillSummary | null): void {
  if (!bill) return
  pendingVoid.value = null
  errorText.value = ''
  statusText.value = ''
  paymentError.value = ''
  paymentFor.value = bill
  paymentVendor.value = bill.contact_id ?? null
  paymentDate.value = todayDateString()
  paymentAmount.value = centsToDecimalString(balanceOf(bill))
  paymentAccount.value = preferredAccountId()
  paymentMethod.value = null
  paymentReference.value = ''
  paymentMemo.value = ''
}

function applyPaymentVendorDefaults(): void {
  const vendor = vendors.value.find((row) => row.id === paymentVendor.value)
  if (paymentMemo.value === '' && vendor?.account_no) {
    paymentMemo.value = vendor.account_no
  }
}

function closePayment(): void {
  paymentFor.value = null
  paymentError.value = ''
}

async function submitPayment(): Promise<void> {
  const bill = paymentFor.value
  if (!bill) {
    return
  }
  paymentError.value = ''
  if (!paymentVendor.value) {
    paymentError.value = t('paymentRequiredVendor')
    return
  }
  if (!paymentAccount.value) {
    paymentError.value = t('paymentRequiredAccount')
    return
  }
  const amount = parseDecimalToCents(paymentAmount.value)
  const balance = balanceOf(bill)
  if (amount === null || amount <= 0 || amount > balance) {
    paymentError.value = t('paymentInvalidAmount')
    return
  }
  await perform(async () => {
    const currency = bill.currency_code || homeCurrency.value
    const created = await api.createBillPayment(slug.value, {
      contact_id: paymentVendor.value as number,
      payment_date: paymentDate.value.trim(),
      paid_from_account_id: paymentAccount.value as number,
      ...(paymentMethod.value ? { payment_method_id: paymentMethod.value } : {}),
      ...(paymentReference.value.trim() ? { reference: paymentReference.value.trim() } : {}),
      amount_cents: amount,
      ...(currency ? { currency_code: currency } : {}),
      ...(paymentMemo.value.trim() ? { memo: paymentMemo.value.trim() } : {}),
      applications: [{ bill_id: bill.id, amount_cents: amount }],
    })
    await api.runBillPaymentAction(slug.value, created.id, 'post')
    lastPayment.value = { company: slug.value, id: created.id }
    statusText.value = t('paymentRecorded', { no: billTitle(bill) })
    closePayment()
    await refreshList()
  })
}

async function reconcile(id: number): Promise<void> {
  await perform(async () => {
    const result = await api.reconcileSettled(slug.value, 'bills', id)
    statusText.value = result.cents > 0
      ? `Closed ${formatCents(result.cents)} in settled balance.`
      : 'No ledger-settled balance to close.'
    await refreshList()
  })
}

watch(
  () => route.fullPath,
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
        <h1 class="mt-1 text-2xl font-semibold">{{ t('billsTitle') }}</h1>
        <p class="mt-2 max-w-2xl text-sm text-muted-foreground">{{ t('billsIntro') }}</p>
      </div>
      <button
        type="button"
        data-testid="new-bill"
        class="inline-flex h-10 items-center justify-center rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground disabled:opacity-60"
        :disabled="busy"
        @click="openCreate"
      >
        {{ t('billsNew') }}
      </button>
    </div>

    <div class="mt-4 space-y-3">
      <Notice v-if="loadError" kind="error" :message="loadError" />
      <Notice v-if="errorText" kind="error" :message="errorText" />
      <Notice v-if="statusText" kind="status" :message="statusText" />
      <DocumentPrintButton v-if="lastPayment?.company === slug" :company="slug" :path="`bill-payments/${lastPayment.id}/print`" label="Print payment" />
    </div>

    <form
      v-if="formOpen"
      class="mt-6 rounded-lg border border-border bg-card p-5"
      data-testid="bill-form"
      @submit.prevent="postBillForm"
    >
      <h2 class="text-lg font-semibold">{{ t('billsFormHeading') }}</h2>
      <div
        v-if="duplicateWarning"
        class="mt-3 rounded-md border border-destructive bg-danger-bg p-4"
        data-testid="bill-duplicate-warning"
      >
        <p class="text-sm font-medium">
          {{ t('billsDuplicateWarning', { reference: formReference.trim() }) }}
        </p>
        <div class="mt-3 flex gap-2">
          <button
            type="button"
            data-testid="bill-duplicate-save"
            class="rounded-md bg-primary px-3 py-2 text-sm font-medium text-primary-foreground"
            @click="confirmDuplicateBillNo"
          >
            {{ t('billsDuplicateSaveAnyway') }}
          </button>
          <button
            type="button"
            class="rounded-md border border-border px-3 py-2 text-sm"
            @click="duplicateWarning = false"
          >
            {{ t('billsCancel') }}
          </button>
        </div>
      </div>
      <Notice v-if="formError" kind="error" :message="formError" class="mt-3" />
      <div class="mt-4 grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        <div class="sm:col-span-2">
          <label class="text-sm font-medium" for="bill-vendor">{{ t('billsVendor') }}</label>
          <select
            id="bill-vendor"
            v-model.number="formVendor"
            data-testid="bill-vendor"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            @change="applyVendorDefaults"
          >
            <option :value="null">{{ t('billsVendorPlaceholder') }}</option>
            <option v-for="vendor in vendors" :key="vendor.id" :value="vendor.id">
              {{ vendor.display_name }}
            </option>
          </select>
        </div>
        <NewContactField
          v-model="formNewVendor" :selected="formVendor"
          :label="t('newVendorName')"
          testid="bill-new-vendor"
          :placeholder="t('newVendorPlaceholder')"
        />
        <div>
          <label class="text-sm font-medium" for="bill-number">{{ t('billsNumber') }}</label>
          <input
            id="bill-number"
            v-model="formNumber"
            data-testid="bill-number"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            type="text"
            autocomplete="off"
            :placeholder="t('billsNumberHint')"
          />
        </div>
        <div>
          <label class="text-sm font-medium" for="bill-reference">{{ t('billsVendorReference') }}</label>
          <input
            id="bill-reference"
            v-model="formReference"
            data-testid="bill-reference"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            type="text"
            autocomplete="off"
          />
        </div>
        <div>
          <label class="text-sm font-medium" for="bill-date">{{ t('billsDate') }}</label>
          <input
            id="bill-date"
            v-model="formDate"
            data-testid="bill-date"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            type="date"
          />
        </div>
        <div>
          <label class="text-sm font-medium" for="bill-due">{{ t('billsDueDate') }}</label>
          <input
            id="bill-due"
            v-model="formDueDate"
            data-testid="bill-due"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            type="date"
          />
        </div>
        <div>
          <label class="text-sm font-medium" for="bill-terms">{{ t('billsTerms') }}</label>
          <select
            id="bill-terms"
            v-model.number="formTerms"
            data-testid="bill-terms"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            @change="applyTerms"
          >
            <option :value="null">{{ t('billsTermsNone') }}</option>
            <option v-for="term in termOptions" :key="term.id" :value="term.id">{{ term.name }}</option>
          </select>
        </div>
        <div class="sm:col-span-2">
          <label class="text-sm font-medium" for="bill-memo">{{ t('billsMemo') }}</label>
          <input
            id="bill-memo"
            v-model="formMemo"
            data-testid="bill-memo"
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
          class="grid gap-2 rounded-md border border-border p-2"
          data-testid="bill-line"
        >
          <div class="grid gap-2 sm:grid-cols-4">
            <select
              v-if="companyFeatures.enabled('features_classes')"
              v-model.number="line.class_id"
              data-testid="bill-line-class"
              class="w-full rounded-md border border-border bg-card px-2 py-2 text-sm"
              :aria-label="t('documentLineClass')"
            >
              <option :value="null">{{ t('documentLineClass') }}: {{ t('documentLineNone') }}</option>
              <option v-for="option in classOptions" :key="option.id" :value="option.id">
                {{ option.name }}
              </option>
            </select>
            <select
              v-if="companyFeatures.enabled('features_locations')"
              v-model.number="line.location_id"
              data-testid="bill-line-location"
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
              data-testid="bill-line-fund"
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
              data-testid="bill-line-discount-pct"
              class="w-full rounded-md border border-border bg-card px-2 py-2 text-right font-mono text-sm"
              type="text"
              inputmode="decimal"
              :aria-label="t('documentLineDiscountPct')"
              :placeholder="t('documentLineDiscountPct')"
            />
          </div>
          <div class="grid gap-2 lg:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_minmax(0,1.4fr)_5rem_8rem_auto]">
            <select
              v-model.number="line.item_id"
              data-testid="bill-line-item"
              class="w-full rounded-md border border-border bg-card px-2 py-2 text-sm"
              :aria-label="t('documentLineItem')"
              @change="applyItem(line)"
            >
              <option :value="null">{{ t('documentLineItemPlaceholder') }}</option>
              <option v-for="item in itemOptions" :key="item.id" :value="item.id">
                {{ item.sku ? `${item.sku} · ` : '' }}{{ item.name }}
              </option>
            </select>
            <select
              v-model.number="line.account_id"
              data-testid="bill-line-account"
              @change="selectLineAccount(line)"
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
              data-testid="bill-line-description"
              class="w-full rounded-md border border-border bg-card px-2 py-2 text-sm"
              type="text"
              :aria-label="t('documentLineDescription')"
              :placeholder="t('documentLineDescription')"
            />
            <input
              v-model="line.quantity"
              data-testid="bill-line-quantity"
              class="w-full rounded-md border border-border bg-card px-2 py-2 text-right font-mono text-sm"
              type="text"
              inputmode="decimal"
              :aria-label="t('documentLineQuantity')"
              :placeholder="t('documentLineQuantity')"
            />
            <input
              v-model="line.unit_price"
              data-testid="bill-line-unit-price"
              class="w-full rounded-md border border-border bg-card px-2 py-2 text-right font-mono text-sm"
              type="text"
              inputmode="decimal"
              :aria-label="t('documentLineUnitPrice')"
              :placeholder="t('documentLineUnitPrice')"
            />
            <button
              type="button"
              data-testid="remove-bill-line"
              class="inline-flex h-9 items-center justify-center rounded-md border border-border px-2 text-xs font-medium disabled:opacity-40"
              :disabled="formLines.length <= 1"
              @click="removeLine(index)"
            >
              {{ t('documentRemoveLine') }}
            </button>
          </div>
          <div class="grid gap-2 sm:grid-cols-2 lg:grid-cols-4">
            <label class="text-sm">
              <span class="mb-1 block text-xs font-medium text-muted-foreground">{{ t('documentLineTax') }}</span>
              <select
                v-model.number="line.tax_code_id"
                data-testid="bill-line-tax-code"
                class="w-full rounded-md border border-border bg-card px-2 py-2 text-sm"
                @change="line.tax_overrides = prunePurchaseOverrides(line).tax_overrides"
              >
                <option :value="null">{{ t('documentLineTaxPlaceholder') }}</option>
                <option v-for="code in taxCodeOptions" :key="code.id" :value="code.id">{{ taxCodeLabel(code) }}</option>
              </select>
            </label>
            <label v-if="line.tax_code_id" class="text-sm">
              <span class="mb-1 block text-xs font-medium text-muted-foreground">{{ t('billsTaxOverride') }}</span>
              <input
                v-model="line.tax_overrides[String(line.tax_code_id)]"
                data-testid="bill-line-tax-override"
                class="w-full rounded-md border border-border bg-card px-2 py-2 text-right font-mono text-sm"
                type="text"
                inputmode="decimal"
                :placeholder="t('billsTaxOverridePlaceholder')"
              />
            </label>
            <label class="text-sm">
              <span class="mb-1 block text-xs font-medium text-muted-foreground">{{ t('documentLineSecondTax') }}</span>
              <select
                v-model.number="line.secondary_tax_code_id"
                data-testid="bill-line-secondary-tax-code"
                class="w-full rounded-md border border-border bg-card px-2 py-2 text-sm"
                @change="line.tax_overrides = prunePurchaseOverrides(line).tax_overrides"
              >
                <option :value="null">{{ t('documentLineTaxPlaceholder') }}</option>
                <option v-for="code in taxCodeOptions" :key="code.id" :value="code.id">{{ taxCodeLabel(code) }}</option>
              </select>
            </label>
            <label v-if="line.secondary_tax_code_id" class="text-sm">
              <span class="mb-1 block text-xs font-medium text-muted-foreground">{{ t('billsTaxOverride') }}</span>
              <input
                v-model="line.tax_overrides[String(line.secondary_tax_code_id)]"
                data-testid="bill-line-secondary-tax-override"
                class="w-full rounded-md border border-border bg-card px-2 py-2 text-right font-mono text-sm"
                type="text"
                inputmode="decimal"
                :placeholder="t('billsTaxOverridePlaceholder')"
              />
            </label>
          </div>
        </div>
      </div>

      <button
        type="button"
        data-testid="add-bill-line"
        class="mt-3 inline-flex h-9 items-center justify-center rounded-md border border-border px-3 text-sm font-medium hover:bg-muted"
        @click="addLine"
      >
        {{ t('documentAddLine') }}
      </button>

      <div
        class="mt-4 flex flex-wrap items-center justify-between gap-3 rounded-md border border-border bg-muted px-3 py-2 text-sm"
        data-testid="bill-totals"
      >
        <span>
          {{ t('documentSubtotal') }}:
          <span class="font-mono tabular-nums" data-testid="bill-subtotal">{{ formatCents(formTotals.subtotal) }}</span>
        </span>
        <span>
          {{ t('documentTax') }}:
          <span class="font-mono tabular-nums" data-testid="bill-tax">{{ formatCents(formTotals.tax) }}</span>
        </span>
        <span>
          {{ t('documentTotal') }}:
          <span class="font-mono tabular-nums font-semibold" data-testid="bill-total">{{ formatCents(formTotals.total) }}</span>
        </span>
      </div>

      <AttachmentsPanel
        v-if="editingBill"
        :slug="slug"
        document-type="bill"
        :document-id="editingBill.id"
        class="mt-5"
      />
      <div v-else class="mt-5 rounded-lg border border-border p-4">
        <label class="text-sm font-medium" for="bill-new-attachments">{{ t('billsAttachments') }}</label>
        <input
          id="bill-new-attachments"
          type="file"
          multiple
          accept=".pdf,image/*,.doc,.docx,.xls,.xlsx"
          data-testid="bill-new-attachments"
          class="mt-2 block w-full text-sm"
          @change="choosePendingAttachments"
        />
        <p v-if="pendingAttachments.length" class="mt-2 text-sm text-muted-foreground">
          {{ t('billsAttachmentsQueued', { count: pendingAttachments.length }) }}
        </p>
      </div>

      <div class="mt-5 flex flex-wrap gap-2">
        <button
          v-if="editingBill?.journal_entry_id"
          type="submit"
          data-testid="save-bill"
          class="inline-flex h-10 items-center justify-center rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground disabled:opacity-60"
          :disabled="busy"
        >
          {{ t('billsSaveChanges') }}
        </button>
        <template v-else>
          <button
            type="button"
            data-testid="save-bill-draft"
            class="inline-flex h-10 items-center justify-center rounded-md border border-border bg-card px-4 text-sm font-medium disabled:opacity-60"
            :disabled="busy"
            @click="saveDraft"
          >
            {{ t('billsSaveDraft') }}
          </button>
          <button
            type="submit"
            data-testid="post-bill-form"
            class="inline-flex h-10 items-center justify-center rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground disabled:opacity-60"
            :disabled="busy"
          >
            {{ t('billsPost') }}
          </button>
        </template>
        <button
          type="button"
          data-testid="cancel-bill"
          class="inline-flex h-10 items-center justify-center rounded-md border border-border bg-card px-4 text-sm font-medium"
          @click="closeForm"
        >
          {{ t('billsCancel') }}
        </button>
      </div>
    </form>

    <div v-if="pendingVoid" class="mt-6 rounded-md border border-destructive bg-danger-bg p-4" data-testid="bill-void-confirm">
      <p class="text-sm font-medium">
        {{ t('billsConfirmVoid', { no: billTitle(pendingVoid) }) }}
      </p>
      <div class="mt-3 flex flex-wrap gap-2">
        <button
          type="button"
          data-testid="bill-void-yes"
          class="inline-flex h-10 items-center justify-center rounded-md bg-destructive px-4 text-sm font-medium text-primary-foreground disabled:opacity-60"
          :disabled="busy"
          @click="confirmVoid"
        >
          {{ t('billsVoid') }}
        </button>
        <button
          type="button"
          data-testid="bill-void-no"
          class="inline-flex h-10 items-center justify-center rounded-md border border-border bg-card px-4 text-sm font-medium"
          @click="pendingVoid = null"
        >
          {{ t('billsCancel') }}
        </button>
      </div>
    </div>

    <form
      v-if="paymentFor"
      class="mt-6 rounded-lg border border-border bg-card p-5"
      data-testid="payment-form"
      @submit.prevent="submitPayment"
    >
      <h2 class="text-lg font-semibold">
        {{ t('paymentHeading', { no: billTitle(paymentFor) }) }}
      </h2>
      <p class="mt-1 text-sm text-muted-foreground">
        {{ t('documentTotal') }}: <span class="font-mono tabular-nums">{{ formatCents(paymentFor.total_cents) }}</span>
        · {{ t('billsColBalance') }}:
        <span class="font-mono tabular-nums">{{ formatCents(balanceOf(paymentFor)) }} {{ paymentFor.currency_code || homeCurrency }}</span>
      </p>
      <Notice v-if="paymentError" kind="error" :message="paymentError" class="mt-3" />
      <div class="mt-4 grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
        <div>
          <label class="text-sm font-medium" for="payment-vendor">{{ t('paymentVendor') }}</label>
          <select
            id="payment-vendor"
            v-model.number="paymentVendor"
            data-testid="payment-vendor"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            @change="applyPaymentVendorDefaults"
          >
            <option :value="null">{{ t('billsVendorPlaceholder') }}</option>
            <option v-for="vendor in vendors" :key="vendor.id" :value="vendor.id">
              {{ vendor.display_name }}
            </option>
          </select>
        </div>
        <div>
          <label class="text-sm font-medium" for="payment-date">{{ t('paymentDate') }}</label>
          <input
            id="payment-date"
            v-model="paymentDate"
            data-testid="payment-date"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            type="date"
          />
        </div>
        <div>
          <label class="text-sm font-medium" for="payment-amount">{{ t('paymentAmount') }}</label>
          <input
            id="payment-amount"
            v-model="paymentAmount"
            data-testid="payment-amount"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2 text-right font-mono"
            type="text"
            inputmode="decimal"
          />
        </div>
        <div>
          <label class="text-sm font-medium" for="payment-account">{{ t('paymentAccount') }}</label>
          <select
            id="payment-account"
            v-model.number="paymentAccount"
            data-testid="payment-account"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
          >
            <option :value="null">{{ t('paymentAccountPlaceholder') }}</option>
            <option v-for="account in paymentAccounts" :key="account.id" :value="account.id">
              {{ accountOptionLabel(account) }}
            </option>
          </select>
        </div>
        <div>
          <label class="text-sm font-medium" for="payment-method">{{ t('paymentMethod') }}</label>
          <select
            id="payment-method"
            v-model.number="paymentMethod"
            data-testid="payment-method"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
          >
            <option :value="null">{{ t('paymentMethodPlaceholder') }}</option>
            <option v-for="method in billOptions?.payment_methods ?? []" :key="method.id" :value="method.id">
              {{ method.name }}
            </option>
          </select>
        </div>
        <div>
          <label class="text-sm font-medium" for="payment-reference">{{ t('paymentReference') }}</label>
          <input
            id="payment-reference"
            v-model="paymentReference"
            data-testid="payment-reference"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            type="text"
            autocomplete="off"
          />
        </div>
        <div>
          <label class="text-sm font-medium" for="payment-memo">{{ t('paymentMemo') }}</label>
          <input
            id="payment-memo"
            v-model="paymentMemo"
            data-testid="payment-memo"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            type="text"
            autocomplete="off"
          />
        </div>
      </div>
      <div class="mt-5 flex flex-wrap gap-2">
        <button
          type="submit"
          data-testid="save-payment"
          class="inline-flex h-10 items-center justify-center rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground disabled:opacity-60"
          :disabled="busy"
        >
          {{ t('paymentSave') }}
        </button>
        <button
          type="button"
          data-testid="cancel-payment"
          class="inline-flex h-10 items-center justify-center rounded-md border border-border bg-card px-4 text-sm font-medium"
          @click="closePayment"
        >
          {{ t('paymentCancel') }}
        </button>
      </div>
    </form>

    <p v-if="loading" class="mt-6 text-sm text-muted-foreground">{{ t('billsLoading') }}</p>

    <section v-else-if="detail && billRecord && !formMode" class="mt-6 space-y-4">
      <dl class="grid grid-cols-2 gap-3 rounded-lg border border-border p-4 text-sm sm:grid-cols-4">
        <div><dt class="text-muted-foreground">Vendor</dt><dd>{{ vendors.find((v) => v.id === billRecord?.contact_id)?.display_name || billRecord.contact_id }}</dd></div>
        <div><dt class="text-muted-foreground">Date</dt><dd>{{ billRecord.bill_date }}</dd></div>
        <div><dt class="text-muted-foreground">Due</dt><dd>{{ billRecord.due_date }}</dd></div>
        <div><dt class="text-muted-foreground">Status</dt><dd class="capitalize">{{ billRecord.status }}</dd></div>
      </dl>
      <p v-if="billRecord.memo" class="whitespace-pre-wrap text-sm text-muted-foreground">{{ billRecord.memo }}</p>
      <div class="overflow-x-auto rounded-lg border border-border">
        <table class="w-full text-left text-sm">
          <thead class="bg-muted"><tr>
            <th class="p-3">Description</th><th class="p-3">Account</th>
            <th class="p-3 text-right">Qty</th><th class="p-3 text-right">Unit</th>
            <th class="p-3 text-right">Tax</th><th class="p-3 text-right">Total</th>
          </tr></thead>
          <tbody>
            <tr v-for="line in billRecord.lines" :key="line.id" class="border-t border-border">
              <td class="p-3">{{ line.description }} <RouterLink v-if="accounts.some((account) => account.id === line.account_id && account.subtype === 'fixed_asset')" :to="{ name: 'accounting-assets-create', params: { company: slug }, query: { source_type: 'bill_line', source_id: line.id } }" class="ml-2 text-primary underline">Create asset record</RouterLink></td>
              <td class="p-3">{{ accounts.find((a) => a.id === line.account_id)?.name || line.account_id }}</td>
              <td class="p-3 text-right">{{ line.quantity }}</td>
              <td class="p-3 text-right tabular-nums">{{ formatCents(line.unit_price_cents) }}</td>
              <td class="p-3 text-right tabular-nums">{{ formatCents(line.line_tax_cents) }}</td>
              <td class="p-3 text-right tabular-nums">{{ formatCents(line.line_total_cents) }} {{ billRecord.currency_code }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <dl class="ml-auto grid max-w-xs grid-cols-2 gap-2 text-sm tabular-nums">
        <dt>Subtotal</dt><dd class="text-right">{{ formatCents(billRecord.subtotal_cents) }}</dd>
        <dt>Tax</dt><dd class="text-right">{{ formatCents(billRecord.tax_cents) }}</dd>
        <dt class="font-semibold">Total</dt><dd class="text-right font-semibold">{{ formatCents(billRecord.total_cents) }} {{ billRecord.currency_code }}</dd>
        <dt>Paid</dt><dd class="text-right">{{ formatCents(billRecord.amount_paid_cents) }}</dd>
        <dt class="font-semibold">Balance</dt><dd class="text-right font-semibold">{{ formatCents(balanceOf(billRecord)) }}</dd>
      </dl>
      <div class="flex flex-wrap gap-2">
        <button v-if="billRecord.status === 'draft'" type="button" :class="buttonClass" :disabled="busy" @click="postBill(billRecord)">{{ t('billsPost') }}</button>
        <button
          v-if="billRecord.status !== 'voided'"
          type="button"
          :class="buttonClass"
          :disabled="busy"
          data-testid="edit-bill"
          @click="router.push({ name: 'purchases-bills-edit', params: { company: slug, id: billRecord.id } })"
        >
          {{ t('billsEdit') }}
        </button>
        <button
          v-if="billRecord.status !== 'voided'"
          type="button"
          :class="buttonClass"
          :disabled="busy"
          data-testid="duplicate-bill"
          @click="duplicateBill"
        >
          {{ t('billsDuplicate') }}
        </button>
        <button v-if="billRecord.status === 'posted' || billRecord.status === 'partial'" type="button" :class="buttonClass" :disabled="busy" @click="openPayment(billRecord)">{{ t('billsPay') }}</button>
        <button v-if="billRecord.status === 'posted' || billRecord.status === 'partial'" type="button" :class="buttonClass" :disabled="busy" @click="requestVoid(billRecord)">{{ t('billsVoid') }}</button>
      </div>
      <AttachmentsPanel :slug="slug" document-type="bill" :document-id="billRecord.id" />
    </section>

    <template v-else-if="!formMode">
      <form class="mt-6 flex flex-col gap-2 sm:flex-row" @submit.prevent="applyBillFilters">
        <input v-model="search" type="search" data-testid="bill-search" :placeholder="t('billsSearchPlaceholder')" class="w-full max-w-md rounded-md border border-border bg-card px-3 py-2 text-sm" />
        <select v-model="statusFilter" data-testid="bill-status-filter" class="rounded-md border border-border bg-card px-3 py-2 text-sm" @change="applyBillFilters">
          <option value="">{{ t('billsAllStatuses') }}</option>
          <option value="draft">{{ t('documentStatusDraft') }}</option>
          <option value="posted">{{ t('documentStatusPosted') }}</option>
          <option value="partial">{{ t('documentStatusPartial') }}</option>
          <option value="paid">{{ t('documentStatusPaid') }}</option>
          <option value="void">{{ t('documentStatusVoid') }}</option>
        </select>
        <button type="submit" class="rounded-md border border-border px-4 py-2 text-sm">{{ t('submit') }}</button>
      </form>

      <p
        v-if="!bills.length"
        class="mt-6 rounded-lg border border-border bg-card px-4 py-6 text-sm text-muted-foreground"
      >
        {{ t('billsEmpty') }}
      </p>

      <div v-else class="mt-6 overflow-x-auto rounded-lg border border-border bg-card">
        <table class="w-full text-left text-sm" data-testid="bill-table">
          <thead class="bg-muted">
            <tr>
              <th class="px-3 py-2 font-medium">{{ t('billsColDate') }}</th>
              <th class="px-3 py-2 font-medium">{{ t('billsColNumber') }}</th>
              <th class="px-3 py-2 font-medium">{{ t('billsVendor') }}</th>
              <th class="px-3 py-2 font-medium">{{ t('billsColVendorRef') }}</th>
              <th class="px-3 py-2 font-medium">{{ t('billsColDueDate') }}</th>
              <th class="px-3 py-2 text-right font-medium">{{ t('billsColTotal') }}</th>
              <th class="px-3 py-2 text-right font-medium">{{ t('billsColPaid') }}</th>
              <th class="px-3 py-2 text-right font-medium">{{ t('billsColBalance') }}</th>
              <th class="px-3 py-2 font-medium">{{ t('billsColStatus') }}</th>
              <th class="px-3 py-2 font-medium">{{ t('billsColActions') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="bill in bills"
              :key="bill.id"
              class="border-t border-border align-top"
              :data-testid="`bill-row-${bill.id}`"
            >
              <td class="px-3 py-2">{{ bill.bill_date }}</td>
              <td class="px-3 py-2 font-medium">
                <RouterLink class="text-primary hover:underline" :to="{ name: 'purchases-bills-show', params: { company: slug, id: bill.id } }">
                  {{ bill.bill_no }}
                </RouterLink>
              </td>
              <td class="px-3 py-2">{{ bill.contact_name }}</td>
              <td class="px-3 py-2">{{ bill.vendor_reference }}</td>
              <td class="px-3 py-2">{{ bill.due_date }}</td>
              <td class="px-3 py-2 text-right font-mono tabular-nums">
                {{ formatCents(bill.total_cents) }} {{ bill.currency_code }}
              </td>
              <td class="px-3 py-2 text-right font-mono tabular-nums">
                {{ formatCents(bill.amount_paid_cents) }} {{ bill.currency_code }}
              </td>
              <td class="px-3 py-2 text-right font-mono tabular-nums">
                {{ formatCents(balanceOf(bill)) }} {{ bill.currency_code }}
              </td>
              <td class="px-3 py-2">
                <span
                  :data-testid="`bill-status-${bill.id}`"
                  class="rounded-full px-2 py-0.5 text-xs font-medium"
                  :class="statusClass(bill.status)"
                >
                  {{ statusLabel(bill.status) }}
                </span>
              </td>
              <td class="px-3 py-2">
                <div class="flex flex-wrap gap-2">
                  <DocumentPrintButton :company="slug" :path="`reimbursements/${bill.id}/print`" v-if="bill.bill_type === 'employee_reimbursement'" />
                  <DocumentPrintButton :company="slug" :path="`bills/${bill.id}/print`" v-else />
                  <AttachmentsPanel compact :slug="slug" document-type="bill" :document-id="bill.id" />
                  <button
                    v-if="(bill.status === 'posted' || bill.status === 'partial') && bill.bill_type !== 'employee_reimbursement'"
                    type="button"
                    class="rounded-md border border-border bg-card px-3 text-xs font-medium disabled:opacity-60"
                    :disabled="busy"
                    @click="reconcile(bill.id)"
                  >Close settled balance</button>
                  <button
                    v-if="bill.status === 'draft'"
                    type="button"
                    :data-testid="`post-bill-${bill.id}`"
                    class="inline-flex h-8 items-center justify-center rounded-md bg-primary px-3 text-xs font-medium text-primary-foreground disabled:opacity-60"
                    :disabled="busy"
                    @click="postBill(bill)"
                  >
                    {{ t('billsPost') }}
                  </button>
                  <button
                    v-if="bill.status === 'posted' || bill.status === 'partial'"
                    type="button"
                    :data-testid="`pay-bill-${bill.id}`"
                    class="inline-flex h-8 items-center justify-center rounded-md border border-border bg-card px-3 text-xs font-medium disabled:opacity-60"
                    :disabled="busy"
                    @click="openPayment(bill)"
                  >
                    {{ t('billsPay') }}
                  </button>
                  <button
                    v-if="bill.status === 'posted' || bill.status === 'partial'"
                    type="button"
                    :data-testid="`void-bill-${bill.id}`"
                    class="inline-flex h-8 items-center justify-center rounded-md border border-destructive px-3 text-xs font-medium text-destructive disabled:opacity-60"
                    :disabled="busy"
                    @click="requestVoid(bill)"
                  >
                    {{ t('billsVoid') }}
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <div v-if="listMeta && listMeta.total_pages > 1" class="mt-4 flex items-center justify-between gap-3 text-sm">
        <button type="button" :class="buttonClass" :disabled="listMeta.page <= 1 || loading" @click="changeBillPage(listMeta.page - 1)">Previous</button>
        <span class="text-muted-foreground">Page {{ listMeta.page }} of {{ listMeta.total_pages }}</span>
        <button type="button" :class="buttonClass" :disabled="listMeta.page >= listMeta.total_pages || loading" @click="changeBillPage(listMeta.page + 1)">Next</button>
      </div>
    </template>
  </AppShell>
</template>
