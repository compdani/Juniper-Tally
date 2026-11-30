<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { clientFor } from '@/auth/clients'
import { OTP_LENGTH } from '@/auth/constants'
import { requestStaffVerification } from '@/auth/lifecycle'
import { staffDestination } from '@/auth/me'
import { rememberMe, validateSession } from '@/auth/session'
import { tokenAcceptable } from '@/auth/session-store'
import { completeStaffSignIn, resendStaffOtp, startStaffSignIn } from '@/auth/staff'
import type { AuthFailure, Me, StaffChallenge } from '@/auth/types'
import Notice from '@/components/Notice.vue'
import AuthLayout from '@/components/AuthLayout.vue'
import TurnstileWidget from '@/components/TurnstileWidget.vue'
import { formatRemaining } from '@/format'
import { failureMessageKey } from '@/i18n/failure'
import { consentRequest } from '@/oauth/api'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const client = clientFor('staff')

const step = ref<'password' | 'otp'>('password')
const email = ref('')
const password = ref('')
const verificationRequestToken = ref('')
const code = ref('')
const pending = ref(false)
const failure = ref<AuthFailure | null>(null)
const info = ref('')
const challenge = ref<StaffChallenge | null>(null)
const now = ref(Date.now())
const codeInput = ref<HTMLInputElement | null>(null)
const turnstileToken = ref('')
const turnstile = ref<InstanceType<typeof TurnstileWidget> | null>(null)
let timer = 0

const notice = computed(() => (route.query.notice === 'unavailable' ? t('forbidden') : ''))
const errorText = computed(() => (failure.value ? t(failureMessageKey(failure.value.code)) : ''))
const remaining = computed(() => (challenge.value ? formatRemaining(challenge.value.expiresAt - now.value) : ''))

watch(email, () => { verificationRequestToken.value = '' })

watch(step, async (value) => {
  if (value !== 'otp') {
    return
  }
  await nextTick()
  codeInput.value?.focus()
})

void restore()

function proceed(me: Me): Promise<unknown> {
  if (consentRequest(route.hash)) {
    return router.replace({ name: 'oauth-consent', hash: route.hash })
  }
  return router.replace(staffDestination(me))
}

function restore(): void {
  if (!tokenAcceptable(client.authStore.token)) {
    return
  }
  void validateSession('staff').then(async (me) => {
    await proceed(me)
  }).catch((err: unknown) => {
    const codeName = failureCode(err)
    if (codeName === 'network' || codeName === 'unexpected') {
      void router.replace({ name: 'session-error' })
    }
  })
}

async function onPassword(): Promise<void> {
  failure.value = null
  verificationRequestToken.value = ''
  info.value = ''
  pending.value = true
  const result = await startStaffSignIn(client, email.value, password.value, Date.now(), turnstileToken.value)
  pending.value = false
  turnstile.value?.reset()
  if (!result.ok) {
    failure.value = result.failure
    if (result.failure.verificationRequestToken) {
      verificationRequestToken.value = result.failure.verificationRequestToken
      password.value = ''
      info.value = t('verificationRequired')
      failure.value = null
      return
    }
    if (result.challenge?.mfaId) {
      password.value = ''
      challenge.value = result.challenge
      step.value = 'otp'
      startTimer()
    }
    return
  }
  password.value = ''
  challenge.value = result.challenge
  step.value = 'otp'
  startTimer()
}

async function onCode(): Promise<void> {
  if (!challenge.value?.otpId) {
    step.value = 'password'
    return
  }
  failure.value = null
  pending.value = true
  const result = await completeStaffSignIn(client, challenge.value, code.value)
  pending.value = false
  if (!result.ok) {
    if (client.authStore.isValid && (result.failure.code === 'network' || result.failure.code === 'unexpected')) {
      await router.replace({ name: 'session-error' })
      return
    }
    failure.value = result.failure
    code.value = ''
    if (result.restart) {
      challenge.value = null
      step.value = 'password'
      stopTimer()
    }
    return
  }
  rememberMe(result.me)
  stopTimer()
  await proceed(result.me)
}

async function onResend(): Promise<void> {
  if (!challenge.value) {
    return
  }
  failure.value = null
  pending.value = true
  const result = await resendStaffOtp(client, challenge.value)
  pending.value = false
  if (!result.ok || !result.challenge?.otpId) {
    failure.value = result.ok ? { code: 'unexpected', status: 0, message: '' } : result.failure
    if (!result.ok && result.failure.code === 'challenge_expired') {
      challenge.value = null
      step.value = 'password'
      stopTimer()
    }
    return
  }
  challenge.value = result.challenge
  info.value = t('portalSent')
}

async function onVerification(): Promise<void> {
  failure.value = null
  info.value = ''
  pending.value = true
  const result = await requestStaffVerification(client, email.value, verificationRequestToken.value)
  pending.value = false
  if (!result.ok) {
    failure.value = result.failure
    return
  }
  info.value = t('verificationSent')
}

function startTimer(): void {
  stopTimer()
  now.value = Date.now()
  timer = window.setInterval(() => {
    now.value = Date.now()
    if (challenge.value && now.value >= challenge.value.expiresAt) {
      failure.value = { code: 'challenge_expired', status: 400, message: '' }
      challenge.value = null
      step.value = 'password'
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

onBeforeUnmount(stopTimer)
</script>

<template>
  <AuthLayout>
    <form v-if="step === 'password'" class="flex flex-col gap-4" @submit.prevent="onPassword">
      <div>
        <h1 class="text-xl font-semibold">{{ t('staffTitle') }}</h1>
        <p class="mt-2 text-sm text-muted-foreground">{{ t('staffIntro') }}</p>
      </div>
      <Notice kind="error" :message="notice" />
      <Notice kind="error" :message="errorText" />
      <Notice kind="status" :message="info" />
      <div>
        <label class="text-sm font-medium" for="staff-email">{{ t('email') }}</label>
        <input
          id="staff-email"
          v-model="email"
          class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
          type="email"
          name="email"
          autocomplete="username"
          required
          autofocus
          data-test="staff-login-email"
        />
      </div>
      <div>
        <div class="flex items-center justify-between">
          <label class="text-sm font-medium" for="staff-password">{{ t('password') }}</label>
          <RouterLink class="text-sm text-primary underline-offset-2 hover:underline" to="/forgot-password">
            {{ t('forgot') }}
          </RouterLink>
        </div>
        <input
          id="staff-password"
          v-model="password"
          class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
          type="password"
          name="password"
          autocomplete="current-password"
          required
          data-test="staff-login-password"
        />
      </div>
      <TurnstileWidget ref="turnstile" action="login" @update:token="turnstileToken = $event" />
      <button class="inline-flex h-11 items-center justify-center rounded-md bg-primary px-4 font-medium text-primary-foreground disabled:opacity-60" type="submit" :disabled="pending" data-test="staff-login-submit">
        {{ pending ? t('working') : t('signIn') }}
      </button>
      <button class="text-sm text-primary underline-offset-2 hover:underline disabled:opacity-60" type="button" v-if="verificationRequestToken" :disabled="pending || !email" @click="onVerification">
        {{ t('sendVerification') }}
      </button>
      <RouterLink class="text-sm text-primary underline-offset-2 hover:underline" to="/register" data-test="staff-register-link">
        {{ t('createAccount') }}
      </RouterLink>
    </form>

    <form v-else class="flex flex-col gap-4" @submit.prevent="onCode">
      <div>
        <h1 class="text-xl font-semibold">{{ t('otpTitle') }}</h1>
        <p class="mt-2 text-sm text-muted-foreground">{{ t('otpIntro', { email }) }}</p>
        <p class="mt-2 text-sm">{{ t('expiresIn', { time: remaining }) }}</p>
      </div>
      <Notice kind="error" :message="errorText" />
      <Notice kind="status" :message="info" />
      <div>
        <label class="text-sm font-medium" for="staff-otp">{{ t('otpLabel') }}</label>
        <input
          id="staff-otp"
          ref="codeInput"
          v-model="code"
          class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2 tracking-widest"
          type="text"
          name="otp"
          inputmode="numeric"
          autocomplete="one-time-code"
          spellcheck="false"
          maxlength="8"
          pattern="[0-9]*"
          required
          data-test="staff-otp"
        />
      </div>
      <button class="inline-flex h-11 items-center justify-center rounded-md bg-primary px-4 font-medium text-primary-foreground disabled:opacity-60" type="submit" :disabled="pending || !challenge?.otpId || code.trim().length !== OTP_LENGTH">
        {{ pending ? t('working') : t('verify') }}
      </button>
      <button class="text-sm text-primary underline-offset-2 hover:underline disabled:opacity-60" type="button" :disabled="pending" @click="onResend">
        {{ t('resendCode') }}
      </button>
    </form>
  </AuthLayout>
</template>
