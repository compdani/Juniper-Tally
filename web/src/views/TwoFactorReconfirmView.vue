<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { clientFor } from '@/auth/clients'
import { OTP_LENGTH } from '@/auth/constants'
import { cachedMe, validateSession } from '@/auth/session'
import AuthLayout from '@/components/AuthLayout.vue'
import Notice from '@/components/Notice.vue'
import { settingsApi, SettingsApiError, type SettingsApi } from '@/settings/api'

const props = defineProps<{ api?: SettingsApi }>()
const api = props.api ?? settingsApi
const { t } = useI18n()
const route = useRoute()
const router = useRouter()

const email = ref(cachedMe('staff')?.email ?? '')
const otpId = ref('')
const code = ref('')
const sending = ref(false)
const confirming = ref(false)
const sent = ref(false)
const error = ref('')

onMounted(async () => {
  try {
    const status = await api.twoFactorStatus()
    if (status.confirmed) {
      await leave()
    }
  } catch {
    error.value = t('settingsStepUpFailed')
  }
  if (!email.value) {
    try {
      email.value = (await validateSession('staff')).email
    } catch {
      await router.replace('/login')
    }
  }
})

function destination(): string {
  const from = typeof route.query.from === 'string' ? route.query.from : ''
  return from.startsWith('/') && !from.startsWith('//') ? from : '/settings/security'
}

async function leave(): Promise<void> {
  await router.replace(destination())
}

async function sendCode(): Promise<void> {
  if (!email.value || sending.value) return
  sending.value = true
  error.value = ''
  try {
    const otp = await clientFor('staff').collection('users').requestOTP(email.value)
    otpId.value = otp.otpId ?? ''
    if (!otpId.value) throw new Error('missing otp id')
    sent.value = true
    code.value = ''
  } catch {
    error.value = t('settingsStepUpSendFailed')
  } finally {
    sending.value = false
  }
}

async function confirm(): Promise<void> {
  if (!otpId.value || !code.value || confirming.value) return
  confirming.value = true
  error.value = ''
  try {
    await api.confirmTwoFactor(otpId.value, code.value)
    await leave()
  } catch (err) {
    if (err instanceof SettingsApiError && err.status === 422) {
      error.value = t('settingsStepUpInvalid')
      code.value = ''
    } else {
      error.value = t('settingsStepUpFailed')
    }
  } finally {
    confirming.value = false
  }
}
</script>

<template>
  <AuthLayout>
    <div class="flex flex-col gap-4">
      <h1 class="text-center text-xl font-semibold">{{ t('settingsStepUpTitle') }}</h1>
      <p class="text-sm text-muted-foreground">{{ t('settingsStepUpIntro') }}</p>
      <Notice v-if="error" kind="error" :message="error" />
      <p v-if="sent" class="text-sm">{{ t('settingsStepUpSent', { email }) }}</p>

      <button
        type="button"
        class="self-start rounded-md border border-border px-4 py-2 text-sm font-medium disabled:opacity-60"
        data-testid="step-up-send"
        :disabled="sending || !email"
        @click="sendCode"
      >
        {{ sending ? t('working') : sent ? t('settingsStepUpResend') : t('settingsStepUpSend') }}
      </button>

      <form v-if="sent" class="flex flex-col gap-3" data-testid="step-up-form" @submit.prevent="confirm">
        <label class="block text-sm">
          {{ t('settingsStepUpCode') }}
          <input
            v-model="code"
            class="mt-1 block w-full max-w-xs rounded-md border border-border bg-card px-3 py-2 tracking-widest"
            inputmode="numeric"
            autocomplete="one-time-code"
            :maxlength="OTP_LENGTH"
            data-testid="step-up-code"
          />
        </label>
        <button
          type="submit"
          class="self-start rounded-md bg-primary px-4 py-2 text-sm font-medium text-primary-foreground disabled:opacity-60"
          data-testid="step-up-confirm"
          :disabled="confirming || code.length === 0"
        >
          {{ confirming ? t('working') : t('settingsStepUpConfirm') }}
        </button>
      </form>

      <RouterLink to="/settings/profile" class="text-sm text-primary underline">{{ t('settingsBackToProfile') }}</RouterLink>
    </div>
  </AuthLayout>
</template>
