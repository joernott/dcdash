// SPDX-License-Identifier: GPL-3.0-or-later
// Workflows (task 24.10): texts in two languages, the start form generated from the input
// schema, and the states of instances and tokens.
import type { Schemas } from '@/api/client'

export type WorkflowText = Schemas['WorkflowText']
export type WorkflowInfo = Schemas['WorkflowInfo']
export type WorkflowInstance = Schemas['WorkflowInstance']
export type WorkflowUserTask = Schemas['WorkflowUserTask']
export type InstanceState = WorkflowInstance['state']

/** A text in the language of the UI; falls back to the other language, then to fallback. */
export function localized(text: WorkflowText | undefined, locale: string, fallback = ''): string {
  if (!text) return fallback
  const lang = locale.startsWith('de') ? 'de' : 'en'
  return text[lang] || text[lang === 'de' ? 'en' : 'de'] || fallback
}

/** The kind of input of a form field. */
export type FieldKind = 'text' | 'password' | 'integer' | 'number' | 'boolean' | 'select' | 'json'

/** A field of the start form, from a property of the input schema. */
export interface FormField {
  name: string
  label: string
  hint: string
  kind: FieldKind
  required: boolean
  /** The values of an enum (select). */
  options: string[]
  /** The default value of the schema, as text ("true"/"false" for booleans). */
  initial: string
}

type JsonSchema = Record<string, unknown>

function kindOf(p: JsonSchema): FieldKind {
  if (Array.isArray(p.enum) && p.enum.every((v) => typeof v === 'string')) return 'select'
  switch (p.type) {
    case 'string':
      return p.writeOnly === true || p.format === 'password' ? 'password' : 'text'
    case 'integer':
      return 'integer'
    case 'number':
      return 'number'
    case 'boolean':
      return 'boolean'
    default:
      return 'json'
  }
}

function initialOf(p: JsonSchema, kind: FieldKind): string {
  if (p.default === undefined) return kind === 'boolean' ? 'false' : ''
  return kind === 'json' ? JSON.stringify(p.default) : String(p.default)
}

/** The fields of the start form, in the order of the schema's properties. */
export function formFields(schema: JsonSchema | undefined): FormField[] {
  const props = (schema?.properties ?? {}) as Record<string, JsonSchema>
  const required = new Set(Array.isArray(schema?.required) ? (schema.required as string[]) : [])
  return Object.entries(props).map(([name, p]) => {
    const kind = kindOf(p)
    return {
      name,
      label: typeof p.title === 'string' && p.title ? p.title : name,
      hint: typeof p.description === 'string' ? p.description : '',
      kind,
      required: required.has(name),
      options: kind === 'select' ? (p.enum as string[]) : [],
      initial: initialOf(p, kind),
    }
  })
}

/** A field whose value can't be converted. */
export class FieldError extends Error {
  constructor(
    readonly field: string,
    readonly reason: 'required' | 'integer' | 'number' | 'json',
  ) {
    super(`${field}: ${reason}`)
  }
}

/**
 * Converts the values of the form (text) into the start variables. Empty optional fields are
 * left out; throws a FieldError for the first value that can't be converted. The server
 * checks the result against the schema.
 */
export function startInput(
  fields: FormField[],
  values: Record<string, string>,
): Record<string, unknown> {
  const out: Record<string, unknown> = {}
  for (const f of fields) {
    const raw = values[f.name] ?? ''
    if (f.kind === 'boolean') {
      out[f.name] = raw === 'true'
      continue
    }
    if (raw.trim() === '') {
      if (f.required) throw new FieldError(f.name, 'required')
      continue
    }
    switch (f.kind) {
      case 'integer': {
        const n = Number(raw.trim())
        if (!Number.isInteger(n)) throw new FieldError(f.name, 'integer')
        out[f.name] = n
        break
      }
      case 'number': {
        const n = Number(raw.trim())
        if (!Number.isFinite(n)) throw new FieldError(f.name, 'number')
        out[f.name] = n
        break
      }
      case 'json':
        try {
          out[f.name] = JSON.parse(raw)
        } catch {
          throw new FieldError(f.name, 'json')
        }
        break
      default:
        out[f.name] = raw
    }
  }
  return out
}

/** The badge of an instance state. */
export function stateStatus(state: string): 'ok' | 'warning' | 'error' | 'unknown' {
  switch (state) {
    case 'completed':
      return 'ok'
    case 'running':
      return 'unknown'
    case 'incident':
      return 'error'
    default:
      return 'warning'
  }
}

/** Reports whether an instance has ended. */
export function ended(inst: Pick<WorkflowInstance, 'state'>): boolean {
  return inst.state === 'completed' || inst.state === 'canceled'
}
