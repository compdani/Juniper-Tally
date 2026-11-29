import { createRouter, createWebHistory, type Router, type RouterHistory } from 'vue-router'
import { isCompanySlug, type Audience } from '@/auth/constants'
import { companyBySlug } from '@/auth/me'
import { validateSession } from '@/auth/session'
import type { AuthFailure } from '@/auth/types'
import { safeInternalPath } from '@/format'
import { i18n } from '@/i18n'
import { routes } from './routes'

/** Staff routes whose first segment is a company slug and require membership. */
const COMPANY_ROUTES = new Set([
  'staff-home',
  'contacts',
  'quickbooks-import',
  ...['', 'trial-balance', 'receivables', 'payables', 'cheques', 'deposits'].map((step) => `opening-balances-${step}`),
  'banking',
  'banking-register',
  'banking-transfers',
  'banking-reconcile',
  'banking-reconciliation-show',
  'banking-rules',
  'banking-statement-imports',
  'banking-statement-import',
  'banking-import-legacy',
  'inventory',
  'accounting-accounts',
  'accounting-journals',
  'journal-entry-templates',
  'journal-entry-templates-create',
  'journal-entry-templates-edit',
  'recurring-journal',
  'recurring-journal-create',
  'recurring-journal-show',
  'recurring-journal-edit',
  'recurring',
  'recurring-create',
  'recurring-show',
  'recurring-edit',
  'accounting-assets',
  'payroll',
  'tax-returns',
  'sales-invoices',
  'sales-credit-memos',
  'sales-receipts',
  'sales-receipts-create',
  'sales-receipts-show',
  'sales-receipts-edit',
  'purchases-bills',
  'purchase-orders',
  'purchase-orders-create',
  'purchase-orders-show',
  'purchase-orders-edit',
  'vendor-credits',
  'vendor-credits-create',
  'vendor-credits-show',
  'vendor-credits-edit',
  'expenses',
  'expenses-create',
  'expenses-show',
  'expenses-edit',
  'budgets',
  'budgets-create',
  'budgets-edit',
  'reports',
  'report-viewer',
  'reports-memorized',
  'report-print',
  'report-sales-rep-detail',
  'report-contact-statement',
  'report-stock-history',
  'report-payroll-register',
  'reports-aging',
  'reports-statements',
  'reports-trial-balance',
  'settings-currencies',
  'settings-company',
  'settings-backup',
  'reminders',
  'donations',
  'donations-create',
  'donations-show',
  'donations-edit',
  'grants',
  'grants-create',
  'grants-show',
  'grants-edit',
  'members',
  'members-create',
  'members-show',
  'members-edit',
  'settings-membership-levels',
])

export function createAppRouter(history: RouterHistory = createWebHistory()): Router {
  const router = createRouter({
    history,
    routes,
  })

  router.beforeEach(async (to) => {
    if (to.meta.audience !== 'staff') {
      return true
    }

    try {
      const me = await validateSession('staff')
      if (to.name === 'legal-accept') {
        return me.outstandingLegal?.length ? true : { name: 'companies' }
      }
      if (me.outstandingLegal?.length) {
        return { name: 'legal-accept', query: { from: to.fullPath } }
      }
      if (to.name === 'welcome') {
        // Laravel redirects /welcome to the picker once the user belongs to a
        // company.
        return me.companies.length > 0 ? { name: 'companies' } : true
      }
      if (to.name === 'companies-restore') return true
      if (me.companies.length === 0) {
        // EnsureUserHasCompany: a staff user with no company lands on company
        // creation. The welcome and legal pages stay reachable.
        return { name: 'welcome' }
      }
      if (typeof to.name === 'string' && COMPANY_ROUTES.has(to.name)) {
        const slug = typeof to.params.company === 'string' ? to.params.company : ''
        if (!isCompanySlug(slug)) {
          return { name: 'not-found' }
        }
        if (!companyBySlug(me, slug)) {
          return { name: 'companies', query: { unavailable: '1' } }
        }
      }
      return true
    } catch (err) {
      const failure = asFailure(err)
      if (failure.code === 'network' || failure.code === 'unexpected') {
        const from = safeInternalPath(to.fullPath)
        return { name: 'session-error', query: from ? { from } : { audience: 'staff' satisfies Audience } }
      }
      if (failure.code === 'forbidden') {
        return { name: 'staff-login', query: { notice: 'unavailable' } }
      }
      return to.name === 'oauth-consent' ? { name: 'staff-login', hash: to.hash } : { name: 'staff-login' }
    }
  })

  router.afterEach((to) => {
    if (typeof document === 'undefined') {
      return
    }
    const key = typeof to.meta.title === 'string' ? to.meta.title : 'appName'
    document.title = `${String(i18n.global.t(key))} · Juniper Tally`
  })

  return router
}

function asFailure(err: unknown): AuthFailure {
  if (err && typeof err === 'object' && 'code' in err && 'status' in err) {
    return err as AuthFailure
  }
  return { code: 'unexpected', status: 0, message: '' }
}
