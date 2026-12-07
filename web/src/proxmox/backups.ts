// SPDX-License-Identifier: GPL-3.0-or-later
// Snapshots and backups of Proxmox guests (Sprint 20): names, download links and
// following their tasks.
import { useI18n } from 'vue-i18n'

import type { Schemas } from '@/api/client'
import { useProxmoxTasksStore } from '@/stores/proxmoxTasks'
import { useToastStore } from '@/stores/toast'

export type Snapshot = Schemas['ProxmoxSnapshot']
export type Backup = Schemas['ProxmoxBackup']
export type BackupList = Schemas['ProxmoxBackupList']
export type BackupFile = Schemas['ProxmoxBackupFile']
export type BackupMode = NonNullable<Schemas['ProxmoxBackupRequest']['mode']>
export type ArchiveFormat = 'tar.gz' | 'tar.xz' | 'tar' | 'zip'

export const BACKUP_MODES: BackupMode[] = ['snapshot', 'suspend', 'stop']
export const ARCHIVE_FORMATS: ArchiveFormat[] = ['tar.gz', 'tar.xz', 'tar', 'zip']
/** The default notes of a backup, as in Proxmox. */
export const DEFAULT_NOTES = '{{guestname}}'
/** Backups and restores can take hours. */
export const BACKUP_TASK_MS = 6 * 60 * 60 * 1000

/** A snapshot name as Proxmox accepts it (not "current"). */
export function validSnapshotName(name: string): boolean {
  return /^[A-Za-z][A-Za-z0-9_-]{0,39}$/.test(name) && name !== 'current'
}

/** Variables in backup notes that Proxmox fills in. */
const NOTES_VARIABLES = ['cluster', 'guestname', 'node', 'vmid']

/** Backup notes: at most 1024 characters, only known {{variables}}. */
export function validNotes(notes: string): boolean {
  // Control characters other than line feeds are not allowed.
  const control = [...notes].some((c) => {
    const code = c.charCodeAt(0)
    return (code < 0x20 && c !== '\n') || code === 0x7f
  })
  if (notes.length > 1024 || control) return false
  const rest = notes.replace(/\{\{([a-z]+)\}\}/g, (m, v: string) =>
    NOTES_VARIABLES.includes(v) ? '' : m,
  )
  return !rest.includes('{{') && !rest.includes('}}')
}

/** A guest whose backups are listed. */
export interface GuestRef {
  cluster: string
  type: 'qemu' | 'lxc'
  vmid: number
}

function backupsBase(g: GuestRef): string {
  return `/api/v1/proxmox/clusters/${encodeURIComponent(g.cluster)}/guests/${g.type}/${g.vmid}/backups`
}

/** URL that downloads a file of a backup (the browser streams it). */
export function backupFileUrl(g: GuestRef, volume: string, path: string): string {
  return `${backupsBase(g)}/download?${new URLSearchParams({ volume, path }).toString()}`
}

/** URL that downloads files and directories of a backup as an archive. */
export function backupArchiveUrl(
  g: GuestRef,
  volume: string,
  paths: string[],
  format: ArchiveFormat,
): string {
  const q = new URLSearchParams({ volume, format })
  for (const p of paths) q.append('path', p)
  return `${backupsBase(g)}/archive?${q.toString()}`
}

/** Starts a download through a temporary link, without leaving the page. */
export function startDownload(url: string) {
  const a = document.createElement('a')
  a.href = url
  a.download = ''
  document.body.appendChild(a)
  a.click()
  a.remove()
}

/** Whether a file entry can be opened like a directory. */
export function isDirectory(f: BackupFile): boolean {
  return f.type === 'directory' || f.type === 'virtual'
}

/**
 * Follows a Proxmox task in the task list with toasts for start and end; done runs when
 * it has finished.
 */
export function useTaskFollower() {
  const { t } = useI18n()
  const toast = useToastStore()
  const tasks = useProxmoxTasksStore()
  return (cluster: string, upid: string, label: string, done?: () => void, maxMs?: number) => {
    toast.info(t('proxmox.taskStarted', { task: label }))
    void tasks.track(
      cluster,
      upid,
      label,
      (task) => {
        if (task.state === 'ok') toast.success(t('proxmox.taskOk', { task: label }))
        else if (task.state === 'failed')
          toast.error(t('proxmox.taskFailed', { task: label, message: task.message }))
        else toast.error(t('proxmox.taskUnknown', { task: label }))
        done?.()
      },
      maxMs,
    )
  }
}
