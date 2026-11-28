<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { companyBySlug } from '@/auth/me'
import { cachedMe } from '@/auth/session'
import AppShell from '@/components/AppShell.vue'

const { t } = useI18n()
const route = useRoute()

const slug = computed(() => (typeof route.params.company === 'string' ? route.params.company : ''))
const me = computed(() => cachedMe('staff'))
const company = computed(() => (me.value ? companyBySlug(me.value, slug.value) : undefined))

const cards = [
  {
    name: 'payroll-employees',
    testid: 'payroll-hub-employees',
    title: 'payrollHubEmployees',
    body: 'payrollHubEmployeesNote',
  },
  {
    name: 'pay-runs',
    testid: 'payroll-hub-runs',
    title: 'payrollHubRuns',
    body: 'payrollHubRunsNote',
  },
  {
    name: 'payroll-remittances',
    testid: 'payroll-hub-remittances',
    title: 'payrollHubRemittances',
    body: 'payrollHubRemittancesNote',
  },
  {
    name: 'payroll-t4',
    testid: 'payroll-hub-t4',
    title: 'payrollHubT4',
    body: 'payrollHubT4Note',
  },
  {
    name: 'payroll-rl1',
    testid: 'payroll-hub-rl1',
    title: 'payrollHubRl1',
    body: 'payrollHubRl1Note',
  },
  {
    name: 'payroll-roe',
    testid: 'payroll-hub-roe',
    title: 'payrollHubRoe',
    body: 'payrollHubRoeNote',
  },
] as const
</script>

<template>
  <AppShell>
    <div>
      <p v-if="company" class="text-sm text-muted-foreground">{{ company.name }}</p>
      <h1 class="mt-1 text-2xl font-semibold">{{ t('payrollTitle') }}</h1>
      <p class="mt-2 max-w-2xl text-sm text-muted-foreground">{{ t('payrollIntro') }}</p>
    </div>

    <div class="mt-6 grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
      <RouterLink
        v-for="card in cards"
        :key="card.name"
        :to="{ name: card.name, params: { company: slug } }"
        :data-testid="card.testid"
        class="rounded-lg border border-border bg-card p-5 transition hover:border-primary"
      >
        <h2 class="text-lg font-semibold">{{ t(card.title) }}</h2>
        <p class="mt-2 text-sm text-muted-foreground">{{ t(card.body) }}</p>
      </RouterLink>
    </div>
  </AppShell>
</template>
