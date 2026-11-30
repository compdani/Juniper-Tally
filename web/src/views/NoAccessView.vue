<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import AuthLayout from '@/components/AuthLayout.vue'

const { t } = useI18n()
</script>

<template>
  <AuthLayout>
    <h1 class="text-xl font-semibold">{{ t('sectionAccessTitle') }}</h1>
    <p>{{ t('sectionAccessBody') }}</p>
  </AuthLayout>
</template>
