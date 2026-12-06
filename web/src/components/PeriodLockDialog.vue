<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { periodLockPrompt } from '@/periodLock'
import UiModal from './ui/UiModal.vue'

const { t } = useI18n()
const password = ref('')
const error = ref('')
const busy = ref(false)

watch(periodLockPrompt, () => {
  password.value = ''
  error.value = ''
})

async function confirm(): Promise<void> {
  const prompt = periodLockPrompt.value
  if (!prompt || busy.value) return
  busy.value = true
  try {
    error.value = await prompt.confirm(prompt.mode === 'block' ? password.value : '')
  } catch {
    error.value = t('periodLockFailed')
  } finally {
    password.value = ''
    busy.value = false
  }
}
</script>

<template>
  <UiModal v-if="periodLockPrompt" open :label="t('periodLockTitle')" size="sm" data-testid="period-lock-dialog" @close="periodLockPrompt.cancel()">
    <form class="space-y-4 p-6" @submit.prevent="confirm">
      <h2 id="period-lock-title" class="text-lg font-semibold">{{ t('periodLockTitle') }}</h2>
      <p class="text-sm">{{ periodLockPrompt.mode === 'block' ? t('periodLockBlock') : t('periodLockWarn') }}</p>
      <label v-if="periodLockPrompt.mode === 'block'" class="block text-sm">
        {{ t('periodLockPassword') }}
        <input v-model="password" type="password" autocomplete="current-password" required class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2" data-testid="period-lock-password" />
      </label>
      <p v-if="error" role="alert" class="text-sm text-destructive">{{ error }}</p>
      <div class="flex flex-wrap justify-end gap-2">
        <button type="button" class="rounded-md border border-border px-3 py-2 text-sm" @click="periodLockPrompt.cancel()">{{ t('periodLockCancel') }}</button>
        <button type="submit" :disabled="busy" class="rounded-md bg-primary px-3 py-2 text-sm text-primary-foreground" data-testid="period-lock-confirm">{{ periodLockPrompt.mode === 'block' ? t('periodLockOverride') : t('periodLockContinue') }}</button>
      </div>
    </form>
  </UiModal>
</template>
