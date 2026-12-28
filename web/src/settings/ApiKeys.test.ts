// @vitest-environment happy-dom
import { afterEach, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import ApiKeys from './ApiKeys.vue'

vi.mock('@/auth/clients', () => ({ clientFor: () => ({ authStore: { token: 'test-session' } }) }))
afterEach(() => vi.unstubAllGlobals())

it('requires confirmation, shows the secret once and revokes a company key', async () => {
  const endpoint = '/api/lineledger/companies/acme/api-keys'
  const confirm = '/api/lineledger/auth/confirm-password'
  const request = vi.fn()
    .mockResolvedValueOnce(Response.json({ data: [] }))
    .mockResolvedValueOnce(new Response(null, { status: 422 }))
    .mockResolvedValueOnce(new Response(null, { status: 204 }))
    .mockResolvedValueOnce(Response.json({ data: {
      id: 'key1', label: 'Reports', last_four: '1234', abilities: ['accounts:read'], plaintext: 'sample-secret-1234',
    } }))
    .mockResolvedValueOnce(new Response(null, { status: 204 }))
    .mockResolvedValueOnce(new Response(null, { status: 204 }))
  vi.stubGlobal('fetch', request)
  const wrapper = mount(ApiKeys, { props: { slug: 'acme' } })
  await flushPromises()
  const click = async (name: string) => wrapper.findAll('button').find(b => b.text() === name)!.trigger('click')
  await click('Create API key')
  await wrapper.get('input[maxlength]').setValue('Reports')
  expect(wrapper.get('[type=submit]').attributes('disabled')).toBeDefined()
  await wrapper.get('[data-resource=accounts]').setValue('read')
  const submit = async () => {
    await wrapper.get('input[type=password]').setValue('test-password')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
  }
  await submit()
  expect(request).toHaveBeenCalledTimes(2)
  expect(wrapper.get('[role=alert]').text()).toContain('incorrect')
  await submit()
  expect(request.mock.calls.map(([url]) => url)).toEqual([endpoint, confirm, confirm, endpoint])
  expect(JSON.parse(request.mock.calls[3][1].body)).toEqual({ label: 'Reports', abilities: ['accounts:read'], expires_at: null })
  expect(wrapper.get<HTMLInputElement>('input[readonly]').element.value).toBe('sample-secret-1234')
  await click('Done')
  expect(wrapper.find('input[readonly]').exists()).toBe(false)
  expect(wrapper.text()).toContain('••••1234')
  await click('Revoke')
  await submit()
  expect(request.mock.calls[4][0]).toBe(confirm)
  expect(request).toHaveBeenLastCalledWith(endpoint + '/key1', expect.objectContaining({ method: 'DELETE' }))
  expect(wrapper.text()).toContain('Revoked')
  wrapper.unmount()
})
