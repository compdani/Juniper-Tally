<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { formatCents } from '@/accounting/api'
import { browserStorage, clientFor } from '@/auth/clients'
import { isCompanySlug, OTP_LENGTH, type PortalAudience } from '@/auth/constants'
import { companyBySlug, portalDecision, portalPath } from '@/auth/me'
import {
  clearActivePortalCompany,
  completePortalSignIn,
  readActivePortalCompany,
  requestPortalOtp,
  writeActivePortalCompany,
  type PortalChallenge,
} from '@/auth/portal'
import { cachedMe, rememberMe, signOut, validateSession } from '@/auth/session'
import { tokenAcceptable } from '@/auth/session-store'
import type { AuthFailure, Me } from '@/auth/types'
import AuthLayout from '@/components/AuthLayout.vue'
import LocaleSwitch from '@/components/LocaleSwitch.vue'
import Notice from '@/components/Notice.vue'
import { formatRemaining } from '@/format'
import { applyLocale } from '@/i18n'
import { failureMessageKey } from '@/i18n/failure'
import {
  createPortalApi,
  type PortalApi,
  type PortalInvoice,
  type PortalPayStub,
} from '@/portal/api'

const props = defineProps<{
  audience: PortalAudience
  login: boolean
  api?: PortalApi
}>()

const { t } = useI18n()
const route = useRoute()
const router = useRouter()

const mode = ref<'loading' | 'email' | 'code' | 'home' | 'switch' | 'denied' | 'error'>('loading')
const email = ref('')
const code = ref('')
const pending = ref(false)
const failure = ref<AuthFailure | null>(null)
const info = ref('')
const challenge = ref<PortalChallenge | null>(null)
const me = ref<Me | null>(null)
const now = ref(Date.now())
const codeInput = ref<HTMLInputElement | null>(null)
const invoices = ref<PortalInvoice[]>([])
const payStubs = ref<PortalPayStub[]>([])
const selfServiceLoading = ref(false)
const selfServiceError = ref('')
let timer = 0
let generation = 0
let selfServiceGeneration = 0

const slug = computed(() => (typeof route.params.company === 'string' ? route.params.company : ''))
const title = computed(() => (props.audience === 'customer' ? t('customerPortal') : t('employeePortal')))
const requested = computed(() => (me.value ? companyBySlug(me.value, slug.value) : undefined))
const activeSlug = computed(() => readActivePortalCompany(browserStorage(), props.audience))
const activeCompany = computed(() => (me.value && activeSlug.value ? companyBySlug(me.value, activeSlug.value) : undefined))
const errorText = computed(() => (failure.value ? t(failureMessageKey(failure.value.code)) : ''))
const remaining = computed(() => (challenge.value ? formatRemaining(challenge.value.expiresAt - now.value) : ''))

watch(() => [route.fullPath, props.audience, props.login], () => {
  void load()
}, { immediate: true })

watch(mode, async (value) => {
  if (value === 'home') {
    void loadSelfService()
    return
  }
  if (value !== 'code') {
    return
  }
  await nextTick()
  codeInput.value?.focus()
})

async function loadSelfService(): Promise<void> {
  const current = ++selfServiceGeneration
  invoices.value = []
  payStubs.value = []
  selfServiceError.value = ''
  if (!slug.value) {
    selfServiceLoading.value = false
    return
  }
  selfServiceLoading.value = true
  try {
    const api = props.api ?? createPortalApi(props.audience)
    if (props.audience === 'customer') {
      const page = await api.listCustomerInvoices(slug.value)
      if (current === selfServiceGeneration) {
        invoices.value = page.items
      }
    } else {
      const page = await api.listEmployeePayStubs(slug.value)
      if (current === selfServiceGeneration) {
        payStubs.value = page.items
      }
    }
  } catch {
    if (current === selfServiceGeneration) {
      selfServiceError.value = t('portalSelfServiceError')
    }
  } finally {
    if (current === selfServiceGeneration) {
      selfServiceLoading.value = false
    }
  }
}

async function load(): Promise<void> {
  const current = ++generation
  stopTimer()
  pending.value = false
  challenge.value = null
  code.value = ''
  failure.value = null
  info.value = ''
  mode.value = 'loading'
  if (!isCompanySlug(slug.value)) {
    await router.replace({ name: 'not-found' })
    return
  }
  const client = clientFor(props.audience)
  if (!tokenAcceptable(client.authStore.token)) {
    me.value = null
    mode.value = 'email'
    return
  }
  try {
    const previous = cachedMe(props.audience)
    const session = await validateSession(props.audience)
    if (current !== generation) {
      return
    }
    if (previous?.id !== session.id && (session.locale === 'en' || session.locale === 'fr')) {
      applyLocale(session.locale)
    }
    me.value = session
    const decision = portalDecision(session, slug.value, readActivePortalCompany(browserStorage(), props.audience))
    if (decision === 'enter') {
      writeActivePortalCompany(browserStorage(), props.audience, slug.value)
      if (props.login) {
        const home = portalPath(props.audience, slug.value)
        if (home) {
          await router.replace(home)
          return
        }
      }
      mode.value = 'home'
      return
    }
    mode.value = decision
  } catch (err) {
    if (current !== generation) {
      return
    }
    const codeName = failureCode(err)
    if (codeName === 'network' || codeName === 'unexpected') {
      mode.value = 'error'
      return
    }
    mode.value = 'email'
  }
}

async function onEmail(): Promise<void> {
  failure.value = null
  info.value = ''
  pending.value = true
  const current = generation
  const result = await requestPortalOtp(clientFor(props.audience), props.audience, email.value)
  if (current !== generation) {
    return
  }
  pending.value = false
  if (!result.ok) {
    failure.value = result.failure
    return
  }
  challenge.value = result.challenge
  info.value = t('portalSent')
  mode.value = 'code'
  startTimer()
}

async function onCode(): Promise<void> {
  if (!challenge.value) {
    mode.value = 'email'
    return
  }
  failure.value = null
  pending.value = true
  const current = generation
  const result = await completePortalSignIn(clientFor(props.audience), props.audience, challenge.value, code.value)
  if (current !== generation) {
    return
  }
  pending.value = false
  if (!result.ok) {
    if (clientFor(props.audience).authStore.isValid && (result.failure.code === 'network' || result.failure.code === 'unexpected')) {
      mode.value = 'error'
      return
    }
    failure.value = result.failure
    code.value = ''
    if (result.restart) {
      challenge.value = null
      mode.value = 'email'
      stopTimer()
    }
    return
  }
  rememberMe(result.me)
  if (result.me.locale === 'en' || result.me.locale === 'fr') {
    applyLocale(result.me.locale)
  }
  me.value = result.me
  stopTimer()
  const decision = portalDecision(result.me, slug.value, null)
  if (decision === 'denied') {
    mode.value = 'denied'
    return
  }
  writeActivePortalCompany(browserStorage(), props.audience, slug.value)
  if (props.login) {
    const home = portalPath(props.audience, slug.value)
    if (home) {
      await router.replace(home)
      return
    }
  }
  mode.value = 'home'
}

async function onResend(): Promise<void> {
  failure.value = null
  pending.value = true
  const current = generation
  const result = await requestPortalOtp(clientFor(props.audience), props.audience, email.value)
  if (current !== generation) {
    return
  }
  pending.value = false
  if (!result.ok) {
    failure.value = result.failure
    return
  }
  challenge.value = result.challenge
  info.value = t('portalSent')
  startTimer()
}

function confirmSwitch(): void {
  writeActivePortalCompany(browserStorage(), props.audience, slug.value)
  mode.value = 'home'
  if (props.login) {
    const home = portalPath(props.audience, slug.value)
    if (home) {
      void router.replace(home)
    }
  }
}

function stay(): void {
  const current = activeSlug.value
  if (!current) {
    return
  }
  const path = portalPath(props.audience, current)
  if (path) {
    void router.push(path)
  }
}

function onSignOut(): void {
  signOut(props.audience)
  clearActivePortalCompany(browserStorage(), props.audience)
  me.value = null
  challenge.value = null
  code.value = ''
  mode.value = 'email'
  stopTimer()
}

function useDifferentEmail(): void {
  challenge.value = null
  code.value = ''
  info.value = ''
  failure.value = null
  mode.value = 'email'
  stopTimer()
}

function startTimer(): void {
  stopTimer()
  now.value = Date.now()
  timer = window.setInterval(() => {
    now.value = Date.now()
    if (challenge.value && now.value >= challenge.value.expiresAt) {
      failure.value = { code: 'challenge_expired', status: 400, message: '' }
      challenge.value = null
      mode.value = 'email'
      stopTimer()
    }
  }, 1000)
}

function stopTimer(): void {
  if (timer) {
    window.clearInterval(timer)
    timer = 0
  }
}

function failureCode(err: unknown): string {
  if (err && typeof err === 'object' && 'code' in err) {
    return String((err as { code: unknown }).code)
  }
  return ''
}

onBeforeUnmount(() => {
  generation++
  selfServiceGeneration++
  stopTimer()
})
</script>

<template>
  <AuthLayout v-if="mode === 'loading' || mode === 'email' || mode === 'code' || mode === 'error'">
    <p v-if="mode === 'loading'" role="status">{{ t('loading') }}</p>
    <div v-else-if="mode === 'error'" class="flex flex-col gap-4">
      <h1 class="text-xl font-semibold">{{ title }}</h1>
      <Notice kind="error" :message="t('sessionErrorBody')" />
      <button class="text-sm text-primary underline-offset-2 hover:underline" type="button" @click="load">{{ t('retry') }}</button>
    </div>
    <form v-else-if="mode === 'email'" class="flex flex-col gap-4" @submit.prevent="onEmail">
      <div>
        <h1 class="text-xl font-semibold">{{ title }}</h1>
        <p class="mt-2 text-sm text-muted-foreground">{{ t('portalIntro', { company: slug }) }}</p>
      </div>
      <Notice kind="error" :message="errorText" />
      <div>
        <label class="text-sm font-medium" for="portal-email">{{ t('email') }}</label>
        <input id="portal-email" v-model="email" class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2" type="email" autocomplete="username" required autofocus :data-test="`${audience}-email`" />
      </div>
      <button class="inline-flex h-11 items-center justify-center rounded-md bg-primary px-4 font-medium text-primary-foreground disabled:opacity-60" type="submit" :disabled="pending">
        {{ pending ? t('working') : t('sendCode') }}
      </button>
    </form>
    <form v-else class="flex flex-col gap-4" @submit.prevent="onCode">
      <div>
        <h1 class="text-xl font-semibold">{{ t('otpTitle') }}</h1>
        <p class="mt-2 text-sm text-muted-foreground">{{ t('portalSent') }}</p>
        <p class="mt-2 text-sm">{{ t('expiresIn', { time: remaining }) }}</p>
      </div>
      <Notice kind="error" :message="errorText" />
      <Notice kind="status" :message="info" />
      <div>
        <label class="text-sm font-medium" for="portal-otp">{{ t('otpLabel') }}</label>
        <input
          id="portal-otp"
          ref="codeInput"
          v-model="code"
          class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2 tracking-widest"
          type="text"
          inputmode="numeric"
          autocomplete="one-time-code"
          spellcheck="false"
          maxlength="8"
          pattern="[0-9]*"
          required
        />
      </div>
      <button class="inline-flex h-11 items-center justify-center rounded-md bg-primary px-4 font-medium text-primary-foreground disabled:opacity-60" type="submit" :disabled="pending || code.trim().length !== OTP_LENGTH">
        {{ pending ? t('working') : t('verify') }}
      </button>
      <button class="text-sm text-primary underline-offset-2 hover:underline" type="button" :disabled="pending" @click="onResend">{{ t('resendCode') }}</button>
      <button class="text-sm text-primary underline-offset-2 hover:underline" type="button" @click="useDifferentEmail">{{ t('useDifferentEmail') }}</button>
    </form>
  </AuthLayout>

  <div v-else class="min-h-screen bg-background text-foreground">
    <a class="skip-link" href="#main">{{ t('skip') }}</a>
    <header class="border-b border-sidebar-border bg-sidebar">
      <div class="mx-auto flex max-w-3xl flex-wrap items-center gap-4 px-4 py-3">
        <p class="text-lg font-semibold text-primary">{{ t('appName') }}</p>
        <p class="flex-1 text-sm">{{ title }}</p>
        <LocaleSwitch />
        <button type="button" class="text-sm underline-offset-2 hover:underline" @click="onSignOut">{{ t('signOut') }}</button>
      </div>
    </header>
    <main id="main" tabindex="-1" class="mx-auto max-w-3xl px-4 py-8">
      <div v-if="mode === 'switch'" class="flex max-w-xl flex-col gap-4">
        <h1 class="text-2xl font-semibold">{{ t('switchTitle') }}</h1>
        <p>{{ t('switchBody', { active: activeCompany?.name ?? activeSlug, requested: requested?.name ?? slug }) }}</p>
        <button class="inline-flex h-11 items-center justify-center rounded-md bg-primary px-4 font-medium text-primary-foreground" type="button" @click="confirmSwitch">
          {{ t('switchConfirm', { requested: requested?.name ?? slug }) }}
        </button>
        <button class="text-sm text-primary underline-offset-2 hover:underline" type="button" @click="stay">
          {{ t('stay', { active: activeCompany?.name ?? activeSlug }) }}
        </button>
      </div>
      <div v-else-if="mode === 'denied'" class="flex max-w-xl flex-col gap-4">
        <h1 class="text-2xl font-semibold">{{ title }}</h1>
        <Notice kind="error" :message="t('portalDenied')" />
        <div v-if="me && me.companies.length > 0">
          <h2 class="text-sm font-medium">{{ t('otherCompanies') }}</h2>
          <ul class="mt-2 divide-y divide-border rounded-lg border border-border">
            <li v-for="company in me.companies" :key="company.id">
              <RouterLink class="block px-4 py-3 hover:bg-muted" :to="portalPath(audience, company.slug) ?? '/'">
                {{ company.name }}
              </RouterLink>
            </li>
          </ul>
        </div>
        <button class="text-sm text-primary underline-offset-2 hover:underline" type="button" @click="onSignOut">{{ t('signOut') }}</button>
      </div>
      <div v-else>
        <h1 class="text-2xl font-semibold">{{ requested?.name ?? slug }}</h1>
        <p class="mt-2 text-sm">{{ t('portalHome', { company: requested?.name ?? slug }) }}</p>
        <p v-if="me" class="mt-2 text-sm text-muted-foreground">{{ t('signedInAs', { email: me.email }) }}</p>

        <section v-if="audience === 'customer'" class="mt-8" data-testid="portal-invoices">
          <h2 class="text-lg font-semibold">{{ t('portalInvoicesHeading') }}</h2>
          <p
            v-if="selfServiceLoading"
            class="mt-3 text-sm text-muted-foreground"
            data-testid="portal-invoices-loading"
          >
            {{ t('portalSelfServiceLoading') }}
          </p>
          <template v-else>
            <p
              v-if="selfServiceError"
              class="mt-3 rounded-md border border-destructive bg-danger-bg px-3 py-2 text-sm"
              role="alert"
              data-testid="portal-invoices-error"
            >
              {{ selfServiceError }}
            </p>
            <p
              v-else-if="!invoices.length"
              class="mt-3 rounded-lg border border-border bg-card px-4 py-6 text-sm text-muted-foreground"
              data-testid="portal-invoices-empty"
            >
              {{ t('portalInvoicesEmpty') }}
            </p>
            <div v-else class="mt-3 overflow-x-auto rounded-lg border border-border bg-card">
              <table class="w-full text-left text-sm" data-testid="portal-invoices-table">
                <thead class="bg-muted">
                  <tr>
                    <th class="px-3 py-2 font-medium">{{ t('portalColInvoiceNo') }}</th>
                    <th class="px-3 py-2 font-medium">{{ t('portalColInvoiceDate') }}</th>
                    <th class="px-3 py-2 font-medium">{{ t('portalColDueDate') }}</th>
                    <th class="px-3 py-2 font-medium">{{ t('portalColStatus') }}</th>
                    <th class="px-3 py-2 text-right font-medium">{{ t('portalColSubtotal') }}</th>
                    <th class="px-3 py-2 text-right font-medium">{{ t('portalColTax') }}</th>
                    <th class="px-3 py-2 text-right font-medium">{{ t('portalColTotal') }}</th>
                    <th class="px-3 py-2 text-right font-medium">{{ t('portalColPaid') }}</th>
                    <th class="px-3 py-2 font-medium">{{ t('portalColMemo') }}</th>
                  </tr>
                </thead>
                <tbody>
                  <tr
                    v-for="invoice in invoices"
                    :key="invoice.id"
                    class="border-t border-border align-top"
                    :data-testid="`portal-invoice-row-${invoice.id}`"
                  >
                    <td class="px-3 py-2 font-medium">{{ invoice.invoice_no }}</td>
                    <td class="px-3 py-2">{{ invoice.invoice_date }}</td>
                    <td class="px-3 py-2">{{ invoice.due_date }}</td>
                    <td class="px-3 py-2">{{ invoice.status }}</td>
                    <td class="px-3 py-2 text-right font-mono tabular-nums">
                      {{ formatCents(invoice.subtotal_cents) }}
                    </td>
                    <td class="px-3 py-2 text-right font-mono tabular-nums">
                      {{ formatCents(invoice.tax_cents) }}
                    </td>
                    <td class="px-3 py-2 text-right font-mono tabular-nums">
                      {{ formatCents(invoice.total_cents) }}
                    </td>
                    <td class="px-3 py-2 text-right font-mono tabular-nums">
                      {{ formatCents(invoice.amount_paid_cents) }}
                    </td>
                    <td class="px-3 py-2">{{ invoice.memo || '—' }}</td>
                  </tr>
                </tbody>
              </table>
            </div>
          </template>
        </section>

        <section
          v-else-if="audience === 'employee'"
          class="mt-8"
          data-testid="portal-pay-stubs"
        >
          <h2 class="text-lg font-semibold">{{ t('portalPayStubsHeading') }}</h2>
          <p
            v-if="selfServiceLoading"
            class="mt-3 text-sm text-muted-foreground"
            data-testid="portal-pay-stubs-loading"
          >
            {{ t('portalSelfServiceLoading') }}
          </p>
          <template v-else>
            <p
              v-if="selfServiceError"
              class="mt-3 rounded-md border border-destructive bg-danger-bg px-3 py-2 text-sm"
              role="alert"
              data-testid="portal-pay-stubs-error"
            >
              {{ selfServiceError }}
            </p>
            <p
              v-else-if="!payStubs.length"
              class="mt-3 rounded-lg border border-border bg-card px-4 py-6 text-sm text-muted-foreground"
              data-testid="portal-pay-stubs-empty"
            >
              {{ t('portalPayStubsEmpty') }}
            </p>
            <div v-else class="mt-3 overflow-x-auto rounded-lg border border-border bg-card">
              <table class="w-full text-left text-sm" data-testid="portal-pay-stubs-table">
                <thead class="bg-muted">
                  <tr>
                    <th class="px-3 py-2 font-medium">{{ t('portalColPayRun') }}</th>
                    <th class="px-3 py-2 font-medium">{{ t('portalColPeriod') }}</th>
                    <th class="px-3 py-2 font-medium">{{ t('portalColPayDate') }}</th>
                    <th class="px-3 py-2 font-medium">{{ t('portalColProvince') }}</th>
                    <th class="px-3 py-2 text-right font-medium">{{ t('portalColHours') }}</th>
                    <th class="px-3 py-2 text-right font-medium">{{ t('portalColRegularPay') }}</th>
                    <th class="px-3 py-2 text-right font-medium">{{ t('portalColVacationPay') }}</th>
                    <th class="px-3 py-2 text-right font-medium">{{ t('portalColGross') }}</th>
                    <th class="px-3 py-2 text-right font-medium">{{ t('portalColCpp') }}</th>
                    <th class="px-3 py-2 text-right font-medium">{{ t('portalColEi') }}</th>
                    <th class="px-3 py-2 text-right font-medium">{{ t('portalColFederalTax') }}</th>
                    <th class="px-3 py-2 text-right font-medium">{{ t('portalColProvincialTax') }}</th>
                    <th class="px-3 py-2 text-right font-medium">{{ t('portalColNetPay') }}</th>
                  </tr>
                </thead>
                <tbody>
                  <tr
                    v-for="stub in payStubs"
                    :key="stub.id"
                    class="border-t border-border align-top"
                    :data-testid="`portal-pay-stub-row-${stub.id}`"
                  >
                    <td class="px-3 py-2 font-medium">{{ stub.pay_run_no }}</td>
                    <td class="px-3 py-2">{{ stub.period_start }} – {{ stub.period_end }}</td>
                    <td class="px-3 py-2">{{ stub.pay_date }}</td>
                    <td class="px-3 py-2">{{ stub.province }}</td>
                    <td class="px-3 py-2 text-right font-mono tabular-nums">{{ stub.hours }}</td>
                    <td class="px-3 py-2 text-right font-mono tabular-nums">
                      {{ formatCents(stub.regular_pay_cents) }}
                    </td>
                    <td class="px-3 py-2 text-right font-mono tabular-nums">
                      {{ formatCents(stub.vacation_pay_cents) }}
                    </td>
                    <td class="px-3 py-2 text-right font-mono tabular-nums">
                      {{ formatCents(stub.gross_cents) }}
                    </td>
                    <td class="px-3 py-2 text-right font-mono tabular-nums">
                      {{ formatCents(stub.cpp_cents) }}
                    </td>
                    <td class="px-3 py-2 text-right font-mono tabular-nums">
                      {{ formatCents(stub.ei_cents) }}
                    </td>
                    <td class="px-3 py-2 text-right font-mono tabular-nums">
                      {{ formatCents(stub.federal_tax_cents) }}
                    </td>
                    <td class="px-3 py-2 text-right font-mono tabular-nums">
                      {{ formatCents(stub.provincial_tax_cents) }}
                    </td>
                    <td class="px-3 py-2 text-right font-mono tabular-nums">
                      {{ formatCents(stub.net_pay_cents) }}
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
          </template>
        </section>
      </div>
    </main>
  </div>
</template>
