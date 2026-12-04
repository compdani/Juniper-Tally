<script setup lang="ts">
import UiModal from '@/components/ui/UiModal.vue'
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { companyBySlug } from '@/auth/me'
import { cachedMe } from '@/auth/session'
import AppShell from '@/components/AppShell.vue'
import Notice from '@/components/Notice.vue'
import {
  QuickBooksApiError,
  quickBooksApi,
  type AccountSummary,
  type QuickBooksApi,
  type QuickBooksChartResult,
  type QuickBooksJob,
  type QuickBooksMode,
  type QuickBooksReplayResult,
  type QuickBooksRun,
  type QuickBooksSetupPayload,
  type QuickBooksSourceFormat,
  type QuickBooksSubledgerResult,
  type QuickBooksTrialBalanceResult,
  type ControlAccountsState,
} from '@/quickbooks/api'
import {
  PREVIEW_ROW_LIMIT,
  currentStepKey,
  defaultHistoryStartDate,
  displayCell,
  hasTemplate,
  humanizeKey,
  isOptionalStep,
  nextStepNumber,
  normalizePreview,
  previewColumns,
  stepNumber,
  stepState,
  summaryEntries,
  type NormalizedPreview,
} from '@/quickbooks/wizard'

const props = defineProps<{ api?: QuickBooksApi }>()

const api = props.api ?? quickBooksApi
const { t } = useI18n()
const route = useRoute()
const router = useRouter()

const slug = computed(() => (typeof route.params.company === 'string' ? route.params.company : ''))
const me = computed(() => cachedMe('staff'))
const company = computed(() => (me.value ? companyBySlug(me.value, slug.value) : undefined))
const requestedMode = computed<QuickBooksMode>(() =>
  route.query.mode === 'full_history' ? 'full_history' : 'opening_balance',
)

const STEP_LABEL_KEYS: Record<string, string> = {
  setup: 'quickbooksStepSetup',
  chart_of_accounts: 'quickbooksStepChart',
  confirm_control_accounts: 'quickbooksStepControlAccounts',
  customers: 'quickbooksStepCustomers',
  vendors: 'quickbooksStepVendors',
  items: 'quickbooksStepItems',
  open_invoices: 'quickbooksStepOpenInvoices',
  open_bills: 'quickbooksStepOpenBills',
  inventory_opening_balance: 'quickbooksStepInventory',
  fixed_assets: 'quickbooksStepFixedAssets',
  trial_balance: 'quickbooksStepTrialBalance',
  general_ledger: 'quickbooksStepGeneralLedger',
  review: 'quickbooksStepReview',
}

const run = ref<QuickBooksRun | null>(null)
const loading = ref(true)
const busy = ref(false)
const loadError = ref('')
const errorText = ref('')
const statusText = ref('')
const abandonConfirm = ref(false)
const rollbackConfirm = ref(false)
const lockAtHistoryStart = ref(false)
const replayJob = ref<QuickBooksJob | null>(null)
const replayJobId = ref('')
let replayTimer = 0

const replayRunning = computed(
  () => replayJob.value?.status === 'queued' || replayJob.value?.status === 'running',
)

const setup = reactive({
  mode: 'opening_balance' as QuickBooksMode,
  conversionDate: '',
  historyStartDate: '',
  openInvoicesOriginalDate: true,
  openBillsOriginalDate: true,
  sourceFormat: 'csv' as QuickBooksSourceFormat,
  autoCreateAccounts: false,
  linkContactNames: true,
  reconstructDocuments: false,
})

const controlState = ref<ControlAccountsState | null>(null)
const controlLoading = ref(false)
const mapping = reactive<Record<string, number | null>>({})

interface StepUiState {
  files: File[]
  accountTypesFile: File | null
  preview: NormalizedPreview | null
  committed: NormalizedPreview | null
}

const stepUi = reactive<Record<string, StepUiState>>({})

function uiFor(step: string): StepUiState {
  let state = stepUi[step]
  if (!state) {
    state = { files: [], accountTypesFile: null, preview: null, committed: null }
    stepUi[step] = state
  }
  return state
}

const steps = computed<readonly string[]>(() => run.value?.steps ?? [])
const active = computed(() => (run.value ? currentStepKey(run.value) : 'setup'))
const currentUi = computed(() => uiFor(active.value))
const previewResult = computed(() => currentUi.value.committed ?? currentUi.value.preview)
const previewRows = computed(() => previewResult.value?.rows.slice(0, PREVIEW_ROW_LIMIT) ?? [])
const previewRowTotal = computed(() => previewResult.value?.rows.length ?? 0)
const columns = computed(() => previewColumns(previewRows.value))
const templateDownloading = ref(false)
const canUpload = computed(() => currentUi.value.files.length > 0)

const candidates = computed(() =>
  (controlState.value?.candidates ?? [])
    .filter((account) => account.active)
    .slice()
    .sort((a, b) => a.code.localeCompare(b.code) || a.name.localeCompare(b.name)),
)

const reviewRows = computed(() =>
  steps.value.map((step) => ({ step, state: stepState(run.value, step) })),
)

const historyLockDate = computed(
  () => run.value?.history_start_date || setup.historyStartDate || '',
)

function stepLabel(step: string): string {
  const key = STEP_LABEL_KEYS[step]
  return key ? t(key) : humanizeKey(step)
}

function statusLabel(state: 'committed' | 'skipped' | 'pending'): string {
  switch (state) {
    case 'committed':
      return t('quickbooksStepStatusCommitted')
    case 'skipped':
      return t('quickbooksStepStatusSkipped')
    default:
      return t('quickbooksStepStatusPending')
  }
}

function describe(err: unknown): string {
  if (err instanceof QuickBooksApiError) {
    if (err.status === 0) {
      return t('quickbooksNetworkError')
    }
    return err.message || t('quickbooksUnexpectedError')
  }
  if (err instanceof Error && err.message) {
    return err.message
  }
  return t('quickbooksUnexpectedError')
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

function seedSetup(next: QuickBooksRun): void {
  setup.mode = next.mode
  setup.conversionDate = next.conversion_date
  setup.historyStartDate = defaultHistoryStartDate(next)
  setup.openInvoicesOriginalDate = next.open_invoices_use_original_date
  setup.openBillsOriginalDate = next.open_bills_use_original_date
  setup.sourceFormat = next.source_format === 'iif' ? 'iif' : 'csv'
  setup.autoCreateAccounts = next.auto_create_accounts
  setup.linkContactNames = next.link_contact_names
  setup.reconstructDocuments = next.reconstruct_documents
}

async function loadControlAccounts(force = false): Promise<void> {
  if (controlState.value && !force) {
    return
  }
  controlLoading.value = true
  try {
    const state = await api.getControlAccounts(slug.value)
    controlState.value = state
    for (const role of state.roles) {
      mapping[role.key] = state.mapping[role.key]?.id ?? null
    }
  } catch (err) {
    errorText.value = describe(err)
  } finally {
    controlLoading.value = false
  }
}

async function ensureStepData(step: string): Promise<void> {
  if (step === 'confirm_control_accounts') {
    await loadControlAccounts()
  }
}

async function load(): Promise<void> {
  loading.value = true
  loadError.value = ''
  try {
    const loaded = await api.startOrResumeRun(slug.value, { mode: requestedMode.value })
    run.value = loaded
    seedSetup(loaded)
    await ensureStepData(currentStepKey(loaded))
    if (loaded.current_step > 1) {
      statusText.value = t('quickbooksResumed', {
        step: stepLabel(currentStepKey(loaded)),
      })
    }
    resumeReplay(loaded)
  } catch (err) {
    loadError.value = describe(err)
  } finally {
    loading.value = false
  }
}

/** Resume polling after a reload from the run's stored general-ledger step. */
function resumeReplay(loaded: QuickBooksRun): void {
  const step = loaded.step_results?.general_ledger
  const jobID = typeof step?.job_id === 'string' ? step.job_id : ''
  if (!jobID) {
    return
  }
  if (step?.status === 'queued' || step?.status === 'running') {
    replayJobId.value = jobID
    statusText.value = t('quickbooksReplayProgress', {
      done: typeof step.progress === 'number' ? step.progress : 0,
      total: '…',
    })
    scheduleReplayPoll(0)
    return
  }
  if (step?.status === 'failed' && typeof step.message === 'string') {
    errorText.value = step.message
  }
}

function stopReplayPoll(): void {
  if (replayTimer) {
    window.clearTimeout(replayTimer)
    replayTimer = 0
  }
}

function scheduleReplayPoll(delay = 1500): void {
  stopReplayPoll()
  if (!replayJobId.value) {
    return
  }
  replayTimer = window.setTimeout(() => {
    void pollReplay()
  }, delay)
}

async function pollReplay(): Promise<void> {
  const id = replayJobId.value
  if (!id) {
    return
  }
  try {
    const job = await api.getReplayJob(slug.value, id)
    replayJob.value = job
    if (job.status === 'queued' || job.status === 'running') {
      statusText.value = t('quickbooksReplayProgress', {
        done: job.progress_done,
        total: job.progress_total || '…',
      })
      scheduleReplayPoll()
      return
    }
    stopReplayPoll()
    const state = uiFor('general_ledger')
    if (job.status === 'completed') {
      if (job.result) {
        state.committed = normalizePreview(job.result)
      }
      await refreshRun()
      statusText.value = t('quickbooksCommitted', { step: stepLabel('general_ledger') })
    } else if (job.status === 'failed') {
      errorText.value = job.last_error || t('quickbooksReplayFailed')
      await refreshRun()
    } else {
      statusText.value = t('quickbooksReplayCanceled')
      state.committed = null
      state.preview = null
      await refreshRun()
    }
  } catch (err) {
    stopReplayPoll()
    errorText.value = describe(err)
  }
}

async function refreshRun(): Promise<void> {
  const next = await api.startOrResumeRun(slug.value)
  run.value = next
  seedSetup(next)
}

async function cancelReplay(): Promise<void> {
  const id = replayJobId.value
  if (!id) {
    return
  }
  try {
    replayJob.value = await api.cancelReplayJob(slug.value, id)
    stopReplayPoll()
    statusText.value = t('quickbooksReplayCanceled')
    const state = uiFor('general_ledger')
    state.committed = null
    state.preview = null
    await refreshRun()
  } catch (err) {
    errorText.value = describe(err)
  }
}

async function startReplay(): Promise<void> {
  const state = uiFor('general_ledger')
  const first = state.files[0]
  if (!first) {
    throw new QuickBooksApiError(0, t('quickbooksFileRequired'))
  }
  stopReplayPoll()
  replayJob.value = null
  const job = await api.startGeneralLedgerReplay(slug.value, {
    files: state.files,
    accountTypesFile: state.accountTypesFile,
    sourceFormat: setup.sourceFormat,
    autoCreateAccounts: setup.autoCreateAccounts,
    linkContactNames: setup.linkContactNames,
    reconstructDocuments: setup.reconstructDocuments,
  })
  replayJobId.value = job.id
  replayJob.value = job
  statusText.value = t('quickbooksReplayProgress', { done: 0, total: '…' })
  scheduleReplayPoll(0)
}

async function selectStep(step: string): Promise<void> {
  const current = run.value
  if (!current || busy.value || step === active.value) {
    return
  }
  const target = stepNumber(current, step, current.mode)
  await perform(async () => {
    run.value = await api.jumpToStep(slug.value, target)
    await ensureStepData(step)
  })
}

async function onModeChange(event: Event): Promise<void> {
  const next = (event.target as HTMLInputElement).value as QuickBooksMode
  const current = run.value
  if (!current || next === current.mode) {
    return
  }
  if (!current.is_fresh) {
    seedSetup(current)
    return
  }
  const ok = await perform(async () => {
    const updated = await api.updateSetup(slug.value, { mode: next })
    run.value = updated
    seedSetup(updated)
  })
  if (!ok && run.value) {
    seedSetup(run.value)
  }
}

async function saveSetup(): Promise<void> {
  const current = run.value
  if (!current) {
    return
  }
  const payload: QuickBooksSetupPayload =
    setup.mode === 'full_history'
      ? {
          mode: 'full_history',
          history_start_date: setup.historyStartDate,
          source_format: setup.sourceFormat,
          auto_create_accounts: setup.autoCreateAccounts,
          link_contact_names: setup.linkContactNames,
          reconstruct_documents: setup.reconstructDocuments,
        }
      : {
          mode: 'opening_balance',
          conversion_date: setup.conversionDate,
          open_invoices_use_original_date: setup.openInvoicesOriginalDate,
          open_bills_use_original_date: setup.openBillsOriginalDate,
        }

  await perform(async () => {
    await api.updateSetup(slug.value, payload)
    const next = await api.jumpToStep(slug.value, 2)
    run.value = next
    seedSetup(next)
    await ensureStepData(currentStepKey(next))
  })
}

async function saveControlAccounts(): Promise<void> {
  const current = run.value
  if (!current || !controlState.value) {
    return
  }
  await perform(async () => {
    const chosen: Record<string, number> = {}
    for (const role of controlState.value?.roles ?? []) {
      const id = mapping[role.key]
      if (typeof id === 'number') {
        chosen[role.key] = id
      }
    }
    controlState.value = await api.saveControlAccounts(slug.value, chosen)
    run.value = await api.jumpToStep(
      slug.value,
      nextStepNumber(current, 'confirm_control_accounts'),
    )
    statusText.value = t('quickbooksControlSaved')
  })
}

function onFilesChange(event: Event): void {
  const input = event.target as HTMLInputElement
  const state = uiFor(active.value)
  state.files = input.files ? Array.from(input.files) : []
  state.preview = null
  state.committed = null
  errorText.value = ''
}

function onAccountTypesChange(event: Event): void {
  const input = event.target as HTMLInputElement
  const state = uiFor(active.value)
  state.accountTypesFile = input.files?.[0] ?? null
}

function acceptFor(step: string): string {
  if (step === 'general_ledger' && setup.sourceFormat === 'iif') {
    return '.iif,.csv,text/plain,text/csv'
  }
  return '.csv,text/csv'
}

async function downloadTemplate(): Promise<void> {
  if (templateDownloading.value) {
    return
  }
  errorText.value = ''
  templateDownloading.value = true
  try {
    const { blob, filename } = await api.downloadTemplate(slug.value, active.value)
    const url = URL.createObjectURL(blob)
    const anchor = document.createElement('a')
    anchor.href = url
    anchor.download = filename
    document.body.appendChild(anchor)
    anchor.click()
    anchor.remove()
    setTimeout(() => URL.revokeObjectURL(url), 1000)
  } catch (err) {
    errorText.value = describe(err)
  } finally {
    templateDownloading.value = false
  }
}

function uploadResult(
  step: string,
  mode: 'preview' | 'commit',
): Promise<
  | QuickBooksChartResult
  | QuickBooksTrialBalanceResult
  | QuickBooksReplayResult
  | QuickBooksSubledgerResult
> {
  const state = uiFor(step)
  const first = state.files[0]
  if (!first) {
    throw new QuickBooksApiError(0, t('quickbooksFileRequired'))
  }
  if (step === 'chart_of_accounts') {
    return api.uploadChart(slug.value, mode, first)
  }
  if (step === 'trial_balance') {
    return api.uploadTrialBalance(slug.value, mode, setup.conversionDate, first)
  }
  if (step === 'general_ledger') {
    return api.uploadGeneralLedger(slug.value, mode, {
      files: state.files,
      accountTypesFile: state.accountTypesFile,
      sourceFormat: setup.sourceFormat,
      autoCreateAccounts: setup.autoCreateAccounts,
      linkContactNames: setup.linkContactNames,
      reconstructDocuments: setup.reconstructDocuments,
    })
  }
  const form = new FormData()
  form.append('file', first)
  if (
    step === 'open_invoices' ||
    step === 'open_bills' ||
    step === 'inventory_opening_balance' ||
    step === 'fixed_assets'
  ) {
    const convDate = setup.conversionDate || setup.historyStartDate
    if (convDate) {
      form.append('conversion_date', convDate)
    }
    if (step === 'open_invoices') {
      form.append('use_original_date', setup.openInvoicesOriginalDate ? '1' : '0')
    } else if (step === 'open_bills') {
      form.append('use_original_date', setup.openBillsOriginalDate ? '1' : '0')
    }
  }
  return api.uploadSubledgerStep(slug.value, step, mode, form)
}

async function upload(mode: 'preview' | 'commit'): Promise<void> {
  const step = active.value
  const state = uiFor(step)
  if (state.files.length === 0) {
    errorText.value = t('quickbooksFileRequired')
    return
  }
  await perform(async () => {
    if (mode === 'commit' && step === 'general_ledger') {
      await startReplay()
      return
    }
    const result = normalizePreview(await uploadResult(step, mode))
    state.preview = result
    if (mode === 'commit') {
      state.committed = result
      if (result.errors.length) {
        errorText.value = t('quickbooksCommitHasErrors')
      } else {
        statusText.value = t('quickbooksCommitted', { step: stepLabel(step) })
      }
      const refreshed = await api.startOrResumeRun(slug.value)
      run.value = refreshed
      seedSetup(refreshed)
    }
  })
}

async function previewUpload(): Promise<void> {
  await upload('preview')
}

async function commitUpload(): Promise<void> {
  await upload('commit')
}

async function skipCurrentStep(): Promise<void> {
  const current = run.value
  if (!current) {
    return
  }
  const step = active.value
  await perform(async () => {
    const next = await api.skipStep(slug.value, step)
    run.value = next
    statusText.value = t('quickbooksSkipped', { step: stepLabel(step) })
    await ensureStepData(currentStepKey(next))
  })
}

async function finalizeRun(): Promise<void> {
  const current = run.value
  if (!current) {
    return
  }
  await perform(async () => {
    const lock = current.mode === 'opening_balance' ? true : lockAtHistoryStart.value
    const updated = await api.finalizeRun(slug.value, lock)
    run.value = updated
    statusText.value =
      updated.status === 'completed' ? t('quickbooksRunCompleted') : t('quickbooksFinalized')
  })
}

async function rollback(): Promise<void> {
  await perform(async () => {
    const result = await api.rollbackFullHistory(slug.value)
    rollbackConfirm.value = false
    statusText.value = t('quickbooksRolledBack', { count: result.removed_journal_entries })
    const next = await api.startOrResumeRun(slug.value)
    run.value = next
    seedSetup(next)
  })
}

async function abandon(): Promise<void> {
  await perform(async () => {
    await api.abandonRun(slug.value)
    abandonConfirm.value = false
    await router.push({ name: 'staff-home', params: { company: slug.value } })
  })
}

function finishLater(): void {
  void router.push({ name: 'staff-home', params: { company: slug.value } })
}

function candidateLabel(account: AccountSummary): string {
  return `${account.code} — ${account.name}`
}

onMounted(load)
onBeforeUnmount(stopReplayPoll)
</script>

<template>
  <AppShell>
    <div class="flex flex-wrap items-start justify-between gap-4">
      <div>
        <p v-if="company" class="text-sm text-muted-foreground">{{ company.name }}</p>
        <h1 class="mt-1 text-2xl leading-tight font-semibold tracking-tight">{{ t('quickbooksImportTitle') }}</h1>
        <p class="mt-2 max-w-2xl text-sm text-muted-foreground">{{ t('quickbooksImportIntro') }}</p>
      </div>

    </div>

    <fieldset v-if="run" class="mt-5">
      <legend class="sr-only">{{ t('quickbooksMode') }}</legend>
      <div class="flex flex-wrap gap-2">
        <label
          v-for="mode in (['opening_balance', 'full_history'] as const)"
          :key="mode"
          class="ui-button ui-button-sm cursor-pointer focus-within:outline-2 has-[:disabled]:cursor-default has-[:disabled]:opacity-60"
          :class="setup.mode === mode ? 'ui-button-primary' : 'ui-button-ghost'"
        >
          <input
            v-model="setup.mode"
            type="radio"
            :value="mode"
            class="sr-only"
            :disabled="!run.is_fresh || busy"
            @change="onModeChange"
          />
          {{ t(mode === 'opening_balance' ? 'quickbooksModeOpening' : 'quickbooksModeFull') }}
        </label>
      </div>
      <p class="mt-2 text-xs text-muted-foreground">{{ setup.mode === 'full_history' ? 'Replay historical transactions from a QuickBooks Desktop Journal CSV.' : 'Import balances as of a conversion date, then lock the books.' }}</p>
      <p v-if="!run.is_fresh" class="mt-2 text-sm text-muted-foreground">{{ t('quickbooksModeLocked') }}</p>
    </fieldset>

    <UiModal :open="abandonConfirm" label="Abandon migration" @close="abandonConfirm = false">
      <div v-if="abandonConfirm" class="p-5">
        <h2 class="mb-2 text-lg font-semibold">Abandon migration</h2>
        <p class="text-sm font-medium">{{ setup.mode === 'full_history' ? 'Replayed transaction history will be removed.' : 'Already-imported data stays in the company.' }}</p>
        <div class="mt-3 flex flex-wrap gap-2">
          <button
            type="button"
            data-testid="abandon-confirm"
            class="ui-button ui-button-danger"
            :disabled="busy"
            @click="abandon"
          >
            {{ t('quickbooksAbandonYes') }}
          </button>
          <button
            type="button"
            class="ui-button ui-button-outline"
            @click="abandonConfirm = false"
          >
            {{ t('quickbooksAbandonNo') }}
          </button>
        </div>
      </div>
    </UiModal>

    <div class="mt-4 space-y-3">
      <Notice v-if="loadError" kind="error" :message="loadError" />
      <Notice v-if="errorText" kind="error" :message="errorText" />
      <Notice v-if="statusText" kind="status" :message="statusText" />
    </div>

    <p v-if="loading" class="mt-6 text-sm text-muted-foreground">{{ t('quickbooksLoading') }}</p>

    <div v-else-if="run" class="mt-6 grid gap-6 lg:grid-cols-[18rem_minmax(0,1fr)]">
      <nav :aria-label="t('quickbooksStepsNav')">
        <ol class="ui-card space-y-1 bg-card p-3" data-testid="step-nav">
          <li v-for="(step, index) in steps" :key="step">
            <button
              type="button"
              class="flex w-full items-center justify-between gap-2 rounded-md px-3 py-2 text-left text-sm hover:bg-muted disabled:opacity-60"
              :class="active === step ? 'bg-muted font-semibold' : ''"
              :aria-current="active === step ? 'step' : undefined"
              :disabled="busy"
              @click="selectStep(step)"
            >
              <span class="inline-flex min-w-0 items-center gap-2">
                <span class="grid size-6 shrink-0 place-items-center rounded-full border border-border text-xs tabular-nums" aria-hidden="true"
                  :class="{ 'border-positive bg-positive-bg text-positive': ['committed', 'skipped'].includes(stepState(run, step)) }"
                >{{ ['committed', 'skipped'].includes(stepState(run, step)) ? '✓' : index + 1 }}</span>
                {{ stepLabel(step) }}
              </span>
              <span
                v-if="stepState(run, step) === 'committed'"
                class="rounded-full bg-positive-bg px-2 py-0.5 text-xs text-positive"
              >
                {{ t('quickbooksStepStatusCommitted') }}
              </span>
              <span
                v-else-if="stepState(run, step) === 'skipped'"
                class="rounded-full bg-muted px-2 py-0.5 text-xs text-muted-foreground"
              >
                {{ t('quickbooksStepStatusSkipped') }}
              </span>
            </button>
          </li>
        </ol>
        <div class="mt-4 flex flex-wrap gap-2">
          <button
            type="button"
            data-testid="finish-later"
            class="ui-button ui-button-ghost ui-button-sm"
            @click="finishLater"
          >
            {{ t('quickbooksFinishLater') }}
          </button>
          <button
            type="button"
            data-testid="abandon"
            class="ui-button ui-button-ghost ui-button-sm"
            @click="abandonConfirm = true"
          >
            {{ t('quickbooksAbandon') }}
          </button>
        </div>
      </nav>

      <section class="ui-card bg-card p-5" :aria-labelledby="'wizard-step-heading'">
        <h2 id="wizard-step-heading" class="text-lg font-semibold">{{ stepLabel(active) }}</h2>

        <!-- Setup -->
        <div v-if="active === 'setup'">
          <p class="mt-2 text-sm text-muted-foreground">{{ t('quickbooksSetupIntro') }}</p>
          <form class="mt-4 space-y-5" @submit.prevent="saveSetup">


            <fieldset v-if="setup.mode === 'opening_balance'" class="space-y-3">
              <legend class="text-sm font-medium">{{ t('quickbooksOpeningOptions') }}</legend>
              <div>
                <label class="text-sm font-medium" for="conversion-date">{{ t('quickbooksConversionDate') }}</label>
                <input
                  id="conversion-date"
                  v-model="setup.conversionDate"
                  class="ui-field mt-1 px-3 py-2"
                  type="date"
                  required
                />
              </div>
              <label class="flex items-center gap-2 text-sm">
                <input v-model="setup.openInvoicesOriginalDate" type="checkbox" />
                {{ t('quickbooksOpenInvoicesOriginalDate') }}
              </label>
              <label class="flex items-center gap-2 text-sm">
                <input v-model="setup.openBillsOriginalDate" type="checkbox" />
                {{ t('quickbooksOpenBillsOriginalDate') }}
              </label>
            </fieldset>

            <fieldset v-else class="space-y-3">
              <legend class="text-sm font-medium">{{ t('quickbooksHistoryOptions') }}</legend>
              <div>
                <label class="text-sm font-medium" for="history-start-date">{{ t('quickbooksHistoryStartDate') }}</label>
                <input
                  id="history-start-date"
                  v-model="setup.historyStartDate"
                  class="ui-field mt-1 px-3 py-2"
                  type="date"
                />
              </div>
              <div>
                <label class="text-sm font-medium" for="source-format">{{ t('quickbooksSourceFormat') }}</label>
                <select
                  id="source-format"
                  v-model="setup.sourceFormat"
                  class="ui-field mt-1 px-3 py-2"
                >
                  <option value="csv">{{ t('quickbooksSourceCsv') }}</option>
                  <option value="iif">{{ t('quickbooksSourceIif') }}</option>
                </select>
              </div>
              <label class="flex items-center gap-2 text-sm">
                <input v-model="setup.autoCreateAccounts" type="checkbox" />
                {{ t('quickbooksAutoCreateAccounts') }}
              </label>
              <label class="flex items-center gap-2 text-sm">
                <input v-model="setup.linkContactNames" type="checkbox" />
                {{ t('quickbooksLinkContactNames') }}
              </label>
              <label class="flex items-center gap-2 text-sm">
                <input v-model="setup.reconstructDocuments" type="checkbox" />
                {{ t('quickbooksReconstructDocuments') }}
              </label>
            </fieldset>

            <button
              type="submit"
              data-testid="save-setup"
              class="ui-button ui-button-primary"
              :disabled="busy"
            >
              {{ t('quickbooksSaveContinue') }}
            </button>
          </form>
        </div>

        <!-- Control accounts -->
        <div v-else-if="active === 'confirm_control_accounts'">
          <p class="mt-2 text-sm text-muted-foreground">{{ t('quickbooksControlIntro') }}</p>
          <p v-if="controlLoading" class="mt-4 text-sm text-muted-foreground">{{ t('loading') }}</p>
          <form v-else-if="controlState" class="mt-4 space-y-4" @submit.prevent="saveControlAccounts">
            <div
              v-for="role in controlState.roles"
              :key="role.key"
              class="grid gap-1 sm:grid-cols-[minmax(0,1fr)_16rem] sm:items-center sm:gap-4"
            >
              <label class="text-sm font-medium" :for="`control-${role.key}`">
                {{ role.label }}
                <span class="block text-xs font-normal text-muted-foreground">{{ role.description }}</span>
              </label>
              <select
                :id="`control-${role.key}`"
                v-model="mapping[role.key]"
                class="ui-field px-3 py-2 text-sm"
                :data-role="role.key"
              >
                <option :value="null">{{ t('quickbooksControlNone') }}</option>
                <option v-for="candidate in candidates" :key="candidate.id" :value="candidate.id">
                  {{ candidateLabel(candidate) }}
                </option>
              </select>
            </div>
            <button
              type="submit"
              data-testid="save-control-accounts"
              class="ui-button ui-button-primary"
              :disabled="busy"
            >
              {{ t('quickbooksControlSave') }}
            </button>
          </form>
        </div>

        <!-- Review -->
        <div v-else-if="active === 'review'">
          <p class="mt-2 text-sm text-muted-foreground">{{ t('quickbooksReviewIntro') }}</p>
          <ul class="mt-4 divide-y divide-border rounded-md border border-border">
            <li
              v-for="item in reviewRows"
              :key="item.step"
              class="flex items-center justify-between gap-4 px-4 py-2 text-sm"
            >
              <span>{{ stepLabel(item.step) }}</span>
              <span
                class="text-xs"
                :class="{
                  'text-positive': item.state === 'committed',
                  'text-muted-foreground': item.state !== 'committed',
                }"
              >
                {{ statusLabel(item.state) }}
              </span>
            </li>
          </ul>

          <div v-if="run.mode === 'opening_balance'" class="mt-5 space-y-3">
            <p class="text-sm">
              {{ t('quickbooksOpeningFinalize', { date: run.conversion_date }) }}
            </p>
            <button
              type="button"
              data-testid="finalize"
              class="ui-button ui-button-primary"
              :disabled="busy || run.status === 'completed'"
              @click="finalizeRun"
            >
              {{ t('quickbooksFinalizeLock') }}
            </button>
          </div>

          <div v-else class="mt-5 space-y-4">
            <label class="flex items-start gap-2 text-sm">
              <input
                v-model="lockAtHistoryStart"
                data-testid="lock-history"
                type="checkbox"
                class="mt-0.5"
                :disabled="run.status === 'completed'"
              />
              <span>{{ t('quickbooksLockHistory', { date: historyLockDate }) }}</span>
            </label>
            <div class="flex flex-wrap gap-2">
              <button
                type="button"
                data-testid="finalize"
                class="ui-button ui-button-primary"
                :disabled="busy || run.status === 'completed'"
                @click="finalizeRun"
              >
                {{ t('quickbooksFinalize') }}
              </button>
              <button
                type="button"
                data-testid="rollback"
                class="inline-flex h-10 items-center justify-center rounded-md border border-destructive px-4 text-sm font-medium text-destructive hover:bg-danger-bg"
                :disabled="busy"
                @click="rollbackConfirm = true"
              >
                {{ t('quickbooksRollback') }}
              </button>
            </div>
            <div v-if="rollbackConfirm" class="rounded-md border border-destructive bg-danger-bg p-4">
              <p class="text-sm font-medium">{{ t('quickbooksRollbackConfirm') }}</p>
              <div class="mt-3 flex flex-wrap gap-2">
                <button
                  type="button"
                  data-testid="rollback-confirm"
                  class="ui-button ui-button-danger"
                  :disabled="busy"
                  @click="rollback"
                >
                  {{ t('quickbooksRollbackYes') }}
                </button>
                <button
                  type="button"
                  class="ui-button ui-button-outline"
                  @click="rollbackConfirm = false"
                >
                  {{ t('quickbooksAbandonNo') }}
                </button>
              </div>
            </div>
          </div>
        </div>

        <!-- File upload steps -->
        <div v-else>
          <p class="mt-2 text-sm text-muted-foreground">{{ t('quickbooksUploadIntro') }}</p>
          <button
            v-if="hasTemplate(active)"
            type="button"
            class="mt-3 inline-flex text-sm font-medium text-primary underline-offset-2 hover:underline disabled:opacity-60"
            data-testid="template-link"
            :disabled="busy || templateDownloading"
            @click="downloadTemplate"
          >
            {{ t('quickbooksTemplate') }}
          </button>

          <form class="mt-4 space-y-4" @submit.prevent="previewUpload">
            <div>
              <label class="text-sm font-medium" for="upload-file">
                {{ active === 'general_ledger' ? t('quickbooksChooseFiles') : t('quickbooksChooseFile') }}
              </label>
              <input
                id="upload-file"
                type="file"
                class="mt-1 block w-full text-sm"
                :accept="acceptFor(active)"
                :multiple="active === 'general_ledger'"
                @change="onFilesChange"
              />
              <p v-if="currentUi.files.length" class="mt-1 text-xs text-muted-foreground">
                {{ t('quickbooksSelectedFiles', { count: currentUi.files.length }) }}
              </p>
            </div>

            <div v-if="active === 'general_ledger'">
              <label class="text-sm font-medium" for="account-types-file">
                {{ t('quickbooksAccountTypesFile') }}
              </label>
              <input
                id="account-types-file"
                type="file"
                class="mt-1 block w-full text-sm"
                accept=".csv,text/csv"
                @change="onAccountTypesChange"
              />
              <p class="mt-1 text-xs text-muted-foreground">{{ t('quickbooksAccountTypesHint') }}</p>
            </div>

            <p
              v-if="active === 'general_ledger' && currentUi.files.length > 1"
              class="rounded-md border border-border bg-muted px-3 py-2 text-sm"
              data-testid="first-file-note"
            >
              {{ t('quickbooksFirstFileNote', { count: currentUi.files.length }) }}
            </p>

            <div
              v-if="active === 'general_ledger' && (replayRunning || replayJob?.status === 'failed')"
              class="rounded-md border border-border bg-muted px-3 py-3 text-sm"
              data-testid="replay-panel"
            >
              <p v-if="replayRunning" class="font-medium">
                {{ t('quickbooksReplayProgress', {
                  done: replayJob?.progress_done ?? 0,
                  total: replayJob?.progress_total || '…',
                }) }}
              </p>
              <p v-else class="font-medium text-destructive">
                {{ replayJob?.last_error || t('quickbooksReplayFailed') }}
              </p>
              <button
                v-if="replayRunning"
                type="button"
                data-testid="replay-cancel"
                class="ui-button ui-button-outline mt-2 h-9"
                @click="cancelReplay"
              >
                {{ t('quickbooksReplayCancel') }}
              </button>
            </div>

            <div class="flex flex-wrap gap-2">
              <button
                type="submit"
                data-testid="preview"
                class="ui-button ui-button-primary"
                :disabled="busy || !canUpload"
              >
                {{ t('quickbooksPreview') }}
              </button>
              <button
                type="button"
                data-testid="commit"
                class="inline-flex h-10 items-center justify-center rounded-md border border-primary px-4 text-sm font-medium text-primary disabled:opacity-60"
                :disabled="busy || !canUpload || replayRunning"
                @click="commitUpload"
              >
                {{ t('quickbooksCommit') }}
              </button>
              <button
                v-if="isOptionalStep(active)"
                type="button"
                data-testid="skip-step"
                class="ui-button ui-button-outline"
                :disabled="busy"
                @click="skipCurrentStep"
              >
                {{ t('quickbooksSkipStep') }}
              </button>
            </div>
          </form>

          <div v-if="previewResult" class="mt-6 rounded-md border border-border" data-testid="preview-panel">
            <div class="border-b border-border px-4 py-3">
              <h3 class="text-sm font-semibold">
                {{ previewResult.dryRun ? t('quickbooksPreviewTitle') : t('quickbooksCommittedTitle') }}
              </h3>
              <p v-if="previewResult.dryRun" class="mt-1 text-xs text-muted-foreground">
                {{ t('quickbooksDryRun') }}
              </p>
              <p
                v-if="active === 'general_ledger' && currentUi.files.length > 1"
                class="mt-2 text-xs font-medium"
                data-testid="preview-first-file-note"
              >
                {{ t('quickbooksPreviewFirstFileNote') }}
              </p>
            </div>

            <dl v-if="summaryEntries(previewResult.summary).length" class="grid grid-cols-2 gap-3 px-4 py-3 sm:grid-cols-3">
              <div v-for="[label, value] in summaryEntries(previewResult.summary)" :key="label">
                <dt class="text-xs text-muted-foreground">{{ label }}</dt>
                <dd class="text-sm font-medium">{{ value }}</dd>
              </div>
            </dl>

            <div v-if="previewResult.errors.length" class="border-t border-border px-4 py-3">
              <h4 class="text-sm font-semibold text-destructive">
                {{ t('quickbooksErrorsTitle', { count: previewResult.errors.length }) }}
              </h4>
              <ol class="mt-2 space-y-1 text-sm">
                <li v-for="(diagnostic, index) in previewResult.errors" :key="index">
                  <span v-if="diagnostic.row > 0" class="font-medium">
                    {{ t('quickbooksErrorRow', { row: diagnostic.row }) }}
                  </span>
                  {{ diagnostic.message }}
                </li>
              </ol>
            </div>

            <div v-if="previewRows.length" class="overflow-x-auto border-t border-border">
              <table class="ui-table" data-testid="preview-table">
                <thead class="bg-muted">
                  <tr>
                    <th v-for="column in columns" :key="column" class="px-3 py-2 font-medium">
                      {{ humanizeKey(column) }}
                    </th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="(row, index) in previewRows" :key="index" class="border-t border-border">
                    <td v-for="column in columns" :key="column" class="px-3 py-2 wrap-anywhere">
                      {{ displayCell(row[column]) }}
                    </td>
                  </tr>
                </tbody>
              </table>
              <p v-if="previewRowTotal > previewRows.length" class="px-4 py-2 text-xs text-muted-foreground">
                {{ t('quickbooksPreviewTruncated', { count: PREVIEW_ROW_LIMIT }) }}
              </p>
            </div>
          </div>
        </div>
      </section>
    </div>
  </AppShell>
</template>
