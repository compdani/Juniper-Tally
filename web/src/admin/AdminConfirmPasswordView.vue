<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import AuthLayout from '@/components/AuthLayout.vue'
import Notice from '@/components/Notice.vue'
import { confirmPassword } from '@/oauth/api'

const props = defineProps<{ confirm?: (password: string) => Promise<void> }>()
const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const password = ref('')
const busy = ref(false)
const error = ref('')

async function submit(): Promise<void> {
  const entered = password.value
  password.value = ''
  busy.value = true
  error.value = ''
  try {
    await (props.confirm ?? confirmPassword)(entered)
    const from = typeof route.query.from === 'string' ? route.query.from : ''
    await router.replace(from.startsWith('/admin') ? from : '/admin')
  } catch {
    error.value = t('adminPasswordWrong')
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <AuthLayout>
    <form class="flex flex-col gap-4" data-testid="admin-confirm-password" @submit.prevent="submit">
      <h1 class="text-xl font-semibold">{{ t('confirmPassword') }}</h1>
      <p class="text-sm text-muted-foreground">{{ t('adminPasswordIntro') }}</p>
      <Notice v-if="error" kind="error" :message="error" />
      <label class="block text-sm">
        {{ t('password') }}
        <input v-model="password" class="mt-1 block w-full rounded-md border border-border bg-card px-3 py-2" type="password" autocomplete="current-password" required />
      </label>
      <button class="self-start rounded-md bg-primary px-4 py-2 text-sm font-medium text-primary-foreground disabled:opacity-60" type="submit" :disabled="busy">
        {{ t('confirmPassword') }}
      </button>
    </form>
  </AuthLayout>
</template>
