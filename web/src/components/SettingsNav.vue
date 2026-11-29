<script setup lang="ts">
import { companyBySlug } from '@/auth/me'
import { cachedMe } from '@/auth/session'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'

const { t } = useI18n()
const route = useRoute()

const personal = [
  { name: 'profile', label: 'profile' },
  { name: 'security-settings', label: 'settingsSecurity' },
  { name: 'settings-companies', label: 'companies' },
  { name: 'settings-inbox-email', label: 'inboxEmailHeading' },
  { name: 'report-groups-index', label: 'reportGroupsTitle' },
  { name: 'appearance-settings', label: 'settingsAppearance' },
  { name: 'navigation-settings', label: 'settingsNavigation' },
  { name: 'legal-settings', label: 'settingsLegal' },
] as const

const companySlug = () => (typeof route.params.company === 'string' ? route.params.company : '')
const canBackUp = () => {
  const me = cachedMe('staff')
  return !!me && companyBySlug(me, companySlug())?.role === 'owner'
}
</script>

<template>
  <nav class="mb-8 flex flex-wrap gap-x-4 gap-y-1 border-b border-border pb-3 text-sm" data-testid="settings-nav">
    <RouterLink
      v-for="item in personal"
      :key="item.name"
      :to="{ name: item.name }"
      class="underline-offset-2 hover:underline"
      :class="route.name === item.name ? 'font-semibold text-primary' : 'text-muted-foreground'"
    >
      {{ t(item.label) }}
    </RouterLink>
    <template v-if="companySlug()">
      <RouterLink
        :to="{ name: 'settings-company', params: { company: companySlug() } }"
        class="underline-offset-2 hover:underline"
        :class="route.name === 'settings-company' ? 'font-semibold text-primary' : 'text-muted-foreground'"
      >
        {{ t('companySettingsTitle') }}
      </RouterLink>
      <RouterLink
        :to="{ name: 'settings-invoices', params: { company: companySlug() } }"
        class="underline-offset-2 hover:underline"
      >
        {{ t('invoiceSettingsTitle') }}
      </RouterLink>
      <RouterLink
        :to="{ name: 'settings-other-names', params: { company: companySlug() } }"
        class="underline-offset-2 hover:underline"
        :class="route.name === 'settings-other-names' ? 'font-semibold text-primary' : 'text-muted-foreground'"
      >
        {{ t('otherNamesTitle') }}
      </RouterLink>
      <RouterLink
        :to="{ name: 'settings-inventory', params: { company: companySlug() } }"
        class="underline-offset-2 hover:underline"
        :class="route.name === 'settings-inventory' ? 'font-semibold text-primary' : 'text-muted-foreground'"
      >
        {{ t('inventorySettingsTitle') }}
      </RouterLink>
      <RouterLink
        :to="{ name: 'settings-payroll', params: { company: companySlug() } }"
        class="underline-offset-2 hover:underline"
        :class="route.name === 'settings-payroll' ? 'font-semibold text-primary' : 'text-muted-foreground'"
      >
        {{ t('payrollSettingsTitle') }}
      </RouterLink>
      <RouterLink v-if="canBackUp()" :to="`/${companySlug()}/settings/backup-and-export`"
        class="underline-offset-2 hover:underline"
        :class="route.name === 'settings-backup' ? 'font-semibold text-primary' : 'text-muted-foreground'">
        {{ t('settingsBackupTitle') }}
      </RouterLink>
    </template>
  </nav>
</template>
