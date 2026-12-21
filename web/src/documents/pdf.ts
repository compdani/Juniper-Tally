import { clientFor } from '@/auth/clients'

/** A fetched PDF plus the file name the server suggested for it. */
export interface CompanyPDF {
  blob: Blob
  filename: string
}

/**
 * Fetches a company document PDF with the staff session's Bearer token. A plain
 * `window.open` on the API URL cannot carry the Authorization header, so every
 * print path goes through here.
 */
export async function fetchCompanyPDF(company: string, path: string): Promise<CompanyPDF> {
  const token = clientFor('staff').authStore.token
  const response = await fetch(`/api/lineledger/companies/${encodeURIComponent(company)}/${path}`, {
    headers: { Accept: 'application/pdf', Authorization: `Bearer ${token}` },
  })
  if (!response.ok || !response.headers.get('Content-Type')?.includes('application/pdf')) {
    throw new Error('Could not open the PDF.')
  }
  const disposition = response.headers.get('Content-Disposition') ?? ''
  return {
    blob: await response.blob(),
    filename: /filename="?([a-z0-9._-]+)/i.exec(disposition)?.[1] ?? 'document.pdf',
  }
}

/**
 * Opens a blank tab synchronously, while the click's user activation is still
 * live, so a PDF fetched afterwards can be shown without a popup blocker
 * refusing it. Returns null when the browser blocked the tab.
 */
export function openPendingTab(): Window | null {
  const tab = window.open('about:blank', '_blank')
  if (tab) tab.opener = null
  return tab
}

/** Points a pending tab at a fetched PDF; the Blob URL is revoked a minute later. */
export function showPDFInTab(tab: Window, blob: Blob): void {
  const url = URL.createObjectURL(blob)
  tab.location.href = url
  window.setTimeout(() => URL.revokeObjectURL(url), 60_000)
}

/** Fetches a PDF into a tab opened beforehand, closing the tab if the fetch fails. */
export async function loadPDFIntoTab(tab: Window, company: string, path: string): Promise<void> {
  try {
    const { blob } = await fetchCompanyPDF(company, path)
    showPDFInTab(tab, blob)
  } catch (err) {
    tab.close()
    throw err
  }
}
