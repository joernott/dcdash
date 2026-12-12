// SPDX-License-Identifier: GPL-3.0-or-later
import {
  createRouter,
  createWebHistory,
  type RouteLocationNormalized,
  type RouteLocationRaw,
  type Router,
  type RouterHistory,
} from 'vue-router'

import { PERMISSIONS } from '@/auth/permissions'
import { useSessionStore } from '@/stores/session'

declare module 'vue-router' {
  interface RouteMeta {
    /** Reachable without login. */
    public?: boolean
    /** Permission required to open the page (hidden in the navigation otherwise). */
    permission?: string
    /** Module the user needs at least read on (any instance). */
    module?: string
    /** Only for the root role. */
    root?: boolean
    /** i18n key of the page title. */
    title?: string
  }
}

export const routes = [
  {
    path: '/login',
    name: 'login',
    component: () => import('@/views/LoginView.vue'),
    meta: { public: true, title: 'login.title' },
  },
  {
    path: '/enroll',
    name: 'enroll',
    component: () => import('@/views/EnrollView.vue'),
    meta: { public: true, title: 'enroll.title' },
  },
  {
    path: '/password',
    name: 'password',
    component: () => import('@/views/PasswordView.vue'),
    meta: { public: true, title: 'password.title' },
  },
  {
    path: '/',
    component: () => import('@/layouts/AppLayout.vue'),
    children: [
      {
        path: '',
        name: 'home',
        component: () => import('@/views/HomeView.vue'),
        meta: { title: 'nav.home' },
      },
      {
        path: 'account',
        name: 'account',
        component: () => import('@/views/AccountView.vue'),
        meta: { title: 'account.title' },
      },
      {
        path: 'dns/:provider?',
        name: 'dns',
        component: () => import('@/views/dns/DnsView.vue'),
        meta: { title: 'nav.dns', module: 'dns' },
      },
      {
        path: 'dns/:provider/:zone',
        name: 'dns-zone',
        component: () => import('@/views/dns/ZoneView.vue'),
        meta: { title: 'nav.dns', module: 'dns' },
      },
      {
        path: 'dhcp/:server?',
        name: 'dhcp',
        component: () => import('@/views/dhcp/DhcpView.vue'),
        meta: { title: 'nav.dhcp', module: 'dhcp' },
      },
      {
        path: 'projects',
        name: 'projects',
        component: () => import('@/views/projects/ProjectsView.vue'),
        meta: { title: 'nav.projects', module: 'project' },
      },
      {
        path: 'projects/:name',
        name: 'project',
        component: () => import('@/views/projects/ProjectView.vue'),
        meta: { title: 'nav.projects', module: 'project' },
      },
      {
        path: 'directories/:directory?',
        name: 'directories',
        component: () => import('@/views/directories/DirectoriesView.vue'),
        meta: { title: 'nav.directories', module: 'directory' },
      },
      {
        path: 'firewalls/:firewall?',
        name: 'firewalls',
        component: () => import('@/views/firewalls/FirewallsView.vue'),
        meta: { title: 'nav.firewalls', module: 'firewall' },
      },
      {
        path: 'switches-tree',
        name: 'switch-tree',
        component: () => import('@/views/switches/SwitchTreeView.vue'),
        meta: { title: 'switches.tree.title', module: 'switch' },
      },
      {
        path: 'switches/:switch?',
        name: 'switches',
        component: () => import('@/views/switches/SwitchesView.vue'),
        meta: { title: 'nav.switches', module: 'switch' },
      },
      {
        path: 'netbox/:cluster?',
        name: 'netbox',
        component: () => import('@/views/netbox/NetBoxView.vue'),
        meta: { title: 'nav.netbox', module: 'netbox' },
      },
      {
        path: 'proxmox/:cluster?',
        name: 'proxmox',
        component: () => import('@/views/proxmox/ProxmoxView.vue'),
        meta: { title: 'nav.proxmox', module: 'proxmox' },
      },
      {
        path: 'proxmox/:cluster/:type(qemu|lxc)/:vmid(\\d+)',
        name: 'proxmox-guest',
        component: () => import('@/views/proxmox/GuestView.vue'),
        meta: { title: 'nav.proxmox', module: 'proxmox' },
      },
      {
        path: 'proxmox/:cluster/:type(qemu|lxc)/:vmid(\\d+)/console',
        name: 'proxmox-console',
        component: () => import('@/views/proxmox/ConsoleView.vue'),
        meta: { title: 'proxmox.console', module: 'proxmox' },
      },
      {
        path: 'proxmox/:cluster/nodes/:node/shell',
        name: 'proxmox-shell',
        component: () => import('@/views/proxmox/ConsoleView.vue'),
        meta: { title: 'proxmox.shell', module: 'proxmox' },
      },
      {
        path: 'workflows',
        name: 'workflows',
        component: () => import('@/views/workflows/WorkflowsView.vue'),
        meta: { title: 'nav.workflows', module: 'workflow' },
      },
      {
        path: 'workflows/:name/start',
        name: 'workflow-start',
        component: () => import('@/views/workflows/StartWorkflowView.vue'),
        meta: { title: 'nav.workflows', module: 'workflow' },
      },
      {
        path: 'workflows/:name/definition',
        name: 'workflow-definition',
        component: () => import('@/views/workflows/WorkflowDefinitionView.vue'),
        meta: { title: 'nav.workflows', module: 'workflow' },
      },
      {
        path: 'workflows/instances/:id',
        name: 'workflow-instance',
        component: () => import('@/views/workflows/WorkflowInstanceView.vue'),
        meta: { title: 'nav.workflows', module: 'workflow' },
      },
      {
        path: 'workflows/editor',
        name: 'workflow-editor',
        component: () => import('@/views/workflows/WorkflowEditorView.vue'),
        meta: {
          title: 'workflows.editor.title',
          permission: PERMISSIONS.workflowDefinitionsRead,
        },
      },
      {
        path: 'workflows/form-editor',
        name: 'workflow-form-editor',
        component: () => import('@/views/workflows/FormEditorView.vue'),
        meta: {
          title: 'workflows.formEditor.title',
          permission: PERMISSIONS.workflowDefinitionsRead,
        },
      },
      // The form preview of Sprint 25 became the form editor (task 28.6).
      { path: 'workflows/form-preview', redirect: { name: 'workflow-form-editor' } },
      {
        path: 'workflows/instances/:id/tasks/:token',
        name: 'workflow-task',
        component: () => import('@/views/workflows/WorkflowTaskView.vue'),
        meta: { title: 'nav.workflows', module: 'workflow' },
      },
      {
        path: 'docs/:page?',
        name: 'docs',
        component: () => import('@/views/DocsView.vue'),
        meta: { title: 'nav.docs' },
      },
      {
        path: 'admin/audit',
        name: 'audit',
        component: () => import('@/views/admin/AuditView.vue'),
        meta: { title: 'nav.audit', permission: PERMISSIONS.auditRead },
      },
      {
        path: 'admin/sessions',
        name: 'sessions',
        component: () => import('@/views/admin/SessionsView.vue'),
        meta: { title: 'nav.sessions', permission: PERMISSIONS.sessionsRead },
      },
      {
        path: 'admin/backup-keys',
        name: 'backup-keys',
        component: () => import('@/views/admin/BackupKeysView.vue'),
        meta: { title: 'nav.backupKeys', permission: PERMISSIONS.backupKeysRead },
      },
      {
        path: 'admin/api-tokens',
        name: 'api-tokens',
        component: () => import('@/views/admin/ApiTokensView.vue'),
        meta: { title: 'nav.apiTokens', root: true },
      },
      {
        path: 'forbidden',
        name: 'forbidden',
        component: () => import('@/views/ForbiddenView.vue'),
        meta: { title: 'forbidden.title' },
      },
      {
        path: ':pathMatch(.*)*',
        name: 'not-found',
        component: () => import('@/views/NotFoundView.vue'),
        meta: { title: 'notFound.title' },
      },
    ],
  },
]

/** Accepts only paths within the application as redirect target after login. */
export function safeRedirect(value: unknown): string {
  return typeof value === 'string' && value.startsWith('/') && !value.startsWith('//') ? value : '/'
}

/**
 * Decides where a navigation may go, based on the login stage and permissions.
 * The backend enforces all of this as well; the guard only avoids showing pages
 * that would fail.
 */
export async function guard(to: RouteLocationNormalized): Promise<true | RouteLocationRaw> {
  const session = useSessionStore()
  try {
    await session.ensureLoaded()
  } catch {
    // Server not reachable: continue; the page shows the error when it loads data.
  }
  const stage = session.stage

  if (to.name === 'login') {
    if (session.authenticated) return safeRedirect(to.query.redirect)
    if (stage === 'totp_enroll') return { name: 'enroll', query: to.query }
    return true
  }
  if (to.name === 'enroll') {
    return stage === 'totp_enroll' || session.authenticated ? true : { name: 'login' }
  }
  // The self-service password change works without a login.
  if (to.name === 'password') return true
  if (!session.authenticated) {
    if (stage === 'totp_enroll') return { name: 'enroll' }
    return { name: 'login', query: to.fullPath === '/' ? {} : { redirect: to.fullPath } }
  }
  if (
    (to.meta.permission && !session.can(to.meta.permission)) ||
    (to.meta.root && !session.isRoot) ||
    (to.meta.module && !session.canAny(to.meta.module))
  ) {
    return { name: 'forbidden' }
  }
  return true
}

export function createAppRouter(
  history: RouterHistory = createWebHistory(import.meta.env.BASE_URL),
): Router {
  const router = createRouter({ history, routes })
  router.beforeEach(guard)
  return router
}
