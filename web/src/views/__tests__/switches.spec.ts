// SPDX-License-Identifier: GPL-3.0-or-later
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import { createMemoryHistory, createRouter, type Router } from 'vue-router'

const fake = vi.hoisted(() => ({ api: undefined as unknown }))
vi.mock('@/api/client', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/client')>()),
  api: new Proxy({}, { get: (_, prop) => (fake.api as Record<string | symbol, unknown>)[prop] }),
}))

import SwitchesView from '../switches/SwitchesView.vue'
import { useSessionStore } from '@/stores/session'
import { useToastStore } from '@/stores/toast'
import { FakeApi, sessionInfo, apiError } from '@/__tests__/fakeApi'
import { mountWith, buttonName } from '@/__tests__/helpers'

let api: FakeApi
beforeEach(() => {
  api = new FakeApi()
  fake.api = api.client
})

function last<T>(l: T[]): T | undefined {
  return l[l.length - 1]
}

function lastToast(): string | undefined {
  const l = useToastStore().toasts
  return l[l.length - 1]?.message
}

const switches = [
  {
    name: 'sw1',
    type: 'aoscx',
    url: 'https://192.0.2.33',
    host: '192.0.2.33',
    status: 'ok',
    hostname: 'sw-test',
    model: '6000 24G 4SFP Swch',
    platform: '6000',
    firmware: 'PL.10.08.1010',
    apiVersion: 'v10.08',
    booted: '2026-11-01T00:00:00Z',
    members: [{ name: '1', product: '6000 24G 4SFP Swch', serial: 'CN1', partNumber: 'R8N88A' }],
  },
  {
    name: 'sw2',
    type: 'aoscx',
    url: 'https://sw2.example.org',
    host: 'sw2.example.org',
    status: 'unavailable',
    error: 'switch not reachable',
    members: [],
  },
]

function port(name: string, extra: Record<string, unknown> = {}) {
  return {
    name,
    type: 'system',
    description: '',
    enabled: true,
    adminUp: true,
    linkUp: true,
    speedMbps: 1000,
    mode: 'access',
    vlan: 10,
    trunkVlans: [],
    allVlans: false,
    neighbors: [],
    uplink: false,
    canOperate: true,
    canWrite: true,
    ...extra,
  }
}

const ports = {
  switch: 'sw1',
  ports: [
    port('1/1/1', {
      mode: 'trunk',
      vlan: 1,
      allVlans: true,
      uplink: true,
      description: 'uplink',
      neighbors: [
        {
          chassisId: 'c',
          portId: '1/1/49',
          systemName: 'core-sw',
          capabilities: ['Bridge'],
          bridge: true,
        },
      ],
    }),
    port('1/1/2', { description: 'app1' }),
    port('1/1/4', { enabled: false, linkUp: false, speedMbps: 0 }),
  ],
  vlans: [
    { id: 1, name: 'DEFAULT_VLAN_1', type: 'default', adminUp: true, operUp: true, canWrite: true },
    { id: 10, name: 'servers', type: 'static', adminUp: true, operUp: true, canWrite: true },
    { id: 4000, name: 'test', type: 'static', adminUp: true, operUp: true, canWrite: true },
  ],
}

async function setup(path = '/switches', list: unknown[] = switches) {
  const router: Router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/switches/:switch?', name: 'switches', component: SwitchesView },
      { path: '/switches-tree', name: 'switch-tree', component: { template: '<div />' } },
    ],
  })
  api.on('GET /api/v1/switches', () => [200, { switches: list }])
  if (!api.handlers.has('GET /api/v1/switches/{switch}/config/state')) {
    api.on('GET /api/v1/switches/{switch}/config/state', () => [
      200,
      { unsaved: false, checkedAt: '2026-12-08T10:00:00Z' },
    ])
  }
  api.on('GET /api/v1/switches/{switch}/vlans', () => [
    200,
    {
      switch: 'sw1',
      vlans: ports.vlans,
      usage: { '1': ['1/1/1'], '10': ['1/1/2'] },
      canCreate: true,
    },
  ])
  api.on('GET /api/v1/switches/{switch}/ports', () => [200, structuredClone(ports)])
  api.on('GET /api/v1/projects', () => [200, { projects: [] }])
  api.on('GET /api/v1/netbox', () => [404, apiError('not_found')])
  await router.push(path)
  const w = mountWith(SwitchesView, { attachTo: document.body, global: { plugins: [router] } })
  useSessionStore().info = sessionInfo({ permissions: ['switch:*:*:admin'], roles: ['test'] })
  await flushPromises()
  return { w, router }
}

describe('SwitchesView', () => {
  it('shows the inventory and the ports and changes a port', async () => {
    // The details page of a switch opens with the ports.
    const { w } = await setup('/switches/sw1')
    expect(w.get('h1').text()).toBe('sw1')
    expect(w.findAll('[role="tab"]').map((x) => x.text())).toEqual(['Ports', 'VLANs'])
    expect(w.get('a[href="/switches"]').attributes('aria-label')).toBe('All switches')
    expect(w.text()).toContain('AOS-CX PL.10.08.1010 (v10.08)')
    expect(w.text()).toContain('serial number CN1')
    const rows = () => w.get('tbody').findAll('tr')
    expect(rows()).toHaveLength(3)
    expect(rows()[0]!.text()).toContain('uplink')
    expect(rows()[0]!.text()).toContain('1 + all')
    expect(rows()[0]!.text()).toContain('core-sw')
    expect(rows()[2]!.text()).toContain('Disabled')

    // The filter matches descriptions.
    await w.get('input[inputmode="search"]').setValue('app')
    expect(rows()).toHaveLength(1)
    await w.get('input[inputmode="search"]').setValue('')

    let sent: unknown
    api.on('PUT /api/v1/switches/{switch}/ports/{port}', (body, p) => {
      sent = { body, port: p?.path?.port }
      return [
        200,
        {
          saved: true,
          port: port('1/1/2', { description: 'app2', mode: 'trunk', trunkVlans: [10, 4000] }),
        },
      ]
    })
    await w.get('button[aria-label="Change port 1/1/2"]').trigger('click')
    const dialog = w.get('dialog')
    await dialog.findAll('input')[1]!.setValue('app2')
    await dialog.findAll('select')[0]!.setValue('trunk')
    await dialog.get('input[type="checkbox"]:not([disabled])').setValue(true)
    const allBox = dialog
      .findAll('input[type="checkbox"]')
      .find((c) => c.element.parentElement?.textContent?.includes('Allow all'))!
    await allBox.setValue(false)
    await last(dialog.findAll('input'))!.setValue('10, 4000')
    await dialog.get('form').trigger('submit')
    await flushPromises()
    expect(sent).toEqual({
      body: { description: 'app2', mode: 'trunk', vlan: 10, trunkVlans: [10, 4000] },
      port: '1/1/2',
    })
    expect(lastToast()).toBe('Port 1/1/2 was changed.')
    expect(rows()[1]!.text()).toContain('10 + 4000')
    w.unmount()
  })

  it('asks before changing an uplink and reports a failed save', async () => {
    const { w } = await setup('/switches/sw1?tab=ports')
    api.on('PUT /api/v1/switches/{switch}/ports/{port}', () => [
      200,
      {
        saved: false,
        saveError: 'switch not reachable',
        port: port('1/1/1', { enabled: false, uplink: true }),
      },
    ])
    await w.get('button[aria-label="Change port 1/1/1"]').trigger('click')
    const dialog = w.get('dialog')
    expect(dialog.text()).toContain('This port leads to another switch')
    const save = dialog.findAll('button').find((b) => buttonName(b) === 'Save')!
    expect(save.attributes('disabled')).toBeDefined()
    await dialog.findAll('input[type="checkbox"]')[0]!.setValue(false)
    await last(dialog.findAll('input[type="checkbox"]'))!.setValue(true)
    await dialog.get('form').trigger('submit')
    await flushPromises()
    expect(api.calls.filter((c) => c.route.startsWith('PUT')).map((c) => c.body)).toEqual([
      { enabled: false },
    ])
    expect(lastToast()).toBe(
      'The change is active, but it could not be saved to the startup configuration: switch not reachable',
    )
    w.unmount()
  })

  it('manages VLANs on several switches', async () => {
    const twoOk = [switches[0], { ...switches[0], name: 'sw3', hostname: 'sw-three' }]
    const { w } = await setup('/switches/sw1?tab=vlans', twoOk)
    const rows = () => w.get('tbody').findAll('tr')
    expect(rows()).toHaveLength(3)
    // Only unused VLANs other than VLAN 1 can be deleted.
    expect(
      w
        .get('tbody')
        .findAll('button')
        .filter((b) => buttonName(b).startsWith('Delete VLAN')),
    ).toHaveLength(1)

    const created: string[] = []
    api.on('POST /api/v1/switches/{switch}/vlans', (body, p) => {
      created.push(`${String(p?.path?.switch)}:${JSON.stringify(body)}`)
      return p?.path?.switch === 'sw3'
        ? [409, apiError('exists')]
        : [
            201,
            {
              saved: true,
              vlan: { id: 4001, name: 'lab', type: 'static', adminUp: true, operUp: true },
            },
          ]
    })
    await w
      .findAll('button')
      .find((b) => buttonName(b) === 'Create VLAN')!
      .trigger('click')
    const dialog = w.findAll('dialog').find((d) => d.text().includes('Create a VLAN'))!
    await dialog.findAll('input')[0]!.setValue('4001')
    await dialog.findAll('input')[1]!.setValue('lab')
    await dialog.findAll('input[type="checkbox"]')[1]!.setValue(true)
    await dialog.get('form').trigger('submit')
    await flushPromises()
    expect(created).toEqual(['sw1:{"name":"lab","id":4001}', 'sw3:{"name":"lab","id":4001}'])
    expect(dialog.text()).toContain('sw1: done')
    expect(dialog.text()).toContain('sw3: This entry exists already.')
    w.unmount()
  })

  it('finds a MAC address', async () => {
    const { w } = await setup('/switches')
    api.on('GET /api/v1/switches/macs', () => [
      200,
      {
        query: 'bc2411',
        results: [
          {
            switch: 'sw1',
            mac: 'bc:24:11:00:00:01',
            vlan: 10,
            port: '1/1/2',
            portDescription: 'app1',
            uplink: false,
            from: 'dynamic',
          },
          {
            switch: 'sw3',
            mac: 'bc:24:11:00:00:01',
            vlan: 10,
            port: '1/1/49',
            uplink: true,
            from: 'dynamic',
          },
        ],
        errors: [{ switch: 'sw2', error: 'switch not reachable' }],
      },
    ])
    await w.get('form[role="search"] input').setValue('bc:24:11')
    await w.get('form[role="search"]').trigger('submit')
    await flushPromises()
    const rows = w.get('tbody').findAll('tr')
    expect(rows[0]!.text()).toContain('Connected here')
    expect(rows[1]!.text()).toContain('Behind another switch')
    expect(w.text()).toContain('sw2 could not be searched: switch not reachable')
    w.unmount()
  })
})

describe('switch overview', () => {
  it('shows all switches without tabs and filters them', async () => {
    const { w, router } = await setup()
    // No redirect to the first switch, no tabs; the refresh button is next to the heading.
    expect(router.currentRoute.value.fullPath).toBe('/switches')
    expect(w.find('[role="tablist"]').exists()).toBe(false)
    expect(w.get('h1').text()).toBe('Switches')
    expect(
      w
        .get('h1')
        .element.parentElement!.parentElement!.querySelector('button[aria-label="Refresh"]'),
    ).not.toBeNull()
    // Filter, device search and refresh on the line of the heading, as on the DNS page.
    const top = w.get('h1').element.parentElement!.parentElement!
    const form = top.querySelector('form[role="search"]')!
    expect(form.querySelector('select')).not.toBeNull()
    expect(form.querySelector('input[inputmode="search"]')).not.toBeNull()
    expect(form.querySelector('button[aria-label="Refresh"]')).not.toBeNull()
    expect(w.findAll('tbody')).toHaveLength(2)
    // Each switch in its own box, with a small gap between them (task 21.1).
    const boxes = w.findAll('table').map((x) => x.element.parentElement!)
    expect(boxes).toHaveLength(2)
    expect(boxes[0]).not.toBe(boxes[1])
    expect(boxes[0]!.classList).toContain('border')
    expect(boxes[0]!.parentElement!.classList).toContain('gap-2')
    expect(w.findAll('caption').map((c) => c.text())).toEqual([
      'Front panel of sw1',
      'Front panel of sw2',
    ])
    // A larger name, which opens the details page.
    const link = w.get('a[href="/switches/sw1"]')
    expect(link.classes()).toContain('text-base')

    await w.get('select').setValue('sw1')
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/switches?switch=sw1')
    expect(w.findAll('tbody')).toHaveLength(1)
    await w.get('select').setValue('')
    await flushPromises()
    expect(w.findAll('tbody')).toHaveLength(2)
    // The dependency tree opens on its own page (task 21.6).
    await w.get('button[aria-label="Dependency tree"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.name).toBe('switch-tree')
    w.unmount()
  })

  it('reports an unknown switch', async () => {
    const { w } = await setup('/switches/nope')
    expect(w.get('[role="alert"]').text()).toBe('There is no switch nope, or you may not see it.')
    w.unmount()
  })

  it('shows all switches like their front panels', async () => {
    const { w } = await setup()
    const sw1 = w.findAll('tbody')[0]!
    const rows = sw1.findAll('tr')
    expect(rows).toHaveLength(2)
    const head = rows[0]!.get('th')
    expect(head.attributes('rowspan')).toBe('2')
    // The same UI and SSH buttons as on the overview; the web interface opens in a new tab.
    const ui = head.get('a[href="https://192.0.2.33"]')
    expect(ui.classes()).toContain('link-button')
    expect(ui.attributes('target')).toBe('_blank')
    expect(ui.text()).toMatch(/^UI: Open the web interface of /)
    expect(head.get('a[href="ssh://192.0.2.33"]').text()).toMatch(/^SSH: Connect to /)
    // The SFP columns first (empty here), then port 1 above port 2, port 3 (here 4) in the
    // next column (task 22.3).
    const cells = (r: number) =>
      rows[r]!.findAll('td').map((c) =>
        c.find('.sr-only').exists() ? c.get('.sr-only').text() : '',
      )
    expect(cells(0).slice(0, 2)).toEqual(['', ''])
    expect(cells(0)[2]).toBe('1/1/1: Up, trunk, native VLAN 1, uplink')
    expect(cells(1)[2]).toBe('1/1/2: Up, VLAN 10, app1')
    expect(cells(1)[3]).toBe('1/1/4: Disabled, VLAN 10')
    expect(rows[0]!.findAll('td')[2]!.text()).toContain('▲')
    expect(rows[1]!.findAll('td')[3]!.text()).toContain('▼')
    expect(w.findAll('tbody')[1]!.text()).toContain(
      'The switch is not available: switch not reachable',
    )
    w.unmount()
  })
})

describe('unsaved configuration', () => {
  /** Answers the state of the configurations: sw1 unsaved if dirty; records the queries. */
  function states(dirty: boolean) {
    const seen: unknown[] = []
    api.on('GET /api/v1/switches/{switch}/config/state', (_, params) => {
      seen.push({ switch: params?.path?.switch, ...params?.query })
      return [
        200,
        { unsaved: dirty && params?.path?.switch === 'sw1', checkedAt: '2026-12-08T10:00:00Z' },
      ]
    })
    return seen
  }

  it('marks a switch with an unsaved configuration next to its links', async () => {
    const seen = states(true)
    const { w } = await setup()
    // Only available switches are checked, in the background.
    expect(seen).toEqual([{ switch: 'sw1' }])
    const marks = w.findAll('[data-unsaved]')
    expect(marks).toHaveLength(1)
    const mark = marks[0]!
    expect(mark.attributes('role')).toBe('img')
    expect(mark.attributes('aria-label')).toBe(
      'The running configuration of sw1 is not saved ("write memory" is due).',
    )
    // After the UI and SSH buttons of sw1.
    expect(mark.element.previousElementSibling!.getAttribute('href')).toBe('ssh://192.0.2.33')
    expect(w.findAll('tbody')[0]!.find('[data-unsaved]').exists()).toBe(true)
    w.unmount()
  })

  it('marks it on the details page too', async () => {
    states(true)
    const { w } = await setup('/switches/sw1')
    const top = w.get('h1').element.parentElement!
    expect(top.querySelector('[data-unsaved]')).not.toBeNull()
    w.unmount()
  })

  it('shows no mark for saved switches or unknown states', async () => {
    states(false)
    const { w } = await setup()
    expect(w.find('[data-unsaved]').exists()).toBe(false)
    w.unmount()
    api.on('GET /api/v1/switches/{switch}/config/state', () => [502, apiError('switch_error')])
    const again = await setup()
    expect(again.w.find('[data-unsaved]').exists()).toBe(false)
    again.w.unmount()
  })

  it('compares again on refresh', async () => {
    states(false)
    const { w } = await setup()
    const seen = states(true)
    await w.get('button[aria-label="Refresh"]').trigger('click')
    await flushPromises()
    expect(seen).toEqual([{ switch: 'sw1', fresh: true }])
    expect(w.find('[data-unsaved]').exists()).toBe(true)
    w.unmount()
  })
})
