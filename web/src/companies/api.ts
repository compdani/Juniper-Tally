import { clientFor } from '@/auth/clients'

/**
 * US company onboarding and settings.
 *
 * GET  /api/lineledger/company-setup
 * POST /api/lineledger/companies
 * GET  /api/lineledger/companies/{slug}/settings
 * PUT  /api/lineledger/companies/{slug}/settings
 *
 * The port is US-only; the setup options endpoint returns the 50 states plus
 * DC, the selectable home currencies, fiscal months, timezones and bases.
 */

const API_PREFIX = '/api/lineledger'

export type AccountingBasis = 'accrual' | 'cash'
export type StartMode = 'fresh' | 'import'
export type ImportMode = 'opening_balance' | 'full_history'

export interface SelectOption {
  value: string
  label: string
}

export interface RegionOption {
  code: string
  name: string
}

export interface CurrencyOption {
  code: string
  name: string
  label: string
}

export interface TimezoneOption {
  label: string
  value: string
}

export interface SetupDefaults {
  country: string
  currency_code: string
  fiscal_year_start_month: number
  accounting_basis: AccountingBasis
  timezone: string
  organization_type: string
  contribution_method: string
  features: Record<string, boolean>
}

export interface OrganizationTypeOption {
  value: string
  label: string
  description: string
  help: string
}

export interface ModuleOption {
  key: string
  label: string
  description: string
  default: boolean
}

export interface CompanySetupOptions {
  country: string
  country_label: string
  regions: RegionOption[]
  currencies: CurrencyOption[]
  fiscal_year_start_months: SelectOption[]
  timezones: TimezoneOption[]
  region_timezones: Record<string, string>
  accounting_bases: SelectOption[]
  organization_types: OrganizationTypeOption[]
  modules: ModuleOption[]
  sections?: Record<string, boolean>
  defaults: SetupDefaults
}

export interface CompanyView {
  id: string
  name: string
  slug: string
  country: string
  region: string
  currency_code: string
  fiscal_year_start_month: number
  timezone: string
  accounting_basis: AccountingBasis
  setup_completed_at: string
  updated: string
  capabilities: Record<string, boolean>
}

export interface CreatedCompany extends CompanyView {
  next: string
}

export interface CompanySettings extends CompanyView {
  lock_date: string
  warn_date: string
  agentic_writes?: boolean
  organization_type?: string
  contribution_method?: string
  features_employees?: boolean
  features_inventory?: boolean
  features_fixed_assets?: boolean
  features_estimates?: boolean
  features_sales_orders?: boolean
  features_purchase_orders?: boolean
  features_recurring_invoices?: boolean
  features_recurring_bills?: boolean
  features_classes?: boolean
  features_locations?: boolean
  features_budgets?: boolean
  features_membership?: boolean
  features_fundraising?: boolean
  features_funds?: boolean
  mcp_writes_available?: boolean
  legal_name?: string
  phone?: string
  email?: string
  website?: string
  address_line1?: string
  address_city?: string
  sections?: Record<string, boolean>
  brand_name?: string
  brand_initials?: string
  brand_text_color?: string
  brand_background_color?: string
  document_logo_max_height?: number
  logo_url?: string
  document_logo_url?: string
}

export interface CreateCompanyPayload {
  name: string
  region?: string
  currency_code?: string
  fiscal_year_start_month?: number
  timezone?: string
  accounting_basis?: AccountingBasis
  start_mode?: StartMode
  import_mode?: ImportMode
  start_date?: string
  organization_type?: string
  contribution_method?: string
  features_employees?: boolean
  features_inventory?: boolean
  features_fixed_assets?: boolean
  features_estimates?: boolean
  features_sales_orders?: boolean
  features_purchase_orders?: boolean
  features_recurring_invoices?: boolean
  features_recurring_bills?: boolean
  features_classes?: boolean
  features_locations?: boolean
  features_budgets?: boolean
  features_membership?: boolean
  features_fundraising?: boolean
}

export interface UpdateCompanySettingsPayload {
  name?: string
  region?: string
  currency_code?: string
  fiscal_year_start_month?: number
  timezone?: string
  accounting_basis?: AccountingBasis
  lock_date?: string
  warn_date?: string
  agentic_writes?: boolean
  organization_type?: string
  contribution_method?: string
  features_employees?: boolean
  features_inventory?: boolean
  features_fixed_assets?: boolean
  features_estimates?: boolean
  features_sales_orders?: boolean
  features_purchase_orders?: boolean
  features_recurring_invoices?: boolean
  features_recurring_bills?: boolean
  features_classes?: boolean
  features_locations?: boolean
  features_budgets?: boolean
  features_membership?: boolean
  features_fundraising?: boolean
  features_funds?: boolean
  legal_name?: string
  phone?: string
  email?: string
  website?: string
  address_line1?: string
  address_city?: string
  expected_updated: string
}

export interface SaveLease {
  token: string
  version: string
}

export interface CompanyApi {
  setupOptions(): Promise<CompanySetupOptions>
  createCompany(payload: CreateCompanyPayload): Promise<CreatedCompany>
  getSettings(slug: string): Promise<CompanySettings>
  updateSettings(
    slug: string,
    payload: UpdateCompanySettingsPayload,
    lease?: SaveLease,
  ): Promise<CompanySettings>
}

export interface CompanyApiOptions {
  fetchImpl?: typeof fetch
  token?: () => string | null
  baseUrl?: string
}

export class CompanyApiError extends Error {
  readonly status: number
  readonly payload: unknown
  readonly fields: Record<string, string[]>

  constructor(
    status: number,
    message: string,
    payload: unknown = null,
    fields: Record<string, string[]> = {},
  ) {
    super(message)
    this.name = 'CompanyApiError'
    this.status = status
    this.payload = payload
    this.fields = fields
  }
}

function settingsPath(slug: string): string {
  return `${API_PREFIX}/companies/${encodeURIComponent(slug)}/settings`
}

export function createCompanyApi(options: CompanyApiOptions = {}): CompanyApi {
  const baseURL = options.baseUrl ?? ''

  function staffToken(): string | null {
    if (options.token) {
      return options.token()
    }
    return clientFor('staff').authStore.token || null
  }

  async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
    const headers = new Headers(init.headers)
    headers.set('Accept', 'application/json')
    const token = staffToken()
    if (token) {
      headers.set('Authorization', `Bearer ${token}`)
    }
    let body = init.body
    if (body !== undefined && body !== null) {
      headers.set('Content-Type', 'application/json')
      body = JSON.stringify(body)
    }
    const fetchImpl = options.fetchImpl ?? globalThis.fetch.bind(globalThis)
    let response: Response
    try {
      response = await fetchImpl(`${baseURL}${path}`, { ...init, headers, body })
    } catch {
      throw new CompanyApiError(0, 'network')
    }
    const payload = await readPayload(response)
    if (!response.ok) {
      throw new CompanyApiError(
        response.status,
        errorMessage(payload, response.status),
        payload,
        fieldErrors(payload),
      )
    }
    return payload as T
  }

  return {
    setupOptions() {
      return request<CompanySetupOptions>(`${API_PREFIX}/company-setup`)
    },
    createCompany(payload) {
      return request<CreatedCompany>(`${API_PREFIX}/companies`, {
        method: 'POST',
        body: payload as unknown as BodyInit,
      })
    },
    getSettings(slug) {
      return request<CompanySettings>(settingsPath(slug))
    },
    updateSettings(slug, payload, lease) {
      const headers: Record<string, string> = {}
      if (lease) {
        headers['X-Edit-Lock-Token'] = lease.token
        headers['X-Edit-Lock-Version'] = lease.version
      }
      return request<CompanySettings>(settingsPath(slug), {
        method: 'PUT',
        headers,
        body: payload as unknown as BodyInit,
      })
    },
  }
}

async function readPayload(response: Response): Promise<unknown> {
  const text = await response.text()
  if (!text) {
    return null
  }
  try {
    return JSON.parse(text) as unknown
  } catch {
    return text
  }
}

function errorMessage(payload: unknown, status: number): string {
  if (payload && typeof payload === 'object' && 'message' in payload) {
    const message = (payload as { message?: unknown }).message
    if (typeof message === 'string' && message.trim()) {
      return message
    }
  }
  return `Company request failed (${status}).`
}

function fieldErrors(payload: unknown): Record<string, string[]> {
  if (!payload || typeof payload !== 'object' || !('errors' in payload)) {
    return {}
  }
  const raw = (payload as { errors?: unknown }).errors
  if (!raw || typeof raw !== 'object') {
    return {}
  }
  const fields: Record<string, string[]> = {}
  for (const [key, value] of Object.entries(raw)) {
    if (Array.isArray(value)) {
      fields[key] = value.filter((item): item is string => typeof item === 'string')
    } else if (typeof value === 'string') {
      fields[key] = [value]
    }
  }
  return fields
}

export const companyApi: CompanyApi = createCompanyApi()
