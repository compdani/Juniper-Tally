<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { centsToDecimalString, parseDecimalToCents } from '@/accounting/api'
import AppShell from '@/components/AppShell.vue'
import { useCompanyFeatures } from '@/companies/features'
import Notice from '@/components/Notice.vue'
import type { EditLocksApi } from '@/editlock/api'
import { useServerEditLock } from '@/editlock/useEditLock'
import {
  documentsApi,
  type DocumentsApi,
  type SalesDocumentOptions,
} from '@/documents/api'
import {
  salesTemplatesApi,
  SalesTemplatesApiError,
  type InvoiceTemplateLinePayload,
  type InvoiceTemplatePayload,
  type InvoiceTemplateRow,
  type SalesTemplatesApi,
} from '@/documents/salesTemplatesApi'

const props = defineProps<{ api?: SalesTemplatesApi; documents?: DocumentsApi; locks?: EditLocksApi }>()
const api = props.api ?? salesTemplatesApi
const documents = props.documents ?? documentsApi
const route = useRoute()
const router = useRouter()
const slug = computed(() => String(route.params.company ?? ''))
const companyFeatures = useCompanyFeatures(slug)
void companyFeatures.load()
const mode = computed<'list' | 'create' | 'edit'>(() => {
  if (route.name === 'invoice-templates-create') return 'create'
  if (route.name === 'invoice-templates-edit') return 'edit'
  return 'list'
})
const lock = useServerEditLock({ locks: props.locks })

interface LineState {
  key: number
  itemId: number | null
  accountId: number | null
  description: string
  quantity: string
  unitPrice: string
  discountPct: string
  markupPct: string
  taxCodeId: number | null
  secondaryTaxCodeId: number | null
  classId: number | null
  locationId: number | null
}

const rows = ref<InvoiceTemplateRow[]>([])
const options = ref<SalesDocumentOptions | null>(null)
const loading = ref(true)
const busy = ref(false)
const error = ref('')
const notice = ref('')
const confirmingDelete = ref<number | null>(null)
const template = ref<InvoiceTemplateRow | null>(null)
const name = ref('')
const isActive = ref(true)
const lines = ref<LineState[]>([])

let nextKey = 0
const field = 'mt-1 w-full rounded-md border border-border bg-card px-3 py-2 text-sm'
const button = 'rounded-md border border-border px-3 py-2 text-sm font-medium hover:bg-muted disabled:opacity-50'
const primary = 'rounded-md bg-primary px-3 py-2 text-sm font-medium text-primary-foreground disabled:opacity-50'

function trimQuantity(raw: string): string {
  const value = raw.trim()
  if (!value.includes('.')) return value
  const trimmed = value.replace(/0+$/, '').replace(/\.$/, '')
  return trimmed || '0'
}

function emptyLine(): LineState {
  return {
    key: ++nextKey,
    itemId: null,
    accountId: null,
    description: '',
    quantity: '1',
    unitPrice: '0.00',
    discountPct: '',
    markupPct: '',
    taxCodeId: null,
    secondaryTaxCodeId: null,
    classId: null,
    locationId: null,
  }
}

function reset(): void {
  name.value = ''
  isActive.value = true
  lines.value = [emptyLine()]
}

function describe(err: unknown): string {
  if (err instanceof SalesTemplatesApiError) {
    return err.status === 0 ? 'The server could not be reached.' : err.message
  }
  return err instanceof Error ? err.message : 'The invoice-template request failed.'
}

async function loadList(): Promise<void> {
  loading.value = true
  error.value = ''
  try {
    rows.value = (await api.listInvoiceTemplates(slug.value)).items
  } catch (err) {
    error.value = describe(err)
  } finally {
    loading.value = false
  }
}

async function loadOptions(): Promise<void> {
  if (options.value) return
  try {
    options.value = await documents.getSalesDocumentOptions(slug.value, 'invoices')
  } catch {
    // Pickers stay empty; text fields still work.
  }
}

function loadTemplate(row: InvoiceTemplateRow): void {
  template.value = row
  name.value = row.name
  isActive.value = row.is_active
  lines.value = row.lines.map((line) => ({
    key: ++nextKey,
    itemId: line.item_id || null,
    accountId: line.account_id || null,
    description: line.description ?? '',
    quantity: trimQuantity(line.quantity),
    unitPrice: centsToDecimalString(line.unit_price_cents),
    discountPct: line.line_discount_pct ?? '',
    markupPct: line.line_markup_pct ?? '',
    taxCodeId: line.tax_code_id || null,
    secondaryTaxCodeId: line.secondary_tax_code_id || null,
    classId: line.class_id || null,
    locationId: line.location_id || null,
  }))
  if (!lines.value.length) lines.value = [emptyLine()]
}

async function load(): Promise<void> {
  loading.value = true
  error.value = ''
  notice.value = ''
  confirmingDelete.value = null
  await lock.release()
  try {
    if (mode.value === 'list') {
      await loadList()
      return
    }
    await loadOptions()
    if (mode.value === 'edit') {
      const id = Number(route.params.id)
      if (!Number.isSafeInteger(id) || id <= 0) {
        error.value = 'Invoice template not found.'
        return
      }
      const row = await api.getInvoiceTemplate(slug.value, id)
      loadTemplate(row)
      await lock.begin(slug.value, 'invoice_templates', row.record_id ?? '')
    } else {
      template.value = null
      reset()
    }
  } catch (err) {
    error.value = describe(err)
  } finally {
    loading.value = false
  }
}

function addLine(): void {
  lines.value = [...lines.value, emptyLine()]
}

function removeLine(index: number): void {
  if (lines.value.length <= 1) return
  lines.value = lines.value.filter((_, position) => position !== index)
}

function chooseItem(line: LineState): void {
  const item = options.value?.items.find((row) => row.id === line.itemId)
  if (!item) return
  line.accountId = item.income_account_id || null
  line.description = item.description || item.name
  line.unitPrice = centsToDecimalString(item.default_price_cents)
  line.taxCodeId = item.default_tax_code_id ?? null
  line.secondaryTaxCodeId = item.default_secondary_tax_code_id ?? null
}

function payload(): InvoiceTemplatePayload | null {
  if (!name.value.trim()) {
    error.value = 'Enter a template name.'
    return null
  }
  const bodyLines: InvoiceTemplateLinePayload[] = []
  for (const [index, line] of lines.value.entries()) {
    const cents = parseDecimalToCents(line.unitPrice)
    if (cents === null) {
      error.value = `Enter a valid unit price on line ${index + 1}.`
      return null
    }
    bodyLines.push({
      ...(line.itemId ? { item_id: line.itemId } : {}),
      ...(line.accountId ? { account_id: line.accountId } : {}),
      description: line.description.trim(),
      quantity: line.quantity.trim() || '0',
      unit_price_cents: cents,
      ...(line.discountPct.trim() ? { line_discount_pct: line.discountPct.trim() } : {}),
      ...(line.markupPct.trim() ? { line_markup_pct: line.markupPct.trim() } : {}),
      ...(line.taxCodeId ? { tax_code_id: line.taxCodeId } : {}),
      ...(line.secondaryTaxCodeId ? { secondary_tax_code_id: line.secondaryTaxCodeId } : {}),
      ...(line.classId ? { class_id: line.classId } : {}),
      ...(line.locationId ? { location_id: line.locationId } : {}),
    })
  }
  return { name: name.value.trim(), is_active: isActive.value, lines: bodyLines }
}

async function save(): Promise<void> {
  if (busy.value || lock.blocked.value) return
  error.value = ''
  const body = payload()
  if (!body) return
  busy.value = true
  try {
    if (template.value) {
      await api.updateInvoiceTemplate(slug.value, template.value.id, body, lock.credentials.value)
    } else {
      await api.createInvoiceTemplate(slug.value, body)
    }
    await router.push({ name: 'invoice-templates', params: { company: slug.value } })
  } catch (err) {
    error.value = describe(err)
  } finally {
    busy.value = false
  }
}

async function confirmDelete(row: InvoiceTemplateRow): Promise<void> {
  if (confirmingDelete.value !== row.id) {
    confirmingDelete.value = row.id
    return
  }
  busy.value = true
  error.value = ''
  try {
    if (!await lock.begin(slug.value, 'invoice_templates', row.record_id ?? '')) {
      error.value = lock.message.value
      return
    }
    await api.deleteInvoiceTemplate(slug.value, row.id, lock.credentials.value)
    notice.value = 'Template deleted.'
    confirmingDelete.value = null
    await loadList()
  } catch (err) {
    error.value = describe(err)
  } finally {
    await lock.release()
    busy.value = false
  }
}

watch(() => route.fullPath, load, { immediate: true })
onMounted(loadOptions)
</script>

<template>
  <AppShell>
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <RouterLink v-if="mode !== 'list'" :to="{ name: 'invoice-templates', params: { company: slug } }" class="text-sm text-primary hover:underline">
          Invoice templates
        </RouterLink>
        <h1 class="text-2xl font-semibold">
          {{ mode === 'list' ? 'Invoice templates' : template ? 'Edit invoice template' : 'New invoice template' }}
        </h1>
      </div>
      <RouterLink v-if="mode === 'list'" :to="{ name: 'invoice-templates-create', params: { company: slug } }" :class="primary" data-testid="new-invoice-template">
        New template
      </RouterLink>
    </div>

    <div class="mt-4 space-y-3">
      <Notice v-if="error" kind="error" :message="error" />
      <Notice v-if="notice" kind="status" :message="notice" />
      <div v-if="lock.blocked.value || lock.state.value === 'lost'" class="rounded-lg border border-amber-300 bg-amber-50 p-4 text-sm text-amber-900">
        <p class="font-medium">This template is being edited elsewhere.</p>
        <p class="mt-1">{{ lock.message.value }}</p>
      </div>
    </div>

    <p v-if="loading" class="mt-5 text-sm text-muted-foreground">Loading invoice templates…</p>

    <section v-else-if="mode === 'list'">
      <div v-if="rows.length" class="mt-5 overflow-x-auto rounded-lg border border-border">
        <table class="w-full text-left text-sm" data-testid="invoice-template-table">
          <thead class="bg-muted"><tr>
            <th class="p-3">Name</th><th class="p-3 text-right">Lines</th><th class="p-3">Status</th><th class="p-3"></th>
          </tr></thead>
          <tbody>
            <tr v-for="row in rows" :key="row.id" class="border-t border-border" :data-testid="`invoice-template-row-${row.id}`">
              <td class="p-3 font-medium">
                <RouterLink class="text-primary hover:underline" :to="{ name: 'invoice-templates-edit', params: { company: slug, id: row.id } }">{{ row.name }}</RouterLink>
              </td>
              <td class="p-3 text-right tabular-nums">{{ row.lines.length }}</td>
              <td class="p-3">{{ row.is_active ? 'Active' : 'Inactive' }}</td>
              <td class="p-3 text-right">
                <button type="button" :class="button" :disabled="busy" :data-testid="`delete-invoice-template-${row.id}`" @click="confirmDelete(row)">
                  {{ confirmingDelete === row.id ? 'Confirm delete' : 'Delete' }}
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <p v-else class="mt-5 text-sm text-muted-foreground">No templates yet.</p>
    </section>

    <form v-else class="mt-5 space-y-4" data-testid="invoice-template-form" @submit.prevent="save">
      <div class="grid gap-4 rounded-lg border border-border bg-card p-4 sm:grid-cols-2">
        <label class="text-sm">Template name
          <input v-model="name" :class="field" required maxlength="255" data-testid="invoice-template-name">
        </label>
        <label class="flex items-end gap-2 pb-2 text-sm">
          <input v-model="isActive" type="checkbox" data-testid="invoice-template-active"> Active
        </label>
      </div>

      <div class="space-y-3">
        <div v-for="(line, index) in lines" :key="line.key" class="grid gap-3 rounded-lg border border-border p-3 sm:grid-cols-2 lg:grid-cols-4" data-testid="invoice-template-line">
          <label class="text-sm">Item
            <select v-model.number="line.itemId" :class="field" @change="chooseItem(line)">
              <option :value="null">No item</option>
              <option v-for="item in options?.items ?? []" :key="item.id" :value="item.id">{{ item.name }}</option>
            </select>
          </label>
          <label class="text-sm">Account
            <select v-model.number="line.accountId" :class="field">
              <option :value="null">No account</option>
              <option v-for="account in options?.accounts ?? []" :key="account.id" :value="account.id">{{ account.code }} · {{ account.name }}</option>
            </select>
          </label>
          <label class="text-sm sm:col-span-2">Description
            <input v-model="line.description" :class="field" data-testid="invoice-template-description">
          </label>
          <label class="text-sm">Quantity
            <input v-model="line.quantity" :class="field" inputmode="decimal" data-testid="invoice-template-quantity">
          </label>
          <label class="text-sm">Unit price
            <input v-model="line.unitPrice" :class="field" inputmode="decimal" data-testid="invoice-template-price">
          </label>
          <label class="text-sm">Discount %
            <input v-model="line.discountPct" :class="field" inputmode="decimal">
          </label>
          <label class="text-sm">Markup %
            <input v-model="line.markupPct" :class="field" inputmode="decimal">
          </label>
          <label class="text-sm">Tax
            <select v-model.number="line.taxCodeId" :class="field">
              <option :value="null">None</option>
              <option v-for="code in options?.tax_codes ?? []" :key="code.id" :value="code.id">{{ code.code }} · {{ code.rate }}%</option>
            </select>
          </label>
          <label class="text-sm">Second tax
            <select v-model.number="line.secondaryTaxCodeId" :class="field">
              <option :value="null">None</option>
              <option v-for="code in options?.tax_codes ?? []" :key="code.id" :value="code.id">{{ code.code }} · {{ code.rate }}%</option>
            </select>
          </label>
          <label v-if="companyFeatures.enabled('features_classes')" class="text-sm">Class
            <select v-model.number="line.classId" :class="field">
              <option :value="null">None</option>
              <option v-for="row in options?.classes ?? []" :key="row.id" :value="row.id">{{ row.name }}</option>
            </select>
          </label>
          <label v-if="companyFeatures.enabled('features_locations')" class="text-sm">Location
            <select v-model.number="line.locationId" :class="field">
              <option :value="null">None</option>
              <option v-for="row in options?.locations ?? []" :key="row.id" :value="row.id">{{ row.name }}</option>
            </select>
          </label>
          <div class="flex items-end lg:col-span-4">
            <button type="button" :class="button" :disabled="lines.length <= 1" @click="removeLine(index)">Remove line</button>
          </div>
        </div>
        <button type="button" :class="button" data-testid="add-invoice-template-line" @click="addLine">Add line</button>
      </div>

      <div class="flex gap-2">
        <button type="submit" :class="primary" :disabled="busy || lock.blocked.value" data-testid="save-invoice-template">Save</button>
        <RouterLink :to="{ name: 'invoice-templates', params: { company: slug } }" :class="button">Cancel</RouterLink>
      </div>
    </form>
  </AppShell>
</template>
