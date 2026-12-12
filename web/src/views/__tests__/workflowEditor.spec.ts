// SPDX-License-Identifier: GPL-3.0-or-later
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'

const fake = vi.hoisted(() => ({ api: undefined as unknown }))
vi.mock('@/api/client', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/client')>()),
  api: new Proxy({}, { get: (_, prop) => (fake.api as Record<string | symbol, unknown>)[prop] }),
}))

import WorkflowEditorView from '../workflows/WorkflowEditorView.vue'
import CodeEditor from '@/components/ui/CodeEditor.vue'
import { FakeApi } from '@/__tests__/fakeApi'
import { memoryStorage, mountWith } from '@/__tests__/helpers'
import { NEW_WORKFLOW } from '@/workflows/editor'

// jsdom has no layout; CodeMirror measures text with ranges.
Range.prototype.getClientRects = () =>
  Object.assign([], { item: () => null }) as unknown as DOMRectList
Range.prototype.getBoundingClientRect = () => new DOMRect()

const DRAFT_KEY = 'dcdash.workflowEditor'

const catalog = {
  actions: [
    {
      id: 'dns.record.create',
      description: 'Creates a DNS record',
      input: [
        { name: 'zone', type: 'string', optional: false },
        { name: 'ttl', type: 'integer', optional: true },
      ],
      output: [{ name: 'id', type: 'string', optional: false }],
      idempotent: false,
      undo: 'dns.record.delete',
    },
  ],
  forms: ['ask-host'],
  roles: ['ops'],
  webhooks: ['netbox'],
  workflows: ['create-user'],
  slots: [{ name: 'dns.zone.toolbar', context: ['zone'], description: 'Zone page' }],
  sources: [{ name: 'switch.ports', params: ['switch'], description: 'Ports' }],
}

const twoNodes = {
  nodes: [
    { id: 'start', type: 'startEvent' },
    { id: 'end', type: 'endEvent' },
  ],
  edges: [{ from: 'start', to: 'end', kind: 'flow' }],
}

let api: FakeApi
let checks: { name: string; content: string }[]
beforeEach(() => {
  api = new FakeApi()
  fake.api = api.client
  checks = []
  vi.stubGlobal('localStorage', memoryStorage())
  api.on('GET /api/v1/workflow-editor/catalog', () => [200, catalog])
  api.on('POST /api/v1/workflow-editor/check', (b) => {
    const body = b as { name: string; content: string }
    checks.push(body)
    if (body.content.includes('broken')) {
      return [
        200,
        {
          valid: false,
          problems: [
            { line: 2, message: 'mapping values are not allowed here', source: 'check' },
            { message: 'calls the workflow ghost', source: 'check' },
          ],
        },
      ]
    }
    return [200, { valid: true, problems: [], diagram: twoNodes }]
  })
})

function router() {
  return createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/workflows', name: 'workflows', component: { template: '<div />' } },
      { path: '/workflows/editor', name: 'workflow-editor', component: WorkflowEditorView },
    ],
  })
}

async function mountEditor(path = '/workflows/editor') {
  const r = router()
  await r.push(path)
  const w = mountWith(WorkflowEditorView, { global: { plugins: [r] }, attachTo: document.body })
  await flushPromises()
  return { w, r }
}

describe('WorkflowEditorView', () => {
  it('checks a new workflow and shows its diagram', async () => {
    const { w } = await mountEditor()
    expect(checks[0]).toEqual({ name: 'draft', content: NEW_WORKFLOW })
    expect(w.get('[data-check-status]').text()).toBe('The file is valid.')
    expect(w.findAll('svg[data-drawing] [data-element]')).toHaveLength(2)
    expect(w.get('.cm-content').text()).toContain('title: {en: New workflow')
    w.unmount()
  })

  it('checks while typing, keeps the last diagram and shows the line of a problem', async () => {
    const { w } = await mountEditor()
    const ed = w.findComponent(CodeEditor)
    ed.vm.$emit('update:modelValue', 'title: x\nbroken: [\n')
    await vi.waitFor(async () => {
      await flushPromises()
      if (checks.length < 2) throw new Error('not checked')
    })
    await flushPromises()
    expect(w.get('[data-check-status]').text()).toBe('2 problems')
    expect(w.text()).toContain('The diagram shows the last version that dcdash could read.')
    expect(w.findAll('svg[data-drawing] [data-element]')).toHaveLength(2)
    const problem = w.findAll('li button')[0]!
    expect(problem.text()).toContain('Line 2')
    await problem.trigger('click')
    expect((ed.vm as unknown as { cursor: () => number }).cursor()).toBe(
      'title: x\nbroken: ['.length,
    )
    // The draft stays in the browser.
    expect(JSON.parse(localStorage.getItem(DRAFT_KEY)!)).toEqual({
      name: 'draft',
      content: 'title: x\nbroken: [\n',
    })
    w.unmount()
  })

  it('opens a loaded workflow from the query and from the list', async () => {
    api.on('GET /api/v1/workflows/{name}', (_, params) => [
      200,
      {
        name: (params as { path: { name: string } }).path.name,
        content: 'title: Loaded\n',
      },
    ])
    const { w, r } = await mountEditor('/workflows/editor?open=create-user')
    expect(checks[0]).toEqual({ name: 'create-user', content: 'title: Loaded\n' })
    expect(r.currentRoute.value.query).toEqual({})
    await w.get('select').setValue('create-user')
    const openButton = w.findAll('button').find((b) => b.text() === 'Open')!
    expect(openButton.attributes('disabled')).toBeUndefined()
    await w
      .findAll('button')
      .find((b) => b.text() === 'New')!
      .trigger('click')
    await flushPromises()
    expect(w.get('input').element.value).toBe('draft')
    w.unmount()
  })

  it('restores the draft of the browser and rejects invalid names', async () => {
    localStorage.setItem(DRAFT_KEY, JSON.stringify({ name: 'mine', content: 'title: Mine\n' }))
    const { w } = await mountEditor()
    expect(checks[0]).toEqual({ name: 'mine', content: 'title: Mine\n' })
    await w.get('input').setValue('Bad Name')
    expect(w.text()).toContain('Lower-case letters, digits and -, at most 64.')
    const dl = w.findAll('button').find((b) => b.text() === 'Download')!
    expect(dl.attributes('disabled')).toBeDefined()
    w.unmount()
  })
})
