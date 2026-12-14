// SPDX-License-Identifier: GPL-3.0-or-later
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import { defineComponent, h } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'

const fake = vi.hoisted(() => ({ api: undefined as unknown }))
vi.mock('@/api/client', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/client')>()),
  api: new Proxy({}, { get: (_, prop) => (fake.api as Record<string | symbol, unknown>)[prop] }),
}))

import WorkflowButtons from '../WorkflowButtons.vue'
import { FakeApi, sessionInfo } from '@/__tests__/fakeApi'
import { mountWith } from '@/__tests__/helpers'
import { useSessionStore } from '@/stores/session'
import { slotFromQuery, startQuery } from '@/workflows/buttons'

let api: FakeApi
beforeEach(() => {
  api = new FakeApi()
  fake.api = api.client
})

const Rows = defineComponent({
  setup: () => () =>
    ['a.example', 'b.example'].map((zone) =>
      h('div', { 'data-zone': zone }, [
        h(WorkflowButtons, { at: 'dns.zone.toolbar', context: { provider: 'cf', zone } }),
      ]),
    ),
})

function router() {
  return createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/', component: Rows },
      { path: '/workflows/:name/start', name: 'workflow-start', component: Rows },
    ],
  })
}

describe('WorkflowButtons', () => {
  it('asks once for all places of a slot and links to the start page with the context', async () => {
    const bodies: unknown[] = []
    api.on('POST /api/v1/workflow-buttons', (b) => {
      bodies.push(b)
      return [
        200,
        [
          {
            workflow: 'check-zone',
            title: { en: 'Check a zone' },
            label: { en: 'Check', de: 'Prüfen' },
            icon: 'search',
            contexts: [1],
          },
        ],
      ]
    })
    const r = router()
    await r.push('/')
    const w = mountWith(Rows, { global: { plugins: [r] }, locale: 'de' })
    useSessionStore().info = sessionInfo({ permissions: ['workflow:check-zone:instance:operate'] })
    await flushPromises()
    await flushPromises()
    expect(bodies).toEqual([
      {
        slot: 'dns.zone.toolbar',
        contexts: [
          { provider: 'cf', zone: 'a.example' },
          { provider: 'cf', zone: 'b.example' },
        ],
      },
    ])
    expect(w.find('[data-zone="a.example"] a').exists()).toBe(false)
    const link = w.find('[data-zone="b.example"] a')
    // An icon button as large as the refresh button of the toolbar; the label names it.
    expect(link.text()).toBe('')
    expect(link.attributes('aria-label')).toBe('Prüfen')
    expect(link.classes()).toEqual(expect.arrayContaining(['border', 'px-4', 'py-2']))
    expect(link.find('svg[data-icon="search"]').exists()).toBe(true)
    const href = decodeURIComponent(link.attributes('href')!)
    expect(href).toContain('/workflows/check-zone/start?slot=dns.zone.toolbar')
    expect(href).toContain('"zone":"b.example"')
  })

  it('shows nothing to users who may start no workflow', async () => {
    const r = router()
    await r.push('/')
    const w = mountWith(Rows, { global: { plugins: [r] } })
    useSessionStore().info = sessionInfo({ permissions: ['dns:*:*:read'] })
    await flushPromises()
    expect(w.findAll('a')).toHaveLength(0) // and no request: FakeApi would fail it
  })

  it('reads the slot and context of the start page', () => {
    const q = startQuery('dns.zone.toolbar', { provider: 'cf', zone: 'x', n: 2 })
    expect(slotFromQuery(q)).toEqual({
      slot: 'dns.zone.toolbar',
      context: { provider: 'cf', zone: 'x', n: 2 },
    })
    expect(slotFromQuery({ slot: 'x', context: '[1]' })).toBeNull()
    expect(slotFromQuery({ slot: 'x', context: '{' })).toBeNull()
    expect(slotFromQuery({})).toBeNull()
  })
})
