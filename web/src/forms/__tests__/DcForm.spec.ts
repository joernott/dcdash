// SPDX-License-Identifier: GPL-3.0-or-later
import { flushPromises } from '@vue/test-utils'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, it, vi } from 'vitest'

import { mountWith } from '@/__tests__/helpers'

import DcForm from '../DcForm.vue'
import type { FormDefinition, ItemLoader } from '../schema'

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

  it('loads the options of a select from a data source, without ARIA the combobox may not have', async () => {
    const load = vi.fn<ItemLoader>().mockResolvedValue([{ value: 'z1', label: 'Zone 1' }])
    const w = mountWith(DcForm, {
      props: {
        form: {
          elements: {
            provider: { type: 'hidden', default: 'cf' },
            zone: {
              type: 'select',
              label: 'Zone',
              items: { source: 'dns.zones', params: { provider: 'provider' } },
            },
            roles: { type: 'multiselect', label: 'Roles', items: { a: 'A', b: 'B' } },
          },
        },
        load,
        values: { roles: ['a'] },
        submitLabel: 'Save',
      },
      attachTo: document.body,
    })
    await ready(w)
    await vi.waitFor(() => expect(load).toHaveBeenCalledWith('dns.zones', { provider: 'cf' }))
    await vi.waitFor(() => {
      expect(w.findAll('[role="combobox"]').length).toBe(2)
      expect(w.findAll('[role="combobox"][aria-multiselectable]')).toHaveLength(0)
      // The clear button of the filled multiselect has a name and isn't hidden.
      const clear = w.find('[data-clear]')
      expect(clear.attributes('aria-label')).toBe('Clear the selection')
      expect(clear.attributes('aria-hidden')).toBeUndefined()
    })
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

  // A number input gives Vueform numbers: the rules check them too (task 28.8.8, 1002 was
  // refused as a VM ID).
  it('checks the rules of number inputs', async () => {
    const numberForm: FormDefinition = {
      elements: {
        cluster: { type: 'text', label: 'Cluster' },
        vmid: {
          type: 'text',
          'input-type': 'number',
          label: 'ID',
          rules: ['integer', 'vmid:cluster'],
        },
      },
    }
    const w = mountWith(DcForm, {
      props: { form: numberForm, submitLabel: 'Save' },
      attachTo: document.body,
    })
    await ready(w)
    await fill(w, 'vmid', '1')
    await submit(w)
    expect(w.emitted('submit')).toBeUndefined()
    await fill(w, 'vmid', '1002')
    await submit(w)
    expect(w.emitted('submit')?.[0]?.[0]).toMatchObject({ vmid: 1002 })
    w.unmount()
  })

  // The cases of the shared rules (internal/workflow/form/testdata/rules.json) also run in
  // Go: here they go through Vueform, as a user enters them (task 25.9).
  it('checks the shared rules in Vueform like the server', async () => {
    const cases = JSON.parse(
      readFileSync(join(process.cwd(), '../internal/workflow/form/testdata/rules.json'), 'utf8'),
    ) as { rule: string; value: string; valid: boolean }[]
    const rules = [...new Set(cases.map((c) => c.rule))]
    const ruleForm: FormDefinition = {
      elements: Object.fromEntries(
        rules.map((r) => [r, { type: 'text', label: r, rules: [r === 'vmid' ? 'vmid:mac' : r] }]),
      ),
    }
    const w = mountWith(DcForm, {
      props: { form: ruleForm, submitLabel: 'Save' },
      attachTo: document.body,
    })
    await ready(w)
    const wrong: string[] = []
    for (const c of cases) {
      for (const r of rules) await fill(w, r, r === c.rule ? c.value : '')
      const before = w.emitted('submit')?.length ?? 0
      await submit(w)
      const valid = (w.emitted('submit')?.length ?? 0) > before
      // An empty optional field is not checked, here as in Go (nullable).
      const want = c.valid || c.value.trim() === ''
      if (valid !== want) wrong.push(`${c.rule}(${c.value}): ${valid}`)
    }
    expect(wrong).toEqual([])
    w.unmount()
  }, 60000)
})
