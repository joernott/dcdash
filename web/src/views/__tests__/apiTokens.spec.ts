// SPDX-License-Identifier: GPL-3.0-or-later
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { flushPromises } from '@vue/test-utils'

const fake = vi.hoisted(() => ({ api: undefined as unknown }))
vi.mock('@/api/client', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/client')>()),
  api: new Proxy({}, { get: (_, prop) => (fake.api as Record<string | symbol, unknown>)[prop] }),
}))

import ApiTokensView from '../admin/ApiTokensView.vue'
import { adminNavigation, visibleNavigation } from '@/navigation'
import { useToastStore } from '@/stores/toast'
import { FakeApi, apiError } from '@/__tests__/fakeApi'
import { buttonName, mountWith } from '@/__tests__/helpers'

let api: FakeApi
beforeEach(() => {
  api = new FakeApi()
  fake.api = api.client
})

const ci = {
  id: '0123456789abcdef',
  name: 'ci',
  role: 'ops',
  workflows: ['add-dns', 'new-project'],
  api: false,
  created: '2026-12-01T10:00:00Z',
  createdBy: 'admin',
  expires: '2099-03-01T10:00:00Z',
  lastUsed: '2026-12-10T10:00:00Z',
}
const old = {
  ...ci,
  id: 'fedcba9876543210',
  name: 'old',
  workflows: ['add-dns'],
  revoked: '2026-12-05T10:00:00Z',
  lastUsed: undefined,
}
const workflows = [
  { name: 'add-dns', title: { en: 'Add a DNS record', de: 'DNS-Eintrag anlegen' }, version: 'v' },
  { name: 'new-project', title: { en: 'New project' }, version: 'v' },
]

async function mountView(tokens: unknown[] = [ci, old], roles = ['ops', 'dns']) {
  api.on('GET /api/v1/admin/api-tokens', () => [200, { tokens: structuredClone(tokens), roles }])
  api.on('GET /api/v1/workflows', () => [200, structuredClone(workflows)])
  const w = mountWith(ApiTokensView, { attachTo: document.body })
  await flushPromises()
  return w
}

describe('ApiTokensView', () => {
  it('lists the tokens', async () => {
    const w = await mountView()
    const rows = w.findAll('tbody tr')
    expect(rows).toHaveLength(2)
    expect(rows[0]!.text()).toContain('ci')
    expect(rows[0]!.text()).toContain('created by admin')
    expect(rows[0]!.text()).toContain('add-dns, new-project')
    expect(rows[0]!.text()).toContain('valid')
    expect(rows[1]!.text()).toContain('revoked')
    expect(rows[1]!.text()).toContain('never')
    // A revoked token can't be revoked again.
    expect(w.findAll('button[aria-label^="Revoke"]').map(buttonName)).toEqual(['Revoke ci'])
    expect(w.findAll('[data-workflow]').map((l) => l.text())).toEqual([
      'Add a DNS recordadd-dns',
      'New projectnew-project',
    ])
    w.unmount()
  })

  it('creates a token and shows its secret once', async () => {
    const bodies: unknown[] = []
    api.on('POST /api/v1/admin/api-tokens', (body) => {
      bodies.push(body)
      return [201, { token: { ...ci, name: 'deploy', role: 'dns' }, secret: 'dcd_0123_secret' }]
    })
    const w = await mountView([], ['ops', 'dns'])
    const submit = () => w.findAll('form button[type="submit"]')[0]!
    expect(submit().attributes('disabled')).toBeDefined()
    await w.findAll('input:not([type="checkbox"])')[0]!.setValue('deploy')
    await w.get('select').setValue('dns')
    await w.findAll('input:not([type="checkbox"])')[1]!.setValue('30')
    // The first checkbox is the REST API, then the workflows.
    await w.findAll('input[type="checkbox"]')[2]!.setValue(true)
    expect(submit().attributes('disabled')).toBeUndefined()
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(bodies).toEqual([
      { name: 'deploy', role: 'dns', workflows: ['new-project'], api: false, days: 30 },
    ])
    const dialog = w.findAll('dialog')[0]!
    expect(dialog.text()).toContain('The token deploy')
    expect(dialog.get('[data-secret]').text()).toBe('dcd_0123_secret')
    await dialog
      .findAll('button')
      .find((b) => buttonName(b) === 'Done')!
      .trigger('click')
    expect(w.find('[data-secret]').text()).toBe('')
    w.unmount()
  })

  it('creates a token for the REST API without workflows', async () => {
    const bodies: unknown[] = []
    api.on('POST /api/v1/admin/api-tokens', (body) => {
      bodies.push(body)
      return [
        201,
        { token: { ...ci, name: 'foreman', workflows: [], api: true }, secret: 'dcd_1_s' },
      ]
    })
    const w = await mountView([{ ...ci, api: true }])
    expect(w.findAll('tbody tr')[0]!.text()).toContain('allowed')
    const submit = () => w.findAll('form button[type="submit"]')[0]!
    await w.findAll('input:not([type="checkbox"])')[0]!.setValue('foreman')
    expect(submit().attributes('disabled')).toBeDefined()
    await w.get('[data-api] input').setValue(true)
    expect(submit().attributes('disabled')).toBeUndefined()
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(bodies).toEqual([{ name: 'foreman', role: 'ops', workflows: [], api: true, days: 90 }])
    // The form is reset.
    expect((w.get('[data-api] input').element as HTMLInputElement).checked).toBe(false)
    w.unmount()
  })

  it('reports a failed creation', async () => {
    api.on('POST /api/v1/admin/api-tokens', () => [409, apiError('conflict')])
    const w = await mountView()
    await w.findAll('input:not([type="checkbox"])')[0]!.setValue('ci')
    await w.findAll('input[type="checkbox"]')[1]!.setValue(true)
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(useToastStore().toasts).toHaveLength(1)
    expect(w.find('[data-secret]').text()).toBe('')
    w.unmount()
  })

  it('revokes a token after confirmation', async () => {
    const revoked: unknown[] = []
    api.on('DELETE /api/v1/admin/api-tokens/{id}', (_body, params) => {
      revoked.push(params?.path?.id)
      return [200, { ...ci, revoked: '2026-12-12T10:00:00Z' }]
    })
    const w = await mountView()
    await w.get('button[aria-label="Revoke ci"]').trigger('click')
    const dialog = w.findAll('dialog')[1]!
    expect(dialog.text()).toContain('Revoke the API token ci?')
    await dialog
      .findAll('button')
      .find((b) => buttonName(b) === 'Revoke')!
      .trigger('click')
    await flushPromises()
    expect(revoked).toEqual([ci.id])
    expect(useToastStore().toasts.map((x) => x.message)).toContain('The token ci was revoked.')
    w.unmount()
  })

  it('explains that no role can be bound and reports errors', async () => {
    let w = await mountView([], [])
    expect(w.text()).toContain('configure a role other than root')
    expect(w.find('form').exists()).toBe(false)
    w.unmount()
    api.on('GET /api/v1/admin/api-tokens', () => [403, apiError('forbidden')])
    w = mountWith(ApiTokensView, { attachTo: document.body })
    await flushPromises()
    expect(w.find('[role="alert"]').exists()).toBe(true)
    w.unmount()
  })

  it('is in the navigation of root only', () => {
    const all = () => true
    const names = (root: boolean) =>
      visibleNavigation(adminNavigation, all, all, root).map((i) => i.name)
    expect(names(true)).toContain('api-tokens')
    expect(names(false)).not.toContain('api-tokens')
  })
})
