<script setup lang="ts">
import { companyBySlug } from '@/auth/me'
import { cachedMe } from '@/auth/session'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { computed } from 'vue'

const { t } = useI18n()
const route = useRoute()

const personal = [
  { path: '/settings/profile', label: 'profileTitle' },
  { path: '/settings/security', label: 'settingsSecurity' },
  { path: '/settings/security/authorized-apps', label: 'authorizedAppsTitle' },
  { path: '/settings/companies', label: 'companies' },
  { path: '/settings/report-groups', label: 'reportGroupsTitle' },
  { path: '/settings/appearance', label: 'settingsAppearance' },
  { path: '/settings/navigation', label: 'settingsNavigation' },
  { path: '/settings/legal', label: 'settingsLegal' },
  { path: '/settings/inbox-email', label: 'inboxEmailHeading' },
] as const

const companyLinks = [
  { path: 'company', label: 'companySettingsTitle' },
  { path: 'invoices', label: 'invoiceSettingsTitle' },
  { path: 'currencies', label: 'currenciesTitle' },
  { path: 'inventory', label: 'inventorySettingsTitle' },
  { path: 'payroll', label: 'payrollSettingsTitle' },
] as const

const slug = computed(() => typeof route.params.company === 'string' ? route.params.company : '')
const canBackUp = computed(() => {
  const me = cachedMe('staff')
  return !!me && companyBySlug(me, slug.value)?.role === 'owner'
})
</script>

<template>
  <nav class="border-b border-border pb-4 md:self-start md:border-b-0" aria-label="Settings" data-testid="settings-nav">
    <div class="ui-sidebar-group">
      <h2 class="ui-sidebar-heading">{{ t('settingsAccountGroup') }}</h2>
      <ul role="list" class="ui-sidebar-group-links">
        <li v-for="item in personal" :key="item.path" class="min-w-0">
          <RouterLink :to="item.path" class="ui-sidebar-item">{{ t(item.label) }}</RouterLink>
        </li>
      </ul>
    </div>
    <template v-if="slug">
      <div class="ui-sidebar-group">
        <h2 class="ui-sidebar-heading">{{ t('settingsCompanyGroup') }}</h2>
        <ul role="list" class="ui-sidebar-group-links">
          <li v-for="item in companyLinks" :key="item.path" class="min-w-0">
            <RouterLink :to="`/${slug}/settings/${item.path}`" class="ui-sidebar-item">{{ t(item.label) }}</RouterLink>
          </li>
          <li v-if="canBackUp" class="min-w-0">
            <RouterLink :to="`/${slug}/settings/backup-and-export`" class="ui-sidebar-item">{{ t('settingsBackupTitle') }}</RouterLink>
          </li>
        </ul>
      </div>
      <div class="ui-sidebar-group">
        <h2 class="ui-sidebar-heading">{{ t('settingsListsGroup') }}</h2>
        <ul role="list" class="ui-sidebar-group-links">
          <li><RouterLink :to="`/${slug}/settings/lists`" class="ui-sidebar-item">{{ t('listsTitle') }}</RouterLink></li>
          <li><RouterLink :to="`/${slug}/settings/lists/other-names`" class="ui-sidebar-item">{{ t('otherNamesTitle') }}</RouterLink></li>
        </ul>
      </div>
    </template>
  </nav>
</template>
