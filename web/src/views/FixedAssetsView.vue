<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import {
  accountingApi,
  formatCents,
  parseDecimalToCents,
  todayDateString,
  type AccountingApi,
  type AccountSummary,
} from '@/accounting/api'
import { companyBySlug } from '@/auth/me'
import { cachedMe } from '@/auth/session'
import AppShell from '@/components/AppShell.vue'
import Notice from '@/components/Notice.vue'
import type { EditLocksApi } from '@/editlock/api'
import { useServerEditLock } from '@/editlock/useEditLock'
import {
  ReportsApiError,
  reportsApi,
  type AssetSummary,
  type AssetWritePayload,
  type ReportsApi,
} from '@/reports/api'

const props = defineProps<{
  api?: ReportsApi
  accounts?: Pick<AccountingApi, 'listAllAccounts'>
  locks?: EditLocksApi
}>()

const api = props.api ?? reportsApi
const ledger = props.accounts ?? accountingApi
const { t } = useI18n()
const route = useRoute()

const slug = computed(() => (typeof route.params.company === 'string' ? route.params.company : ''))
const me = computed(() => cachedMe('staff'))
const company = computed(() => (me.value ? companyBySlug(me.value, slug.value) : undefined))

const assets = ref<AssetSummary[]>([])
const accounts = ref<AccountSummary[]>([])
const loading = ref(true)
const busy = ref(false)
const loadError = ref('')
const errorText = ref('')
const statusText = ref('')

const lock = useServerEditLock({
  locks: props.locks,
  onError: (err) => {
    errorText.value = err instanceof Error ? err.message : t('assetsUnexpectedError')
  },
})
const pendingAsset = ref<AssetSummary | null>(null)
const pendingAction = ref<'depreciate' | 'dispose' | null>(null)

const formOpen = ref(false)
const formName = ref('')
const formNumber = ref('')
const formAcquired = ref(todayDateString())
const formInService = ref('')
const formCost = ref('')
const formSalvage = ref('')
const formLife = ref('')
const formAssetAccount = ref<number | null>(null)
const formAccumAccount = ref<number | null>(null)
const formExpenseAccount = ref<number | null>(null)
const formError = ref('')

const depreciationAsset = ref<AssetSummary | null>(null)
const depreciationPeriod = ref(todayDateString().slice(0, 7))
const depreciationError = ref('')

const disposalAsset = ref<AssetSummary | null>(null)
const disposalDate = ref(todayDateString())
const disposalProceeds = ref('')
const disposalProceedsAccount = ref<number | null>(null)
const disposalGainLossAccount = ref<number | null>(null)
const disposalMemo = ref('')
const disposalError = ref('')

const selectableAccounts = computed(() =>
  [...accounts.value].sort(
    (a, b) =>
      a.code.localeCompare(b.code, undefined, { numeric: true }) ||
      a.name.localeCompare(b.name) ||
      a.id - b.id,
  ),
)

const assetAccounts = computed(() =>
  selectableAccounts.value.filter((account) => account.type === 'asset' && account.active),
)

const expenseAccounts = computed(() =>
  selectableAccounts.value.filter((account) => account.type === 'expense' && account.active),
)

function accountOptionLabel(account: AccountSummary): string {
  return `${account.code} — ${account.name}`
}

function preferredAssetAccountId(): number | null {
  const fixed = assetAccounts.value.find((account) => account.subtype === 'fixed_asset')
  return (fixed ?? assetAccounts.value[0])?.id ?? null
}

function preferredExpenseAccountId(): number | null {
  return expenseAccounts.value[0]?.id ?? null
}

function describe(err: unknown): string {
  if (err instanceof ReportsApiError) {
    if (err.status === 0) {
      return t('assetsNetworkError')
    }
    return err.message || t('assetsUnexpectedError')
  }
  if (err instanceof Error && err.message) {
    return err.message
  }
  return t('assetsUnexpectedError')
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

function netBookValue(asset: AssetSummary): number {
  return asset.cost_cents - asset.accumulated_depreciation_cents
}

function statusLabel(status: string): string {
  switch (status) {
    case 'active':
      return t('assetsStatusActive')
    case 'fully_depreciated':
      return t('assetsStatusFullyDepreciated')
    case 'disposed':
      return t('assetsStatusDisposed')
    default:
      return status
  }
}

function statusClass(status: string): string {
  switch (status) {
    case 'active':
      return 'bg-positive-bg text-positive'
    case 'disposed':
      return 'bg-muted text-muted-foreground'
    default:
      return 'border border-border bg-card'
  }
}

async function refreshAssets(): Promise<void> {
  const page = await api.listAssets(slug.value)
  assets.value = page.items
}

async function loadInitial(): Promise<void> {
  loading.value = true
  loadError.value = ''
  try {
    const [assetPage, accountList] = await Promise.all([
      api.listAssets(slug.value),
      ledger.listAllAccounts(slug.value),
    ])
    assets.value = assetPage.items
    accounts.value = accountList
  } catch (err) {
    loadError.value = describe(err)
  } finally {
    loading.value = false
  }
}

function openCreate(): void {
  errorText.value = ''
  statusText.value = ''
  formName.value = ''
  formNumber.value = ''
  formAcquired.value = todayDateString()
  formInService.value = ''
  formCost.value = ''
  formSalvage.value = ''
  formLife.value = ''
  formAssetAccount.value = preferredAssetAccountId()
  formAccumAccount.value = preferredAssetAccountId()
  formExpenseAccount.value = preferredExpenseAccountId()
  formError.value = ''
  formOpen.value = true
}

function closeForm(): void {
  formOpen.value = false
  formError.value = ''
}

function buildPayload(): AssetWritePayload | null {
  formError.value = ''
  if (!formName.value.trim()) {
    formError.value = t('assetsRequiredName')
    return null
  }
  if (!formAssetAccount.value || !formAccumAccount.value || !formExpenseAccount.value) {
    formError.value = t('assetsRequiredAccounts')
    return null
  }
  const acquired = formAcquired.value.trim()
  const inService = formInService.value.trim()
  if (
    !/^\d{4}-\d{2}-\d{2}$/.test(acquired) ||
    (inService !== '' && !/^\d{4}-\d{2}-\d{2}$/.test(inService))
  ) {
    formError.value = t('assetsRequiredDate')
    return null
  }
  const cost = parseDecimalToCents(formCost.value)
  const salvage = formSalvage.value.trim() === '' ? 0 : parseDecimalToCents(formSalvage.value)
  const life = Number(String(formLife.value).trim())
  if (cost === null || cost <= 0 || salvage === null || salvage < 0 || cost < salvage) {
    formError.value = t('assetsInvalidAmount')
    return null
  }
  if (!Number.isInteger(life) || life <= 0 || life > 1200) {
    formError.value = t('assetsRequiredLife')
    return null
  }
  const payload: AssetWritePayload = {
    name: formName.value.trim(),
    asset_account_id: formAssetAccount.value,
    accum_depreciation_account_id: formAccumAccount.value,
    depreciation_expense_account_id: formExpenseAccount.value,
    acquired_date: acquired,
    cost_cents: cost,
    salvage_value_cents: salvage,
    useful_life_months: life,
  }
  if (formNumber.value.trim()) {
    payload.asset_no = formNumber.value.trim()
  }
  if (inService !== '') {
    payload.in_service_date = inService
  }
  return payload
}

async function saveAsset(): Promise<void> {
  const payload = buildPayload()
  if (!payload) {
    return
  }
  await perform(async () => {
    const result = await api.createAsset(slug.value, payload)
    statusText.value = t('assetsCreated', { no: result.asset_no })
    closeForm()
    await refreshAssets()
  })
}

async function openDepreciation(asset: AssetSummary, leaseHeld = false): Promise<void> {
  if (!leaseHeld) {
    const claimed = await claimAssetLock(asset, 'depreciate')
    if (!claimed) {
      return
    }
  }
  disposalAsset.value = null
  errorText.value = ''
  statusText.value = ''
  depreciationError.value = ''
  depreciationAsset.value = asset
  depreciationPeriod.value = todayDateString().slice(0, 7)
}

function closeDepreciation(): void {
  depreciationAsset.value = null
  depreciationError.value = ''
  void lock.release()
}

async function postDepreciation(): Promise<void> {
  const asset = depreciationAsset.value
  if (!asset) {
    return
  }
  depreciationError.value = ''
  const period = depreciationPeriod.value.trim()
  if (!/^\d{4}-\d{2}$/.test(period)) {
    depreciationError.value = t('assetsRequiredPeriod')
    return
  }
  await perform(async () => {
    const result = await api.depreciateAsset(slug.value, asset.id, period, lock.credentials.value)
    statusText.value = result.already_posted
      ? t('assetsAlreadyPosted', { period: result.period })
      : t('assetsDepreciated', {
          amount: formatCents(result.amount_cents),
          period: result.period,
        })
    closeDepreciation()
    await refreshAssets()
  })
}

async function openDisposal(asset: AssetSummary, leaseHeld = false): Promise<void> {
  if (!leaseHeld) {
    const claimed = await claimAssetLock(asset, 'dispose')
    if (!claimed) {
      return
    }
  }
  depreciationAsset.value = null
  errorText.value = ''
  statusText.value = ''
  disposalError.value = ''
  disposalAsset.value = asset
  disposalDate.value = todayDateString()
  disposalProceeds.value = ''
  disposalProceedsAccount.value = preferredAssetAccountId()
  disposalGainLossAccount.value = preferredExpenseAccountId()
  disposalMemo.value = ''
}

function closeDisposal(): void {
  disposalAsset.value = null
  disposalError.value = ''
  void lock.release()
}

async function claimAssetLock(asset: AssetSummary, action: 'depreciate' | 'dispose'): Promise<boolean> {
  errorText.value = ''
  statusText.value = ''
  pendingAsset.value = asset
  pendingAction.value = action
  const claimed = await lock.begin(slug.value, 'assets', asset.record_id ?? '')
  if (!claimed) {
    return false
  }
  pendingAsset.value = null
  pendingAction.value = null
  return true
}

async function takeOverAssetLock(): Promise<void> {
  const asset = pendingAsset.value
  const action = pendingAction.value
  if (!asset || !action) {
    return
  }
  const claimed = await lock.takeOver(slug.value, 'assets', asset.record_id ?? '')
  if (!claimed) {
    return
  }
  pendingAsset.value = null
  pendingAction.value = null
  if (action === 'depreciate') {
    await openDepreciation(asset, true)
  } else {
    await openDisposal(asset, true)
  }
}

async function submitDisposal(): Promise<void> {
  const asset = disposalAsset.value
  if (!asset) {
    return
  }
  disposalError.value = ''
  if (!/^\d{4}-\d{2}-\d{2}$/.test(disposalDate.value.trim())) {
    disposalError.value = t('assetsRequiredDate')
    return
  }
  const proceeds =
    disposalProceeds.value.trim() === '' ? 0 : parseDecimalToCents(disposalProceeds.value)
  if (proceeds === null || proceeds < 0) {
    disposalError.value = t('assetsInvalidAmount')
    return
  }
  if (proceeds > 0 && !disposalProceedsAccount.value) {
    disposalError.value = t('assetsRequiredProceedsAccount')
    return
  }
  if (!disposalGainLossAccount.value) {
    disposalError.value = t('assetsRequiredGainLossAccount')
    return
  }
  await perform(async () => {
    const result = await api.disposeAsset(slug.value, asset.id, {
      disposal_date: disposalDate.value.trim(),
      proceeds_cents: proceeds,
      ...(disposalProceedsAccount.value
        ? { proceeds_account_id: disposalProceedsAccount.value }
        : {}),
      gain_loss_account_id: disposalGainLossAccount.value as number,
      ...(disposalMemo.value.trim() ? { memo: disposalMemo.value.trim() } : {}),
    }, lock.credentials.value)
    statusText.value = t('assetsDisposalDone', {
      name: result.asset.name || asset.name,
      amount: formatCents(result.gain_loss_cents),
    })
    closeDisposal()
    await refreshAssets()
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
        <h1 class="mt-1 text-2xl font-semibold">{{ t('assetsTitle') }}</h1>
        <p class="mt-2 max-w-2xl text-sm text-muted-foreground">{{ t('assetsIntro') }}</p>
      </div>
      <button
        type="button"
        data-testid="new-asset"
        class="inline-flex h-10 items-center justify-center rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground disabled:opacity-60"
        :disabled="busy"
        @click="openCreate"
      >
        {{ t('assetsNew') }}
      </button>
    </div>

    <div class="mt-4 space-y-3">
      <Notice v-if="loadError" kind="error" :message="loadError" />
      <Notice v-if="errorText" kind="error" :message="errorText" />
      <Notice v-if="statusText" kind="status" :message="statusText" />
      <div
        v-if="lock.blocked.value || lock.state.value === 'lost'"
        class="rounded-lg border border-amber-300 bg-amber-50 px-4 py-3 text-sm text-amber-900"
        data-testid="asset-lock-banner"
      >
        <p class="font-medium">{{ t('editLockHeldTitle') }}</p>
        <p class="mt-1">{{ lock.message.value || t('editLockExpired') }}</p>
        <button
          v-if="lock.blocked.value"
          type="button"
          class="mt-3 inline-flex h-9 items-center rounded-md border border-amber-400 px-3 text-sm font-medium"
          data-testid="asset-take-over"
          @click="takeOverAssetLock"
        >
          {{ t('editLockTakeOver') }}
        </button>
      </div>
    </div>

    <form
      v-if="formOpen"
      class="mt-6 rounded-lg border border-border bg-card p-5"
      data-testid="asset-form"
      @submit.prevent="saveAsset"
    >
      <h2 class="text-lg font-semibold">{{ t('assetsFormHeading') }}</h2>
      <Notice v-if="formError" kind="error" :message="formError" class="mt-3" />
      <div class="mt-4 grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
        <div>
          <label class="text-sm font-medium" for="asset-name">{{ t('assetsName') }}</label>
          <input
            id="asset-name"
            v-model="formName"
            data-testid="asset-name"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            type="text"
            autocomplete="off"
          />
        </div>
        <div>
          <label class="text-sm font-medium" for="asset-number">{{ t('assetsNumber') }}</label>
          <input
            id="asset-number"
            v-model="formNumber"
            data-testid="asset-number"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            type="text"
            autocomplete="off"
            :placeholder="t('assetsNumberHint')"
          />
        </div>
        <div>
          <label class="text-sm font-medium" for="asset-life">{{ t('assetsUsefulLife') }}</label>
          <input
            id="asset-life"
            v-model="formLife"
            data-testid="asset-life"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            type="number"
            min="1"
            max="1200"
          />
        </div>
        <div>
          <label class="text-sm font-medium" for="asset-acquired">{{ t('assetsAcquiredDate') }}</label>
          <input
            id="asset-acquired"
            v-model="formAcquired"
            data-testid="asset-acquired"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            type="date"
          />
        </div>
        <div>
          <label class="text-sm font-medium" for="asset-in-service">{{ t('assetsInServiceDate') }}</label>
          <input
            id="asset-in-service"
            v-model="formInService"
            data-testid="asset-in-service"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            type="date"
          />
        </div>
        <div>
          <label class="text-sm font-medium" for="asset-cost">{{ t('assetsCost') }}</label>
          <input
            id="asset-cost"
            v-model="formCost"
            data-testid="asset-cost"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2 text-right font-mono"
            type="text"
            inputmode="decimal"
          />
        </div>
        <div>
          <label class="text-sm font-medium" for="asset-salvage">{{ t('assetsSalvage') }}</label>
          <input
            id="asset-salvage"
            v-model="formSalvage"
            data-testid="asset-salvage"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2 text-right font-mono"
            type="text"
            inputmode="decimal"
          />
        </div>
        <div>
          <label class="text-sm font-medium" for="asset-account">{{ t('assetsAssetAccount') }}</label>
          <select
            id="asset-account"
            v-model.number="formAssetAccount"
            data-testid="asset-account"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
          >
            <option :value="null">{{ t('assetsAccountPlaceholder') }}</option>
            <option v-for="account in assetAccounts" :key="account.id" :value="account.id">
              {{ accountOptionLabel(account) }}
            </option>
          </select>
        </div>
        <div>
          <label class="text-sm font-medium" for="asset-accum-account">{{ t('assetsAccumAccount') }}</label>
          <select
            id="asset-accum-account"
            v-model.number="formAccumAccount"
            data-testid="asset-accum-account"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
          >
            <option :value="null">{{ t('assetsAccountPlaceholder') }}</option>
            <option v-for="account in assetAccounts" :key="account.id" :value="account.id">
              {{ accountOptionLabel(account) }}
            </option>
          </select>
        </div>
        <div>
          <label class="text-sm font-medium" for="asset-expense-account">{{ t('assetsExpenseAccount') }}</label>
          <select
            id="asset-expense-account"
            v-model.number="formExpenseAccount"
            data-testid="asset-expense-account"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
          >
            <option :value="null">{{ t('assetsAccountPlaceholder') }}</option>
            <option v-for="account in expenseAccounts" :key="account.id" :value="account.id">
              {{ accountOptionLabel(account) }}
            </option>
          </select>
        </div>
      </div>
      <div class="mt-5 flex flex-wrap gap-2">
        <button
          type="submit"
          data-testid="save-asset"
          class="inline-flex h-10 items-center justify-center rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground disabled:opacity-60"
          :disabled="busy"
        >
          {{ t('assetsSave') }}
        </button>
        <button
          type="button"
          data-testid="cancel-asset"
          class="inline-flex h-10 items-center justify-center rounded-md border border-border bg-card px-4 text-sm font-medium"
          @click="closeForm"
        >
          {{ t('assetsCancel') }}
        </button>
      </div>
    </form>

    <form
      v-if="depreciationAsset"
      class="mt-6 rounded-lg border border-border bg-card p-5"
      data-testid="depreciation-form"
      @submit.prevent="postDepreciation"
    >
      <h2 class="text-lg font-semibold">
        {{ t('assetsDepreciateHeading', { name: depreciationAsset.name }) }}
      </h2>
      <p class="mt-1 text-sm text-muted-foreground">
        {{ t('assetsCost') }}:
        <span class="font-mono tabular-nums">{{ formatCents(depreciationAsset.cost_cents) }}</span>
        · {{ t('assetsColAccumDep') }}:
        <span class="font-mono tabular-nums">
          {{ formatCents(depreciationAsset.accumulated_depreciation_cents) }}
        </span>
      </p>
      <Notice v-if="depreciationError" kind="error" :message="depreciationError" class="mt-3" />
      <div class="mt-4 max-w-xs">
        <label class="text-sm font-medium" for="depreciation-period">{{ t('assetsPeriod') }}</label>
        <input
          id="depreciation-period"
          v-model="depreciationPeriod"
          data-testid="depreciation-period"
          class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
          type="month"
        />
      </div>
      <div class="mt-5 flex flex-wrap gap-2">
        <button
          type="submit"
          data-testid="post-depreciation"
          class="inline-flex h-10 items-center justify-center rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground disabled:opacity-60"
          :disabled="busy"
        >
          {{ t('assetsPostDepreciation') }}
        </button>
        <button
          type="button"
          data-testid="cancel-depreciation"
          class="inline-flex h-10 items-center justify-center rounded-md border border-border bg-card px-4 text-sm font-medium"
          @click="closeDepreciation"
        >
          {{ t('assetsCancel') }}
        </button>
      </div>
    </form>

    <form
      v-if="disposalAsset"
      class="mt-6 rounded-lg border border-destructive bg-card p-5"
      data-testid="disposal-form"
      @submit.prevent="submitDisposal"
    >
      <h2 class="text-lg font-semibold">
        {{ t('assetsDisposeHeading', { name: disposalAsset.name }) }}
      </h2>
      <p class="mt-1 text-sm text-muted-foreground">
        {{ t('assetsColNbv') }}:
        <span class="font-mono tabular-nums">{{ formatCents(netBookValue(disposalAsset)) }}</span>
      </p>
      <Notice v-if="disposalError" kind="error" :message="disposalError" class="mt-3" />
      <div class="mt-4 grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
        <div>
          <label class="text-sm font-medium" for="disposal-date">{{ t('assetsDisposalDate') }}</label>
          <input
            id="disposal-date"
            v-model="disposalDate"
            data-testid="disposal-date"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            type="date"
          />
        </div>
        <div>
          <label class="text-sm font-medium" for="disposal-proceeds">{{ t('assetsProceeds') }}</label>
          <input
            id="disposal-proceeds"
            v-model="disposalProceeds"
            data-testid="disposal-proceeds"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2 text-right font-mono"
            type="text"
            inputmode="decimal"
          />
        </div>
        <div>
          <label class="text-sm font-medium" for="disposal-proceeds-account">
            {{ t('assetsProceedsAccount') }}
          </label>
          <select
            id="disposal-proceeds-account"
            v-model.number="disposalProceedsAccount"
            data-testid="disposal-proceeds-account"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
          >
            <option :value="null">{{ t('assetsProceedsAccountNone') }}</option>
            <option v-for="account in assetAccounts" :key="account.id" :value="account.id">
              {{ accountOptionLabel(account) }}
            </option>
          </select>
        </div>
        <div>
          <label class="text-sm font-medium" for="disposal-gainloss-account">
            {{ t('assetsGainLossAccount') }}
          </label>
          <select
            id="disposal-gainloss-account"
            v-model.number="disposalGainLossAccount"
            data-testid="disposal-gainloss-account"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
          >
            <option :value="null">{{ t('assetsAccountPlaceholder') }}</option>
            <option v-for="account in expenseAccounts" :key="account.id" :value="account.id">
              {{ accountOptionLabel(account) }}
            </option>
          </select>
        </div>
        <div class="sm:col-span-2">
          <label class="text-sm font-medium" for="disposal-memo">{{ t('assetsDisposalMemo') }}</label>
          <input
            id="disposal-memo"
            v-model="disposalMemo"
            data-testid="disposal-memo"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            type="text"
            autocomplete="off"
          />
        </div>
      </div>
      <div class="mt-5 flex flex-wrap gap-2">
        <button
          type="submit"
          data-testid="confirm-disposal"
          class="inline-flex h-10 items-center justify-center rounded-md bg-destructive px-4 text-sm font-medium text-primary-foreground disabled:opacity-60"
          :disabled="busy"
        >
          {{ t('assetsDispose') }}
        </button>
        <button
          type="button"
          data-testid="cancel-disposal"
          class="inline-flex h-10 items-center justify-center rounded-md border border-border bg-card px-4 text-sm font-medium"
          @click="closeDisposal"
        >
          {{ t('assetsCancel') }}
        </button>
      </div>
    </form>

    <p v-if="loading" class="mt-6 text-sm text-muted-foreground">{{ t('assetsLoading') }}</p>

    <template v-else>
      <p
        v-if="!assets.length"
        class="mt-6 rounded-lg border border-border bg-card px-4 py-6 text-sm text-muted-foreground"
      >
        {{ t('assetsEmpty') }}
      </p>

      <div v-else class="mt-6 overflow-x-auto rounded-lg border border-border bg-card">
        <table class="w-full text-left text-sm" data-testid="asset-table">
          <thead class="bg-muted">
            <tr>
              <th class="px-3 py-2 font-medium">{{ t('assetsColNumber') }}</th>
              <th class="px-3 py-2 font-medium">{{ t('assetsColName') }}</th>
              <th class="px-3 py-2 font-medium">{{ t('assetsColAcquired') }}</th>
              <th class="px-3 py-2 font-medium">{{ t('assetsColInService') }}</th>
              <th class="px-3 py-2 text-right font-medium">{{ t('assetsColCost') }}</th>
              <th class="px-3 py-2 text-right font-medium">{{ t('assetsColAccumDep') }}</th>
              <th class="px-3 py-2 text-right font-medium">{{ t('assetsColNbv') }}</th>
              <th class="px-3 py-2 font-medium">{{ t('assetsColStatus') }}</th>
              <th class="px-3 py-2 font-medium">{{ t('assetsColActions') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="asset in assets"
              :key="asset.id"
              class="border-t border-border align-top"
              :data-testid="`asset-row-${asset.id}`"
            >
              <td class="px-3 py-2 font-medium">{{ asset.asset_no }}</td>
              <td class="px-3 py-2">{{ asset.name }}</td>
              <td class="px-3 py-2">{{ asset.acquired_date }}</td>
              <td class="px-3 py-2">{{ asset.in_service_date || '—' }}</td>
              <td class="px-3 py-2 text-right font-mono tabular-nums">
                {{ formatCents(asset.cost_cents) }}
              </td>
              <td class="px-3 py-2 text-right font-mono tabular-nums">
                {{ formatCents(asset.accumulated_depreciation_cents) }}
              </td>
              <td
                class="px-3 py-2 text-right font-mono tabular-nums"
                :data-testid="`asset-nbv-${asset.id}`"
              >
                {{ formatCents(netBookValue(asset)) }}
              </td>
              <td class="px-3 py-2">
                <span
                  :data-testid="`asset-status-${asset.id}`"
                  class="rounded-full px-2 py-0.5 text-xs font-medium"
                  :class="statusClass(asset.status)"
                >
                  {{ statusLabel(asset.status) }}
                </span>
              </td>
              <td class="px-3 py-2">
                <div class="flex flex-wrap gap-2">
                  <button
                    v-if="asset.status === 'active'"
                    type="button"
                    :data-testid="`depreciate-asset-${asset.id}`"
                    class="inline-flex h-8 items-center justify-center rounded-md bg-primary px-3 text-xs font-medium text-primary-foreground disabled:opacity-60"
                    :disabled="busy"
                    @click="openDepreciation(asset)"
                  >
                    {{ t('assetsDepreciate') }}
                  </button>
                  <button
                    v-if="asset.status === 'active' || asset.status === 'fully_depreciated'"
                    type="button"
                    :data-testid="`dispose-asset-${asset.id}`"
                    class="inline-flex h-8 items-center justify-center rounded-md border border-destructive px-3 text-xs font-medium text-destructive disabled:opacity-60"
                    :disabled="busy"
                    @click="openDisposal(asset)"
                  >
                    {{ t('assetsDisposeAction') }}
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
