// SPDX-License-Identifier: GPL-3.0-or-later
// The dependency tree of the switches as a graph (task 22.1): the nodes and their positions.
import { cluster, hierarchy, type HierarchyPointNode } from 'd3-hierarchy'

import {
  shownDevices,
  shownPorts,
  type TopologyDevice,
  type TopologyPort,
  type TopologySwitch,
  type TreeNode,
} from './topology'

/** Ports with more devices than this are collapsed at first. */
export const OPEN_UP_TO = 5

/** A node of the graph: a switch, one of its ports or a device on a port. */
export type GraphDatum =
  | { kind: 'root'; id: string; children: GraphDatum[] }
  | { kind: 'switch'; id: string; node: TreeNode; children: GraphDatum[] }
  | {
      kind: 'port'
      id: string
      sw: TopologySwitch
      port: TopologyPort
      /** The devices shown for the filter, also when collapsed. */
      devices: number
      collapsed: boolean
      children: GraphDatum[]
    }
  | { kind: 'device'; id: string; device: TopologyDevice; children: GraphDatum[] }

export const switchId = (name: string) => `s:${name}`
export const portId = (sw: string, port: string) => `p:${sw}:${port}`

/**
 * The graph of a forest: below each switch its ports, below each port the switches connected
 * to it and the devices. Ports to other switches that aren't in the port list (the server
 * leaves them out, they have no devices) are added. expanded overrides whether a port is open;
 * with a filter all ports are open and show only what matches. switchesOnly leaves out the
 * devices and the ports without a link to another switch (task 23.3); a filter overrides it.
 */
export function graphData(
  forest: TreeNode[],
  filter: string,
  expanded: ReadonlyMap<string, boolean>,
  switchesOnly = false,
): GraphDatum {
  const q = filter.trim()
  const sw = (n: TreeNode): GraphDatum => {
    const name = n.sw.name
    const ports = new Map<string, Extract<GraphDatum, { kind: 'port' }>>()
    const port = (p: TopologyPort, devices: TopologyDevice[]) => {
      const id = portId(name, p.name)
      const collapsed = q ? false : !(expanded.get(id) ?? devices.length <= OPEN_UP_TO)
      const d = {
        kind: 'port' as const,
        id,
        sw: n.sw,
        port: p,
        devices: devices.length,
        collapsed,
        children: collapsed
          ? []
          : devices.map((x) => ({
              kind: 'device' as const,
              id: `${id}:${x.mac}|${x.lldpName ?? ''}`,
              device: x,
              children: [],
            })),
      }
      ports.set(p.name, d)
      return d
    }
    const linkPort = (name: string) =>
      ports.get(name) ?? port({ name, neighbors: [], devices: [] }, [])
    if (!switchesOnly || q) for (const p of shownPorts(n.sw, q)) port(p, shownDevices(p, q))
    for (const c of n.children) {
      const p = linkPort(c.via?.peerPort || '?')
      // Switches first, then the devices.
      const switches = p.children.filter((x) => x.kind === 'switch').length
      p.children.splice(switches, 0, sw(c))
    }
    for (const a of n.also) linkPort(a.port || '?')
    const children = [...ports.values()].sort((a, b) =>
      a.port.name.localeCompare(b.port.name, undefined, { numeric: true }),
    )
    return { kind: 'switch', id: switchId(name), node: n, children }
  }
  return { kind: 'root', id: 'root', children: forest.map(sw) }
}

/** A node with its position: x to the right, y down; left if its label is left of it. */
export interface Placed {
  datum: GraphDatum
  x: number
  y: number
  left: boolean
}

/** A link between two nodes; dashed links are the redundant links between switches. */
export interface Edge {
  id: string
  path: string
  dashed: boolean
  from: GraphDatum
  to: GraphDatum
}

export interface Layout {
  nodes: Placed[]
  edges: Edge[]
  width: number
  height: number
}

/** The height of a row (a leaf) and the margin around the graph, in pixels. */
export const ROW = 22
const MARGIN = 16
/** The narrowest column and the room between a label and the links on its left. */
const MIN_COLUMN = 120
const GAP = 56
/** The room before a label on the left of a node, where the link to it ends. */
const LABEL_PAD = 16
/** The text styles of the labels: switch names (14px, bold), 12px text and monospace. */
export type Font = 'switch' | 'text' | 'mono'

/** The width of a character of a font, estimated, where texts can't be measured. */
const CHAR: Record<Font, number> = { switch: 8.4, text: 6.4, mono: 7.3 }
/** The canvas that measures texts and the CSS fonts, null without a canvas (tests). */
let measure: { ctx: OffscreenCanvasRenderingContext2D; fonts: Record<Font, string> } | null
let measureReady = false

function measurer() {
  if (measureReady) return measure
  measureReady = true
  const ctx =
    typeof OffscreenCanvas === 'undefined' ? null : new OffscreenCanvas(1, 1).getContext('2d')
  if (!ctx) return (measure = null)
  const sans = getComputedStyle(document.body).fontFamily || 'sans-serif'
  const mono =
    getComputedStyle(document.documentElement).getPropertyValue('--font-mono').trim() || 'monospace'
  measure = {
    ctx,
    fonts: { switch: `600 14px ${sans}`, text: `12px ${sans}`, mono: `12px ${mono}` },
  }
  return measure
}

/**
 * The width of a text in pixels: measured in the browser with the fonts of the page, estimated
 * where there is no canvas (tests).
 */
export function textWidth(s: string, font: Font = 'text'): number {
  const m = measurer()
  if (!m) return Math.ceil(s.length * CHAR[font])
  m.ctx.font = m.fonts[font]
  return Math.ceil(m.ctx.measureText(s).width)
}

/**
 * Lays the graph out from left to right with d3-hierarchy's cluster layout: every leaf has a
 * row of its own and a node is centered on its children, so the label of a leaf, on the right,
 * never meets a node or a link further right. The columns come from the depth: nodes with
 * children have their label on the left, and each column is wide enough for those labels. The
 * root of the data isn't drawn.
 */
export function layoutGraph(data: GraphDatum, labelWidth: (d: GraphDatum) => number): Layout {
  const root = cluster<GraphDatum>()
    .nodeSize([ROW, 1])
    .separation((a, b) => (a.parent === b.parent ? 1 : 1.4))(hierarchy(data))
  const all = root.descendants().filter((n) => n.depth > 0)
  if (all.length === 0) return { nodes: [], edges: [], width: 0, height: 0 }

  const hasChildren = (n: HierarchyPointNode<GraphDatum>) => (n.children?.length ?? 0) > 0
  // The widest label on the left of a node, per depth.
  const leftLabel: number[] = []
  for (const n of all) {
    if (hasChildren(n)) {
      leftLabel[n.depth] = Math.max(leftLabel[n.depth] ?? 0, labelWidth(n.data))
    }
  }
  const column: number[] = [0, MARGIN + (leftLabel[1] ?? 0) + 12]
  const depth = Math.max(...all.map((n) => n.depth))
  for (let d = 2; d <= depth; d++) {
    column[d] = column[d - 1]! + Math.max(MIN_COLUMN, (leftLabel[d] ?? 0) + GAP)
  }
  const top = Math.min(...all.map((n) => n.x))
  const pos = new Map<HierarchyPointNode<GraphDatum>, Placed>()
  let width = 0
  let height = 0
  for (const n of all) {
    const p: Placed = {
      datum: n.data,
      x: column[n.depth]!,
      y: n.x - top + MARGIN,
      left: hasChildren(n),
    }
    pos.set(n, p)
    width = Math.max(width, p.x + (p.left ? 0 : 12 + labelWidth(n.data)))
    height = Math.max(height, p.y)
  }

  // A link ends at the node, or before its label if that is on the left, so that it doesn't
  // run through the label.
  const curve = (a: Placed, b: Placed, toNode = false) => {
    const x = b.left && !toNode ? b.x - labelWidth(b.datum) - LABEL_PAD : b.x
    const m = (a.x + x) / 2
    return `M${a.x},${a.y}C${m},${a.y} ${m},${b.y} ${x},${b.y}`
  }
  const edges: Edge[] = []
  for (const n of all) {
    if (n.depth < 2) continue
    const a = pos.get(n.parent!)!
    const b = pos.get(n)!
    edges.push({
      id: `${a.datum.id}>${b.datum.id}`,
      path: curve(a, b),
      dashed: false,
      from: a.datum,
      to: b.datum,
    })
  }
  // The redundant links: from the port of one switch to the other switch, once per link.
  const byId = new Map([...pos.values()].map((p) => [p.datum.id, p]))
  for (const p of pos.values()) {
    if (p.datum.kind !== 'switch') continue
    const name = p.datum.node.sw.name
    for (const a of p.datum.node.also) {
      if (a.switch < name) continue
      const from = byId.get(portId(name, a.port || '?'))
      const to = byId.get(switchId(a.switch))
      if (!from || !to) continue
      edges.push({
        id: `${from.datum.id}~${to.datum.id}|${a.peerPort}`,
        path: curve(from, to, true),
        dashed: true,
        from: from.datum,
        to: to.datum,
      })
    }
  }
  return { nodes: [...pos.values()], edges, width: width + MARGIN, height: height + MARGIN }
}
