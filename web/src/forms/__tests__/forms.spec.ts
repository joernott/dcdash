// SPDX-License-Identifier: GPL-3.0-or-later
import { readFileSync } from 'node:fs'
import { join } from 'node:path'

import { describe, expect, it, vi } from 'vitest'

import { sharedRules } from '../rules'
import {
  rules,
  sourceDependencies,
  text,
  toVueform,
  vueformRule,
  type FormDefinition,
  type ItemLoader,
} from '../schema'

// The same cases run through the server's rules (internal/workflow/form).
const cases = JSON.parse(
  readFileSync(join(process.cwd(), '../internal/workflow/form/testdata/rules.json'), 'utf8'),
) as { rule: string; value: string; valid: boolean }[]

describe('form rules', () => {
  it.each(cases)('$rule($value) is $valid', ({ rule, value, valid }) => {
    expect(sharedRules[rule]!(value)).toBe(valid)
  })
})

const form: FormDefinition = {
  title: { en: 'Onboard', de: 'Anbinden' },
  elements: {
    purpose: {
      type: 'radiogroup',
      label: { en: 'Purpose', de: 'Zweck' },
      items: { server: { en: 'Server' }, camera: { en: 'Camera', de: 'Kamera' } },
      rules: ['required'],
    },
    switch: { type: 'select', label: 'Switch', items: { source: 'switches' } },
    port: {
      type: 'select',
      label: 'Port',
      items: { source: 'switch.ports', params: { switch: 'switch' } },
      conditions: [['switch', 'not_empty']],
    },
    name: {
      type: 'text',
      rules: ['required', 'regex:^[a-z/]+$', 'hostname'],
      conditions: [
        ['purpose', 'server'],
        ['purpose', '!=', 'camera'],
        ['purpose', '=', 'server'],
      ],
    },
    password: { type: 'text', secret: true, placeholder: { de: 'Geheim' } },
    since: { type: 'date' },
    tier: { type: 'select', items: [{ value: 1, label: { en: 'Gold', de: 'Gold' } }] },
  },
}

describe('form schema', () => {
  it('picks texts in the language', () => {
    expect(text({ en: 'Purpose', de: 'Zweck' }, 'de-AT')).toBe('Zweck')
    expect(text({ en: 'Purpose' }, 'de')).toBe('Purpose')
    expect(text({ de: 'Zweck' }, 'en')).toBe('Zweck')
    expect(text('Port', 'de')).toBe('Port')
    expect(text(undefined, 'de')).toBeUndefined()
  })

  it('wraps regular expressions and makes optional fields nullable', () => {
    expect(vueformRule('regex:^a/b:c$')).toBe('regex:/^a/b:c$/')
    expect(vueformRule('not_regex:x')).toBe('not_regex:/x/')
    expect(vueformRule('min:3')).toBe('min:3')
    expect(rules(['email'])).toEqual(['nullable', 'email'])
    expect(rules(['required', 'email'])).toEqual(['required', 'email'])
    expect(rules(['nullable', 'email'])).toEqual(['nullable', 'email'])
  })

  it('translates the form into a Vueform schema', () => {
    const s = toVueform(form, 'de')
    expect(s.purpose).toEqual({
      type: 'radiogroup',
      label: 'Zweck',
      rules: ['required'],
      items: [
        { value: 'server', label: 'Server' },
        { value: 'camera', label: 'Kamera' },
      ],
    })
    expect(s.name!.rules).toEqual(['required', 'regex:/^[a-z/]+$/', 'hostname'])
    expect(s.name!.conditions).toEqual([
      ['purpose', '==', 'server'],
      ['purpose', '!=', 'camera'],
      ['purpose', '==', 'server'],
    ])
    expect(s.port!.conditions).toEqual([['switch', 'not_empty']])
    expect(s.password).toEqual({ type: 'text', placeholder: 'Geheim', inputType: 'password' })
    expect(s.since).toMatchObject({ valueFormat: 'YYYY-MM-DD', displayFormat: 'DD.MM.YYYY' })
    expect(toVueform(form, 'en').since).toMatchObject({ displayFormat: 'YYYY-MM-DD' })
    expect(s.tier!.items).toEqual([{ value: 1, label: 'Gold' }])
  })

  it('keeps the chosen options of a multiselect in its list and names them', () => {
    const s = toVueform(
      { elements: { roles: { type: 'multiselect', items: { a: 'Alpha', b: 'Beta' } } } },
      'en',
    )
    expect(s.roles).toMatchObject({ hideSelected: false, closeOnSelect: false })
    const label = s.roles!.multipleLabel as (o: { label?: string; value: string }[]) => string
    expect(label([{ value: 'a', label: 'Alpha' }, { value: 'b' }])).toBe('Alpha, b')
  })

  it('loads options from data sources with the values of other fields', async () => {
    const load = vi.fn<ItemLoader>().mockResolvedValue([{ value: 'p1', label: 'Port 1' }])
    const s = toVueform(form, 'en', load)
    const values: Record<string, unknown> = { switch: '' }
    const el$ = { form$: { el$: (n: string) => ({ value: values[n] }) } }
    const items = s.port!.items as (e: typeof el$) => Promise<unknown>
    expect(await items(el$)).toEqual([])
    expect(load).not.toHaveBeenCalled()
    values.switch = 'sw1'
    expect(await items(el$)).toEqual([{ value: 'p1', label: 'Port 1' }])
    expect(load).toHaveBeenCalledWith('switch.ports', { switch: 'sw1' })
    await (s.switch!.items as (e: typeof el$) => Promise<unknown>)(el$)
    expect(load).toHaveBeenCalledWith('switches', {})
    expect(sourceDependencies(form)).toEqual({ port: ['switch'] })
  })

  it('takes the values from valueOf when the multiselect calls with the search text', async () => {
    const load = vi.fn<ItemLoader>().mockResolvedValue([])
    const values: Record<string, unknown> = { switch: 'sw2' }
    const s = toVueform(form, 'en', load, {}, (field) => values[field])
    const items = s.port!.items as (query: string | null, select$: unknown) => Promise<unknown>
    await items(null, {})
    expect(load).toHaveBeenCalledWith('switch.ports', { switch: 'sw2' })
  })
})
