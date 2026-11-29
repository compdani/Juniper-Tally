<script setup lang="ts">
import DocumentPrintButton from '@/components/DocumentPrintButton.vue'
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  centsToDecimalString,
  formatCents,
  parseDecimalToCents,
  todayDateString,
} from '@/accounting/api'
import AppShell from '@/components/AppShell.vue'
import AttachmentsPanel from '@/components/AttachmentsPanel.vue'
import Notice from '@/components/Notice.vue'
import {
  documentsApi,
  DocumentsApiError,
  lineSubtotalCents,
  parseQuantityToScaledUnits,
  type DocumentsApi,
  type ReimbursementOptions,
  type ReimbursementResult,
  type ReimbursementSummary,
} from '@/documents/api'
import type { EditLocksApi } from '@/editlock/api'
import { useServerEditLock } from '@/editlock/useEditLock'

const props = defineProps<{ api?: DocumentsApi; locks?: EditLocksApi }>()
const api = props.api ?? documentsApi
const route = useRoute()
const router = useRouter()
const slug = computed(() => String(route.params.company ?? ''))
const params = computed(() => ({ company: slug.value }))
const mode = computed(() => String(route.name))
const editing = computed(() => mode.value === 'reimbursements-edit')
const form = computed(() => editing.value || mode.value === 'reimbursements-create')
const listing = computed(() => mode.value === 'reimbursements')
const lock = useServerEditLock({ locks: props.locks })

interface Line {
  key: number
  account_id: number | null
  description: string
  quantity: string
  unit_price: string
  tax_code_id: number | null
  secondary_tax_code_id: number | null
}

let nextKey = 0
function newLine(): Line {
  return {
    key: ++nextKey,
    account_id: null,
    description: '',
    quantity: '1',
    unit_price: '',
    tax_code_id: null,
    secondary_tax_code_id: null,
  }
}

const rows = ref<ReimbursementSummary[]>([])
const reimbursement = ref<ReimbursementResult | null>(null)
const options = ref<ReimbursementOptions | null>(null)
const loading = ref(true)
const busy = ref(false)
const error = ref('')
const notice = ref('')
const search = ref('')
const status = ref('')
const confirming = ref<'void' | 'delete' | null>(null)
const employee = ref<number | null>(null)
const number = ref('')
const date = ref(todayDateString())
const dueDate = ref(todayDateString())
const memo = ref('')
const lines = ref<Line[]>([newLine()])
const paying = ref(false)
const payDate = ref(todayDateString())
const payAmount = ref('')
const payAccount = ref<number | null>(null)
const payMethod = ref<number | null>(null)
const payReference = ref('')
const payMemo = ref('')
const payError = ref('')

const field = 'w-full rounded-md border border-border bg-background px-3 py-2 text-sm'
const button = 'rounded-md border border-border px-3 py-2 text-sm font-medium hover:bg-muted disabled:opacity-50'
const primary = 'rounded-md bg-primary px-3 py-2 text-sm font-medium text-primary-foreground disabled:opacity-50'

const visibleRows = computed(() => {
  const term = search.value.trim().toLowerCase()
  return rows.value.filter((row) =>
    (!status.value || row.status === status.value) &&
    [row.bill_no, row.contact_name, row.memo].some((text) => text?.toLowerCase().includes(term)),
  )
})

function describe(err: unknown): string {
  if (err instanceof DocumentsApiError) {
    if (err.payload && typeof err.payload === 'object' && 'errors' in err.payload) {
      const fields = (err.payload as { errors?: Record<string, string[]> }).errors ?? {}
      const text = Object.values(fields).flat().join(' ')
      if (text) return text
    }
    return err.message || 'The reimbursement request failed.'
  }
  return err instanceof Error ? err.message : 'The reimbursement request failed.'
}

function balanceOf(row: ReimbursementSummary): number {
  return row.balance_cents ?? row.total_cents - row.amount_paid_cents - (row.reconciled_cents ?? 0)
}

function taxRate(id: number | null): string {
  if (!id || !options.value) return '0'
  return options.value.tax_codes.find((code) => code.id === id)?.rate ?? '0'
}

function lineTotal(line: Line): number | null {
  const unit = parseDecimalToCents(line.unit_price)
  if (unit === null) return null
  const gross = lineSubtotalCents(unit, line.quantity)
  if (gross === null) return null
  const primary = line.tax_code_id ? taxPercent(gross, taxRate(line.tax_code_id)) : 0
  const secondary = line.secondary_tax_code_id ? taxPercent(gross, taxRate(line.secondary_tax_code_id)) : 0
  if (primary === null || secondary === null) return null
  return gross + primary + secondary
}

function taxPercent(base: number, rate: string): number | null {
  const trimmed = String(rate ?? '').trim()
  if (!/^\d+(?:\.\d+)?$/.test(trimmed)) return null
  const scaled = Number(trimmed)
  if (!Number.isFinite(scaled)) return null
  const numerator = BigInt(base) * BigInt(Math.round(scaled * 10000))
  const denominator = 10000n * 100n
  const negative = numerator < 0n
  const absolute = negative ? -numerator : numerator
  const quotient = absolute / denominator
  const remainder = absolute % denominator
  const rounded = remainder * 2n >= denominator ? quotient + 1n : quotient
  return Number(negative ? -rounded : rounded)
}

const totals = computed(() => {
  let subtotal = 0
  let total = 0
  for (const line of lines.value) {
    const unit = parseDecimalToCents(line.unit_price)
    const gross = unit === null ? null : lineSubtotalCents(unit, line.quantity)
    const value = lineTotal(line)
    if (gross !== null) subtotal += gross
    if (value !== null) total += value
  }
  return { subtotal, tax: total - subtotal, total }
})

function loadForm(value: ReimbursementResult | null, opts: ReimbursementOptions): void {
  employee.value = value?.contact_id ?? null
  number.value = value?.bill_no ?? opts.next_number
  date.value = value?.bill_date ?? opts.today
  dueDate.value = value?.due_date ?? opts.today
  memo.value = value?.memo ?? ''
  lines.value = value?.lines?.map((line) => ({
    key: ++nextKey,
    account_id: line.account_id || null,
    description: line.description,
    quantity: line.quantity,
    unit_price: centsToDecimalString(line.unit_price_cents),
    tax_code_id: line.tax_code_id || null,
    secondary_tax_code_id: line.secondary_tax_code_id || null,
  })) ?? [newLine()]
  if (!lines.value.length) lines.value = [newLine()]
}

watch(() => route.fullPath, async (_, __, onCleanup) => {
  let cancelled = false
  onCleanup(() => { cancelled = true })
  const company = slug.value
  await lock.release()
  if (cancelled || !mode.value.startsWith('reimbursements')) return
  loading.value = true
  error.value = ''
  notice.value = ''
  confirming.value = null
  paying.value = false
  reimbursement.value = null
  try {
    if (listing.value) {
      const page = await api.listReimbursements(company)
      if (!cancelled) rows.value = page.items
      return
    }
    const id = Number(route.params.id)
    const current = Number.isSafeInteger(id) && id > 0 ? await api.getReimbursement(company, id) : null
    if (cancelled) return
    reimbursement.value = current
    const loaded = await api.getReimbursementOptions(company)
    if (cancelled) return
    options.value = loaded
    if (!form.value) {
      if (!current) error.value = 'Reimbursement not found.'
      return
    }
    if (editing.value) {
      if (!current || current.status === 'voided') {
        error.value = 'This reimbursement cannot be edited.'
        return
      }
      await lock.begin(company, 'bills', current.record_id ?? '')
      if (cancelled) return
    }
    loadForm(current, loaded)
  } catch (err) {
    if (!cancelled) error.value = describe(err)
  } finally {
    if (!cancelled) loading.value = false
  }
}, { immediate: true })

function addLine(): void {
  lines.value = [...lines.value, newLine()]
}

function removeLine(index: number): void {
  if (lines.value.length <= 1) return
  lines.value = lines.value.filter((_, position) => position !== index)
}

function payload() {
  if (!employee.value) {
    error.value = 'Select an employee.'
    return null
  }
  if (!/^\d{4}-\d{2}-\d{2}$/.test(date.value) || !/^\d{4}-\d{2}-\d{2}$/.test(dueDate.value)) {
    error.value = 'Enter valid expense and pay-by dates.'
    return null
  }
  const bodyLines = []
  for (const [index, line] of lines.value.entries()) {
    const price = parseDecimalToCents(line.unit_price)
    const quantity = parseQuantityToScaledUnits(line.quantity)
    if (!line.account_id || price === null || quantity === null || quantity < 0) {
      error.value = `Check the expense account, quantity and amount on line ${index + 1}.`
      return null
    }
    bodyLines.push({
      account_id: line.account_id,
      description: line.description.trim(),
      quantity: line.quantity.trim(),
      unit_price_cents: price,
      line_tax_cents: line.tax_code_id || line.secondary_tax_code_id ? 0 : (lineTotal(line) ?? 0) - (lineSubtotalCents(price, line.quantity) ?? 0),
      ...(line.tax_code_id ? { tax_code_id: line.tax_code_id } : {}),
      ...(line.secondary_tax_code_id ? { secondary_tax_code_id: line.secondary_tax_code_id } : {}),
    })
  }
  return {
    contact_id: employee.value,
    bill_no: number.value.trim(),
    bill_date: date.value,
    due_date: dueDate.value,
    memo: memo.value.trim(),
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
    const current = reimbursement.value
    const saved = editing.value && current
      ? await api.updateReimbursement(slug.value, current.id, body, lock.credentials.value)
      : await api.createReimbursement(slug.value, body)
    if (post && !saved.journal_entry_id) {
      const posted = await api.runReimbursementAction(slug.value, saved.id, 'post', editing.value ? lock.credentials.value : undefined)
      await router.push({ name: 'reimbursements-show', params: { ...params.value, id: posted.id } })
    } else if (post) {
      await router.push({ name: 'reimbursements-show', params: { ...params.value, id: saved.id } })
    } else {
      await router.push({ name: 'reimbursements-edit', params: { ...params.value, id: saved.id } })
    }
  } catch (err) {
    error.value = describe(err)
  } finally {
    busy.value = false
  }
}

async function act(action: 'void' | 'delete' | 'post'): Promise<void> {
  const current = reimbursement.value
  if (busy.value || !current) return
  busy.value = true
  error.value = ''
  try {
    if (!await lock.begin(slug.value, 'bills', current.record_id ?? '')) {
      error.value = lock.message.value
      return
    }
    if (action === 'delete') {
      await api.deleteReimbursement(slug.value, current.id, lock.credentials.value)
      await router.push({ name: 'reimbursements', params: params.value })
    } else {
      reimbursement.value = await api.runReimbursementAction(slug.value, current.id, action, lock.credentials.value)
    }
    confirming.value = null
  } catch (err) {
    error.value = describe(err)
  } finally {
    await lock.release()
    busy.value = false
  }
}

function openPay(): void {
  const current = reimbursement.value
  if (!current || !options.value) return
  paying.value = true
  payError.value = ''
  notice.value = ''
  payDate.value = options.value.today
  payAmount.value = centsToDecimalString(Math.max(0, balanceOf(current)))
  payAccount.value = options.value.payment_accounts[0]?.id ?? null
  payMethod.value = null
  payReference.value = ''
  payMemo.value = ''
}

async function submitPay(): Promise<void> {
  const current = reimbursement.value
  if (!current || !payAccount.value) {
    payError.value = 'Select the account the reimbursement was paid from.'
    return
  }
  const amount = parseDecimalToCents(payAmount.value)
  if (amount === null || amount <= 0 || amount > balanceOf(current)) {
    payError.value = 'Enter an amount within the balance owed.'
    return
  }
  busy.value = true
  payError.value = ''
  try {
    if (!await lock.begin(slug.value, 'bills', current.record_id ?? '')) {
      payError.value = lock.message.value
      return
    }
    await api.payReimbursement(slug.value, current.id, {
      payment_date: payDate.value,
      paid_from_account_id: payAccount.value,
      amount_cents: amount,
      ...(payMethod.value ? { payment_method_id: payMethod.value } : {}),
      ...(payReference.value.trim() ? { reference: payReference.value.trim() } : {}),
      ...(payMemo.value.trim() ? { memo: payMemo.value.trim() } : {}),
    }, lock.credentials.value)
    reimbursement.value = await api.getReimbursement(slug.value, current.id)
    notice.value = 'Payment recorded.'
    paying.value = false
  } catch (err) {
    payError.value = describe(err)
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
        <RouterLink v-if="!listing" :to="{ name: 'reimbursements', params }" class="text-sm text-primary hover:underline">
          Employee reimbursements
        </RouterLink>
        <h1 class="text-2xl font-semibold">
          {{ listing ? 'Employee reimbursements' : editing ? 'Edit reimbursement' : form ? 'New reimbursement' : reimbursement?.bill_no || 'Reimbursement' }}
        </h1>
      </div>
      <RouterLink v-if="listing" :to="{ name: 'reimbursements-create', params }" :class="primary">
        New reimbursement
      </RouterLink>
      <DocumentPrintButton :company="slug" :path="`reimbursements/${reimbursement.id}/print`" v-if="reimbursement && !form" />
      <button v-if="reimbursement && !form && reimbursement.status !== 'voided'" type="button" :class="button"
        @click="router.push({ name: 'reimbursements-edit', params: { ...params, id: reimbursement.id } })">
        Edit
      </button>
    </div>
    <Notice kind="error" class="mt-4" :message="error" />
    <Notice kind="status" class="mt-4" :message="notice" />
    <p v-if="loading" class="mt-5 text-sm text-muted-foreground" role="status">Loading reimbursements…</p>

    <section v-else-if="listing" class="mt-5">
      <div class="mb-4 flex flex-wrap gap-3">
        <input v-model="search" type="search" aria-label="Search reimbursements" placeholder="Search reimbursement # or employee…" :class="field" class="max-w-sm">
        <select v-model="status" aria-label="Filter by status" :class="field" class="max-w-40">
          <option value="">All statuses</option>
          <option value="draft">Draft</option>
          <option value="posted">Posted</option>
          <option value="partial">Partial</option>
          <option value="paid">Paid</option>
          <option value="voided">Void</option>
        </select>
      </div>
      <div v-if="visibleRows.length" class="overflow-x-auto rounded-lg border border-border">
        <table class="w-full text-left text-sm">
          <thead class="bg-muted"><tr>
            <th class="p-3">Date</th><th class="p-3">Reimb #</th><th class="p-3">Employee</th>
            <th class="p-3">Due</th><th class="p-3 text-right">Total</th>
            <th class="p-3 text-right">Balance</th><th class="p-3">Status</th>
          </tr></thead>
          <tbody>
            <tr v-for="row in visibleRows" :key="row.id" class="border-t border-border">
              <td class="p-3">{{ row.bill_date }}</td>
              <td class="p-3 font-mono">
                <RouterLink class="text-primary hover:underline" :to="{ name: 'reimbursements-show', params: { ...params, id: row.id } }">
                  {{ row.bill_no }}
                </RouterLink>
              </td>
              <td class="p-3">{{ row.contact_name }}</td>
              <td class="p-3">{{ row.due_date }}</td>
              <td class="p-3 text-right tabular-nums">{{ formatCents(row.total_cents) }}</td>
              <td class="p-3 text-right tabular-nums">{{ formatCents(balanceOf(row)) }}</td>
              <td class="p-3 capitalize">{{ row.status }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <p v-else class="text-sm text-muted-foreground">No reimbursements found.</p>
    </section>

    <form v-else-if="form && options" class="mt-5 space-y-5" data-testid="reimbursement-form" @submit.prevent="save(false)">
      <Notice kind="status" :message="lock.message.value" />
      <fieldset :disabled="busy || lock.blocked.value" class="space-y-5">
        <div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          <label class="space-y-1 text-sm">Employee
            <select v-model="employee" data-testid="reimbursement-employee" required :class="field">
              <option :value="null" disabled>Select an employee</option>
              <option v-for="row in options.employees" :key="row.id" :value="row.id">{{ row.name }}</option>
            </select>
          </label>
          <label class="space-y-1 text-sm">Reimbursement #
            <input v-model="number" maxlength="40" :class="field" placeholder="Assigned on save">
          </label>
          <label class="space-y-1 text-sm">Expense date
            <input v-model="date" type="date" required :class="field">
          </label>
          <label class="space-y-1 text-sm">Pay by
            <input v-model="dueDate" type="date" required :class="field">
          </label>
          <label class="space-y-1 text-sm sm:col-span-2">Memo
            <input v-model="memo" :class="field" placeholder="e.g. October expense report">
          </label>
        </div>

        <div class="space-y-3">
          <div v-for="(line, index) in lines" :key="line.key" class="grid gap-3 rounded-lg border border-border p-3 sm:grid-cols-2 lg:grid-cols-4">
            <label class="text-sm">Description
              <input v-model="line.description" data-testid="reimbursement-line-description" :class="field">
            </label>
            <label class="text-sm">Expense account
              <select v-model.number="line.account_id" data-testid="reimbursement-line-account" :class="field">
                <option :value="null" disabled>Select an account</option>
                <option v-for="account in options.expense_accounts" :key="account.id" :value="account.id">
                  {{ account.code }} · {{ account.name }}
                </option>
              </select>
            </label>
            <label class="text-sm">Quantity
              <input v-model="line.quantity" data-testid="reimbursement-line-quantity" inputmode="decimal" :class="field">
            </label>
            <label class="text-sm">Amount
              <input v-model="line.unit_price" data-testid="reimbursement-line-unit-price" inputmode="decimal" :class="field" placeholder="0.00">
            </label>
            <label class="text-sm">Tax
              <select v-model.number="line.tax_code_id" data-testid="reimbursement-line-tax-code" :class="field">
                <option :value="null">None</option>
                <option v-for="code in options.tax_codes" :key="code.id" :value="code.id">{{ code.code }} · {{ code.rate }}%</option>
              </select>
            </label>
            <label class="text-sm">Second tax
              <select v-model.number="line.secondary_tax_code_id" :class="field">
                <option :value="null">None</option>
                <option v-for="code in options.tax_codes" :key="code.id" :value="code.id">{{ code.code }} · {{ code.rate }}%</option>
              </select>
            </label>
            <div class="flex items-end justify-end gap-4 lg:col-span-2">
              <output class="py-2 text-sm tabular-nums" aria-label="Line total">{{ formatCents(lineTotal(line) ?? 0) }}</output>
              <button v-if="lines.length > 1" type="button" :class="button" @click="removeLine(index)">Remove</button>
            </div>
          </div>
          <div class="flex items-center justify-between">
            <button type="button" :class="button" @click="addLine">Add line</button>
            <p class="text-sm font-semibold tabular-nums">Total {{ formatCents(totals.total) }}</p>
          </div>
        </div>

        <div class="flex flex-wrap gap-2">
          <button v-if="!reimbursement?.journal_entry_id" type="submit" :class="button">Save draft</button>
          <button type="button" :class="primary" :disabled="busy" @click="save(true)">
            {{ reimbursement?.journal_entry_id ? 'Save changes' : 'Post reimbursement' }}
          </button>
          <RouterLink :to="reimbursement ? { name: 'reimbursements-show', params: { ...params, id: reimbursement.id } } : { name: 'reimbursements', params }" :class="button">
            Cancel
          </RouterLink>
        </div>
      </fieldset>
    </form>

    <section v-else-if="reimbursement" class="mt-5 space-y-4">
      <dl class="grid grid-cols-2 gap-3 rounded-lg border border-border p-4 text-sm sm:grid-cols-4">
        <div><dt class="text-muted-foreground">Employee</dt><dd>{{ reimbursement.contact_name }}</dd></div>
        <div><dt class="text-muted-foreground">Expense date</dt><dd>{{ reimbursement.bill_date }}</dd></div>
        <div><dt class="text-muted-foreground">Pay by</dt><dd>{{ reimbursement.due_date }}</dd></div>
        <div><dt class="text-muted-foreground">Status</dt><dd class="capitalize">{{ reimbursement.status }}</dd></div>
      </dl>
      <div class="overflow-x-auto rounded-lg border border-border">
        <table class="w-full text-left text-sm">
          <thead class="bg-muted"><tr>
            <th class="p-3">Description</th><th class="p-3">Account</th>
            <th class="p-3 text-right">Qty</th><th class="p-3 text-right">Amount</th>
            <th class="p-3 text-right">Tax</th><th class="p-3 text-right">Total</th>
          </tr></thead>
          <tbody>
            <tr v-for="line in reimbursement.lines" :key="line.id" class="border-t border-border">
              <td class="p-3">{{ line.description }}</td>
              <td class="p-3">{{ options?.expense_accounts.find((a) => a.id === line.account_id)?.name || line.account_id }}</td>
              <td class="p-3 text-right">{{ line.quantity }}</td>
              <td class="p-3 text-right tabular-nums">{{ formatCents(line.unit_price_cents) }}</td>
              <td class="p-3 text-right tabular-nums">{{ formatCents(line.line_tax_cents + (line.secondary_tax_cents ?? 0)) }}</td>
              <td class="p-3 text-right tabular-nums">{{ formatCents(line.line_total_cents) }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <dl class="ml-auto grid max-w-xs grid-cols-2 gap-2 text-sm tabular-nums">
        <dt>Subtotal</dt><dd class="text-right">{{ formatCents(reimbursement.subtotal_cents) }}</dd>
        <dt>Tax</dt><dd class="text-right">{{ formatCents(reimbursement.tax_cents) }}</dd>
        <dt class="font-semibold">Total</dt><dd class="text-right font-semibold">{{ formatCents(reimbursement.total_cents) }}</dd>
        <dt>Paid</dt><dd class="text-right">{{ formatCents(reimbursement.amount_paid_cents) }}</dd>
        <dt class="font-semibold">Owed</dt><dd class="text-right font-semibold">{{ formatCents(balanceOf(reimbursement)) }}</dd>
      </dl>
      <p v-if="reimbursement.memo" class="whitespace-pre-wrap text-sm text-muted-foreground">{{ reimbursement.memo }}</p>

      <div class="flex flex-wrap gap-2">
        <button v-if="options?.can_pay !== false && (reimbursement.status === 'posted' || reimbursement.status === 'partial') && balanceOf(reimbursement) > 0"
          type="button" :class="primary" :disabled="busy" @click="openPay">Pay employee</button>
        <button v-if="reimbursement.status === 'draft'" type="button" :class="button" :disabled="busy" @click="act('post')">Post</button>
        <button v-if="reimbursement.status !== 'voided' && reimbursement.status !== 'draft'" type="button" :class="button"
          :disabled="busy" @click="confirming = 'void'">Void</button>
        <button v-if="reimbursement.status === 'draft'" type="button" :class="button" :disabled="busy"
          @click="confirming = 'delete'">Delete draft</button>
      </div>

      <form v-if="paying && options" class="space-y-3 rounded-lg border border-border p-4" data-testid="reimbursement-pay-form" @submit.prevent="submitPay">
        <h2 class="font-semibold">Pay employee</h2>
        <Notice v-if="payError" kind="error" :message="payError" />
        <div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          <label class="text-sm">Date
            <input v-model="payDate" type="date" required :class="field">
          </label>
          <label class="text-sm">Amount
            <input v-model="payAmount" inputmode="decimal" required :class="field">
          </label>
          <label class="text-sm">Paid from
            <select v-model.number="payAccount" required :class="field">
              <option :value="null" disabled>Select an account</option>
              <option v-for="account in options.payment_accounts" :key="account.id" :value="account.id">
                {{ account.code }} · {{ account.name }}
              </option>
            </select>
          </label>
          <label class="text-sm">Payment method
            <select v-model.number="payMethod" :class="field">
              <option :value="null">None</option>
              <option v-for="method in options.payment_methods" :key="method.id" :value="method.id">{{ method.name }}</option>
            </select>
          </label>
          <label class="text-sm">Reference
            <input v-model="payReference" maxlength="100" :class="field">
          </label>
          <label class="text-sm">Memo
            <input v-model="payMemo" :class="field">
          </label>
        </div>
        <div class="flex gap-2">
          <button type="submit" :class="primary" :disabled="busy">Save payment</button>
          <button type="button" :class="button" @click="paying = false">Cancel</button>
        </div>
      </form>

      <div v-if="confirming" class="space-y-3 rounded-lg border border-border p-4 text-sm">
        <p>{{ confirming === 'void' ? 'Void this reimbursement and reverse its posting?' : 'Delete this draft reimbursement?' }}</p>
        <div class="flex gap-2">
          <button type="button" :class="button" :disabled="busy" @click="act(confirming)">
            {{ confirming === 'void' ? 'Confirm void' : 'Confirm delete' }}
          </button>
          <button type="button" :class="button" :disabled="busy" @click="confirming = null">Cancel</button>
        </div>
      </div>

      <AttachmentsPanel :slug="slug" document-type="bill" :document-id="reimbursement.id" />
    </section>
  </AppShell>
</template>
