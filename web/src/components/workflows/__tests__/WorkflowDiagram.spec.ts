// SPDX-License-Identifier: GPL-3.0-or-later
import { describe, expect, it } from 'vitest'

import WorkflowDiagram from '../WorkflowDiagram.vue'
import { mountWith } from '@/__tests__/helpers'
import type { Diagram, ElementState } from '@/workflows/diagram'

const diagram: Diagram = {
  nodes: [
    { id: 'start', type: 'startEvent' },
    { id: 'check', type: 'exclusiveGateway' },
    {
      id: 'create',
      type: 'serviceTask',
      name: { en: 'Create the record', de: 'Eintrag anlegen' },
      action: 'dns.record.create',
    },
    {
      id: 'oops',
      type: 'boundaryEvent',
      attachedTo: 'create',
      event: 'error',
      errorCode: 'conflict',
    },
    { id: 'undo', type: 'intermediateThrowEvent', compensate: true },
    { id: 'done', type: 'endEvent' },
  ],
  edges: [
    { from: 'start', to: 'check', kind: 'flow' },
    { from: 'check', to: 'create', kind: 'flow', when: 'input.dns == true' },
    { from: 'check', to: 'done', kind: 'default' },
    { from: 'create', to: 'done', kind: 'flow' },
    { from: 'oops', to: 'undo', kind: 'flow' },
    { from: 'undo', to: 'done', kind: 'flow' },
  ],
}

describe('WorkflowDiagram', () => {
  it('draws the elements with the state of an instance', () => {
    const states = new Map<string, ElementState>([
      ['start', 'done'],
      ['check', 'done'],
      ['create', 'incident'],
    ])
    const w = mountWith(WorkflowDiagram, { props: { diagram, states } })
    const svg = w.get('svg[data-drawing]')
    expect(svg.attributes('role')).toBe('img')
    expect(svg.findAll('[data-element]')).toHaveLength(6)
    expect(svg.findAll('path[data-edge]')).toHaveLength(6)
    const create = svg.get('[data-element="create"]')
    expect(create.attributes('data-state')).toBe('incident')
    expect(create.text()).toContain('Create the record')
    expect(create.text()).toContain('dns.record.create')
    expect(create.get('rect').classes()).toContain('stroke-danger')
    expect(svg.get('[data-element="start"] circle').classes()).toContain('stroke-success')
    expect(svg.get('[data-edge="check>create"] title').text()).toBe('input.dns == true')
  })

  it('shows the same as a list', async () => {
    const w = mountWith(WorkflowDiagram, { props: { diagram }, locale: 'de' })
    await w.get('[data-view="list"]').trigger('click')
    expect(w.find('svg[data-drawing]').exists()).toBe(false)
    expect(w.get('[data-view="list"]').attributes('aria-pressed')).toBe('true')
    const rows = w.findAll('tbody tr')
    expect(rows).toHaveLength(6)
    const check = rows[1]!.text()
    expect(check).toContain('Exklusives Gateway')
    expect(check).toContain('Eintrag anlegen, wenn input.dns == true')
    expect(check).toContain('done (sonst)')
    expect(rows[3]!.text()).toContain('An Eintrag anlegen, beim Fehler conflict')
    // Without an instance there is no state column.
    expect(w.findAll('th').map((th) => th.text())).not.toContain('Status')
  })
})
