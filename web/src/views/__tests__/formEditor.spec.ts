// SPDX-License-Identifier: GPL-3.0-or-later
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { flushPromises, type VueWrapper } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'

const fake = vi.hoisted(() => ({ api: undefined as unknown }))
vi.mock('@/api/client', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/client')>()),
  api: new Proxy({}, { get: (_, prop) => (fake.api as Record<string | symbol, unknown>)[prop] }),
}))

import FormEditorView from '../workflows/FormEditorView.vue'
import CodeEditor from '@/components/ui/CodeEditor.vue'
import { FakeApi } from '@/__tests__/fakeApi'
import { memoryStorage, mountWith } from '@/__tests__/helpers'
import { NEW_FORM, problemsOf } from '@/workflows/editor'

// jsdom has no layout; CodeMirror measures text with ranges.
Range.prototype.getClientRects = () =>
  Object.assign([], { item: () => null }) as unknown as DOMRectList
Range.prototype.getBoundingClientRect = () => new DOMRect()

const hostForm = {
  name: 'preview',
  elements: { host: { type: 'text', label: 'Host', rules: ['required'] } },
}

let api: FakeApi
let bodies: { content: string; values?: Record<string, unknown> }[]
beforeEach(() => {
  api = new FakeApi()
  fake.api = api.client
  bodies = []
  vi.stubGlobal('localStorage', memoryStorage())
  api.on('GET /api/v1/workflow-editor/catalog', () => [200, { forms: ['ask-host'] }])
  api.on('GET /api/v1/workflow-editor/forms/{name}', () => [
    200,
    { name: 'ask-host', content: 'elements:\n  host: {type: text}\n' },
  ])
  api.on('POST /api/v1/workflow-forms/preview', (b) => {
    const body = b as { content: string; values?: Record<string, unknown> }
    bodies.push(body)
    if (body.content.includes('nope')) {
      return [
        400,
        {
          error: {
            code: 'invalid_form',
            message: 'element "x" (line 2): unknown type nope\nline 4: mapping values',
          },
        },
      ]
    }
    if (!body.values) return [200, { form: hostForm, checked: false }]
    if (body.values.host === 'bad') {
      return [200, { form: hostForm, checked: true, errors: [{ field: 'host', code: 'option' }] }]
    }
    return [200, { form: hostForm, checked: true, values: body.values }]
  })
})

async function mountEditor() {
  const r = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/workflows', name: 'workflows', component: { template: '<div />' } },
      { path: '/workflows/form-editor', name: 'workflow-form-editor', component: FormEditorView },
    ],
  })
  await r.push('/workflows/form-editor')
  const w = mountWith(FormEditorView, { global: { plugins: [r] }, attachTo: document.body })
  await flushPromises()
  return w
}

function button(w: VueWrapper, name: string) {
  const b = w.findAll('button').find((x) => x.text() === name)
  if (!b) throw new Error(`no button ${name}`)
  return b
}

async function waitFor(cond: () => boolean, timeout = 1000) {
  await vi.waitFor(
    async () => {
      await flushPromises()
      if (!cond()) throw new Error('not yet')
    },
    { timeout },
  )
}

describe('FormEditorView', () => {
  it('reads the lines of problems from the messages of the server', () => {
    expect(problemsOf('element "x" (line 2): unknown type\n\nline 4: bad\nno line')).toEqual([
      { line: 2, message: 'element "x" (line 2): unknown type' },
      { line: 4, message: 'bad' },
      { message: 'no line' },
    ])
  })

  it('shows the form while typing, marks problems and checks values', async () => {
    const w = await mountEditor()
    expect(bodies[0]).toEqual({ content: NEW_FORM })
    // Vueform is loaded on demand.
    await waitFor(() => w.find('input[name="host"]').exists(), 10000)
    expect(w.get('[data-check-status]').text()).toBe('The file is valid.')

    const ed = w.findComponent(CodeEditor)
    ed.vm.$emit('update:modelValue', 'elements:\n  x: {type: nope}\n')
    await waitFor(() => bodies.length >= 2)
    await flushPromises()
    expect(w.get('[data-check-status]').text()).toBe('2 problems')
    expect(w.text()).toContain('The form shows the last version that dcdash could read.')
    expect(w.find('input[name="host"]').exists()).toBe(true)
    const problem = w.findAll('li button')[1]!
    expect(problem.text()).toContain('Line 4')
    await problem.trigger('click')
    expect((ed.vm as unknown as { cursor: () => number }).cursor()).toBe(
      'elements:\n  x: {type: nope}\n'.length,
    )

    ed.vm.$emit('update:modelValue', NEW_FORM)
    await waitFor(() => bodies.length >= 3)
    await flushPromises()
    expect(w.get('[data-check-status]').text()).toBe('The file is valid.')

    await w.get('input[name="host"]').setValue('bad')
    await button(w, 'Check').trigger('click')
    await waitFor(() => w.text().includes('This option is not available (any more).'))
    expect(bodies.slice(-1)[0]!.values).toEqual({ host: 'bad' })
    await w.get('input[name="host"]').setValue('web1')
    await button(w, 'Check').trigger('click')
    await waitFor(() => w.find('[data-checked]').exists())
    expect(w.get('[data-checked]').text()).toContain('The values are valid.')
    expect(w.get('[data-checked] pre').text()).toContain('"host": "web1"')
    expect(JSON.parse(localStorage.getItem('dcdash.formEditor')!).content).toBe(NEW_FORM)
    w.unmount()
  })

  it('opens a loaded form', async () => {
    const w = await mountEditor()
    await w.get('select').setValue('ask-host')
    await button(w, 'Open').trigger('click')
    await flushPromises()
    expect((w.get('input').element as HTMLInputElement).value).toBe('ask-host')
    expect(w.get('.cm-content').text()).toContain('host: {type: text}')
    w.unmount()
  })
})
