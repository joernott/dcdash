// SPDX-License-Identifier: GPL-3.0-or-later
// Forms of workflows (ADR 0012): dcdash's subset of the Vueform schema and its translation
// into the schema Vueform renders.

/** A text in one language, or in English and German. */
export type Text = string | { en?: string; de?: string }

export interface FormItem {
  value: string | number | boolean
  label: Text
}

/** Options loaded from a data source; params name other fields of the form. */
export interface ItemSource {
  source: string
  params?: Record<string, string>
}

export type Condition = [string, unknown] | [string, string, unknown?]

export interface FormElement {
  type: string
  label?: Text
  info?: Text
  description?: Text
  placeholder?: Text
  /** The text next to a checkbox or toggle. */
  text?: Text
  default?: unknown
  rules?: string[]
  items?: Record<string, Text> | FormItem[] | ItemSource
  'input-type'?: string
  conditions?: Condition[]
  columns?: unknown
  disabled?: boolean
  secret?: boolean
  content?: Text
  tag?: string
}

export interface FormDefinition {
  title?: Text
  description?: Text
  elements: Record<string, FormElement>
}

/** Loads the options of a data source for the current values of its parameters. */
export type ItemLoader = (
  source: string,
  params: Record<string, unknown>,
) => Promise<{ value: unknown; label: string }[]>

/** An element of Vueform's schema. */
export type VueformElement = { type: string } & Record<string, unknown>

/** The text in the given language, else English, else any. */
export function text(t: Text | undefined, locale: string): string | undefined {
  if (t === undefined || typeof t === 'string') return t
  const lang = locale.split('-')[0] as 'en' | 'de'
  return t[lang] ?? t.en ?? Object.values(t).find((v) => v !== undefined)
}

function isSource(items: FormElement['items']): items is ItemSource {
  return !!items && !Array.isArray(items) && typeof (items as ItemSource).source === 'string'
}

/** A rule in Vueform's form: regular expressions get the slashes Vueform strips again. */
export function vueformRule(rule: string): string {
  const m = /^(regex|not_regex):(.*)$/s.exec(rule)
  return m ? `${m[1]}:/${m[2]}/` : rule
}

/**
 * The rules in Vueform's form. A field without `required` may stay empty: it gets
 * `nullable`, so that its other rules only check a value that was entered (the server does
 * the same).
 */
export function rules(rs: string[]): string[] {
  const out = rs.map(vueformRule)
  if (!rs.includes('required') && !rs.includes('nullable')) out.unshift('nullable')
  return out
}

function conditions(cs: Condition[]): unknown[] {
  return cs.map((c) => {
    if (c.length === 3 || (c.length === 2 && (c[1] === 'empty' || c[1] === 'not_empty'))) {
      const [field, op, value] = c as [string, string, unknown?]
      const vop = op === '=' ? '==' : op
      return value === undefined ? [field, vop] : [field, vop, value]
    }
    return [c[0], '==', c[1]]
  })
}

/** Returns the current value of a field of the form. */
export type ValueOf = (field: string) => unknown

/**
 * The Vueform schema of a form in the given language. Options from data sources are
 * loaded with load and loaded again when a field they depend on changes; valueOf gives the
 * values of the fields they depend on. values replace the defaults of the form (the
 * evaluated defaults of a user task).
 */
export function toVueform(
  form: FormDefinition,
  locale: string,
  load?: ItemLoader,
  values: Record<string, unknown> = {},
  valueOf?: ValueOf,
): Record<string, VueformElement> {
  const schema: Record<string, VueformElement> = {}
  for (const [name, el] of Object.entries(form.elements)) {
    const out: VueformElement = { type: el.type }
    for (const key of ['label', 'info', 'description', 'placeholder', 'text', 'content'] as const) {
      const v = text(el[key], locale)
      if (v !== undefined) out[key] = v
    }
    const value = name in values ? values[name] : el.default
    if (value !== undefined) out.default = value
    if (el.rules?.length) out.rules = rules(el.rules)
    if (el['input-type']) out.inputType = el['input-type']
    // Numbers are sent as numbers, as the server stores them.
    if (el['input-type'] === 'number') out.forceNumbers = true
    if (el.conditions?.length) out.conditions = conditions(el.conditions)
    if (el.columns !== undefined) out.columns = el.columns
    if (el.disabled) out.disabled = true
    if (el.tag) out.tag = el.tag
    if (el.type === 'date') {
      out.valueFormat = 'YYYY-MM-DD'
      out.loadFormat = 'YYYY-MM-DD'
      out.displayFormat = locale.startsWith('de') ? 'DD.MM.YYYY' : 'YYYY-MM-DD'
    }
    if (el.type === 'text' && el.secret && !el['input-type']) out.inputType = 'password'
    if (el.type === 'select' || el.type === 'multiselect' || el.type === 'tags') {
      out.search = true
      out.native = false
    }
    // A multiselect keeps the chosen options in its list (ticked) and names them, instead
    // of hiding them and showing "1 option selected" (task 28.8.8).
    if (el.type === 'multiselect') {
      out.hideSelected = false
      out.closeOnSelect = false
      out.multipleLabel = (opts: { label?: unknown; value?: unknown }[]) =>
        opts.map((o) => String(o.label ?? o.value)).join(', ')
    }
    if (isSource(el.items)) {
      const { source, params = {} } = el.items
      // A native select calls this with its element, the non-native one (multiselect) with
      // the search text and itself: the values come from valueOf if there is one.
      out.items = async (arg?: unknown) => {
        if (!load) return []
        const el$ = arg as { form$?: { el$: (n: string) => { value: unknown } | undefined } }
        const get: ValueOf = valueOf ?? ((field) => el$?.form$?.el$(field)?.value)
        const values: Record<string, unknown> = {}
        for (const [param, field] of Object.entries(params)) {
          const v = get(field)
          if (v === undefined || v === null || v === '') return []
          values[param] = v
        }
        return load(source, values)
      }
      out.resolveOnLoad = true
    } else if (Array.isArray(el.items)) {
      out.items = el.items.map((i) => ({
        value: i.value,
        label: text(i.label, locale) ?? String(i.value),
      }))
    } else if (el.items) {
      out.items = Object.entries(el.items).map(([value, label]) => ({
        value,
        label: text(label, locale) ?? value,
      }))
    }
    schema[name] = out
  }
  return schema
}

/** The fields whose options depend on other fields: field name -> the fields it depends on. */
export function sourceDependencies(form: FormDefinition): Record<string, string[]> {
  const deps: Record<string, string[]> = {}
  for (const [name, el] of Object.entries(form.elements)) {
    if (isSource(el.items) && el.items.params) deps[name] = Object.values(el.items.params)
  }
  return deps
}
