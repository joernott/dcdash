// SPDX-License-Identifier: GPL-3.0-or-later
// Backups of switch and firewall configurations (tasks 19.4, 19.5): create, store in the
// git repository of dcdash and download.
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'

import { api, unwrap, type Schemas } from '@/api/client'
import { errorMessage } from '@/api/errors'
import { useSessionStore } from '@/stores/session'
import { useToastStore } from '@/stores/toast'

export type BackupResult = Schemas['BackupResult']
export type BackupModule = 'switches' | 'firewalls'

/** The permission module of each page. */
const permissionModule: Record<BackupModule, string> = { switches: 'switch', firewalls: 'firewall' }

/** Saves data as a file through a temporary link. */
export function saveFile(fileName: string, data: Blob) {
  const url = URL.createObjectURL(data)
  const a = document.createElement('a')
  a.href = url
  a.download = fileName.replace(/[^A-Za-z0-9._-]/g, '_')
  document.body.appendChild(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

async function createOne(module: BackupModule, name: string): Promise<BackupResult> {
  return module === 'switches'
    ? unwrap(api.POST('/api/v1/switches/{switch}/backup', { params: { path: { switch: name } } }))
    : unwrap(
        api.POST('/api/v1/firewalls/{firewall}/backup', { params: { path: { firewall: name } } }),
      )
}

async function download(module: BackupModule, name: string): Promise<Blob> {
  const res =
    module === 'switches'
      ? api.GET('/api/v1/switches/{switch}/backup', {
          params: { path: { switch: name } },
          parseAs: 'blob',
        })
      : api.GET('/api/v1/firewalls/{firewall}/backup', {
          params: { path: { firewall: name } },
          parseAs: 'blob',
        })
  return (await unwrap(res)) as unknown as Blob
}

async function createAll(module: BackupModule): Promise<BackupResult[]> {
  const res =
    module === 'switches'
      ? await unwrap(api.POST('/api/v1/switches/backup'))
      : await unwrap(api.POST('/api/v1/firewalls/backup'))
  return res.results
}

/** Backing up the devices of a page, with messages. busy is the device being backed up, or '*'. */
export function useBackup(module: BackupModule) {
  const i18n = useI18n()
  const { t } = i18n
  const session = useSessionStore()
  const toast = useToastStore()
  const busy = ref('')

  /** Whether the user may back up the device. */
  function can(name: string) {
    return session.can(`${permissionModule[module]}:${name}:backup:write`)
  }

  function reportPush(r: BackupResult) {
    if (r.pushError) toast.error(t('backup.notPushed', { error: r.pushError }))
  }

  /** Backs up one device and downloads the backup. */
  async function one(name: string) {
    busy.value = name
    try {
      const r = await createOne(module, name)
      saveFile(r.file, await download(module, name))
      toast.success(t(r.changed ? 'backup.done' : 'backup.unchanged', { name }))
      reportPush(r)
    } catch (e) {
      toast.error(t('backup.failed', { name, error: errorMessage(i18n, e) }))
    } finally {
      busy.value = ''
    }
  }

  /** Backs up all devices the user may back up. */
  async function all() {
    busy.value = '*'
    try {
      const results = await createAll(module)
      const ok = results.filter((r) => !r.error)
      toast.success(
        t('backup.allDone', {
          ok: ok.length,
          total: results.length,
          changed: ok.filter((r) => r.changed).length,
        }),
      )
      for (const r of results) {
        if (r.error) toast.error(t('backup.failed', { name: r.name, error: r.error }))
      }
      const pushed = ok.find((r) => r.pushError)
      if (pushed) reportPush(pushed)
    } catch (e) {
      toast.error(errorMessage(i18n, e))
    } finally {
      busy.value = ''
    }
  }

  return { busy, can, one, all }
}
