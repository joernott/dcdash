// SPDX-License-Identifier: GPL-3.0-or-later
import { describe, it, expect } from 'vitest'

import { FieldError, ended, formFields, localized, startInput, stateStatus } from '../workflows'

const schema = {
  type: 'object',
  required: ['name', 'size'],
  properties: {
    name: { type: 'string', title: 'Name', description: 'The host name' },
    size: { type: 'integer', default: 2 },
    ratio: { type: 'number' },
    password: { type: 'string', writeOnly: true },
    pin: { type: 'string', format: 'password' },
    tier: { type: 'string', enum: ['gold', 'silver'] },
    backup: { type: 'boolean', title: 'Backup' },
    tags: { type: 'array', items: { type: 'string' } },
  },
}

describe('workflows', () => {
  it('localizes texts with fallbacks', () => {
    expect(localized({ en: 'Create', de: 'Anlegen' }, 'de')).toBe('Anlegen')
    expect(localized({ en: 'Create' }, 'de')).toBe('Create')
    expect(localized({ de: 'Anlegen' }, 'en-US')).toBe('Anlegen')
    expect(localized(undefined, 'en', 'name')).toBe('name')
  })

  it('generates the form fields from the input schema', () => {
    const fields = formFields(schema)
    expect(fields.map((f) => [f.name, f.kind, f.required])).toEqual([
      ['name', 'text', true],
      ['size', 'integer', true],
      ['ratio', 'number', false],
      ['password', 'password', false],
      ['pin', 'password', false],
      ['tier', 'select', false],
      ['backup', 'boolean', false],
      ['tags', 'json', false],
    ])
    expect(fields[0]).toMatchObject({ label: 'Name', hint: 'The host name', initial: '' })
    expect(fields[1]!.initial).toBe('2')
    expect(fields[5]!.options).toEqual(['gold', 'silver'])
    expect(fields[6]).toMatchObject({ label: 'Backup', initial: 'false' })
    expect(formFields(undefined)).toEqual([])
  })

  it('converts the form values to start variables', () => {
    const fields = formFields(schema)
    expect(
      startInput(fields, {
        name: 'web1',
        size: ' 4 ',
        ratio: '0.5',
        password: 'geheim',
        pin: '',
        tier: 'gold',
        backup: 'true',
        tags: '["a","b"]',
      }),
    ).toEqual({
      name: 'web1',
      size: 4,
      ratio: 0.5,
      password: 'geheim',
      tier: 'gold',
      backup: true,
      tags: ['a', 'b'],
    })
    const fail = (values: Record<string, string>) => {
      try {
        startInput(fields, { name: 'x', size: '1', ...values })
      } catch (e) {
        return e instanceof FieldError ? `${e.field}:${e.reason}` : String(e)
      }
      return 'ok'
    }
    expect(fail({ name: ' ' })).toBe('name:required')
    expect(fail({ size: '1.5' })).toBe('size:integer')
    expect(fail({ ratio: 'x' })).toBe('ratio:number')
    expect(fail({ tags: '[' })).toBe('tags:json')
    expect(fail({})).toBe('ok')
  })

  it('maps states', () => {
    expect(stateStatus('completed')).toBe('ok')
    expect(stateStatus('incident')).toBe('error')
    expect(stateStatus('canceled')).toBe('warning')
    expect(stateStatus('running')).toBe('unknown')
    expect(ended({ state: 'canceled' })).toBe(true)
    expect(ended({ state: 'incident' })).toBe(false)
  })
})
