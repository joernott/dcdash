// SPDX-License-Identifier: GPL-3.0-or-later
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { flushPromises } from '@vue/test-utils'

const fake = vi.hoisted(() => ({ api: undefined as unknown }))
vi.mock('@/api/client', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/client')>()),
  api: new Proxy({}, { get: (_, prop) => (fake.api as Record<string | symbol, unknown>)[prop] }),
}))

import BackupKeysView from '../admin/BackupKeysView.vue'
import { useSessionStore } from '@/stores/session'
import { useToastStore } from '@/stores/toast'
import { FakeApi, apiError, sessionInfo } from '@/__tests__/fakeApi'
import { buttonName, mountWith } from '@/__tests__/helpers'

let api: FakeApi
beforeEach(() => {
  api = new FakeApi()
  fake.api = api.client
})

const FA = '3AA5C34371543F2D9C528A341F1B1E30E7F02D07'
const FB = '9E8D1C0B5A4F3E2D1C0B5A4F3E2D1C0B5A4F3E2D'
const FM = '0000000000000000000000000000000000000000'

const alice = {
  fingerprint: FA,
  keyId: FA.slice(24),
  userIds: ['Alice <alice@example.org>'],
  algorithm: 'EdDSA',
  created: '2026-01-02T03:04:05Z',
  revoked: false,
  expired: false,
  canEncrypt: true,
  usedBy: ['firewalls'],
}
const bob = {
  ...alice,
  fingerprint: FB,
  keyId: FB.slice(24),
  userIds: ['Bob <bob@example.org>'],
  algorithm: 'RSA',
  bits: 4096,
  expires: '2026-06-01T00:00:00Z',
  expired: true,
  canEncrypt: false,
  usedBy: [],
}

function list(over: Record<string, unknown> = {}) {
  return {
    keys: [alice, bob],
    recipients: [
      { repository: 'firewalls', fingerprint: FA },
      { repository: 'switches', fingerprint: FM, problem: 'missing' },
    ],
    keyserver: 'https://keys.openpgp.org',
    ...over,
  }
}

async function mountAs(permissions: string[], body = list()) {
  api.on('GET /api/v1/backups/keys', () => [200, structuredClone(body)])
  const w = mountWith(BackupKeysView, { attachTo: document.body })
  useSessionStore().info = sessionInfo({ permissions })
  await flushPromises()
  return w
}

describe('BackupKeysView', () => {
  it('lists the keys and the recipients that fail, read-only', async () => {
    const w = await mountAs(['system:core:backupkeys:read'])
    const rows = w.findAll('tbody tr')
    expect(rows).toHaveLength(2)
    expect(rows[0]!.text()).toContain('Alice <alice@example.org>')
    expect(rows[0]!.text()).toContain('3AA5 C343 7154 3F2D 9C52  8A34 1F1B 1E30 E7F0 2D07')
    expect(rows[0]!.text()).toContain('valid')
    expect(rows[0]!.text()).toContain('firewall backups')
    expect(rows[0]!.text()).toContain('never')
    expect(rows[1]!.text()).toContain('RSA 4096')
    expect(rows[1]!.text()).toContain('expired')
    const problems = w.findAll('[data-problem]')
    expect(problems.map((p) => p.text())).toEqual([
      'The switch backups are encrypted to 0000 0000 0000 0000 0000  0000 0000 0000 0000 0000, but that key is not in the keyring. Those backups fail until it is added.',
    ])
    expect(w.text()).not.toContain('Add keys')
    expect(w.find('button[aria-label^="Delete the key"]').exists()).toBe(false)
    w.unmount()
  })

  it('uploads a key file', async () => {
    const bodies: unknown[] = []
    api.on('POST /api/v1/backups/keys', (body) => {
      bodies.push(body)
      return [200, { added: [{ ...bob, replaced: true }] }]
    })
    const w = await mountAs(['system:core:backupkeys:write'])
    const input = w.get('input[type="file"]')
    Object.defineProperty(input.element, 'files', {
      value: [new File(['-----BEGIN PGP PUBLIC KEY BLOCK-----'], 'bob.asc')],
    })
    await w.findAll('form')[0]!.trigger('submit')
    await flushPromises()
    expect(bodies).toEqual([{ data: btoa('-----BEGIN PGP PUBLIC KEY BLOCK-----') }])
    expect(useToastStore().toasts.map((x) => x.message)).toContain(
      'The key of Bob <bob@example.org> was updated.',
    )
    w.unmount()
  })

  it('searches the keyserver and adds a key', async () => {
    const searches: unknown[] = []
    const adds: unknown[] = []
    api.on('POST /api/v1/backups/keys/search', (body) => {
      searches.push(body)
      return [200, { keys: [{ ...alice, usedBy: undefined }] }]
    })
    api.on('POST /api/v1/backups/keys/keyserver', (body) => {
      adds.push(body)
      return [200, { added: [{ ...alice, replaced: false }] }]
    })
    const w = await mountAs(['system:core:backupkeys:write'], list({ keys: [bob] }))
    expect(w.text()).toContain('on https://keys.openpgp.org')
    await w.get('input:not([type="file"])').setValue(' alice@example.org ')
    await w.findAll('form')[1]!.trigger('submit')
    await flushPromises()
    expect(searches).toEqual([{ query: 'alice@example.org' }])
    const tables = w.findAll('table')
    const found = tables[tables.length - 1]!
    expect(found.text()).toContain('Alice <alice@example.org>')
    await w
      .findAll('button')
      .find((b) => buttonName(b) === 'Add')!
      .trigger('click')
    await flushPromises()
    expect(adds).toEqual([{ fingerprint: FA }])
    w.unmount()
  })

  it('deletes a key after confirmation, but not one in use', async () => {
    const deleted: unknown[] = []
    api.on('DELETE /api/v1/backups/keys/{fingerprint}', (_body, params) => {
      deleted.push(params?.path?.fingerprint)
      return [204, undefined]
    })
    const w = await mountAs(['system:core:backupkeys:write'])
    const buttons = w.findAll('button[aria-label^="Delete the key"]')
    expect(buttons.map((b) => b.attributes('disabled') !== undefined)).toEqual([true, false])
    await buttons[1]!.trigger('click')
    expect(w.get('dialog').text()).toContain('Delete the key of Bob <bob@example.org>')
    await w
      .findAll('dialog button')
      .find((b) => buttonName(b) === 'Delete')!
      .trigger('click')
    await flushPromises()
    expect(deleted).toEqual([FB])
    w.unmount()
  })

  it('shows that the keyserver is off and reports errors', async () => {
    let w = await mountAs(['system:core:backupkeys:write'], list({ keyserver: '' }))
    expect(w.text()).toContain('The keyserver search is off')
    w.unmount()
    api.on('GET /api/v1/backups/keys', () => [500, apiError('internal_error')])
    w = mountWith(BackupKeysView, { attachTo: document.body })
    await flushPromises()
    expect(w.find('[role="alert"]').exists()).toBe(true)
    w.unmount()
  })
})
