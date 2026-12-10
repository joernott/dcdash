// SPDX-License-Identifier: GPL-3.0-or-later
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'

const fake = vi.hoisted(() => ({ api: undefined as unknown }))
vi.mock('@/api/client', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/client')>()),
  api: new Proxy({}, { get: (_, prop) => (fake.api as Record<string | symbol, unknown>)[prop] }),
}))

import SwitchTreeView from '../switches/SwitchTreeView.vue'
import { FakeApi, apiError } from '@/__tests__/fakeApi'
import { memoryStorage, mountWith } from '@/__tests__/helpers'

let api: FakeApi
beforeEach(() => {
  api = new FakeApi()
  fake.api = api.client
  vi.stubGlobal('localStorage', memoryStorage())
})

const topology = {
  root: 'core',
  netbox: true,
  switches: [
    {
      name: 'acc1',
      hostname: 'acc1.example.org',
      status: 'ok',
      ports: [
        {
          name: '1/1/2',
          description: 'pve1',
          neighbors: [],
          devices: [
            {
              mac: 'bc:24:11:00:00:01',
              vlans: [10, 20],
              ips: ['192.0.2.10'],
              netbox: { name: 'app1', interface: 'eth0', vm: true, ips: ['192.0.2.10'] },
            },
            { mac: 'bc:24:11:00:00:02', vlans: [10], ips: [] },
          ],
        },
      ],
    },
    {
      name: 'core',
      status: 'ok',
      ports: [
        {
          name: '1/1/3',
          neighbors: [
            {
              chassisId: 'd4:e0:53:00:00:99',
              portId: '1/1/29',
              systemName: 'foreign-sw',
              capabilities: [],
              bridge: true,
            },
          ],
          devices: [
            { mac: 'd4:e0:53:00:00:99', vlans: [], ips: ['192.0.2.99'], lldpName: 'foreign-sw' },
          ],
        },
      ],
    },
    { name: 'sw4', status: 'unavailable', error: 'switch not reachable', ports: [] },
  ],
  links: [{ a: 'acc1', aPort: '1/1/49', b: 'core', bPort: '1/1/1' }],
}

async function setup(body: unknown = topology, status = 200, view = 'list') {
  localStorage.setItem('dcdash.switchTreeView', view)
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/switches-tree', name: 'switch-tree', component: SwitchTreeView },
      { path: '/switches/:switch?', name: 'switches', component: { template: '<div />' } },
    ],
  })
  api.on('GET /api/v1/switches/topology', () => [status, structuredClone(body)])
  await router.push('/switches-tree')
  const w = mountWith(SwitchTreeView, { attachTo: document.body, global: { plugins: [router] } })
  await flushPromises()
  return w
}

describe('SwitchTreeView', () => {
  it('hangs the switches below the root with their devices', async () => {
    const w = await setup()
    expect(w.find('h1').text()).toBe('Dependency tree of the switches')
    expect(w.find('[data-summary]').text()).toBe('3 switches, 3 devices.')
    // core is the root; acc1 below it; sw4 is a tree of its own.
    const top = w.findAll('ul[aria-label="Dependency tree of the switches"] > li')
    expect(top.map((l) => l.attributes('data-switch'))).toEqual(['core', 'sw4'])
    const acc1 = top[0]!.find('li[data-switch="acc1"]')
    expect(acc1.find('[data-via]').text()).toBe('port 1/1/49 → core port 1/1/1')
    expect(acc1.find('h2').text()).toBe('acc1')
    const rows = acc1.findAll('[data-port="1/1/2"] tbody tr')
    const cells = rows.map((r) => r.findAll('td').map((c) => c.text().replace(/\s+/g, ' ').trim()))
    expect(cells).toEqual([
      ['bc:24:11:00:00:01', '192.0.2.10', 'app1 (eth0), VM', '10, 20'],
      ['bc:24:11:00:00:02', '–', '–', '10'],
    ])
    const core = top[0]!.find('[data-port="1/1/3"]')
    expect(core.find('summary').text()).toContain('LLDP: foreign-sw')
    expect(core.find('tbody').text()).toContain('LLDP: foreign-sw')
    expect(top[1]!.text()).toContain('The switch is not available: switch not reachable')
  })

  it('filters the devices and changes the root', async () => {
    const w = await setup()
    await w.find('input[inputmode="search"]').setValue('app1')
    expect(w.findAll('tbody tr')).toHaveLength(1)
    expect(w.find('[data-port="1/1/3"]').exists()).toBe(false)
    expect(w.text()).toContain('No devices match the filter.')
    await w.find('select').setValue('acc1')
    expect(localStorage.getItem('dcdash.switchTreeRoot')).toBe('acc1')
    const top = w.findAll('ul[aria-label="Dependency tree of the switches"] > li')
    expect(top.map((l) => l.attributes('data-switch'))).toEqual(['acc1', 'sw4'])
    await w.find('select').setValue('')
    expect(localStorage.getItem('dcdash.switchTreeRoot')).toBeNull()
    expect(w.find('select option').text()).toBe('Automatic (core)')
  })

  it('reports NetBox failures and errors', async () => {
    let w = await setup({ ...topology, netbox: false, netboxError: 'connection refused' })
    expect(w.find('[role="status"]').text()).toBe(
      'The names could not be read from NetBox: connection refused',
    )
    w.unmount()
    w = await setup({ ...topology, netbox: false })
    expect(w.find('[data-summary]').text()).toContain('Names from NetBox are not shown.')
    w.unmount()
    w = await setup(apiError('upstream_error'), 502)
    expect(w.find('[role="alert"]').exists()).toBe(true)
  })

  it('shows the graph by default and switches to the list', async () => {
    const w = await setup(topology, 200, 'graph')
    const tabs = w.findAll('[role="tab"]')
    expect(tabs.map((x) => [x.text(), x.attributes('aria-selected')])).toEqual([
      ['Graph', 'true'],
      ['List', 'false'],
    ])
    const svg = w.find('svg[aria-label="Graph of the dependency tree"]')
    const kinds = (k: string) =>
      svg.findAll(`[data-kind="${k}"]`).map((n) => n.attributes('data-node'))
    expect(kinds('switch')).toEqual(['s:core', 's:sw4', 's:acc1'])
    expect(kinds('port')).toEqual(['p:core:1/1/1', 'p:core:1/1/3', 'p:acc1:1/1/2'])
    expect(kinds('device')).toHaveLength(3)
    // A device shows MAC, address and NetBox name, with the details in its tooltip.
    const app1 = svg.find('[data-node="p:acc1:1/1/2:bc:24:11:00:00:01|"]')
    expect(app1.findAll('tspan').map((x) => x.text())).toEqual([
      'bc:24:11:00:00:01',
      '192.0.2.10',
      'app1 (eth0), VM',
    ])
    expect(app1.find('title').text()).toBe(
      'bc:24:11:00:00:01\nIP addresses: 192.0.2.10\nNetBox: app1 (eth0), VM\nVLAN: 10, 20',
    )
    expect(svg.find('[data-node="s:acc1"] title').text()).toContain('port 1/1/49 → core port 1/1/1')
    expect(svg.find('[data-node="s:sw4"] title').text()).toContain('switch not reachable')
    expect(svg.findAll('path[data-edge="tree"]')).toHaveLength(7)

    // A port with devices closes and opens.
    const port = () => svg.find('[data-node="p:acc1:1/1/2"] [role="button"]')
    expect(port().attributes('aria-expanded')).toBe('true')
    await port().trigger('click')
    expect(port().attributes('aria-expanded')).toBe('false')
    expect(kinds('device')).toHaveLength(1)
    await port().trigger('keydown', { key: 'Enter' })
    expect(kinds('device')).toHaveLength(3)
    // A port without devices is no button.
    expect(svg.find('[data-node="p:core:1/1/1"] [role="button"]').exists()).toBe(false)

    // Zoom.
    expect(w.find('[data-zoom]').text()).toBe('100 %')
    await w.find('button[aria-label="Zoom in"]').trigger('click')
    expect(w.find('[data-zoom]').text()).toBe('125 %')
    await w.find('button[aria-label="Zoom out"]').trigger('click')
    await w.find('button[aria-label="Zoom out"]').trigger('click')
    expect(w.find('[data-zoom]').text()).toBe('90 %')

    // One button shows and hides all devices.
    const devices = () => w.find('button[data-toggle="devices"]')
    expect(devices().text()).toBe('Show all devices')
    await port().trigger('click')
    expect(kinds('device')).toHaveLength(1)
    await devices().trigger('click')
    expect(kinds('device')).toHaveLength(3)
    expect(devices().text()).toBe('Hide all devices')
    await devices().trigger('click')
    expect(kinds('device')).toHaveLength(0)
    expect(devices().text()).toBe('Show all devices')

    // "Switches only" leaves out the devices and the ports without a link to a switch.
    const switches = () => w.find('button[data-toggle="switches"]')
    expect(switches().text()).toBe('Switches only')
    await switches().trigger('click')
    expect(switches().text()).toBe('Switches and devices')
    expect(kinds('switch')).toEqual(['s:core', 's:sw4', 's:acc1'])
    expect(kinds('port')).toEqual(['p:core:1/1/1'])
    expect(devices().attributes('disabled')).toBeDefined()
    await switches().trigger('click')
    expect(kinds('port')).toEqual(['p:core:1/1/1', 'p:core:1/1/3', 'p:acc1:1/1/2'])
    expect(devices().attributes('disabled')).toBeUndefined()

    // The filter: only what matches.
    await w.find('input[inputmode="search"]').setValue('app1')
    expect(kinds('device')).toHaveLength(1)
    expect(kinds('port')).toEqual(['p:core:1/1/1', 'p:acc1:1/1/2'])
    expect(switches().attributes('disabled')).toBeDefined()

    await tabs[1]!.trigger('click')
    expect(localStorage.getItem('dcdash.switchTreeView')).toBe('list')
    expect(w.find('svg[aria-label="Graph of the dependency tree"]').exists()).toBe(false)
    expect(w.find('ul[aria-label="Dependency tree of the switches"]').exists()).toBe(true)
  })

  it('shows the graph in full screen', async () => {
    Object.defineProperty(document, 'fullscreenEnabled', { value: true, configurable: true })
    let active = false
    const request = vi.fn<HTMLElement['requestFullscreen']>(() => {
      active = true
      document.dispatchEvent(new Event('fullscreenchange'))
      return Promise.resolve()
    })
    // The element in full screen is the one requestFullscreen was last called on.
    const current = () =>
      active ? (request.mock.contexts[request.mock.contexts.length - 1] as Element) : null
    Object.defineProperty(document, 'fullscreenElement', { get: current, configurable: true })
    HTMLElement.prototype.requestFullscreen = request
    document.exitFullscreen = () => {
      active = false
      document.dispatchEvent(new Event('fullscreenchange'))
      return Promise.resolve()
    }
    try {
      const w = await setup(topology, 200, 'graph')
      const button = () => w.find('button[data-fullscreen]')
      expect(button().attributes('aria-label')).toBe('Full screen')
      await button().trigger('click')
      await flushPromises()
      expect(current()).toBe(w.find('[data-graph-root]').element)
      expect(button().attributes('aria-label')).toBe('Exit full screen')
      expect(w.find('[data-graph]').classes()).toContain('flex-1')
      await button().trigger('click')
      await flushPromises()
      expect(current()).toBeNull()
      expect(button().attributes('aria-label')).toBe('Full screen')
      expect(w.find('button[aria-label="Download as PNG image"]').exists()).toBe(true)
    } finally {
      Reflect.deleteProperty(document, 'fullscreenEnabled')
      Reflect.deleteProperty(document, 'fullscreenElement')
    }
  })

  it('opens a switch from the graph', async () => {
    const w = await setup(topology, 200, 'graph')
    const router = w.vm.$router
    await w.find('[data-node="s:acc1"] a').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/switches/acc1')
  })
})
