// SPDX-License-Identifier: GPL-3.0-or-later
import { describe, expect, it } from 'vitest'

import { elementStates, layoutDiagram, type Diagram } from '../diagram'

const node = (id: string, type: string, extra: Partial<Diagram['nodes'][number]> = {}) => ({
  id,
  type,
  ...extra,
})
const flow = (from: string, to: string, kind: 'flow' | 'default' | 'compensation' = 'flow') => ({
  from,
  to,
  kind,
})

describe('layoutDiagram', () => {
  // start -> gw -> task -> done; gw -> done (default); a boundary event of task -> undo ->
  // failed; task has a compensation task; a loop from check back to task.
  const d: Diagram = {
    nodes: [
      node('start', 'startEvent'),
      node('gw', 'exclusiveGateway'),
      node('task', 'serviceTask', { action: 'dns.record.create' }),
      node('check', 'exclusiveGateway'),
      node('oops', 'boundaryEvent', { attachedTo: 'task', event: 'error' }),
      node('undo', 'intermediateThrowEvent', { compensate: true }),
      node('undo-task', 'serviceTask', { compensationOf: 'task' }),
      node('done', 'endEvent'),
      node('failed', 'endEvent'),
    ],
    edges: [
      flow('start', 'gw'),
      { ...flow('gw', 'task'), when: 'input.x' },
      flow('gw', 'done', 'default'),
      flow('task', 'check'),
      flow('check', 'task'),
      flow('check', 'done', 'default'),
      flow('task', 'undo-task', 'compensation'),
      flow('oops', 'undo'),
      flow('undo', 'failed'),
    ],
  }
  const l = layoutDiagram(d)
  const at = (id: string) => l.nodes.find((n) => n.node.id === id)!

  it('places the elements in columns by the longest path', () => {
    expect([at('start').col, at('gw').col, at('task').col, at('check').col]).toEqual([0, 1, 2, 3])
    // done follows check (the longest path), not gw.
    expect(at('done').col).toBe(4)
    // The handler of the boundary event follows the task.
    expect(at('undo').col).toBe(3)
    expect(at('failed').col).toBe(4)
  })

  it('keeps the first path on one row', () => {
    for (const id of ['start', 'gw', 'task', 'check', 'done']) expect(at(id).row).toBe(0)
    expect(at('undo').row).toBe(1)
    expect(at('failed').row).toBe(1)
  })

  it('puts boundary events on their task and compensation tasks below the flow', () => {
    const task = at('task')
    const oops = at('oops')
    expect(oops.shape).toBe('boundary')
    expect(oops.y).toBe(task.y + task.h / 2)
    expect(oops.col).toBe(task.col)
    const comp = at('undo-task')
    expect(comp.col).toBe(task.col)
    expect(comp.row).toBe(2)
    expect(l.height).toBeGreaterThan(comp.y + comp.h / 2)
    expect(l.width).toBeGreaterThan(at('done').x + at('done').w / 2)
  })

  it('marks loops as back edges and draws every flow', () => {
    expect(l.edges).toHaveLength(d.edges.length)
    const back = l.edges.filter((e) => e.back).map((e) => `${e.edge.from}>${e.edge.to}`)
    expect(back).toEqual(['check>task'])
    for (const e of l.edges) expect(e.path).toMatch(/^M[\d.]+,[\d.]+ [CL]/)
  })

  it('places elements that the start event does not reach', () => {
    const lone: Diagram = {
      nodes: [node('start', 'startEvent'), node('end', 'endEvent'), node('x', 'serviceTask')],
      edges: [flow('start', 'end')],
    }
    expect(layoutDiagram(lone).nodes.map((n) => n.node.id)).toEqual(['start', 'end', 'x'])
  })
})

describe('elementStates', () => {
  it('combines the history and the tokens', () => {
    const s = elementStates(
      [
        { element: 'wait', state: 'waiting' },
        { element: 'bad', state: 'incident' },
      ],
      [
        { element: 'start', event: 'entered' },
        { element: 'task', event: 'completed' },
        { element: 'task', event: 'compensated' },
        { element: 'wait', event: 'entered' },
        { element: 'bad', event: 'failed' },
      ],
    )
    expect(Object.fromEntries(s)).toEqual({
      start: 'done',
      task: 'compensated',
      wait: 'active',
      bad: 'incident',
    })
  })
})
