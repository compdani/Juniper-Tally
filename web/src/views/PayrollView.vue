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
    name: 'payroll-schedules',
    testid: 'payroll-hub-schedules',
    title: 'payrollHubSchedules',
    body: 'payrollHubSchedulesNote',
  },
  {
    name: 'time-entries',
    testid: 'payroll-hub-time-entries',
    title: 'payrollHubTimeEntries',
    body: 'payrollHubTimeEntriesNote',
  },
  {
    name: 'time-off-policies',
    testid: 'payroll-hub-time-off-policies',
    title: 'payrollHubTimeOffPolicies',
    body: 'payrollHubTimeOffPoliciesNote',
  },
  {
    name: 'time-off-requests',
    testid: 'payroll-hub-time-off-requests',
    title: 'payrollHubTimeOffRequests',
    body: 'payrollHubTimeOffRequestsNote',
  },
  {
    name: 'payroll-staff-calendar',
    testid: 'payroll-hub-staff-calendar',
    title: 'staffCalendarHeading',
    body: 'payrollHubStaffCalendarNote',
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
