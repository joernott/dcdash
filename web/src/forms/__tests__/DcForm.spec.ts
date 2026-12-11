// SPDX-License-Identifier: GPL-3.0-or-later
import { flushPromises } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'

import { mountWith } from '@/__tests__/helpers'

import DcForm from '../DcForm.vue'
import type { FormDefinition } from '../schema'

const form: FormDefinition = {
  elements: {
    name: {
      type: 'text',
      label: { en: 'Host name', de: 'Hostname' },
      rules: ['required', 'hostname'],
    },
    mac: { type: 'text', label: 'MAC', rules: ['mac'] },
    kind: {
      type: 'radiogroup',
      label: 'Kind',
      items: { vm: 'VM', ct: { en: 'Container', de: 'Container' } },
      default: 'vm',
    },
    memory: { type: 'text', label: 'Memory', conditions: [['kind', 'vm']] },
  },
}

async function ready(w: { find: (s: string) => { exists: () => boolean } }) {
  await vi.waitFor(
    async () => {
      await flushPromises()
      if (!w.find('form').exists()) throw new Error('not rendered')
    },
    { timeout: 10000 },
  )
}

async function fill(w: ReturnType<typeof mountWith>, name: string, value: string) {
  await w.find(`input[name="${name}"]`).setValue(value)
  await flushPromises()
}

async function submit(w: ReturnType<typeof mountWith>) {
  const b = w.findAll('button').find((b) => b.text() === 'Save')!
  await b.trigger('click')
  await vi.waitFor(async () => {
    await flushPromises()
  })
  await flushPromises()
}

describe('DcForm', () => {
  it('renders the form in the language of the user', async () => {
    const w = mountWith(DcForm, {
      props: { form, submitLabel: 'Save' },
      locale: 'de',
      attachTo: document.body,
    })
    await ready(w)
    expect(w.text()).toContain('Hostname')
    expect(w.text()).toContain('Container')
    w.unmount()
  })

  it('validates with dcdash rules and submits the visible fields', async () => {
    const w = mountWith(DcForm, { props: { form, submitLabel: 'Save' }, attachTo: document.body })
    await ready(w)
    await fill(w, 'name', 'bad_name')
    await fill(w, 'mac', '00:11')
    await submit(w)
    expect(w.emitted('submit')).toBeUndefined()
    expect(w.text()).toContain('The Host name must be a host name.')
    expect(w.text()).toContain('The MAC must be a MAC address.')

    await fill(w, 'name', 'web01')
    await fill(w, 'mac', '')
    await fill(w, 'memory', '2048')
    await submit(w)
    expect(w.emitted('submit')?.[0]?.[0]).toEqual({
      name: 'web01',
      mac: '',
      kind: 'vm',
      memory: '2048',
    })

    // A hidden field is not submitted.
    await w.find('input[value="ct"]').setValue(true)
    await flushPromises()
    expect(w.find('input[name="memory"]').isVisible()).toBe(false)
    await submit(w)
    expect(w.emitted('submit')?.[1]?.[0]).toEqual({ name: 'web01', mac: '', kind: 'ct' })
    w.unmount()
  })

  it('shows the errors of the server', async () => {
    const w = mountWith(DcForm, { props: { form, submitLabel: 'Save' }, attachTo: document.body })
    await ready(w)
    await w.setProps({ errors: { name: 'Name already taken', '': 'Try again later' } })
    await flushPromises()
    expect(w.text()).toContain('Name already taken')
    expect(w.find('[role="alert"]').text()).toBe('Try again later')
    w.unmount()
  })
})
