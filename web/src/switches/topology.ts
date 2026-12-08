// SPDX-License-Identifier: GPL-3.0-or-later
// The dependency tree of the switches (task 21.6).
import type { Schemas } from '@/api/client'

export type Topology = Schemas['SwitchTopology']
export type TopologySwitch = Schemas['SwitchTopologySwitch']
export type TopologyLink = Schemas['SwitchTopologyLink']
export type TopologyPort = Schemas['SwitchTopologyPort']
export type TopologyDevice = Schemas['SwitchTopologyDevice']

/** A link of a switch: its port, the other switch and that switch's port. */
export interface Peer {
  port: string
  switch: string
  peerPort: string
}

/** A switch in the tree: via is the link to its parent, also its other links to switches. */
export interface TreeNode {
  sw: TopologySwitch
  via: Peer | null
  children: TreeNode[]
  also: Peer[]
}

/** The links of each switch, seen from that switch. */
function peers(t: Topology): Map<string, Peer[]> {
  const out = new Map<string, Peer[]>(t.switches.map((s) => [s.name, []]))
  for (const l of t.links) {
    out.get(l.a)?.push({ port: l.aPort, switch: l.b, peerPort: l.bPort })
    out.get(l.b)?.push({ port: l.bPort, switch: l.a, peerPort: l.aPort })
  }
  return out
}

/**
 * Builds the tree, breadth first from root (or the server's root if root is unknown): each
 * switch hangs below the first switch that reaches it. Switches that aren't connected to it
 * become further trees, in the order of the switches. Links that aren't edges of the tree are
 * listed as "also" on both switches.
 */
export function buildForest(t: Topology, root: string): TreeNode[] {
  const byName = new Map(t.switches.map((s) => [s.name, s]))
  const links = peers(t)
  const nodes = new Map<string, TreeNode>()
  const edges = new Set<string>()
  const forest: TreeNode[] = []
  const start = byName.has(root) ? root : t.root
  const order = [start, ...t.switches.map((s) => s.name).filter((n) => n !== start)]
  for (const r of order) {
    const sw = byName.get(r)
    if (!sw || nodes.has(r)) continue
    const top: TreeNode = { sw, via: null, children: [], also: [] }
    nodes.set(r, top)
    forest.push(top)
    const queue = [top]
    while (queue.length > 0) {
      const n = queue.shift()!
      for (const p of links.get(n.sw.name) ?? []) {
        if (nodes.has(p.switch)) continue
        const child: TreeNode = {
          sw: byName.get(p.switch)!,
          via: { port: p.peerPort, switch: n.sw.name, peerPort: p.port },
          children: [],
          also: [],
        }
        edges.add(edgeKey(n.sw.name, p.port, p.switch, p.peerPort))
        nodes.set(p.switch, child)
        n.children.push(child)
        queue.push(child)
      }
    }
  }
  for (const [name, ps] of links) {
    for (const p of ps) {
      if (!edges.has(edgeKey(name, p.port, p.switch, p.peerPort))) nodes.get(name)?.also.push(p)
    }
  }
  return forest
}

function edgeKey(a: string, aPort: string, b: string, bPort: string): string {
  return a < b ? `${a}|${aPort}|${b}|${bPort}` : `${b}|${bPort}|${a}|${aPort}`
}

/** The hex digits of a MAC address or a part of one, in lower case. */
function hex(s: string): string {
  return s.toLowerCase().replace(/[^0-9a-f]/g, '')
}

/**
 * Whether a device matches a filter: its MAC address (also without separators), an
 * address, its LLDP or NetBox name, or a VLAN.
 */
export function deviceMatches(d: TopologyDevice, q: string): boolean {
  const s = q.trim().toLowerCase()
  if (!s) return true
  const texts = [d.mac, ...d.ips, d.lldpName ?? '', d.netbox?.name ?? '', d.netbox?.interface ?? '']
  if (texts.some((x) => x.toLowerCase().includes(s))) return true
  const h = hex(s)
  if (h.length >= 4 && h.length === s.replace(/[:.-]/g, '').length && hex(d.mac).includes(h)) {
    return true
  }
  return d.vlans.some((v) => String(v) === s)
}

/** Whether a port matches a filter by its name, description or LLDP neighbors. */
export function portMatches(p: TopologyPort, q: string): boolean {
  const s = q.trim().toLowerCase()
  if (!s) return true
  return [p.name, p.description ?? '', ...p.neighbors.map((n) => n.systemName ?? '')].some((x) =>
    x.toLowerCase().includes(s),
  )
}

/** The devices of a port shown for a filter: all if the port matches, otherwise the matching. */
export function shownDevices(p: TopologyPort, q: string): TopologyDevice[] {
  if (portMatches(p, q)) return p.devices
  return p.devices.filter((d) => deviceMatches(d, q))
}

/** The ports of a switch shown for a filter: those that match or have matching devices. */
export function shownPorts(sw: TopologySwitch, q: string): TopologyPort[] {
  if (!q.trim()) return sw.ports
  return sw.ports.filter((p) => portMatches(p, q) || p.devices.some((d) => deviceMatches(d, q)))
}

/** The number of devices of a tree, for the summary. */
export function countDevices(t: Topology): number {
  return t.switches.reduce((n, s) => n + s.ports.reduce((m, p) => m + p.devices.length, 0), 0)
}
