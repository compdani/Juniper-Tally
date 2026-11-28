<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { clientFor } from '@/auth/clients'
import { ensureFragmentCaptured, takeCapturedAuthFragment } from '@/auth/fragment'
import { confirmStaffEmailChange } from '@/auth/lifecycle'
import type { AuthFailure } from '@/auth/types'
import AuthLayout from '@/components/AuthLayout.vue'
import Notice from '@/components/Notice.vue'
import { failureMessageKey } from '@/i18n/failure'

ensureFragmentCaptured(window.location, window.history)
const token = takeCapturedAuthFragment()
const hasToken = token.length > 0

const { t } = useI18n()
const password = ref('')
const pending = ref(false)
const done = ref(false)
const failure = ref<AuthFailure | null>(null)

async function onSubmit(): Promise<void> {
  failure.value = null
  pending.value = true
  const result = await confirmStaffEmailChange(clientFor('staff'), token, password.value)
  pending.value = false
  if (!result.ok) {
    failure.value = result.failure
    return
  }
  password.value = ''
  done.value = true
}
</script>

<template>
  <AuthLayout>
    <div class="flex flex-col gap-4">
      <div>
        <h1 class="text-xl font-semibold">{{ t('emailChangeTitle') }}</h1>
        <p class="mt-2 text-sm text-muted-foreground">{{ t('emailChangeIntro') }}</p>
      </div>
      <Notice v-if="!hasToken" kind="error" :message="t('missingToken')" />
      <Notice v-if="done" kind="status" :message="t('emailChangeDone')" />
      <form v-else-if="hasToken" class="flex flex-col gap-4" @submit.prevent="onSubmit">
        <Notice v-if="failure" kind="error" :message="t(failureMessageKey(failure.code))" />
        <div>
          <label class="text-sm font-medium" for="email-change-password">{{ t('currentPassword') }}</label>
          <input id="email-change-password" v-model="password" class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2" type="password" autocomplete="current-password" required autofocus />
        </div>
        <button class="inline-flex h-11 items-center justify-center rounded-md bg-primary px-4 font-medium text-primary-foreground disabled:opacity-60" type="submit" :disabled="pending">
          {{ pending ? t('working') : t('confirmEmail') }}
        </button>
      </form>
      <RouterLink class="text-sm text-primary underline-offset-2 hover:underline" to="/login">{{ t('goToSignIn') }}</RouterLink>
    </div>
  </AuthLayout>
</template>
