// SPDX-License-Identifier: GPL-3.0-or-later

import { Document, isMap, isScalar, isSeq, parseDocument, type YAMLMap } from 'yaml'

/**
 * The elements and triggers of a workflow file for the dialogs of the workflow editor
 * (tasks 28.4 and 28.5): their values in the dialog, their YAML, and where they are in the
 * text. The allowed properties follow docs/workflow.schema.json.
 */

export const ELEMENT_TYPES = [
  'startEvent',
  'endEvent',
  'serviceTask',
  'userTask',
  'exclusiveGateway',
  'parallelGateway',
  'intermediateTimerEvent',
  'boundaryEvent',
  'intermediateThrowEvent',
  'callActivity',
] as const
export type ElementType = (typeof ELEMENT_TYPES)[number]

export const TRIGGER_KINDS = ['schedule', 'webhook', 'event'] as const
export type TriggerKind = (typeof TRIGGER_KINDS)[number]

/** The properties of each element type besides id, type and name, in the order of the file. */
export const FIELDS: Record<ElementType, readonly string[]> = {
  startEvent: ['form', 'next'],
  endEvent: ['terminate'],
  serviceTask: ['action', 'input', 'output', 'retries', 'timeout', 'poll', 'compensation', 'next'],
  userTask: ['form', 'next'],
  exclusiveGateway: ['flows'],
  parallelGateway: ['next'],
  intermediateTimerEvent: ['wait', 'next'],
  boundaryEvent: ['attached_to', 'event', 'error_code', 'after', 'next'],
  intermediateThrowEvent: ['compensate', 'task', 'next'],
  callActivity: ['workflow', 'input', 'output', 'timeout', 'next'],
}

/** The ID prefix of new elements of a type. */
const PREFIX: Record<ElementType, string> = {
  startEvent: 'start',
  endEvent: 'end',
  serviceTask: 'task',
  userTask: 'ask',
  exclusiveGateway: 'decide',
  parallelGateway: 'fork',
  intermediateTimerEvent: 'wait',
  boundaryEvent: 'on-error',
  intermediateThrowEvent: 'undo',
  callActivity: 'call',
}

export interface Row {
  key: string
  value: string
}
export interface FlowRow {
  to: string
  when: string
  default: boolean
}

/** The values of an element in its dialog; text fields are strings, empty means unset. */
export interface ElementValues {
  id: string
  type: ElementType
  nameEn: string
  nameDe: string
  /** IDs separated by commas. */
  next: string
  flows: FlowRow[]
  action: string
  workflow: string
  form: string
  input: Row[]
  output: Row[]
  retries: string
  timeout: string
  pollUntil: string
  pollEvery: string
  pollTimeout: string
  compensation: string
  terminate: boolean
  wait: string
  attachedTo: string
  event: 'error' | 'timer'
  errorCode: string
  after: string
  task: string
}

export interface TriggerValues {
  kind: TriggerKind
  schedule: string
  timezone: string
  overlap: boolean
  webhook: string
  event: string
  when: string
  input: Row[]
}

export type Item =
  { kind: 'element'; values: ElementValues } | { kind: 'trigger'; values: TriggerValues }

const ID = /^[A-Za-z][A-Za-z0-9_-]{0,63}$/

/** Whether an ID is valid. */
export function validId(id: string): boolean {
  return ID.test(id)
}

/** A new element of a type with an ID that isn't used yet. */
export function newElement(type: ElementType, used: Iterable<string> = []): ElementValues {
  const taken = new Set(used)
  const prefix = PREFIX[type]
  let id = prefix
  for (let n = 2; taken.has(id); n++) id = `${prefix}-${n}`
  return {
    id,
    type,
    nameEn: '',
    nameDe: '',
    next: '',
    flows: type === 'exclusiveGateway' ? [{ to: '', when: '', default: false }] : [],
    action: '',
    workflow: '',
    form: '',
    input: [],
    output: [],
    retries: '',
    timeout: '',
    pollUntil: '',
    pollEvery: '',
    pollTimeout: '',
    compensation: '',
    terminate: false,
    wait: '',
    attachedTo: '',
    event: 'error',
    errorCode: '',
    after: '',
    task: '',
  }
}

export function newTrigger(kind: TriggerKind): TriggerValues {
  return {
    kind,
    schedule: '',
    timezone: '',
    overlap: false,
    webhook: '',
    event: '',
    when: '',
    input: [],
  }
}

function str(v: unknown): string {
  if (v === undefined || v === null) return ''
  return typeof v === 'string' ? v : String(v)
}

/** The text of a value in a row: strings as they are, everything else as YAML. */
export function valueText(v: unknown): string {
  if (typeof v === 'string') return v
  const d = new Document(v)
  if (isMap(d.contents) || isSeq(d.contents)) d.contents.flow = true
  return d.toString({ flowCollectionPadding: false, lineWidth: 0 }).trimEnd()
}

/** The value of a row's text: YAML if it reads as YAML, else the text. */
export function parseValue(s: string): unknown {
  const t = s.trim()
  if (t === '') return ''
  // Expressions and plain words stay strings.
  if (t.startsWith('${')) return t
  const d = parseDocument(t)
  if (d.errors.length) return t
  return d.toJS()
}

function rows(v: unknown): Row[] {
  if (!v || typeof v !== 'object' || Array.isArray(v)) return []
  return Object.entries(v as Record<string, unknown>).map(([key, value]) => ({
    key,
    value: valueText(value),
  }))
}

function rowsObject(rs: Row[], parse: boolean): Record<string, unknown> | undefined {
  const out: Record<string, unknown> = {}
  for (const r of rs) {
    // Rows without a value are fields the user left out ("" is an empty text).
    if (r.key.trim() === '' || r.value.trim() === '') continue
    out[r.key.trim()] = parse ? parseValue(r.value) : r.value
  }
  return Object.keys(out).length ? out : undefined
}

function list(s: string): string[] {
  return s
    .split(',')
    .map((x) => x.trim())
    .filter(Boolean)
}

/** The dialog values of an element of a file. */
export function elementValues(o: Record<string, unknown>): ElementValues {
  const type = (ELEMENT_TYPES as readonly string[]).includes(str(o.type))
    ? (o.type as ElementType)
    : 'serviceTask'
  const v = newElement(type)
  v.id = str(o.id)
  if (typeof o.name === 'string') v.nameEn = o.name
  else if (o.name && typeof o.name === 'object') {
    const n = o.name as Record<string, unknown>
    v.nameEn = str(n.en)
    v.nameDe = str(n.de)
  }
  v.next = Array.isArray(o.next) ? o.next.map(str).join(', ') : str(o.next)
  if (Array.isArray(o.flows)) {
    v.flows = o.flows.map((f: Record<string, unknown>) => ({
      to: str(f?.to),
      when: str(f?.when),
      default: f?.default === true,
    }))
  }
  v.action = str(o.action)
  v.workflow = str(o.workflow)
  v.form = str(o.form)
  v.input = rows(o.input)
  v.output = rows(o.output)
  v.retries = str(o.retries)
  v.timeout = str(o.timeout)
  const poll = (o.poll ?? {}) as Record<string, unknown>
  v.pollUntil = str(poll.until)
  v.pollEvery = str(poll.every)
  v.pollTimeout = str(poll.timeout)
  v.compensation = str(o.compensation)
  v.terminate = o.terminate === true
  v.wait = str(o.wait)
  v.attachedTo = str(o.attached_to)
  v.event = o.event === 'timer' ? 'timer' : 'error'
  v.errorCode = str(o.error_code)
  v.after = str(o.after)
  v.task = str(o.task)
  return v
}

/** The object of an element for the file: only the properties of its type, none empty. */
export function elementObject(v: ElementValues): Record<string, unknown> {
  const o: Record<string, unknown> = { id: v.id.trim(), type: v.type }
  if (v.nameDe.trim()) o.name = { en: v.nameEn.trim(), de: v.nameDe.trim() }
  else if (v.nameEn.trim()) o.name = v.nameEn.trim()
  const set = (k: string, x: unknown) => {
    if (x === undefined || x === '' || x === false) return
    o[k] = x
  }
  for (const f of FIELDS[v.type]) {
    switch (f) {
      case 'next': {
        const n = list(v.next)
        set('next', n.length > 1 ? n : n[0])
        break
      }
      case 'flows': {
        const fl = v.flows
          .filter((x) => x.to.trim())
          .map((x) => {
            const r: Record<string, unknown> = { to: x.to.trim() }
            if (x.when.trim()) r.when = x.when.trim()
            if (x.default) r.default = true
            return r
          })
        if (fl.length) o.flows = fl
        break
      }
      case 'input':
        set('input', rowsObject(v.input, true))
        break
      case 'output':
        set('output', rowsObject(v.output, false))
        break
      case 'retries':
        set('retries', v.retries.trim() === '' ? undefined : Number(v.retries))
        break
      case 'poll':
        if (v.pollUntil.trim() || v.pollEvery.trim() || v.pollTimeout.trim()) {
          o.poll = {
            until: v.pollUntil.trim(),
            every: v.pollEvery.trim(),
            timeout: v.pollTimeout.trim(),
          }
        }
        break
      case 'terminate':
        set('terminate', v.terminate)
        break
      case 'compensate':
        o.compensate = true
        break
      case 'attached_to':
        set('attached_to', v.attachedTo.trim())
        break
      case 'event':
        o.event = v.event
        break
      case 'error_code':
        if (v.event === 'error') set('error_code', v.errorCode.trim())
        break
      case 'after':
        if (v.event === 'timer') set('after', v.after.trim())
        break
      default:
        set(f, (v[f as keyof ElementValues] as string).trim())
    }
  }
  return o
}

export function triggerValues(o: Record<string, unknown>): TriggerValues {
  const kind: TriggerKind = 'webhook' in o ? 'webhook' : 'event' in o ? 'event' : 'schedule'
  return {
    kind,
    schedule: str(o.schedule),
    timezone: str(o.timezone),
    overlap: o.overlap === true,
    webhook: str(o.webhook),
    event: str(o.event),
    when: str(o.when),
    input: rows(o.input),
  }
}

export function triggerObject(v: TriggerValues): Record<string, unknown> {
  const o: Record<string, unknown> = {}
  if (v.kind === 'schedule') {
    o.schedule = v.schedule.trim()
    if (v.timezone.trim()) o.timezone = v.timezone.trim()
    if (v.overlap) o.overlap = true
  } else {
    o[v.kind] = (v.kind === 'webhook' ? v.webhook : v.event).trim()
    if (v.when.trim()) o.when = v.when.trim()
  }
  const input = rowsObject(v.input, true)
  if (input) o.input = input
  return o
}

/** The problems of an element's values that the dialog reports (as i18n keys). */
export function elementProblems(v: ElementValues): string[] {
  const p: string[] = []
  if (!validId(v.id.trim())) p.push('id')
  if (v.nameDe.trim() && !v.nameEn.trim()) p.push('nameEn')
  const needs: Partial<Record<ElementType, string[]>> = {
    startEvent: ['next'],
    serviceTask: ['action'],
    userTask: ['form', 'next'],
    parallelGateway: ['next'],
    intermediateTimerEvent: ['wait', 'next'],
    boundaryEvent: ['attachedTo', 'next'],
    intermediateThrowEvent: ['next'],
    callActivity: ['workflow', 'next'],
  }
  for (const f of needs[v.type] ?? []) {
    if (!String(v[f as keyof ElementValues]).trim()) p.push(f)
  }
  if (v.type === 'exclusiveGateway' && !v.flows.some((f) => f.to.trim())) p.push('flows')
  return p
}

export function triggerProblems(v: TriggerValues): string[] {
  const field = v.kind === 'schedule' ? v.schedule : v.kind === 'webhook' ? v.webhook : v.event
  return field.trim() ? [] : [v.kind]
}

/** The YAML of an object: on one line if it is short, else as a block. */
export function render(o: Record<string, unknown>): string {
  const flow = new Document(o)
  if (isMap(flow.contents)) flow.contents.flow = true
  const line = flow.toString({ flowCollectionPadding: false, lineWidth: 0 }).trimEnd()
  if (line.length <= 96 && !line.includes('\n')) return line
  return new Document(o).toString({ lineWidth: 0 }).trimEnd()
}

/** Where an element or trigger is in the text. */
export interface ItemRange {
  kind: 'element' | 'trigger'
  index: number
  /** The ID of an element. */
  id?: string
  /** The offsets of the item's map, without the "- " and the last line break. */
  from: number
  to: number
}

function sequence(doc: Document, key: string) {
  const n = isMap(doc.contents) ? doc.contents.get(key, true) : undefined
  return isSeq(n) ? n : undefined
}

/** The elements and triggers of a file with their places; empty if it can't be read. */
export function items(text: string): ItemRange[] {
  const doc = parseDocument(text)
  if (!isMap(doc.contents)) return []
  const out: ItemRange[] = []
  for (const kind of ['triggers', 'elements'] as const) {
    const seq = sequence(doc, kind)
    seq?.items.forEach((n, index) => {
      if (!isMap(n) || !n.range) return
      let to = n.range[1]
      while (to > n.range[0] && /\s/.test(text[to - 1]!)) to--
      const id = n.get('id')
      out.push({
        kind: kind === 'elements' ? 'element' : 'trigger',
        index,
        id: kind === 'elements' && typeof id === 'string' ? id : undefined,
        from: n.range[0],
        to,
      })
    })
  }
  return out.sort((a, b) => a.from - b.from)
}

/** The item at an offset, if any. */
export function itemAt(list: ItemRange[], offset: number): ItemRange | undefined {
  return list.find((r) => r.from <= offset && offset <= r.to)
}

/** The values of an item. */
export function readItem(text: string, r: ItemRange): Item | null {
  const doc = parseDocument(text)
  const n = sequence(doc, r.kind === 'element' ? 'elements' : 'triggers')?.items[r.index]
  if (!isMap(n)) return null
  const o = (n as YAMLMap).toJSON() as Record<string, unknown>
  return r.kind === 'element'
    ? { kind: 'element', values: elementValues(o) }
    : { kind: 'trigger', values: triggerValues(o) }
}

/** An edit of the text: the new text and the place of the changed item in it. */
export interface Edit {
  text: string
  from: number
  to: number
}

function lineStart(text: string, offset: number): number {
  return text.lastIndexOf('\n', offset - 1) + 1
}

function indent(body: string, column: number): string {
  return body.replace(/\n/g, `\n${' '.repeat(column)}`)
}

/** Replaces an item with the YAML of an object. */
export function replaceItem(text: string, r: ItemRange, o: Record<string, unknown>): Edit {
  const body = indent(render(o), r.from - lineStart(text, r.from))
  return {
    text: text.slice(0, r.from) + body + text.slice(r.to),
    from: r.from,
    to: r.from + body.length,
  }
}

/**
 * Inserts an element or trigger: after the item of its kind at the offset, else after the
 * last one; a missing list is added.
 */
export function insertItem(
  text: string,
  kind: 'element' | 'trigger',
  o: Record<string, unknown>,
  offset: number,
): Edit {
  const key = kind === 'element' ? 'elements' : 'triggers'
  const all = items(text).filter((r) => r.kind === kind)
  const anchor = all.find((r) => r.from <= offset && offset <= r.to) ?? all[all.length - 1]
  if (anchor) {
    const start = lineStart(text, anchor.from)
    const dash = Math.max(0, text.slice(start, anchor.from).indexOf('-'))
    const body = indent(render(o), dash + 2)
    const insert = `\n${' '.repeat(dash)}- ${body}`
    const from = anchor.to + 1 + dash + 2
    return {
      text: text.slice(0, anchor.to) + insert + text.slice(anchor.to),
      from,
      to: from + body.length,
    }
  }
  const body = indent(render(o), 4)
  const doc = parseDocument(text)
  const node = isMap(doc.contents) ? doc.contents.get(key, true) : undefined
  if (node && (isSeq(node) || isScalar(node)) && node.range) {
    // An empty list ([] or nothing after the key): the item replaces it.
    let start = node.range[0]
    while (start > 0 && text[start - 1] === ' ') start--
    const insert = `\n  - ${body}`
    const from = start + 5
    return {
      text: text.slice(0, start) + insert + text.slice(node.range[1]),
      from,
      to: from + body.length,
    }
  }
  // No list: triggers go before the elements, elements to the end.
  const block = `${key}:\n  - ${body}\n`
  const elements = kind === 'trigger' ? /^elements:/m.exec(text) : null
  const at = elements ? elements.index : text.length
  const sep = at > 0 && !text.slice(0, at).endsWith('\n') ? '\n' : ''
  const from = at + sep.length + key.length + 6
  return {
    text: text.slice(0, at) + sep + block + text.slice(at),
    from,
    to: from + body.length,
  }
}
