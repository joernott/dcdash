// SPDX-License-Identifier: GPL-3.0-or-later

import type { Schemas } from '@/api/client'

/**
 * The layout of the read-only workflow diagram (task 26.4): the elements in columns from
 * left to right by the longest path from the start event, the flows as curves. Flows back
 * to an earlier column (loops) run below the elements. Boundary events sit on the lower
 * edge of their task, compensation tasks in a row of their own below the flow.
 */

export type Diagram = Schemas['WorkflowDiagram']
export type DiagramNode = Diagram['nodes'][number]
export type DiagramEdge = Diagram['edges'][number]

export type Shape = 'event' | 'gateway' | 'task' | 'boundary'

export interface PlacedNode {
  node: DiagramNode
  shape: Shape
  /** The center. */
  x: number
  y: number
  /** Width and height of the shape. */
  w: number
  h: number
  col: number
  row: number
}

export interface PlacedEdge {
  id: string
  edge: DiagramEdge
  path: string
  /** A flow to an earlier or the same column. */
  back: boolean
}

export interface DiagramLayout {
  nodes: PlacedNode[]
  edges: PlacedEdge[]
  width: number
  height: number
}

export const COL_WIDTH = 190
export const ROW_HEIGHT = 96
export const TASK_W = 150
export const TASK_H = 52
export const EVENT_R = 17
export const GATEWAY_R = 22
export const BOUNDARY_R = 10
const PAD = 24

const TASKS = new Set(['serviceTask', 'userTask', 'callActivity'])

export function shapeOf(n: DiagramNode): Shape {
  if (n.type === 'boundaryEvent') return 'boundary'
  if (TASKS.has(n.type)) return 'task'
  if (n.type.endsWith('Gateway')) return 'gateway'
  return 'event'
}

function size(shape: Shape): [number, number] {
  switch (shape) {
    case 'task':
      return [TASK_W, TASK_H]
    case 'gateway':
      return [GATEWAY_R * 2, GATEWAY_R * 2]
    case 'boundary':
      return [BOUNDARY_R * 2, BOUNDARY_R * 2]
    default:
      return [EVENT_R * 2, EVENT_R * 2]
  }
}

/** Lays out a diagram. */
export function layoutDiagram(d: Diagram): DiagramLayout {
  const byId = new Map(d.nodes.map((n) => [n.id, n]))
  // A boundary event's flows leave from its task for the ranking.
  const owner = (id: string) => byId.get(id)?.attachedTo || id
  const flows = d.edges.filter(
    (e) => e.kind !== 'compensation' && byId.has(e.from) && byId.has(e.to),
  )
  const out = new Map<string, string[]>()
  for (const e of flows) {
    const from = owner(e.from)
    if (!out.has(from)) out.set(from, [])
    out.get(from)!.push(e.to)
  }

  // Depth-first from the start event: the order of discovery, and the back edges of loops.
  const main = d.nodes.filter((n) => shapeOf(n) !== 'boundary' && !n.compensationOf)
  const start = main.find((n) => n.type === 'startEvent') ?? main[0]
  const order: string[] = []
  const state = new Map<string, 1 | 2>()
  const back = new Set<string>()
  const visit = (id: string) => {
    state.set(id, 1)
    order.push(id)
    for (const to of out.get(id) ?? []) {
      if (state.get(to) === 1) back.add(`${id}>${to}`)
      else if (!state.has(to)) visit(to)
    }
    state.set(id, 2)
  }
  if (start) visit(start.id)
  for (const n of main) if (!state.has(n.id)) visit(n.id)

  // The column: the longest path without back edges (Kahn's order over the discovery order).
  const col = new Map<string, number>(order.map((id) => [id, 0]))
  const indeg = new Map<string, number>(order.map((id) => [id, 0]))
  const forward = (id: string) => (out.get(id) ?? []).filter((to) => !back.has(`${id}>${to}`))
  for (const id of order) for (const to of forward(id)) indeg.set(to, (indeg.get(to) ?? 0) + 1)
  const queue = order.filter((id) => indeg.get(id) === 0)
  while (queue.length) {
    const id = queue.shift()!
    for (const to of forward(id)) {
      col.set(to, Math.max(col.get(to) ?? 0, col.get(id)! + 1))
      indeg.set(to, indeg.get(to)! - 1)
      if (indeg.get(to) === 0) queue.push(to)
    }
  }

  // The row: in each column by the mean row of the predecessors, the first path on row 0.
  const preds = new Map<string, string[]>()
  for (const id of order) {
    for (const to of forward(id)) {
      if (!preds.has(to)) preds.set(to, [])
      preds.get(to)!.push(id)
    }
  }
  const row = new Map<string, number>()
  const columns = new Map<number, string[]>()
  for (const id of order) {
    const c = col.get(id)!
    if (!columns.has(c)) columns.set(c, [])
    columns.get(c)!.push(id)
  }
  const rank = new Map(order.map((id, i) => [id, i]))
  const maxCol = Math.max(0, ...columns.keys())
  for (let c = 0; c <= maxCol; c++) {
    const ids = columns.get(c) ?? []
    const want = (id: string) => {
      const p = (preds.get(id) ?? []).filter((x) => row.has(x))
      return p.length ? Math.min(...p.map((x) => row.get(x)!)) : 0
    }
    ids.sort((a, b) => want(a) - want(b) || rank.get(a)! - rank.get(b)!)
    let next = 0
    for (const id of ids) {
      const r = Math.max(want(id), next)
      row.set(id, r)
      next = r + 1
    }
  }
  let rows = Math.max(0, ...row.values()) + 1

  // Compensation tasks below the flow, under the task they undo.
  const used = new Set<number>()
  for (const n of d.nodes) {
    if (!n.compensationOf || row.has(n.id)) continue
    let c = col.get(n.compensationOf) ?? 0
    while (used.has(c)) c++
    used.add(c)
    col.set(n.id, c)
    row.set(n.id, rows)
  }
  if (used.size) rows++

  const placed = new Map<string, PlacedNode>()
  const cx = (c: number) => PAD + c * COL_WIDTH + COL_WIDTH / 2
  const cy = (r: number) => PAD + r * ROW_HEIGHT + ROW_HEIGHT / 2
  for (const n of d.nodes) {
    const shape = shapeOf(n)
    if (shape === 'boundary' || !col.has(n.id)) continue
    const [w, h] = size(shape)
    const c = col.get(n.id)!
    const r = row.get(n.id)!
    placed.set(n.id, { node: n, shape, x: cx(c), y: cy(r), w, h, col: c, row: r })
  }
  // Boundary events on the lower edge of their task, from the right.
  const attached = new Map<string, number>()
  for (const n of d.nodes) {
    if (shapeOf(n) !== 'boundary') continue
    const task = placed.get(n.attachedTo ?? '')
    if (!task) continue
    const i = attached.get(task.node.id) ?? 0
    attached.set(task.node.id, i + 1)
    placed.set(n.id, {
      node: n,
      shape: 'boundary',
      x: task.x + task.w / 2 - 18 - i * 26,
      y: task.y + task.h / 2,
      w: BOUNDARY_R * 2,
      h: BOUNDARY_R * 2,
      col: task.col,
      row: task.row,
    })
  }

  const edges: PlacedEdge[] = []
  d.edges.forEach((e, i) => {
    const a = placed.get(e.from)
    const b = placed.get(e.to)
    if (!a || !b) return
    const isBack =
      e.kind !== 'compensation' &&
      b.col <= a.col &&
      !(a.shape === 'boundary' && b.col === a.col && b.row > a.row)
    edges.push({
      id: `${i}`,
      edge: e,
      path: route(a, b, e.kind === 'compensation', isBack),
      back: isBack,
    })
  })

  const nodes = d.nodes.map((n) => placed.get(n.id)).filter((n): n is PlacedNode => !!n)
  // Compensation tasks may be pushed to columns after the last one.
  const cols = Math.max(maxCol, ...nodes.map((n) => n.col)) + 1
  return {
    nodes,
    edges,
    width: PAD * 2 + cols * COL_WIDTH,
    height: PAD * 2 + rows * ROW_HEIGHT + 16,
  }
}

function round(n: number): number {
  return Math.round(n * 10) / 10
}

/** The path of a flow from a to b. */
function route(a: PlacedNode, b: PlacedNode, compensation: boolean, back: boolean): string {
  if (compensation) {
    // From the bottom of the task straight down (or across) to the top of the compensation task.
    const x0 = a.x
    const y0 = a.y + a.h / 2
    const x1 = b.x
    const y1 = b.y - b.h / 2
    const m = (y0 + y1) / 2
    return `M${round(x0)},${round(y0)} C${round(x0)},${round(m)} ${round(x1)},${round(m)} ${round(x1)},${round(y1)}`
  }
  if (back) {
    // Below both elements, back to the bottom of the target.
    const x0 = a.x
    const y0 = a.y + a.h / 2
    const x1 = b.x
    const y1 = b.y + b.h / 2
    const low = Math.max(y0, y1) + (ROW_HEIGHT - TASK_H) / 2 - 4
    return `M${round(x0)},${round(y0)} L${round(x0)},${round(low)} L${round(x1)},${round(low)} L${round(x1)},${round(y1)}`
  }
  const x1 = b.x - b.w / 2
  const y1 = b.y
  if (a.shape === 'boundary') {
    // Down from the boundary event, then to the left side of the target.
    const x0 = a.x
    const y0 = a.y + a.h / 2
    if (b.col === a.col) {
      const top = b.y - b.h / 2
      return `M${round(x0)},${round(y0)} L${round(x0)},${round(top)}`
    }
    return `M${round(x0)},${round(y0)} C${round(x0)},${round(y1)} ${round(x0)},${round(y1)} ${round(x1)},${round(y1)}`
  }
  const x0 = a.x + a.w / 2
  const y0 = a.y
  const dx = Math.max(24, (x1 - x0) / 2)
  return `M${round(x0)},${round(y0)} C${round(x0 + dx)},${round(y0)} ${round(x1 - dx)},${round(y1)} ${round(x1)},${round(y1)}`
}

/** The state of an element in an instance, for the colors of the diagram and the list. */
export type ElementState = 'active' | 'incident' | 'done' | 'compensated' | ''

/**
 * The state of every element of an instance: active or incident while a token is on it,
 * done if the history shows it was entered or completed, compensated if it was undone.
 */
export function elementStates(
  tokens: { element: string; state: string }[],
  history: { element: string; event: string }[],
): Map<string, ElementState> {
  const out = new Map<string, ElementState>()
  for (const h of history) {
    if (h.event === 'compensated') out.set(h.element, 'compensated')
    else if (!out.has(h.element) && ['entered', 'completed', 'interrupted'].includes(h.event)) {
      out.set(h.element, 'done')
    }
  }
  for (const tok of tokens) {
    out.set(tok.element, tok.state === 'incident' ? 'incident' : 'active')
  }
  return out
}
