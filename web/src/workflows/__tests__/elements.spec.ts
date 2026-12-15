// SPDX-License-Identifier: GPL-3.0-or-later
import { describe, expect, it } from 'vitest'
import { parse } from 'yaml'

import {
  elementObject,
  elementProblems,
  elementValues,
  insertItem,
  itemAt,
  items,
  newElement,
  parseValue,
  readItem,
  render,
  replaceItem,
  triggerObject,
  triggerProblems,
  triggerValues,
  valueText,
} from '../elements'

const file = `title: x
run_as: ops
triggers:
  - {schedule: '@daily', timezone: Europe/Berlin}
elements:
  - {id: start, type: startEvent, next: t}
  - id: t
    type: serviceTask
    name: {en: Create, de: Anlegen}
    action: dns.record.create
    input:
      zone: \${input.zone}
      ttl: 300
    output: {record: "\${result.id}"}
    retries: 3
    next: end

  - {id: end, type: endEvent}
`

describe('workflow elements', () => {
  it('finds the elements and triggers in the text', () => {
    const l = items(file)
    expect(l.map((r) => [r.kind, r.id, r.index])).toEqual([
      ['trigger', undefined, 0],
      ['element', 'start', 0],
      ['element', 't', 1],
      ['element', 'end', 2],
    ])
    const t = l[2]!
    expect(file.slice(t.from, t.to)).toMatch(/^id: t\n[\s\S]*next: end$/)
    expect(itemAt(l, file.indexOf('ttl'))?.id).toBe('t')
    expect(itemAt(l, 0)).toBeUndefined()
    expect(items('elements: [\n')).toEqual([])
  })

  it('reads an element into dialog values and writes it back unchanged', () => {
    const l = items(file)
    const item = readItem(file, l[2]!)!
    expect(item.kind).toBe('element')
    if (item.kind !== 'element') return
    const v = item.values
    expect(v).toMatchObject({ id: 't', type: 'serviceTask', nameEn: 'Create', nameDe: 'Anlegen' })
    expect(v.input).toEqual([
      { key: 'zone', value: '${input.zone}' },
      { key: 'ttl', value: '300' },
    ])
    const original = parse(file).elements[1]
    expect(elementObject(v)).toEqual(original)
  })

  it('keeps only the properties of the type and leaves out empty ones', () => {
    const v = newElement('boundaryEvent', ['on-error'])
    expect(v.id).toBe('on-error-2')
    Object.assign(v, { attachedTo: 't', next: 'undo, end', action: 'x.y', errorCode: 'gone' })
    expect(elementObject(v)).toEqual({
      id: 'on-error-2',
      type: 'boundaryEvent',
      attached_to: 't',
      event: 'error',
      error_code: 'gone',
      next: ['undo', 'end'],
    })
    v.event = 'timer'
    v.after = '1h'
    expect(elementObject(v)).toMatchObject({ event: 'timer', after: '1h' })
    expect(elementObject(v).error_code).toBeUndefined()
    const g = newElement('exclusiveGateway')
    g.flows = [
      { to: 'a', when: 'x > 1', default: false },
      { to: 'b', when: '', default: true },
      { to: '', when: 'ignored', default: false },
    ]
    expect(elementObject(g).flows).toEqual([
      { to: 'a', when: 'x > 1' },
      { to: 'b', default: true },
    ])
    const th = newElement('intermediateThrowEvent')
    th.next = 'end'
    expect(elementObject(th)).toEqual({
      id: 'undo',
      type: 'intermediateThrowEvent',
      compensate: true,
      next: 'end',
    })
  })

  it('reports missing required values', () => {
    const v = newElement('userTask')
    v.id = '1bad'
    v.nameDe = 'Nur deutsch'
    expect(elementProblems(v)).toEqual(['id', 'nameEn', 'form', 'next'])
    expect(elementProblems(newElement('exclusiveGateway'))).toEqual(['flows'])
    expect(elementProblems(newElement('endEvent'))).toEqual([])
    expect(triggerProblems(triggerValues({ webhook: '' }))).toEqual(['webhook'])
  })

  it('converts triggers', () => {
    const w = triggerValues({
      webhook: 'netbox',
      when: 'payload.event == "created"',
      input: { name: '${payload.data.name}' },
    })
    expect(w.kind).toBe('webhook')
    expect(triggerObject(w)).toEqual({
      webhook: 'netbox',
      when: 'payload.event == "created"',
      input: { name: '${payload.data.name}' },
    })
    const s = triggerValues({ schedule: '@daily', overlap: true })
    expect(triggerObject(s)).toEqual({ schedule: '@daily', overlap: true })
    expect(triggerValues({ event: 'dns.*' }).kind).toBe('event')
  })

  it('reads values of rows as YAML, but keeps expressions and text', () => {
    expect(parseValue('300')).toBe(300)
    expect(parseValue('true')).toBe(true)
    expect(parseValue('[a, b]')).toEqual(['a', 'b'])
    expect(parseValue('${input.x}')).toBe('${input.x}')
    expect(parseValue('host: [')).toBe('host: [')
    expect(valueText(['a', 1])).toBe('[a, 1]')
    expect(valueText({ a: 1 })).toBe('{a: 1}')
  })

  it('renders short elements on one line and long ones as a block', () => {
    expect(render({ id: 'end', type: 'endEvent' })).toBe('{id: end, type: endEvent}')
    expect(render({ id: 't', type: 'serviceTask', input: { a: 'x'.repeat(100) } })).toBe(
      `id: t\ntype: serviceTask\ninput:\n  a: ${'x'.repeat(100)}`,
    )
  })

  it('replaces an element in place, also as a block', () => {
    const l = items(file)
    const e = replaceItem(file, l[1]!, { id: 'start', type: 'startEvent', next: 'end' })
    expect(e.text).toContain('  - {id: start, type: startEvent, next: end}\n  - id: t')
    expect(e.text.slice(e.from, e.to)).toBe('{id: start, type: startEvent, next: end}')
    const long = { id: 'end', type: 'endEvent', name: { en: 'E'.repeat(60), de: 'F'.repeat(30) } }
    const b = replaceItem(file, items(file)[3]!, long)
    expect(
      b.text.endsWith(
        `  - id: end\n    type: endEvent\n    name:\n      en: ${'E'.repeat(60)}\n      de: ${'F'.repeat(30)}\n`,
      ),
    ).toBe(true)
    expect(parse(b.text).elements[2]).toEqual(long)
  })

  it('inserts after the element at the cursor or the last one', () => {
    const o = { id: 'wait', type: 'intermediateTimerEvent', wait: '5m', next: 'end' }
    const a = insertItem(file, 'element', o, file.indexOf('type: startEvent'))
    expect(a.text).toContain(
      'next: t}\n  - {id: wait, type: intermediateTimerEvent, wait: 5m, next: end}\n  - id: t',
    )
    expect(a.text.slice(a.from, a.to)).toBe(
      '{id: wait, type: intermediateTimerEvent, wait: 5m, next: end}',
    )
    const b = insertItem(file, 'element', o, 0)
    expect(parse(b.text).elements.map((x: { id: string }) => x.id)).toEqual([
      'start',
      't',
      'end',
      'wait',
    ])
    const t = insertItem(file, 'trigger', { webhook: 'netbox' }, 0)
    expect(parse(t.text).triggers).toEqual([
      { schedule: '@daily', timezone: 'Europe/Berlin' },
      { webhook: 'netbox' },
    ])
    expect(t.text.slice(t.from, t.to)).toBe('{webhook: netbox}')
  })

  it('adds missing lists', () => {
    const o = { id: 'end', type: 'endEvent' }
    for (const text of [
      'title: x\nelements: []\n',
      'title: x\nelements:\n',
      'title: x\n',
      'title: x',
    ]) {
      const e = insertItem(text, 'element', o, 0)
      expect(parse(e.text)).toEqual({ title: 'x', elements: [o] })
      expect(e.text.slice(e.from, e.to)).toBe('{id: end, type: endEvent}')
    }
    const t = insertItem(
      'title: x\nelements:\n  - {id: end, type: endEvent}\n',
      'trigger',
      { event: 'dns.*' },
      0,
    )
    expect(t.text).toBe(
      'title: x\ntriggers:\n  - {event: dns.*}\nelements:\n  - {id: end, type: endEvent}\n',
    )
    expect(t.text.slice(t.from, t.to)).toBe('{event: dns.*}')
  })

  it('reads the elements of a file with unknown types as service tasks', () => {
    expect(elementValues({ id: 'x', type: 'nope' }).type).toBe('serviceTask')
  })
})
