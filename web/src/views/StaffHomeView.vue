<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { companyBySlug } from '@/auth/me'
import { cachedMe } from '@/auth/session'
import AppShell from '@/components/AppShell.vue'

const { t } = useI18n()
const route = useRoute()
const me = computed(() => cachedMe('staff'))
const slug = computed(() => (typeof route.params.company === 'string' ? route.params.company : ''))
const company = computed(() => (me.value ? companyBySlug(me.value, slug.value) : undefined))

function companyPath(suffix: string): string {
  return slug.value ? `/${slug.value}/${suffix}` : '/companies'
}

const accountsPath = computed(() => companyPath('accounting/accounts'))
const journalsPath = computed(() => companyPath('accounting/journal-entries'))
const assetsPath = computed(() => companyPath('accounting/assets'))
const bankingPath = computed(() => companyPath('banking'))
const transfersPath = computed(() => companyPath('transfers'))
const inventoryPath = computed(() => companyPath('inventory'))
const invoicesPath = computed(() => companyPath('sales/invoices'))
const creditMemosPath = computed(() => companyPath('sales/credit-memos'))
const estimatesPath = computed(() => companyPath('estimates'))
const billsPath = computed(() => companyPath('purchases/bills'))
const expensesPath = computed(() => companyPath('expenses'))
const reportsPath = computed(() => companyPath('reports'))
const agingPath = computed(() => companyPath('reports/aging'))
const statementsPath = computed(() => companyPath('reports/financial-statements'))
const trialBalancePath = computed(() => companyPath('reports/trial-balance'))
const importPath = computed(() => companyPath('import-from-quickbooks'))
const contactsPath = computed(() => companyPath('contacts'))
const payrollPath = computed(() => companyPath('payroll'))
const taxPath = computed(() => companyPath('tax'))
const currenciesPath = computed(() => companyPath('settings/currencies'))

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
    <p v-if="me" class="text-sm text-muted-foreground">{{ t('signedInAs', { email: me.email }) }}</p>
    <h1 class="mt-2 text-2xl font-semibold">{{ company?.name }}</h1>
    <p v-if="company" class="mt-2 text-sm">{{ t('role') }}: {{ roleLabel(company.role) }}</p>
    <p class="mt-6 text-sm">{{ t('shellNote') }}</p>

    <h2 class="mt-8 text-lg font-semibold">{{ t('contactsHeading') }}</h2>
    <div class="mt-3 grid gap-3 sm:grid-cols-2">
      <RouterLink
        :to="contactsPath"
        class="block rounded-lg border border-border bg-card px-4 py-4 hover:bg-muted"
        data-testid="contacts-link"
      >
        <span class="font-medium text-primary underline-offset-2 hover:underline">{{ t('contactsLink') }}</span>
        <span class="mt-1 block text-sm text-muted-foreground">{{ t('contactsHomeNote') }}</span>
      </RouterLink>
    </div>

    <h2 class="mt-8 text-lg font-semibold">{{ t('accountingHeading') }}</h2>
    <div class="mt-3 grid gap-3 sm:grid-cols-2">
      <RouterLink
        :to="accountsPath"
        class="block rounded-lg border border-border bg-card px-4 py-4 hover:bg-muted"
        data-testid="accounts-link"
      >
        <span class="font-medium text-primary underline-offset-2 hover:underline">{{ t('accountsLink') }}</span>
        <span class="mt-1 block text-sm text-muted-foreground">{{ t('accountsHomeNote') }}</span>
      </RouterLink>
      <RouterLink
        :to="journalsPath"
        class="block rounded-lg border border-border bg-card px-4 py-4 hover:bg-muted"
        data-testid="journal-entries-link"
      >
        <span class="font-medium text-primary underline-offset-2 hover:underline">{{ t('journalsLink') }}</span>
        <span class="mt-1 block text-sm text-muted-foreground">{{ t('journalsHomeNote') }}</span>
      </RouterLink>
      <RouterLink
        :to="assetsPath"
        class="block rounded-lg border border-border bg-card px-4 py-4 hover:bg-muted"
        data-testid="assets-link"
      >
        <span class="font-medium text-primary underline-offset-2 hover:underline">{{ t('assetsLink') }}</span>
        <span class="mt-1 block text-sm text-muted-foreground">{{ t('assetsHomeNote') }}</span>
      </RouterLink>
      <RouterLink
        :to="bankingPath"
        class="block rounded-lg border border-border bg-card px-4 py-4 hover:bg-muted"
        data-testid="banking-link"
      >
        <span class="font-medium text-primary underline-offset-2 hover:underline">{{ t('bankingLink') }}</span>
        <span class="mt-1 block text-sm text-muted-foreground">{{ t('bankingHomeNote') }}</span>
      </RouterLink>
      <RouterLink
        :to="transfersPath"
        class="block rounded-lg border border-border bg-card px-4 py-4 hover:bg-muted"
        data-testid="transfers-link"
      >
        <span class="font-medium text-primary underline-offset-2 hover:underline">{{ t('transfersTitle') }}</span>
        <span class="mt-1 block text-sm text-muted-foreground">{{ t('transfersHomeNote') }}</span>
      </RouterLink>
      <RouterLink
        :to="invoicesPath"
        class="block rounded-lg border border-border bg-card px-4 py-4 hover:bg-muted"
        data-testid="invoices-link"
      >
        <span class="font-medium text-primary underline-offset-2 hover:underline">{{ t('invoicesLink') }}</span>
        <span class="mt-1 block text-sm text-muted-foreground">{{ t('invoicesHomeNote') }}</span>
      </RouterLink>
      <RouterLink
        :to="companyPath('sales-receipts')"
        class="block rounded-lg border border-border bg-card px-4 py-4 hover:bg-muted"
      >
        <span class="font-medium text-primary underline-offset-2 hover:underline">{{ t('salesReceiptsTitle') }}</span>
        <span class="mt-1 block text-sm text-muted-foreground">{{ t('salesReceiptsHomeNote') }}</span>
      </RouterLink>
      <RouterLink
        :to="creditMemosPath"
        class="block rounded-lg border border-border bg-card px-4 py-4 hover:bg-muted"
        data-testid="credit-memos-link"
      >
        <span class="font-medium text-primary underline-offset-2 hover:underline">{{ t('creditMemosLink') }}</span>
        <span class="mt-1 block text-sm text-muted-foreground">{{ t('creditMemosHomeNote') }}</span>
      </RouterLink>
      <RouterLink
        :to="estimatesPath"
        class="block rounded-lg border border-border bg-card px-4 py-4 hover:bg-muted"
        data-testid="estimates-link"
      >
        <span class="font-medium text-primary underline-offset-2 hover:underline">{{ t('estimatesLink') }}</span>
        <span class="mt-1 block text-sm text-muted-foreground">{{ t('estimatesHomeNote') }}</span>
      </RouterLink>
      <RouterLink
        :to="billsPath"
        class="block rounded-lg border border-border bg-card px-4 py-4 hover:bg-muted"
        data-testid="bills-link"
      >
        <span class="font-medium text-primary underline-offset-2 hover:underline">{{ t('billsLink') }}</span>
        <span class="mt-1 block text-sm text-muted-foreground">{{ t('billsHomeNote') }}</span>
      </RouterLink>
      <RouterLink
        :to="expensesPath"
        class="block rounded-lg border border-border bg-card px-4 py-4 hover:bg-muted"
        data-testid="expenses-link"
      >
        <span class="font-medium text-primary underline-offset-2 hover:underline">{{ t('expensesLink') }}</span>
        <span class="mt-1 block text-sm text-muted-foreground">{{ t('expensesHomeNote') }}</span>
      </RouterLink>
      <RouterLink
        :to="reportsPath"
        class="block rounded-lg border border-border bg-card px-4 py-4 hover:bg-muted"
      >
        <span class="font-medium text-primary underline-offset-2 hover:underline">Reports</span>
        <span class="mt-1 block text-sm text-muted-foreground">Browse financial, sales, purchase, and operational reports.</span>
      </RouterLink>
      <RouterLink
        :to="agingPath"
        class="block rounded-lg border border-border bg-card px-4 py-4 hover:bg-muted"
        data-testid="aging-link"
      >
        <span class="font-medium text-primary underline-offset-2 hover:underline">{{ t('agingLink') }}</span>
        <span class="mt-1 block text-sm text-muted-foreground">{{ t('agingHomeNote') }}</span>
      </RouterLink>
      <RouterLink
        :to="statementsPath"
        class="block rounded-lg border border-border bg-card px-4 py-4 hover:bg-muted"
        data-testid="financial-statements-link"
      >
        <span class="font-medium text-primary underline-offset-2 hover:underline">{{ t('statementsLink') }}</span>
        <span class="mt-1 block text-sm text-muted-foreground">{{ t('statementsHomeNote') }}</span>
      </RouterLink>
      <RouterLink
        :to="trialBalancePath"
        class="block rounded-lg border border-border bg-card px-4 py-4 hover:bg-muted"
        data-testid="trial-balance-link"
      >
        <span class="font-medium text-primary underline-offset-2 hover:underline">{{ t('trialBalanceLink') }}</span>
        <span class="mt-1 block text-sm text-muted-foreground">{{ t('trialBalanceHomeNote') }}</span>
      </RouterLink>
      <RouterLink
        :to="importPath"
        class="block rounded-lg border border-border bg-card px-4 py-4 hover:bg-muted"
        data-testid="quickbooks-import-link"
      >
        <span class="font-medium text-primary underline-offset-2 hover:underline">{{ t('quickbooksImportLink') }}</span>
        <span class="mt-1 block text-sm text-muted-foreground">{{ t('quickbooksImportHomeNote') }}</span>
      </RouterLink>
    </div>

    <h2 class="mt-8 text-lg font-semibold">{{ t('payrollTitle') }}</h2>
    <div class="mt-3 grid gap-3 sm:grid-cols-2">
      <RouterLink
        :to="payrollPath"
        class="block rounded-lg border border-border bg-card px-4 py-4 hover:bg-muted"
        data-testid="payroll-link"
      >
        <span class="font-medium text-primary underline-offset-2 hover:underline">{{ t('payrollLink') }}</span>
        <span class="mt-1 block text-sm text-muted-foreground">{{ t('payrollHomeNote') }}</span>
      </RouterLink>
      <RouterLink
        :to="taxPath"
        class="block rounded-lg border border-border bg-card px-4 py-4 hover:bg-muted"
        data-testid="tax-returns-link"
      >
        <span class="font-medium text-primary underline-offset-2 hover:underline">{{ t('taxLink') }}</span>
        <span class="mt-1 block text-sm text-muted-foreground">{{ t('taxHomeNote') }}</span>
      </RouterLink>
    </div>

    <h2 class="mt-8 text-lg font-semibold">{{ t('settingsHeading') }}</h2>
    <div class="mt-3 grid gap-3 sm:grid-cols-2">
      <RouterLink
        :to="currenciesPath"
        class="block rounded-lg border border-border bg-card px-4 py-4 hover:bg-muted"
        data-testid="currencies-link"
      >
        <span class="font-medium text-primary underline-offset-2 hover:underline">{{ t('currenciesLink') }}</span>
        <span class="mt-1 block text-sm text-muted-foreground">{{ t('currenciesHomeNote') }}</span>
      </RouterLink>
    </div>

    <h2 class="mt-8 text-lg font-semibold">{{ t('inventoryHeading') }}</h2>
    <div class="mt-3 grid gap-3 sm:grid-cols-2">
      <RouterLink
        :to="inventoryPath"
        class="block rounded-lg border border-border bg-card px-4 py-4 hover:bg-muted"
        data-testid="inventory-link"
      >
        <span class="font-medium text-primary underline-offset-2 hover:underline">{{ t('inventoryLink') }}</span>
        <span class="mt-1 block text-sm text-muted-foreground">{{ t('inventoryHomeNote') }}</span>
      </RouterLink>
    </div>
  </AppShell>
</template>
