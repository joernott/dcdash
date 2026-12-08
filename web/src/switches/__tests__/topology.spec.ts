// SPDX-License-Identifier: GPL-3.0-or-later
import { describe, expect, it } from 'vitest'

import {
  buildForest,
  countDevices,
  deviceMatches,
  shownDevices,
  shownPorts,
  type Topology,
  type TopologyDevice,
  type TreeNode,
} from '../topology'

function sw(name: string, ports: Topology['switches'][number]['ports'] = []) {
  return { name, status: 'ok' as const, ports }
}

// core - acc1 - acc2, a second link core - acc2, and lone, which isn't connected.
const topo: Topology = {
  root: 'core',
  netbox: true,
  switches: [sw('acc1'), sw('acc2'), sw('core'), sw('lone')],
  links: [
    { a: 'acc1', aPort: '1/1/49', b: 'core', bPort: '1/1/1' },
    { a: 'acc1', aPort: '1/1/50', b: 'acc2', bPort: '1/1/49' },
    { a: 'acc2', aPort: '1/1/50', b: 'core', bPort: '1/1/2' },
  ],
}

/** The tree as "name(child, ...)". */
function shape(n: TreeNode): string {
  return n.children.length ? `${n.sw.name}(${n.children.map(shape).join(', ')})` : n.sw.name
}

describe('buildForest', () => {
  it('hangs the switches below the root, breadth first', () => {
    const f = buildForest(topo, '')
    expect(f.map(shape)).toEqual(['core(acc1, acc2)', 'lone'])
    const acc1 = f[0]!.children[0]!
    expect(acc1.via).toEqual({ port: '1/1/49', switch: 'core', peerPort: '1/1/1' })
    // The link acc1 - acc2 isn't an edge of the tree: listed on both.
    expect(acc1.also).toEqual([{ port: '1/1/50', switch: 'acc2', peerPort: '1/1/49' }])
    expect(f[0]!.children[1]!.also).toEqual([
      { port: '1/1/49', switch: 'acc1', peerPort: '1/1/50' },
    ])
    expect(f[0]!.also).toEqual([])
  })

  it('starts at the chosen root, or the server root if it is unknown', () => {
    expect(buildForest(topo, 'acc1').map(shape)).toEqual(['acc1(core, acc2)', 'lone'])
    expect(buildForest(topo, 'gone').map(shape)).toEqual(['core(acc1, acc2)', 'lone'])
    expect(buildForest({ ...topo, switches: [], links: [], root: '' }, '')).toEqual([])
  })
})

const dev = (extra: Partial<TopologyDevice> = {}): TopologyDevice => ({
  mac: 'bc:24:11:00:00:01',
  vlans: [10, 20],
  ips: ['192.0.2.10'],
  ...extra,
})

describe('filters', () => {
  it('match devices by MAC, address, names and VLAN', () => {
    const d = dev({
      lldpName: 'ip-phone',
      netbox: { name: 'app1', interface: 'eth0', vm: true, ips: [] },
    })
    for (const q of [
      '',
      'BC:24:11',
      'bc2411',
      '0000.01',
      '192.0.2',
      'phone',
      'APP1',
      'eth0',
      '20',
    ]) {
      expect({ q, match: deviceMatches(d, q) }).toEqual({ q, match: true })
    }
    for (const q of ['30', 'printer', 'cafe']) {
      expect({ q, match: deviceMatches(d, q) }).toEqual({ q, match: false })
    }
  })

  it('show matching ports with all devices, other ports with matching devices', () => {
    const printer = dev({ mac: '00:11:22:33:44:66', vlans: [30], ips: [] })
    const s = sw('core', [
      { name: '1/1/3', description: 'servers', neighbors: [], devices: [dev(), printer] },
      { name: '1/1/4', neighbors: [], devices: [printer] },
    ])
    expect(shownPorts(s, '').map((p) => p.name)).toEqual(['1/1/3', '1/1/4'])
    expect(shownPorts(s, '30').map((p) => p.name)).toEqual(['1/1/3', '1/1/4'])
    expect(shownPorts(s, 'servers').map((p) => p.name)).toEqual(['1/1/3'])
    expect(shownDevices(s.ports[0]!, 'servers')).toHaveLength(2)
    expect(shownDevices(s.ports[0]!, '192.0.2.10')).toEqual([dev()])
    expect(countDevices({ ...topo, switches: [s] })).toBe(3)
  })
})
