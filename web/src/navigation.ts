// SPDX-License-Identifier: GPL-3.0-or-later
import { PERMISSIONS, type Action } from '@/auth/permissions'

/** An entry of the main navigation. */
export interface NavItem {
  /** Route name. */
  name: string
  /** i18n key of the label. */
  label: string
  /** Shown only with this permission. */
  permission?: string
  /** Shown only with at least `module.action` on any instance of the module. */
  module?: { name: string; action: Action }
  /** Shown only to the root role. */
  root?: boolean
}

/**
 * The main navigation: the modules, each only for users who may use it. The overview has no
 * entry: the name "dcdash" leads there.
 */
export const navigation: NavItem[] = [
  { name: 'projects', label: 'nav.projects', module: { name: 'project', action: 'read' } },
  {
    name: 'directories',
    label: 'nav.directories',
    module: { name: 'directory', action: 'read' },
  },
  { name: 'netbox', label: 'nav.netbox', module: { name: 'netbox', action: 'read' } },
  { name: 'proxmox', label: 'nav.proxmox', module: { name: 'proxmox', action: 'read' } },
  { name: 'dns', label: 'nav.dns', module: { name: 'dns', action: 'read' } },
  { name: 'dhcp', label: 'nav.dhcp', module: { name: 'dhcp', action: 'read' } },
  { name: 'firewalls', label: 'nav.firewalls', module: { name: 'firewall', action: 'read' } },
  { name: 'switches', label: 'nav.switches', module: { name: 'switch', action: 'read' } },
  { name: 'workflows', label: 'nav.workflows', module: { name: 'workflow', action: 'read' } },
]

/** The administration pages, on the right next to the documentation. */
export const adminNavigation: NavItem[] = [
  { name: 'audit', label: 'nav.audit', permission: PERMISSIONS.auditRead },
  { name: 'sessions', label: 'nav.sessions', permission: PERMISSIONS.sessionsRead },
  { name: 'backup-keys', label: 'nav.backupKeys', permission: PERMISSIONS.backupKeysRead },
  { name: 'api-tokens', label: 'nav.apiTokens', root: true },
]

/** Returns the entries the user may see. */
export function visibleNavigation(
  items: NavItem[],
  can: (permission: string) => boolean,
  canAny: (module: string, action: Action) => boolean,
  isRoot = false,
): NavItem[] {
  return items.filter(
    (i) =>
      (!i.permission || can(i.permission)) &&
      (!i.module || canAny(i.module.name, i.module.action)) &&
      (!i.root || isRoot),
  )
}
