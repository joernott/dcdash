// SPDX-License-Identifier: GPL-3.0-or-later
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { flushPromises, type VueWrapper } from '@vue/test-utils'

const fake = vi.hoisted(() => ({ api: undefined as unknown }))
vi.mock('@/api/client', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/client')>()),
  api: new Proxy({}, { get: (_, prop) => (fake.api as Record<string | symbol, unknown>)[prop] }),
}))

import BackupsPanel from '@/components/proxmox/BackupsPanel.vue'
import GuestActions from '@/components/proxmox/GuestActions.vue'
import SnapshotsPanel from '@/components/proxmox/SnapshotsPanel.vue'
import { FakeApi, sessionInfo } from '@/__tests__/fakeApi'
import { mountWith, buttonName } from '@/__tests__/helpers'
import {
  backupArchiveUrl,
  backupFileUrl,
  validNotes,
  validSnapshotName,
  type Backup,
} from '@/proxmox/backups'
import { useProxmoxTasksStore } from '@/stores/proxmoxTasks'
import { useSessionStore } from '@/stores/session'

const g = '/api/v1/proxmox/clusters/{cluster}/guests/{type}/{vmid}'
const guest = {
  type: 'qemu' as const,
  vmid: 101,
  name: 'web',
  status: 'stopped' as const,
  node: 'pve1',
  template: false,
  lock: '',
}
const pbs: Backup = {
  volume: 'pbs:backup/vm/101/2026-12-07T09:32:31Z',
  storage: 'pbs',
  time: '2026-12-07T09:32:31Z',
  size: 2147483648,
  format: 'pbs-vm',
  notes: 'web on pve1',
  protected: false,
  verification: 'ok',
  browsable: true,
}
const local: Backup = {
  volume: 'local:backup/vzdump-qemu-101-2026_12_01-02_00_00.vma.zst',
  storage: 'local',
  time: '2026-12-01T02:00:00Z',
  size: 1073741824,
  format: 'vma.zst',
  notes: '',
  protected: true,
  browsable: false,
}

let api: FakeApi
beforeEach(() => {
  api = new FakeApi()
  fake.api = api.client
  api.on('GET /api/v1/proxmox/clusters', () => [
    200,
    { clusters: [{ name: 'lab', provisioning: true, terminals: false }] },
  ])
  api.on('GET /api/v1/proxmox/clusters/{cluster}/tasks/{upid}', () => [
    200,
    { upid: 'UPID:x', node: 'pve1', running: false, ok: true, exitStatus: 'OK', log: [] },
  ])
})
afterEach(() => vi.restoreAllMocks())

function setPermissions(permissions: string[]) {
  useSessionStore().info = sessionInfo({ permissions, roles: ['x'] })
}

function dialog(w: VueWrapper, title: string) {
  return w.findAll('dialog').find((d) => d.find('h2').text() === title)!
}

function button(w: VueWrapper, text: string) {
  return w
    .findAll('button')
    .filter((b) => !b.element.closest('dialog'))
    .find((b) => buttonName(b) === text)
}

async function typeInto(d: VueWrapper | ReturnType<VueWrapper['get']>, label: string, v: string) {
  const l = d.findAll('label').find((x) => x.text().startsWith(label))!
  const input = l.element.htmlFor ? d.get(`#${CSS.escape(l.element.htmlFor)}`) : l.get('input')
  await input.setValue(v)
}

describe('helpers', () => {
  it('validates snapshot names and notes', () => {
    expect(validSnapshotName('before_update-1')).toBe(true)
    for (const bad of ['1st', 'current', 'a b', '', 'x'.repeat(41)]) {
      expect(validSnapshotName(bad)).toBe(false)
    }
    expect(validNotes('{{guestname}} on {{node}}\n{{vmid}} {{cluster}}')).toBe(true)
    expect(validNotes('{{secret}}')).toBe(false)
    expect(validNotes('a }} b')).toBe(false)
    expect(validNotes('tab\there')).toBe(false)
    expect(validNotes('x'.repeat(1025))).toBe(false)
  })

  it('builds download links', () => {
    const ref = { cluster: 'lab one', type: 'qemu' as const, vmid: 101 }
    expect(backupFileUrl(ref, pbs.volume, 'L2V0Yy9ob3N0cw==')).toBe(
      '/api/v1/proxmox/clusters/lab%20one/guests/qemu/101/backups/download?volume=pbs%3Abackup%2Fvm%2F101%2F2026-12-07T09%3A32%3A31Z&path=L2V0Yy9ob3N0cw%3D%3D',
    )
    const u = new URL(backupArchiveUrl(ref, pbs.volume, ['a', 'b'], 'tar.xz'), 'https://x')
    expect(u.searchParams.getAll('path')).toEqual(['a', 'b'])
    expect(u.searchParams.get('format')).toBe('tar.xz')
  })
})

describe('GuestActions', () => {
  it('offers backup with operate and snapshot with write', async () => {
    const mount = (perms: string[], g2 = guest) => {
      const w = mountWith(GuestActions, { props: { cluster: 'lab', guest: g2 } })
      setPermissions(perms)
      return w
    }
    let w = mount(['proxmox:lab:qemu/101:read'])
    await flushPromises()
    expect(w.findAll('button')).toHaveLength(0)
    w = mount(['proxmox:lab:qemu/101:operate'])
    await flushPromises()
    expect(w.findAll('button').map(buttonName)).toEqual(['Start', 'Back up'])
    w = mount(['proxmox:lab:qemu/101:write'])
    await flushPromises()
    expect(w.findAll('button').map(buttonName)).toEqual(['Start', 'Back up', 'Create snapshot'])
    await w.findAll('button')[2]!.trigger('click')
    expect(w.emitted('snapshot')).toHaveLength(1)
    // Locked guests and templates: no snapshot.
    w = mount(['proxmox:lab:qemu/101:write'], { ...guest, template: true })
    await flushPromises()
    expect(w.findAll('button').map(buttonName)).not.toContain('Create snapshot')
    w = mount(['proxmox:lab:qemu/101:write'], { ...guest, lock: 'backup' })
    await flushPromises()
    expect(w.findAll('button').map(buttonName)).toEqual(['Start'])
  })
})

describe('SnapshotsPanel', () => {
  beforeEach(() => {
    api.on(`GET ${g}/snapshots`, () => [
      200,
      {
        snapshots: [
          {
            name: 'first',
            description: 'base',
            time: '2026-12-01T10:00:00Z',
            ram: false,
            current: false,
          },
          {
            name: 'second',
            description: '',
            parent: 'first',
            time: '2026-12-02T10:00:00Z',
            ram: true,
            current: true,
          },
        ],
      },
    ])
  })

  function mount(canWrite: boolean, locale: 'en' | 'de' = 'en') {
    return mountWith(SnapshotsPanel, {
      locale,
      attachTo: document.body,
      props: { cluster: 'lab', guest, canWrite },
    })
  }

  it('lists the snapshots newest first and rolls back after confirmation', async () => {
    let posted: { path?: string; body?: unknown } = {}
    api.on(`POST ${g}/snapshots/{snapshot}/rollback`, (body, params) => {
      posted = { path: String(params?.path?.snapshot), body }
      return [202, { upid: 'UPID:pve1:1:2:3:qmrollback:101:x:', node: 'pve1' }]
    })
    const w = mount(true)
    await flushPromises()
    const rows = w.findAll('tbody tr')
    expect(rows.map((r) => r.find('td').text())).toEqual([
      'secondcurrent statewith memory',
      'first',
    ])
    await rows[1]!
      .findAll('button')
      .find((b) => buttonName(b) === 'Roll back')!
      .trigger('click')
    const d = dialog(w, 'Roll back')
    expect(d.text()).toContain('Roll web (101) back to the snapshot first?')
    await d.get('input[type="checkbox"]').setValue(true)
    await d.get('form').trigger('submit')
    await flushPromises()
    expect(posted).toEqual({ path: 'first', body: { start: true } })
    expect(useProxmoxTasksStore().tasks[0]!.label).toBe('web (101): roll back to first')
    w.unmount()
  })

  it('deletes a snapshot', async () => {
    let deleted = ''
    api.on(`DELETE ${g}/snapshots/{snapshot}`, (_, params) => {
      deleted = String(params?.path?.snapshot)
      return [202, { upid: 'UPID:x', node: 'pve1' }]
    })
    const w = mount(true)
    await flushPromises()
    await w.findAll('tbody tr')[0]!.findAll('button')[1]!.trigger('click')
    const d = dialog(w, 'Delete snapshot')
    await d.get('form').trigger('submit')
    await flushPromises()
    expect(deleted).toBe('second')
    w.unmount()
  })

  it('creates a snapshot with a valid name', async () => {
    let body: unknown
    api.on(`POST ${g}/snapshots`, (b) => {
      body = b
      return [202, { upid: 'UPID:x', node: 'pve1' }]
    })
    const w = mount(true, 'de')
    await flushPromises()
    await button(w, 'Snapshot erstellen')!.trigger('click')
    const d = dialog(w, 'Snapshot erstellen')
    const submit = d.findAll('button').find((b) => buttonName(b) === 'Snapshot erstellen')!
    await typeInto(d, 'Name', '1st')
    expect(d.text()).toContain('Ungültiger Name.')
    expect(submit.attributes('disabled')).toBeDefined()
    await typeInto(d, 'Name', 'before_update')
    await d.get('textarea').setValue('vor dem Update')
    // RAM only for running VMs.
    expect(d.find('input[type="checkbox"]').exists()).toBe(false)
    await d.get('form').trigger('submit')
    await flushPromises()
    expect(body).toEqual({ name: 'before_update', description: 'vor dem Update', ram: false })
    w.unmount()
  })

  it('has no buttons without write', async () => {
    const w = mount(false)
    await flushPromises()
    expect(w.findAll('button').filter((b) => !b.element.closest('dialog'))).toHaveLength(0)
    w.unmount()
  })
})

describe('BackupsPanel', () => {
  beforeEach(() => {
    api.on(`GET ${g}/backups`, () => [
      200,
      {
        storages: [
          { name: 'pbs', type: 'pbs', browsable: true, avail: 1e12, total: 2e12 },
          { name: 'local', type: 'dir', browsable: false, avail: 1e11, total: 2e11 },
        ],
        backups: [pbs, local],
        errors: [{ storage: 'nfs', message: 'timeout' }],
      },
    ])
  })

  function mount(perms: string[], locale: 'en' | 'de' = 'en') {
    const w = mountWith(BackupsPanel, {
      locale,
      attachTo: document.body,
      props: { cluster: 'lab', guest },
    })
    setPermissions(perms)
    return w
  }

  it('lists backups; read only has no actions and cannot browse', async () => {
    const w = mount(['proxmox:lab:qemu/101:read'])
    await flushPromises()
    expect(w.text()).toContain('Backups on nfs could not be read: timeout')
    const rows = w.findAll('tbody tr')
    expect(rows).toHaveLength(2)
    expect(rows[0]!.text()).toContain('web on pve1')
    expect(rows[0]!.text()).toContain('verified')
    expect(rows[1]!.text()).toContain('protected')
    expect(w.findAll('tbody button')).toHaveLength(0)
    expect(button(w, 'Back up')).toBeUndefined()
    w.unmount()
  })

  it('creates a backup on the chosen storage', async () => {
    let body: unknown
    api.on(`POST ${g}/backups`, (b) => {
      body = b
      return [202, { upid: 'UPID:pve1:1:2:3:vzdump:101:x:', node: 'pve1' }]
    })
    const w = mount(['proxmox:lab:qemu/101:operate'])
    await flushPromises()
    await button(w, 'Back up')!.trigger('click')
    await flushPromises()
    const d = dialog(w, 'Back up')
    expect(d.get('select').text()).toContain('pbs (')
    await d.findAll('select')[1]!.setValue('stop')
    await d.get('textarea').setValue('{{guestname}} {{secret}}')
    expect(d.text()).toContain('only the variables')
    await d.get('textarea').setValue('{{guestname}} before update')
    await d.get('input[type="checkbox"]').setValue(true)
    await d.get('form').trigger('submit')
    await flushPromises()
    expect(body).toEqual({
      storage: 'pbs',
      mode: 'stop',
      notes: '{{guestname}} before update',
      protected: true,
    })
    w.unmount()
  })

  it('deletes unprotected backups only', async () => {
    let query: unknown
    api.on(`DELETE ${g}/backups`, (_, params) => {
      query = params?.query
      return [202, { upid: 'UPID:pve1:1:2:3:imgdel:101@pbs:x:', node: 'pve1' }]
    })
    const w = mount(['proxmox:lab:qemu/101:admin'])
    await flushPromises()
    const rows = w.findAll('tbody tr')
    const del = (r: number) =>
      rows[r]!.findAll('button').find((b) => buttonName(b) === 'Delete backup')!
    expect(del(1).attributes('disabled')).toBeDefined()
    await del(0).trigger('click')
    const d = dialog(w, 'Delete backup')
    expect(d.text()).toContain('on pbs')
    await d.get('form').trigger('submit')
    await flushPromises()
    expect(query).toEqual({ volume: pbs.volume })
    w.unmount()
  })

  it('restores over the guest after typing its name, or as a new guest', async () => {
    const bodies: unknown[] = []
    api.on(`POST ${g}/backups/restore`, (b) => {
      bodies.push(b)
      return [202, { upid: 'UPID:x', node: 'pve1', type: 'qemu', vmid: 5000 }]
    })
    api.on('GET /api/v1/proxmox/clusters/{cluster}/provisioning', () => [
      200,
      { storages: [{ name: 'local-lvm' }, { name: 'ceph' }], defaults: { storage: 'ceph' } },
    ])
    const w = mount(['proxmox:lab:qemu/101:admin'])
    await flushPromises()
    const restore = () =>
      w
        .findAll('tbody tr')[0]!
        .findAll('button')
        .find((b) => buttonName(b) === 'Restore')!
    await restore().trigger('click')
    await flushPromises()
    let d = dialog(w, 'Restore')
    expect(d.get('[data-testid="restore-warning"]').text()).toContain('web (101)')
    const submit = () => d.findAll('button').find((b) => buttonName(b) === 'Restore')!
    expect(submit().attributes('disabled')).toBeDefined()
    await typeInto(d, 'Type web', 'web')
    await d.get('form').trigger('submit')
    await flushPromises()
    expect(bodies[0]).toEqual({ volume: pbs.volume, target: 'replace', start: false })

    await restore().trigger('click')
    await flushPromises()
    d = dialog(w, 'Restore')
    await d.get('input[value="new"]').setValue(true)
    expect(d.get('select').element.value).toBe('ceph')
    await typeInto(d, 'ID', '5000')
    await typeInto(d, 'Name', 'web-copy')
    await d.get('form').trigger('submit')
    await flushPromises()
    expect(bodies[1]).toEqual({
      volume: pbs.volume,
      target: 'new',
      storage: 'ceph',
      vmid: 5000,
      name: 'web-copy',
      start: false,
    })
    w.unmount()
  })

  it('browses a backup, downloads a file and a selection as archive', async () => {
    api.on(`GET ${g}/backups/files`, (_, params) => {
      const path = params?.query?.path
      return [
        200,
        path
          ? {
              path: '/drive-scsi0.img.fidx',
              entries: [
                { path: 'ZXRj', name: 'etc', type: 'directory', size: 0 },
                {
                  path: 'UkVBRE1F',
                  name: 'README.txt',
                  type: 'file',
                  size: 30,
                  mtime: '2026-12-01T10:00:00Z',
                },
                { path: 'bG5r', name: 'link', type: 'symlink', size: 0 },
              ],
            }
          : {
              path: '/',
              entries: [
                { path: 'L2RyaXZl', name: 'drive-scsi0.img.fidx', type: 'virtual', size: 0 },
              ],
            },
      ]
    })
    const clicked: string[] = []
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (
      this: HTMLAnchorElement,
    ) {
      clicked.push(this.getAttribute('href') ?? '')
    })
    const w = mount(['proxmox:lab:qemu/101:console'], 'de')
    await flushPromises()
    expect(w.text()).toContain('Klicken Sie auf die Zeit')
    // Only the backup on the Proxmox Backup Server can be browsed.
    const rows = w.findAll('tbody tr')
    expect(rows[1]!.find('button').exists()).toBe(false)
    await rows[0]!.get('button').trigger('click')
    await flushPromises()
    const browser = w.get('[data-testid="backup-browser"]')
    await browser.get('tbody button').trigger('click')
    await flushPromises()
    expect(browser.text()).toContain('Sicherung/drive-scsi0.img.fidx')
    const file = browser.get('a[download]')
    expect(file.text()).toBe('README.txt')
    expect(file.attributes('href')).toContain('/backups/download?volume=')
    // Symlinks can't be selected.
    expect(browser.findAll('tbody input[type="checkbox"]')).toHaveLength(2)
    await browser.findAll('tbody input[type="checkbox"]')[0]!.setValue(true)
    await browser.get('select').setValue('zip')
    await browser
      .findAll('button')
      .find((b) => buttonName(b) === 'Auswahl herunterladen (1)')!
      .trigger('click')
    expect(clicked).toHaveLength(1)
    const u = new URL(clicked[0]!, 'https://x')
    expect(u.pathname).toBe('/api/v1/proxmox/clusters/lab/guests/qemu/101/backups/archive')
    expect(u.searchParams.getAll('path')).toEqual(['ZXRj'])
    expect(u.searchParams.get('format')).toBe('zip')
    // Back to the root through the breadcrumb.
    await browser.get('nav button').trigger('click')
    await flushPromises()
    expect(browser.text()).toContain('drive-scsi0.img.fidx')
    expect(browser.find('a[download]').exists()).toBe(false)
    w.unmount()
  })
})
