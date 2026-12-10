// SPDX-License-Identifier: GPL-3.0-or-later
import { describe, expect, it } from 'vitest'

import { graphData, layoutGraph, OPEN_UP_TO, textWidth, type GraphDatum } from '../graph'
import { buildForest, type Topology, type TopologyDevice } from '../topology'

const dev = (n: number, extra: Partial<TopologyDevice> = {}): TopologyDevice => ({
  mac: `bc:24:11:00:00:${String(n).padStart(2, '0')}`,
  vlans: [10],
  ips: [],
  ...extra,
})

// core - acc1 - acc2, a second link core - acc2, and lone, which isn't connected. acc1 has a
// port with two devices, core one with more than OPEN_UP_TO.
const topo: Topology = {
  root: 'core',
  netbox: true,
  switches: [
    {
      name: 'acc1',
      status: 'ok',
      ports: [
        {
          name: '1/1/2',
          neighbors: [],
          devices: [
            dev(1, { ips: ['192.0.2.10'], netbox: { name: 'app1', vm: true, ips: [] } }),
            dev(2),
          ],
        },
      ],
    },
    { name: 'acc2', status: 'ok', ports: [] },
    {
      name: 'core',
      status: 'ok',
      ports: [
        {
          name: '1/1/10',
          neighbors: [],
          devices: Array.from({ length: OPEN_UP_TO + 1 }, (_, i) => dev(10 + i)),
        },
      ],
    },
    { name: 'lone', status: 'unavailable', error: 'timeout', ports: [] },
  ],
  links: [
    { a: 'acc1', aPort: '1/1/49', b: 'core', bPort: '1/1/1' },
    { a: 'acc1', aPort: '1/1/50', b: 'acc2', bPort: '1/1/49' },
    { a: 'acc2', aPort: '1/1/50', b: 'core', bPort: '1/1/2' },
  ],
}

/** The graph as "id(child, ...)", without the "s:"/"p:" prefixes of switches and ports. */
function shape(d: GraphDatum): string {
  const name =
    d.kind === 'switch'
      ? d.node.sw.name
      : d.kind === 'port'
        ? `${d.port.name}${d.collapsed ? '+' : ''}`
        : d.kind === 'device'
          ? d.device.mac.slice(-2)
          : 'root'
  return d.children.length ? `${name}(${d.children.map(shape).join(' ')})` : name
}

describe('graphData', () => {
  const forest = buildForest(topo, '')

  it('puts the ports below the switches and switches and devices below the ports', () => {
    expect(shape(graphData(forest, '', new Map()))).toBe(
      'root(core(1/1/1(acc1(1/1/2(01 02) 1/1/50)) 1/1/2(acc2(1/1/49)) 1/1/10+) lone)',
    )
  })

  it('opens and closes ports', () => {
    const open = new Map([
      ['p:core:1/1/10', true],
      ['p:acc1:1/1/2', false],
    ])
    const s = shape(graphData(forest, '', open))
    expect(s).toContain('1/1/10(10 11 12 13 14 15)')
    expect(s).toContain('acc1(1/1/2+ 1/1/50)')
  })

  it('opens all ports and shows only what matches for a filter', () => {
    const closed = new Map([['p:acc1:1/1/2', false]])
    expect(shape(graphData(forest, 'app1', closed))).toBe(
      'root(core(1/1/1(acc1(1/1/2(01) 1/1/50)) 1/1/2(acc2(1/1/49))) lone)',
    )
    // The filter overrides "switches only".
    expect(shape(graphData(forest, 'app1', closed, true))).toBe(
      'root(core(1/1/1(acc1(1/1/2(01) 1/1/50)) 1/1/2(acc2(1/1/49))) lone)',
    )
  })

  it('shows only the switches and the ports between them', () => {
    const open = new Map([['p:core:1/1/10', true]])
    expect(shape(graphData(forest, '', open, true))).toBe(
      'root(core(1/1/1(acc1(1/1/50)) 1/1/2(acc2(1/1/49))) lone)',
    )
  })
})

describe('layoutGraph', () => {
  const forest = buildForest(topo, '')
  const label = (d: GraphDatum) => (d.kind === 'switch' ? d.node.sw.name : d.id)
  const width = (d: GraphDatum) => textWidth(label(d))

  it('lays the graph out from left to right', () => {
    const l = layoutGraph(graphData(forest, '', new Map()), width)
    const at = new Map(l.nodes.map((n) => [n.datum.id, n]))
    expect(at.has('root')).toBe(false)
    const core = at.get('s:core')!
    const port = at.get('p:core:1/1/1')!
    const acc1 = at.get('s:acc1')!
    expect(core.left).toBe(true)
    expect(port.x).toBeGreaterThan(core.x)
    expect(acc1.x).toBeGreaterThan(port.x)
    // The column of acc1 leaves room for the labels left of the ports.
    expect(acc1.x - port.x).toBeGreaterThanOrEqual(textWidth('s:acc1'))
    // The leaves have their labels on the right; the graph is wide enough for them.
    const leaf = at.get('p:core:1/1/10')!
    expect(leaf.left).toBe(false)
    expect(l.width).toBeGreaterThan(leaf.x + textWidth(label(leaf.datum)))
    // No two nodes in one column overlap.
    const columns = new Map<number, number[]>()
    for (const n of l.nodes) columns.set(n.x, [...(columns.get(n.x) ?? []), n.y])
    const gaps = [...columns.values()].flatMap((ys) =>
      ys
        .sort((a, b) => a - b)
        .slice(1)
        .map((y, i) => y - ys[i]!),
    )
    expect(gaps.length).toBeGreaterThan(0)
    expect(Math.min(...gaps)).toBeGreaterThanOrEqual(20)
    expect(Math.max(...l.nodes.map((n) => n.y))).toBeLessThanOrEqual(l.height)
  })

  it('draws the tree edges and the further links dashed', () => {
    const l = layoutGraph(graphData(forest, '', new Map()), width)
    const tree = l.edges.filter((e) => !e.dashed)
    // Every node except the switches at the top has an edge to its parent.
    expect(tree).toHaveLength(l.nodes.length - 2)
    expect(l.edges.filter((e) => e.dashed).map((e) => `${e.from.id} ${e.to.id}`)).toEqual([
      'p:acc1:1/1/50 s:acc2',
    ])
    expect(tree.every((e) => /^M[\d.-]+,[\d.-]+C/.test(e.path))).toBe(true)
  })

  it('handles an empty graph', () => {
    expect(layoutGraph(graphData([], '', new Map()), width)).toEqual({
      nodes: [],
      edges: [],
      width: 0,
      height: 0,
    })
  })
})
