// SPDX-License-Identifier: GPL-3.0-or-later
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'

const fake = vi.hoisted(() => ({ api: undefined as unknown }))
vi.mock('@/api/client', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/client')>()),
  api: new Proxy({}, { get: (_, prop) => (fake.api as Record<string | symbol, unknown>)[prop] }),
}))

import WorkflowsView from '../workflows/WorkflowsView.vue'
import StartWorkflowView from '../workflows/StartWorkflowView.vue'
import WorkflowInstanceView from '../workflows/WorkflowInstanceView.vue'
import WorkflowTaskView from '../workflows/WorkflowTaskView.vue'
import FormPreviewView from '../workflows/FormPreviewView.vue'
import WorkflowDefinitionView from '../workflows/WorkflowDefinitionView.vue'
import { useToastStore } from '@/stores/toast'
import { FakeApi, apiError } from '@/__tests__/fakeApi'
import { mountWith, buttonName } from '@/__tests__/helpers'
import { sessionInfo } from '@/__tests__/fakeApi'
import { useSessionStore } from '@/stores/session'

let api: FakeApi
beforeEach(() => {
  api = new FakeApi()
  fake.api = api.client
})
afterEach(() => {
  vi.useRealTimers()
})

function lastToast(): string | undefined {
  const l = useToastStore().toasts
  return l[l.length - 1]?.message
}

function router() {
  return createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/workflows', name: 'workflows', component: WorkflowsView },
      { path: '/workflows/:name/start', name: 'workflow-start', component: StartWorkflowView },
      {
        path: '/workflows/:name/definition',
        name: 'workflow-definition',
        component: WorkflowDefinitionView,
      },
      {
        path: '/workflows/instances/:id',
        name: 'workflow-instance',
        component: WorkflowInstanceView,
      },
      {
        path: '/workflows/instances/:id/tasks/:token',
        name: 'workflow-task',
        component: WorkflowTaskView,
      },
      {
        path: '/workflows/form-preview',
        name: 'workflow-form-preview',
        component: FormPreviewView,
      },
      { path: '/workflows/editor', name: 'workflow-editor', component: { template: '<div />' } },
    ],
  })
}

const createUser = {
  name: 'create-user',
  title: { en: 'Create user', de: 'Benutzer anlegen' },
  description: { en: 'Creates an AD user' },
  version: 'abc123',
  modified: '2026-12-11T10:00:00Z',
  input: {
    type: 'object',
    required: ['name'],
    properties: {
      name: { type: 'string', title: 'Account name' },
      password: { type: 'string', writeOnly: true, title: 'Password' },
      groups: { type: 'integer', title: 'Count' },
    },
  },
  canStart: true,
  canRead: false,
}

const instance = {
  id: '0123456789abcdef',
  workflow: 'create-user',
  version: 'abc123def4567890',
  state: 'incident',
  starter: { username: 'alice', displayName: 'Alice', source: 'ldap' },
  input: { name: 'jdoe', password: '[secret]' },
  vars: { dn: 'CN=jdoe' },
  steps: 3,
  started: '2026-12-11T10:00:00Z',
  deadline: '2027-01-10T10:00:00Z',
}

function detail(state = 'incident') {
  return {
    instance: {
      ...instance,
      state,
      ...(state === 'incident' ? {} : { ended: '2026-12-11T10:05:00Z' }),
    },
    title: { en: 'Create user' },
    elements: { create: { type: 'serviceTask', name: { en: 'Create the user' } } },
    tokens:
      state === 'incident'
        ? [
            {
              id: 't1',
              element: 'create',
              state: 'incident',
              error: { code: 'forbidden', message: 'permission denied' },
            },
          ]
        : [],
    completions: [
      { seq: 1, element: 'reserve', action: 'dhcp.reservation.add', input: {}, output: {} },
    ],
    history: [
      { time: '2026-12-11T10:00:00Z', token: 't1', element: 'start', event: 'entered' },
      {
        time: '2026-12-11T10:00:01Z',
        token: 't1',
        element: 'create',
        event: 'incident',
        code: 'forbidden',
        message: 'permission denied',
      },
    ],
  }
}

describe('Workflows', () => {
  it('lists the workflows and the instances', async () => {
    api.on('GET /api/v1/workflows', () => [
      200,
      [
        createUser,
        { ...createUser, name: 'audit', title: { en: 'Audit' }, canStart: false, canRead: true },
      ],
    ])
    const queries: unknown[] = []
    api.on('GET /api/v1/workflow-instances', (_, p) => {
      queries.push(p?.query)
      return [200, [instance]]
    })
    api.on('GET /api/v1/workflow-tasks', () => [
      200,
      [
        {
          instance: '0123456789abcdef',
          workflow: 'create-user',
          title: { en: 'Create user', de: 'Benutzer anlegen' },
          token: 't1',
          element: 'approve',
          name: { en: 'Approve', de: 'Freigeben' },
          form: 'approve',
          since: '2026-12-11T10:05:00Z',
          started: '2026-12-11T10:00:00Z',
        },
      ],
    ])
    const r = router()
    await r.push('/workflows')
    const w = mountWith(WorkflowsView, { global: { plugins: [r] }, locale: 'de' })
    await flushPromises()
    expect(w.find('#workflow-tasks').text()).toBe('Meine offenen Aufgaben')
    const task = w.findAll('a').find((a) => a.text() === 'Freigeben')
    expect(task?.attributes('href')).toBe('/workflows/instances/0123456789abcdef/tasks/t1')
    expect(w.text()).toContain('Benutzer anlegen')
    expect(w.text()).toContain('Creates an AD user')
    expect(w.findAll('a').filter((a) => a.text() === 'Starten')).toHaveLength(1)
    // Only the workflow with definition:read links to its definition.
    expect(w.findAll('a').filter((a) => a.text() === 'Definition')).toHaveLength(1)
    expect(w.text()).toContain('Fehler')
    expect(w.text()).toContain('Alice')
    await w.findAll('input[type="checkbox"]')[0]!.setValue(true)
    await flushPromises()
    expect(queries[queries.length - 1]).toEqual({ active: true, mine: undefined })
  })

  it('starts a workflow from a button with the context of its page', async () => {
    api.on('GET /api/v1/workflows/{name}', () => [200, createUser])
    let body: unknown
    api.on('POST /api/v1/workflows/{name}/instances', (b) => {
      body = b
      return [201, instance]
    })
    api.on('GET /api/v1/workflow-instances/{id}', () => [200, detail()])
    const r = router()
    await r.push({
      path: '/workflows/create-user/start',
      query: { slot: 'directories.directory.toolbar', context: '{"name":"lab"}' },
    })
    const w = mountWith(StartWorkflowView, { global: { plugins: [r] } })
    await flushPromises()
    // The field of the same name is filled in from the context.
    expect((w.findAll('input')[0]!.element as HTMLInputElement).value).toBe('lab')
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(body).toEqual({
      input: { name: 'lab' },
      slot: 'directories.directory.toolbar',
      context: { name: 'lab' },
    })
  })

  it('starts a workflow with the generated form', async () => {
    api.on('GET /api/v1/workflows/{name}', () => [200, createUser])
    let body: unknown
    api.on('POST /api/v1/workflows/{name}/instances', (b) => {
      body = b
      return [201, instance]
    })
    api.on('GET /api/v1/workflow-instances/{id}', () => [200, detail()])
    const r = router()
    await r.push('/workflows/create-user/start')
    const w = mountWith(StartWorkflowView, { global: { plugins: [r] } })
    await flushPromises()
    expect(w.text()).toContain('Start Create user')
    expect(w.find('input[type="password"]').exists()).toBe(true)

    // Client-side checks first.
    await w.find('form').trigger('submit')
    expect(w.text()).toContain('Required')
    const inputs = w.findAll('input')
    await inputs[0]!.setValue('jdoe')
    await inputs[2]!.setValue('x')
    await w.find('form').trigger('submit')
    expect(w.text()).toContain('Enter a whole number.')
    expect(api.calls.some((c) => c.route.startsWith('POST'))).toBe(false)

    // The server rejects the input.
    api.on('POST /api/v1/workflows/{name}/instances', () => [
      400,
      { error: { code: 'invalid_input', message: 'name: too short' } },
    ])
    await inputs[2]!.setValue('2')
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(w.text()).toContain('The input does not match the workflow: name: too short')

    api.on('POST /api/v1/workflows/{name}/instances', (b) => {
      body = b
      return [201, instance]
    })
    await inputs[1]!.setValue('geheim')
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(body).toEqual({ input: { name: 'jdoe', password: 'geheim', groups: 2 } })
    expect(r.currentRoute.value.name).toBe('workflow-instance')
  })

  it('starts a workflow with its start form and the options of a data source', async () => {
    api.on('GET /api/v1/workflows/{name}', () => [
      200,
      {
        ...createUser,
        canStart: true,
        canRead: false,
        startForm: {
          name: 'start',
          elements: {
            name: { type: 'text', label: 'Account', rules: ['required'] },
            project: { type: 'select', label: 'Project', items: { source: 'projects' } },
          },
        },
      },
    ])
    const sources: unknown[] = []
    api.on('GET /api/v1/form-sources/{source}', (_, p) => {
      sources.push(p?.path)
      return [200, [{ value: 'lab', label: 'Lab' }]]
    })
    let posts = 0
    let body: unknown
    api.on('POST /api/v1/workflows/{name}/instances', (b) => {
      body = b
      posts++
      if (posts === 1) {
        return [
          400,
          {
            error: {
              code: 'invalid_input',
              message: 'invalid',
              fields: [{ field: 'project', code: 'option' }],
            },
          },
        ]
      }
      return [201, { ...instance, id: 'new1' }]
    })
    api.on('GET /api/v1/workflow-instances/{id}', () => [200, detail()])
    const r = router()
    await r.push('/workflows/create-user/start')
    const w = mountWith(StartWorkflowView, { global: { plugins: [r] }, attachTo: document.body })
    await vi.waitFor(async () => {
      await flushPromises()
      if (!w.find('input[name="name"]').exists()) throw new Error('no form')
    }, 10000) // Vueform is loaded on demand
    expect(sources).toContainEqual({ source: 'projects' })
    expect(w.find('select').exists()).toBe(false) // not the generated form
    await w.find('input[name="name"]').setValue('jdoe')

    const submit = async (n: number) => {
      await w
        .findAll('button')
        .find((b) => b.text() === 'Start')!
        .trigger('click')
      await vi.waitFor(async () => {
        await flushPromises()
        if (posts < n) throw new Error('not sent')
      })
      await flushPromises()
    }
    await submit(1)
    expect((body as { input: Record<string, unknown> }).input.name).toBe('jdoe')
    expect(w.text()).toContain('This option is not available (any more).')
    await submit(2)
    await vi.waitFor(() => {
      if (r.currentRoute.value.name !== 'workflow-instance') throw new Error('not moved')
    })
    expect(r.currentRoute.value.params.id).toBe('new1')
    w.unmount()
  })

  it('tells users who may not start the workflow', async () => {
    api.on('GET /api/v1/workflows/{name}', () => [
      200,
      { ...createUser, canStart: false, canRead: true },
    ])
    const r = router()
    await r.push('/workflows/create-user/start')
    const w = mountWith(StartWorkflowView, { global: { plugins: [r] } })
    await flushPromises()
    expect(w.text()).toContain('You may see this workflow, but not start it.')
    expect(w.find('form').exists()).toBe(false)
  })

  it('shows the definition with its diagram and file', async () => {
    api.on('GET /api/v1/workflows/{name}', () => [
      200,
      {
        ...createUser,
        canStart: false,
        canRead: true,
        content: 'title: Create user\n',
        diagram: {
          nodes: [
            { id: 'start', type: 'startEvent' },
            { id: 'task', type: 'serviceTask', action: 'directory.user.create' },
            { id: 'done', type: 'endEvent' },
          ],
          edges: [
            { from: 'start', to: 'task', kind: 'flow' },
            { from: 'task', to: 'done', kind: 'flow' },
          ],
        },
      },
    ])
    const r = router()
    await r.push('/workflows/create-user/definition')
    const w = mountWith(WorkflowDefinitionView, { global: { plugins: [r] } })
    await flushPromises()
    expect(w.get('h1').text()).toBe('Create user')
    expect(w.findAll('svg[data-drawing] [data-element]')).toHaveLength(3)
    expect(w.get('pre').text()).toContain('title: Create user')
    expect(
      w
        .findAll('a')
        .find((a) => a.text() === 'Open in the workflow editor')
        ?.attributes('href'),
    ).toBe('/workflows/editor?open=create-user')
    // Without start permission there is no start link.
    expect(w.findAll('a').map((a) => a.text())).not.toContain('Start')
  })

  it('says that the definition may not be read', async () => {
    api.on('GET /api/v1/workflows/{name}', () => [200, { ...createUser }])
    const r = router()
    await r.push('/workflows/create-user/definition')
    const w = mountWith(WorkflowDefinitionView, { global: { plugins: [r] } })
    await flushPromises()
    expect(w.text()).toContain('You may not read the definition of this workflow.')
    expect(w.find('svg[data-drawing]').exists()).toBe(false)
    expect(w.findAll('a').map((a) => a.text())).toContain('Start')
  })

  it('shows an instance, retries and cancels it', async () => {
    let state = 'incident'
    api.on('GET /api/v1/workflow-instances/{id}', () => [200, detail(state)])
    api.on('POST /api/v1/workflow-instances/{id}/retry', () => {
      state = 'completed'
      return [204, null]
    })
    const r = router()
    await r.push('/workflows/instances/0123456789abcdef')
    const w = mountWith(WorkflowInstanceView, { global: { plugins: [r] } })
    await flushPromises()
    const text = w.text()
    expect(text).toContain('Create user')
    expect(text).toContain('Incident')
    expect(text).toContain('forbidden: permission denied')
    expect(text).toContain('Create the user')
    expect(text).toContain('"password": "[secret]"')
    expect(text).toContain('"dn": "CN=jdoe"')
    expect(text).toContain('dhcp.reservation.add')
    expect(text).toContain('abc123def456')

    const retry = w.findAll('button').find((b) => buttonName(b) === 'Retry')!
    await retry.trigger('click')
    await flushPromises()
    expect(lastToast()).toBe('The instance continues.')
    expect(w.text()).toContain('Completed')
    expect(w.findAll('button').some((b) => buttonName(b) === 'Cancel instance')).toBe(false)
  })

  it('cancels a running instance after confirmation and reports errors', async () => {
    api.on('GET /api/v1/workflow-instances/{id}', () => [200, detail()])
    api.on('POST /api/v1/workflow-instances/{id}/cancel', () => [409, apiError('ended')])
    const r = router()
    await r.push('/workflows/instances/0123456789abcdef')
    const w = mountWith(WorkflowInstanceView, { global: { plugins: [r] } })
    await flushPromises()
    const cancel = () => w.findAll('button').filter((b) => buttonName(b) === 'Cancel instance')
    await cancel()[0]!.trigger('click')
    expect(w.text()).toContain('Cancel the instance?')
    await cancel()[1]!.trigger('click')
    await flushPromises()
    expect(api.calls.some((c) => c.route === 'POST /api/v1/workflow-instances/{id}/cancel')).toBe(
      true,
    )
    expect(lastToast()).toBe('The workflow instance has already ended.')
  })

  it('reloads a running instance', async () => {
    vi.useFakeTimers()
    let n = 0
    api.on('GET /api/v1/workflow-instances/{id}', () => {
      n++
      return [200, detail(n > 1 ? 'completed' : 'incident')]
    })
    const r = router()
    await r.push('/workflows/instances/0123456789abcdef')
    const w = mountWith(WorkflowInstanceView, { global: { plugins: [r] } })
    await flushPromises()
    expect(n).toBe(1)
    await vi.advanceTimersByTimeAsync(3000)
    await flushPromises()
    expect(n).toBe(2)
    await vi.advanceTimersByTimeAsync(10000)
    expect(n).toBe(2) // ended: no more reloads
    w.unmount()
  })

  it('shows a missing instance', async () => {
    const r = router()
    await r.push('/workflows/instances/nope')
    const w = mountWith(WorkflowInstanceView, { global: { plugins: [r] } })
    await flushPromises()
    expect(w.find('[role="alert"]').text()).toBe('Not found.')
  })

  it('links an open user task of the own instance to its form', async () => {
    const d = detail('running')
    d.instance.ended = undefined as unknown as string
    d.tokens = [{ id: 'tu', element: 'ask', state: 'user' } as (typeof d.tokens)[number]]
    api.on('GET /api/v1/workflow-instances/{id}', () => [200, d])
    const r = router()
    await r.push('/workflows/instances/0123456789abcdef')
    const w = mountWith(WorkflowInstanceView, { global: { plugins: [r] } })
    useSessionStore().info = sessionInfo()
    await flushPromises()
    const link = w.findAll('a').find((a) => a.text() === 'Fill in the form')
    expect(link?.attributes('href')).toBe('/workflows/instances/0123456789abcdef/tasks/tu')
    w.unmount()
  })

  it('completes a user task with its form', async () => {
    const task = {
      instance: 'i1',
      workflow: 'onboard',
      title: { en: 'Onboard', de: 'Anbinden' },
      token: 'tu',
      element: 'ask',
      name: { en: 'Details', de: 'Details' },
      form: 'details',
      since: '2026-12-11T10:00:00Z',
      started: '2026-12-11T09:59:00Z',
      definition: {
        name: 'details',
        elements: {
          size: { type: 'text', label: { en: 'Size', de: 'Größe' }, rules: ['required'] },
        },
      },
      values: { size: '3' },
    }
    api.on('GET /api/v1/workflow-instances/{id}/tasks/{token}', () => [200, task])
    let posts = 0
    let body: unknown
    api.on('POST /api/v1/workflow-instances/{id}/tasks/{token}', (b) => {
      body = b
      posts++
      if (posts === 1) {
        return [
          400,
          {
            error: {
              code: 'invalid_input',
              message: 'invalid',
              fields: [{ field: 'size', code: 'invalid', rule: 'between' }],
            },
          },
        ]
      }
      return [204, null]
    })
    api.on('GET /api/v1/workflow-instances/{id}', () => [200, detail()])
    const r = router()
    await r.push('/workflows/instances/i1/tasks/tu')
    const w = mountWith(WorkflowTaskView, { global: { plugins: [r] }, attachTo: document.body })
    await vi.waitFor(async () => {
      await flushPromises()
      if (!w.find('input[name="size"]').exists()) throw new Error('no form')
    }, 10000) // Vueform is loaded on demand
    expect(w.find('h1').text()).toBe('Details – Onboard')
    expect((w.find('input[name="size"]').element as HTMLInputElement).value).toBe('3')

    const submit = async () => {
      await w
        .findAll('button')
        .find((b) => b.text() === 'Submit')!
        .trigger('click')
      await vi.waitFor(async () => {
        await flushPromises()
        if (posts === 0) throw new Error('not sent')
      })
      await flushPromises()
    }
    await submit()
    expect(body).toEqual({ values: { size: '3' } })
    expect(w.text()).toContain('The value is not valid (rule between).')

    await submit()
    await vi.waitFor(() => {
      if (r.currentRoute.value.name !== 'workflow-instance') throw new Error('not moved')
    })
    expect(lastToast()).toBe('The task is completed; the workflow continues.')
    w.unmount()
  })

  it('previews a form and checks values on the server', async () => {
    const previewForm = {
      name: 'preview',
      elements: { host: { type: 'text', label: 'Host', rules: ['required'] } },
    }
    const bodies: unknown[] = []
    api.on('POST /api/v1/workflow-forms/preview', (b) => {
      bodies.push(b)
      const values = (b as { values?: Record<string, unknown> }).values
      if (bodies.length === 1) {
        return [400, { error: { code: 'invalid_form', message: 'line 2: unknown type nope' } }]
      }
      if (!values) return [200, { form: previewForm, checked: false }]
      if (bodies.length === 3) {
        return [
          200,
          { form: previewForm, checked: true, errors: [{ field: 'host', code: 'option' }] },
        ]
      }
      return [200, { form: previewForm, checked: true, values: { host: 'web1' } }]
    })
    const r = router()
    await r.push('/workflows/form-preview')
    const w = mountWith(FormPreviewView, { global: { plugins: [r] }, attachTo: document.body })
    const button = (name: string) => w.findAll('button').find((b) => b.text() === name)!

    await button('Show').trigger('click')
    await flushPromises()
    expect(w.find('#preview-error').text()).toContain('line 2: unknown type nope')

    await button('Show').trigger('click')
    await vi.waitFor(async () => {
      await flushPromises()
      if (!w.find('input[name="host"]').exists()) throw new Error('no form')
    }, 10000) // Vueform is loaded on demand
    expect(w.find('#preview-error').text()).toBe('')
    expect((bodies[1] as { content: string }).content).toContain('elements:')
    await w.find('input[name="host"]').setValue('web1')

    const check = async (n: number) => {
      await button('Check').trigger('click')
      await vi.waitFor(async () => {
        await flushPromises()
        if (bodies.length < n) throw new Error('not sent')
      })
      await flushPromises()
    }
    await check(3)
    expect((bodies[2] as { values: unknown }).values).toEqual({ host: 'web1' })
    expect(w.text()).toContain('This option is not available (any more).')
    await check(4)
    expect(w.find('[role="status"]').text()).toContain('The values are valid.')
    expect(w.find('pre').text()).toContain('"host": "web1"')
    w.unmount()
  })
})
