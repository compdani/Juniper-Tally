// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { defineComponent, ref } from 'vue'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { clearRememberedMe, rememberMe } from '@/auth/session'
import { i18n } from '@/i18n'
import ClassSelect from './ClassSelect.vue'

let wrapper: VueWrapper | undefined
const submitted = vi.fn()

function signIn(sections: string[]) {
  rememberMe({
    id: 'u1', email: 'a@example.com', name: 'A', locale: 'en', audience: 'staff',
    companies: [{ id: 'c1', slug: 'acme', name: 'Acme', role: 'member', sections }],
  })
}

function setup(start: number | string | null = 1, reply?: Response) {
  const fetchMock = vi.fn(async (_url: string, _init: RequestInit) =>
    reply ?? new Response(JSON.stringify({ id: 9, record_id: 'r9', name: 'West', is_active: true }), { status: 201 }))
  vi.stubGlobal('fetch', fetchMock)
  const value = ref(start)
  const Form = defineComponent({
    components: { ClassSelect },
    setup() {
      const rows = ref([{ id: 1, name: 'East' }])
      const id = (row: { id: number }) => (typeof start === 'string' ? String(row.id) : row.id)
      return { rows, value, id, submitted }
    },
    template: `<form @submit.prevent="submitted">
      <ClassSelect slug="acme" v-model="value" class="ui-field" data-testid="line" @created="rows.push($event)">
        <option :value="null">None</option>
        <option v-for="row in rows" :key="row.id" :value="id(row)">{{ row.name }}</option>
      </ClassSelect></form>`,
  })
  wrapper = mount(Form, { attachTo: document.body, global: { plugins: [i18n] } })
  const select = wrapper.get<HTMLSelectElement>('select')
  const labels = () => select.findAll('option').map((option) => option.text())
  const shown = () => select.element.selectedOptions[0]?.textContent?.trim()
  const add = async (name: string) => {
    await select.setValue('__add_class__')
    const input = document.querySelector<HTMLInputElement>('[data-testid="class-add-name"]')!
    input.value = name
    input.dispatchEvent(new Event('input'))
    document.querySelector('[data-testid="class-add-form"]')!
      .dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }))
    await flushPromises()
  }
  return { fetchMock, value, select, labels, shown, add }
}

beforeEach(() => signIn(['lists']))
afterEach(() => {
  wrapper?.unmount()
  wrapper = undefined
  submitted.mockReset()
  clearRememberedMe()
  vi.unstubAllGlobals()
})

describe('ClassSelect', () => {
  it('adds a class and chooses it without submitting the form around it', async () => {
    const { fetchMock, value, labels, add } = setup()
    await add('  West ')
    const [url, init] = fetchMock.mock.calls[0]!
    expect(url).toContain('/companies/acme/reference-lists/classifications')
    expect(init.method).toBe('POST')
    expect(JSON.parse(String(init.body))).toEqual({ name: 'West', is_active: true })
    // happy-dom keeps a stale selectedIndex when an option is inserted, so this
    // checks the value and not the text shown.
    expect(value.value).toBe(9)
    expect(labels()).toEqual(['None', 'East', 'West', '+ Add class…'])
    expect(document.querySelector('[data-testid="class-add-form"]')).toBeNull()
    expect(submitted).not.toHaveBeenCalled()
  })

  it('keeps a text ID as text', async () => {
    const { value, add } = setup('1')
    await add('West')
    expect(value.value).toBe('9')
  })

  it('goes back to the earlier class on cancel', async () => {
    const { fetchMock, value, select, shown } = setup()
    await select.setValue('__add_class__')
    expect(value.value).toBe(1)
    document.querySelector<HTMLButtonElement>('[data-testid="class-add-cancel"]')!.click()
    await flushPromises()
    expect(value.value).toBe(1)
    expect(shown()).toBe('East')
    expect(fetchMock).not.toHaveBeenCalled()
  })

  it('shows why a name was refused and stays open', async () => {
    const { value, add } = setup(1, new Response(JSON.stringify({
      message: 'The given data was invalid.', errors: { name: ['The name has already been taken.'] },
    }), { status: 422 }))
    await add('East')
    expect(document.querySelector('[data-testid="class-add-form"]')!.textContent).toContain('The name has already been taken.')
    expect(value.value).toBe(1)
  })

  it('is a plain picker for people who cannot edit lists', async () => {
    signIn(['vendors'])
    const { labels, value, select } = setup(null)
    expect(labels()).toEqual(['None', 'East'])
    await select.setValue('1')
    expect(value.value).toBe(1)
  })
})
