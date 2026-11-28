<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { clientFor } from '@/auth/clients'
import { ensureFragmentCaptured, takeCapturedAuthFragment } from '@/auth/fragment'
import { confirmStaffPasswordReset } from '@/auth/lifecycle'
import { passwordMeetsPolicy } from '@/auth/constants'
import type { AuthFailure } from '@/auth/types'
import AuthLayout from '@/components/AuthLayout.vue'
import Notice from '@/components/Notice.vue'
import { failureMessageKey } from '@/i18n/failure'

ensureFragmentCaptured(window.location, window.history)
const token = takeCapturedAuthFragment()
const hasToken = token.length > 0

const { t } = useI18n()
const password = ref('')
const passwordConfirm = ref('')
const pending = ref(false)
const done = ref(false)
const localMessage = ref('')
const failure = ref<AuthFailure | null>(null)

async function onSubmit(): Promise<void> {
  failure.value = null
  localMessage.value = ''
  if (!passwordMeetsPolicy(password.value)) {
    localMessage.value = t('passwordPolicy')
    return
  }
  if (password.value !== passwordConfirm.value) {
    localMessage.value = t('passwordMismatch')
    return
  }
  pending.value = true
  const result = await confirmStaffPasswordReset(clientFor('staff'), token, password.value, passwordConfirm.value)
  pending.value = false
  if (!result.ok) {
    failure.value = result.failure
    if (result.failure.code === 'validation') {
      localMessage.value = t('passwordPolicy')
    }
    return
  }
  password.value = ''
  passwordConfirm.value = ''
  done.value = true
}
</script>

<template>
  <AuthLayout>
    <div class="flex flex-col gap-4">
      <h1 class="text-xl font-semibold">{{ t('resetConfirmTitle') }}</h1>
      <Notice v-if="!hasToken" kind="error" :message="t('missingToken')" />
      <Notice v-if="done" kind="status" :message="t('resetDone')" />
      <form v-else-if="hasToken" class="flex flex-col gap-4" @submit.prevent="onSubmit">
        <Notice kind="error" :message="localMessage" />
        <Notice v-if="failure && !localMessage" kind="error" :message="t(failureMessageKey(failure.code))" />
        <div>
          <label class="text-sm font-medium" for="reset-password">{{ t('newPassword') }}</label>
          <input id="reset-password" v-model="password" class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2" type="password" autocomplete="new-password" required />
          <p class="mt-1 text-sm text-muted-foreground">{{ t('passwordPolicy') }}</p>
        </div>
        <div>
          <label class="text-sm font-medium" for="reset-password-confirm">{{ t('confirmPassword') }}</label>
          <input id="reset-password-confirm" v-model="passwordConfirm" class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2" type="password" autocomplete="new-password" required />
        </div>
        <button class="inline-flex h-11 items-center justify-center rounded-md bg-primary px-4 font-medium text-primary-foreground disabled:opacity-60" type="submit" :disabled="pending">
          {{ pending ? t('working') : t('savePassword') }}
        </button>
      </form>
      <RouterLink class="text-sm text-primary underline-offset-2 hover:underline" to="/login">{{ t('goToSignIn') }}</RouterLink>
    </div>
  </AuthLayout>
</template>
