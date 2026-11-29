<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import AppShell from '@/components/AppShell.vue'

const { t } = useI18n()
const route = useRoute()

const items = [
  { name: 'admin-dashboard', label: 'adminOverview' },
  { name: 'admin-security', label: 'adminSecurity' },
  { name: 'admin-settings', label: 'adminFeatureToggles' },
  { name: 'admin-users', label: 'adminUsers' },
  { name: 'admin-support', label: 'adminSupport' },
  { name: 'admin-companies', label: 'adminCompanies' },
  { name: 'admin-mail', label: 'adminMail' },
] as const
</script>

<template>
  <AppShell>
    <div class="mb-6 rounded-lg border border-border bg-muted/40 p-3">
      <p class="text-xs font-medium uppercase tracking-wide text-muted-foreground">{{ t('adminPortal') }}</p>
      <nav class="mt-2 flex flex-wrap gap-x-4 gap-y-1 text-sm" :aria-label="t('adminPortal')" data-testid="admin-nav">
        <RouterLink
          v-for="item in items"
          :key="item.name"
          :to="{ name: item.name }"
          class="underline-offset-2 hover:underline"
          :class="route.name === item.name ? 'font-semibold text-primary' : 'text-muted-foreground'"
        >
          {{ t(item.label) }}
        </RouterLink>
      </nav>
    </div>
    <slot />
  </AppShell>
</template>
