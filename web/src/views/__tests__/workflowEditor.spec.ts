// SPDX-License-Identifier: GPL-3.0-or-later
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { flushPromises, type VueWrapper } from '@vue/test-utils'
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

/** The input or select of a label in a wrapper. */
function field(w: VueWrapper, label: string) {
  const l = w.findAll('label').find((x) => x.text() === label)
  if (!l) throw new Error(`no label ${label}`)
  return w.get(`[id="${l.attributes('for')}"]`)
}

function button(w: VueWrapper, name: string) {
  const b = w.findAll('button').find((x) => x.text() === name)
  if (!b) throw new Error(`no button ${name}`)
  return b
}

/** Waits for the check of a text that contains a part. */
async function checked(part: string) {
  await vi.waitFor(async () => {
    await flushPromises()
    if (!checks.some((c) => c.content.includes(part))) throw new Error(`not checked: ${part}`)
  })
  return checks.filter((c) => c.content.includes(part)).slice(-1)[0]!.content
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
  it('inserts elements from the palette with their dialogs', async () => {
    const { w } = await mountEditor()
    const palette = w.get('[data-palette]')
    expect(palette.attributes('role')).toBe('toolbar')
    await button(w, 'End event').trigger('click')
    expect(w.get('dialog').text()).toContain('New: End event')
    expect((field(w, 'ID').element as HTMLInputElement).value).toBe('end-2')
    await w.get('form#element-dialog').trigger('submit')
    let text = await checked('end-2')
    expect(text).toBe(NEW_WORKFLOW + '  - {id: end-2, type: endEvent}\n')

    await button(w, 'Service task').trigger('click')
    await w.get('form#element-dialog').trigger('submit')
    expect(w.get('[data-dialog-problems]').text()).toBe('Please check: Action.')
    await field(w, 'Action').setValue('dns.record.create')
    await flushPromises()
    const rows = w.findAll('[data-row="input"]')
    expect(rows.map((r) => (r.find('input').element as HTMLInputElement).value)).toEqual([
      'zone',
      'ttl',
    ])
    expect(rows[1]!.text()).toContain('integer, optional')
    expect(w.text()).toContain('Instance variables set from the result: ${result.id}.')
    await rows[0]!.findAll('input')[1]!.setValue('example.com')
    await field(w, 'Next elements').setValue('end')
    await w.get('form#element-dialog').trigger('submit')
    text = await checked('dns.record.create')
    expect(text).toContain(
      '  - {id: end-2, type: endEvent}\n  - {id: task, type: serviceTask, action: dns.record.create, input: {zone: example.com}, next: end}\n',
    )

    await button(w, 'Trigger').trigger('click')
    await field(w, 'Kind').setValue('webhook')
    await field(w, 'Webhook').setValue('netbox')
    await w.get('form#element-dialog').trigger('submit')
    text = await checked('webhook')
    expect(text).toContain('triggers:\n  - {webhook: netbox}\nelements:\n')
    w.unmount()
  })

  it('edits an element chosen in the diagram or at the cursor', async () => {
    const { w } = await mountEditor()
    const start = w.get('svg[data-drawing] [data-element="start"]')
    expect(start.attributes('role')).toBe('button')
    await start.trigger('keydown', { key: 'Enter' })
    expect(w.get('dialog').text()).toContain('Edit: Start event')
    expect((field(w, 'Next elements').element as HTMLInputElement).value).toBe('end')
    await field(w, 'Name (English)').setValue('Begin')
    await w.get('form#element-dialog').trigger('submit')
    const text = await checked('Begin')
    expect(text).toContain('  - {id: start, type: startEvent, name: Begin, next: end}\n')
    // The edited element is at the cursor: it is marked and can be edited again.
    await flushPromises()
    expect(w.get('[data-element="start"]').attributes('data-selected')).toBe('true')
    await button(w, 'Edit the element at the cursor').trigger('click')
    expect((field(w, 'Name (English)').element as HTMLInputElement).value).toBe('Begin')
    w.unmount()
  })
})
