<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import AuthLayout from '@/components/AuthLayout.vue'

const { t } = useI18n()
</script>

<template>
  <AuthLayout>
    <div class="flex flex-col gap-4">
      <h1 class="text-xl font-semibold">{{ t('noAccessTitle') }}</h1>
      <p>{{ t('noAccessBody') }}</p>
      <RouterLink class="text-sm text-primary underline-offset-2 hover:underline" to="/">{{ t('noAccessHome') }}</RouterLink>
    </div>
  </AuthLayout>
</template>
