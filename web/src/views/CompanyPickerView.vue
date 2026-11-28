<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { staffHomePath } from '@/auth/me'
import { cachedMe } from '@/auth/session'
import AppShell from '@/components/AppShell.vue'
import Notice from '@/components/Notice.vue'

const { t } = useI18n()
const route = useRoute()
const me = computed(() => cachedMe('staff'))
const unavailable = computed(() => route.query.unavailable === '1')

function href(slug: string): string {
  return staffHomePath(slug) ?? '/companies'
}

function roleLabel(role: string): string {
  switch (role) {
    case 'owner':
      return t('roleOwner')
    case 'admin':
      return t('roleAdmin')
    case 'accountant':
      return t('roleAccountant')
    case 'custom':
      return t('roleCustom')
    default:
      return role
  }
}
</script>

<template>
  <AppShell>
    <h1 class="text-2xl font-semibold">{{ t('companiesTitle') }}</h1>
    <p class="mt-2 text-sm text-muted-foreground">{{ t('companiesIntro') }}</p>
    <div v-if="unavailable" class="mt-4">
      <Notice kind="error" :message="t('companyUnavailable')" />
    </div>
    <p v-if="me && me.companies.length === 0" class="mt-6 text-sm">{{ t('companiesEmpty') }}</p>
    <ul v-else-if="me" class="mt-6 divide-y divide-border rounded-lg border border-border bg-card">
      <li v-for="company in me.companies" :key="company.id">
        <RouterLink class="flex items-center justify-between gap-4 px-4 py-3 hover:bg-muted" :to="href(company.slug)">
          <span class="font-medium">{{ company.name }}</span>
          <span class="text-sm text-muted-foreground">{{ roleLabel(company.role) }}</span>
        </RouterLink>
      </li>
    </ul>
  </AppShell>
</template>
