// @vitest-environment happy-dom
import { describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import type { AttachmentsApi } from '@/attachments/api'
import type { AttachmentPage, FolderFile, FoldersApi } from '@/documents/foldersApi'
import { en } from '@/i18n/en'
import AttachmentIndexView from './AttachmentIndexView.vue'

function file(overrides: Partial<FolderFile> = {}): FolderFile {
  return {
    id: 'att-1',
    record_id: 'att-1',
    document_type: 'invoice',
    document_id: 77,
    original_filename: 'signed-contract.pdf',
    description: '',
    mime_type: 'application/pdf',
    size_bytes: 2048,
    uploaded_by_name: 'Alice Owner',
    created: '2026-06-01 00:00:00.000Z',
    is_image: false,
    inline_viewable: true,
    ...overrides,
  }
}

function makeFake() {
  const attachmentIndex = vi.fn(async (): Promise<AttachmentPage> => ({
    items: [file()],
    total: 1,
    page: 1,
    per_page: 25,
  }))
  const updateDescription = vi.fn(async (_slug: string, _id: string, description: string) => file({ description }))
  const api = {
    list: vi.fn(),
    create: vi.fn(),
    get: vi.fn(),
    update: vi.fn(),
    remove: vi.fn(),
    attachmentIndex,
    updateDescription,
    updateFile: vi.fn(),
  } as unknown as FoldersApi
  const download = vi.fn(async () => ({ blob: new Blob(['%PDF']), filename: 'signed-contract.pdf' }))
  const attachments = { list: vi.fn(), upload: vi.fn(), remove: vi.fn(), download } as unknown as AttachmentsApi
  return { api, attachments, attachmentIndex, updateDescription }
}

async function mountView(fake: ReturnType<typeof makeFake>) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/:company/documents', name: 'documents', component: { template: '<div />' } },
      { path: '/:company/sales/invoices/:id', name: 'sales-invoices-show', component: { template: '<div />' } },
      { path: '/:company/purchases/bills/:id', name: 'purchases-bills-show', component: { template: '<div />' } },
      { path: '/:company/inbox/:id', name: 'inbox-item', component: { template: '<div />' } },
      { path: '/:company/documents/attached', name: 'documents-attached', component: AttachmentIndexView },
      { path: '/:company/dashboard', name: 'staff-home', component: { template: '<div />' } },
    ],
  })
  await router.push('/acme/documents/attached')
  await router.isReady()
  const i18n = createI18n({ legacy: false, locale: 'en', messages: { en } })
  const wrapper = mount(AttachmentIndexView, {
    props: { api: fake.api, attachments: fake.attachments },
    global: { plugins: [router, i18n] },
  })
  await flushPromises()
  return { wrapper }
}

describe('AttachmentIndexView', () => {
  it('lists attached files with their source, uploader and size', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake)

    expect(fake.attachmentIndex).toHaveBeenCalledWith('acme', '', 1)
    const row = wrapper.get('[data-testid="attachment-row"]')
    expect(row.text()).toContain('signed-contract.pdf')
    expect(row.text()).toContain('Invoices')
    expect(row.text()).toContain('#77')
    expect(row.text()).toContain('Alice Owner')
    expect(row.text()).toContain('2 KB')
  })

  it('saves a description and reloads the page', async () => {
    const fake = makeFake()
    const { wrapper } = await mountView(fake)

    await wrapper.get('[data-testid="attachment-description"]').trigger('click')
    await wrapper.get('[data-testid="attachment-description-input"]').setValue('Customer purchase order')
    await wrapper.get('[data-testid="attachment-description-submit"]').trigger('click')
    await flushPromises()

    expect(fake.updateDescription).toHaveBeenCalledWith('acme', 'att-1', 'Customer purchase order')
    expect(fake.attachmentIndex).toHaveBeenCalledTimes(2)
    expect(wrapper.get('[role="status"]').text()).toContain('Description updated')
  })

  it('searches file names through the server', async () => {
    vi.useFakeTimers()
    try {
      const fake = makeFake()
      const { wrapper } = await mountView(fake)
      await wrapper.get('[data-testid="attachment-search"]').setValue('contract')
      await vi.advanceTimersByTimeAsync(300)
      await flushPromises()

      expect(fake.attachmentIndex).toHaveBeenLastCalledWith('acme', 'contract', 1)
    } finally {
      vi.useRealTimers()
    }
  })
})
