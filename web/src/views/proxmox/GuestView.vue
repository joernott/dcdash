<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, useTemplateRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'

import { api, unwrap, type Schemas } from '@/api/client'
import { errorMessage } from '@/api/errors'
import GuestProjects from '@/components/projects/GuestProjects.vue'
import WorkflowButtons from '@/components/workflows/WorkflowButtons.vue'
import BackupDialog from '@/components/proxmox/BackupDialog.vue'
import BackupsPanel from '@/components/proxmox/BackupsPanel.vue'
import DeleteGuestDialog from '@/components/proxmox/DeleteGuestDialog.vue'
import GuestActions from '@/components/proxmox/GuestActions.vue'
import HardwarePanel from '@/components/proxmox/HardwarePanel.vue'
import PowerActionDialog from '@/components/proxmox/PowerActionDialog.vue'
import SnapshotDialog from '@/components/proxmox/SnapshotDialog.vue'
import SnapshotsPanel from '@/components/proxmox/SnapshotsPanel.vue'
import TaskList from '@/components/proxmox/TaskList.vue'
import UsageBar from '@/components/proxmox/UsageBar.vue'
import BackLink from '@/components/ui/BackLink.vue'
import IconButton from '@/components/ui/IconButton.vue'
import StatusBadge from '@/components/ui/StatusBadge.vue'
import { formatBytes, ratio, statusStyle, uptimeParts, type PowerAction } from '@/proxmox/guests'
import { guestWritePermission } from '@/proxmox/hardware'
import { guestAdminPermission } from '@/proxmox/provisioning'
import { useProxmoxClustersStore } from '@/stores/proxmoxClusters'
import { useSessionStore } from '@/stores/session'
import { systemStyle } from '@/systems'
import { slotButtons, startQuery, type WorkflowButton } from '@/workflows/buttons'
import { localized } from '@/workflows/workflows'

const DELETE_SLOT = 'proxmox.guest.delete'

type Detail = Schemas['ProxmoxGuestDetail']

const REFRESH_MS = 10_000

const i18n = useI18n()
const { t, locale } = i18n
const route = useRoute()
const router = useRouter()
const session = useSessionStore()
const clusterStore = useProxmoxClustersStore()
const dialog = useTemplateRef<InstanceType<typeof PowerActionDialog>>('dialog')
const deleteDialog = useTemplateRef<InstanceType<typeof DeleteGuestDialog>>('deleteDialog')
const backupDialog = useTemplateRef<InstanceType<typeof BackupDialog>>('backupDialog')
const snapshotDialog = useTemplateRef<InstanceType<typeof SnapshotDialog>>('snapshotDialog')
const backupsPanel = useTemplateRef<InstanceType<typeof BackupsPanel>>('backupsPanel')
const snapshotsPanel = useTemplateRef<InstanceType<typeof SnapshotsPanel>>('snapshotsPanel')

const detail = ref<Detail | null>(null)
const error = ref('')
let timer: ReturnType<typeof setInterval> | undefined

const cluster = computed(() => String(route.params.cluster))
const type = computed(() => String(route.params.type) as 'qemu' | 'lxc')
const vmid = computed(() => Number(route.params.vmid))
const guest = computed(() => detail.value?.guest)
const canDelete = computed(
  () =>
    !!guest.value &&
    clusterStore.provisioning(cluster.value) &&
    session.can(guestAdminPermission(cluster.value, type.value, vmid.value)),
)
const canWrite = computed(() => session.can(guestWritePermission(cluster.value, vmid.value)))
const canAdmin = computed(() =>
  session.can(guestAdminPermission(cluster.value, type.value, vmid.value)),
)

/** The context of the workflow slots of the guest. */
const slotContext = computed(() =>
  guest.value
    ? {
        cluster: cluster.value,
        node: guest.value.node,
        type: guest.value.type,
        vmid: guest.value.vmid,
        name: guest.value.name ?? '',
      }
    : null,
)
/**
 * A workflow in the slot proxmox.guest.delete takes over the Delete button (task 28.8.9): the
 * same red button, enabled only for a stopped guest, opens its start page instead of the
 * dialog. The first one counts if several workflows have a button there.
 */
const deleteWorkflow = ref<WorkflowButton | null>(null)
watch(
  // A string: the guest is loaded again every few seconds, the buttons only when it changes.
  () => `${JSON.stringify(slotContext.value)} ${session.canAny('workflow', 'operate')}`,
  async () => {
    const ctx = slotContext.value
    if (!ctx || !session.canAny('workflow', 'operate')) {
      deleteWorkflow.value = null
      return
    }
    try {
      deleteWorkflow.value = (await slotButtons(DELETE_SLOT, ctx))[0] ?? null
    } catch {
      deleteWorkflow.value = null // the built-in deletion still works
    }
  },
  { immediate: true },
)
const showDelete = computed(() => !!guest.value && (!!deleteWorkflow.value || canDelete.value))
const deleteLabel = computed(() =>
  deleteWorkflow.value
    ? localized(deleteWorkflow.value.label, locale.value, deleteWorkflow.value.workflow)
    : t('proxmox.delete.action'),
)

/** Configuration entries sorted by key, values as text. */
const config = computed(() =>
  Object.entries(detail.value?.config ?? {})
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([key, value]) => ({
      key,
      value: typeof value === 'object' ? JSON.stringify(value) : String(value),
    })),
)

function statusLabel(s: string): string {
  const key = `proxmox.states.${s}`
  return i18n.te(key) ? t(key) : s
}

function bytes(v: number): string {
  return formatBytes(v, locale.value)
}

async function load() {
  try {
    detail.value = await unwrap(
      api.GET('/api/v1/proxmox/clusters/{cluster}/guests/{type}/{vmid}', {
        params: { path: { cluster: cluster.value, type: type.value, vmid: vmid.value } },
      }),
    )
    error.value = ''
  } catch (e) {
    error.value = errorMessage(i18n, e)
  }
}

function act(a: PowerAction) {
  if (guest.value) dialog.value?.ask(cluster.value, guest.value, a)
}

function askDelete() {
  const w = deleteWorkflow.value
  if (w && slotContext.value) {
    void router.push({
      name: 'workflow-start',
      params: { name: w.workflow },
      query: startQuery(DELETE_SLOT, slotContext.value),
    })
  } else if (guest.value) {
    deleteDialog.value?.ask(cluster.value, guest.value)
  }
}

function deleted() {
  void router.push({ name: 'proxmox', params: { cluster: cluster.value } })
}

function askBackup() {
  if (guest.value) void backupDialog.value?.ask(cluster.value, guest.value)
}

function askSnapshot() {
  if (guest.value) snapshotDialog.value?.ask(cluster.value, guest.value)
}

/** After a backup or snapshot from the header: the guest and the open list. */
function reloadAll() {
  void load()
  void backupsPanel.value?.load()
  void snapshotsPanel.value?.load()
}

// The tabs of the page (?tab=); options only for VMs, snapshots not for templates.
type Tab = 'overview' | 'options' | 'configuration' | 'backups' | 'snapshots'
const tabs = computed<Tab[]>(() => {
  const vm = type.value === 'qemu' && !guest.value?.template
  return [
    'overview',
    ...(vm ? (['options'] as const) : []),
    'configuration',
    'backups',
    ...(guest.value?.template ? [] : (['snapshots'] as const)),
  ]
})
const tab = computed<Tab>(() => {
  const q = String(route.query.tab ?? '') as Tab
  return tabs.value.includes(q) ? q : 'overview'
})

function selectTab(next: Tab) {
  void router.replace({ query: next === 'overview' ? {} : { tab: next } })
}

/** Arrow keys move between the tabs (WAI-ARIA tabs pattern). */
function tabKey(e: KeyboardEvent) {
  const i = tabs.value.indexOf(tab.value)
  const n = tabs.value.length
  const next =
    e.key === 'ArrowRight'
      ? (i + 1) % n
      : e.key === 'ArrowLeft'
        ? (i - 1 + n) % n
        : e.key === 'Home'
          ? 0
          : e.key === 'End'
            ? n - 1
            : -1
  if (next < 0) return
  e.preventDefault()
  selectTab(tabs.value[next]!)
  document.getElementById(`guest-tab-${tabs.value[next]}`)?.focus()
}

watch([cluster, type, vmid], () => {
  detail.value = null
  void load()
})
onMounted(() => {
  void load()
  // Whether the console button is shown for containers; errors show in load().
  clusterStore.load(true).catch(() => {})
  timer = setInterval(() => {
    if (!document.hidden) void load()
  }, REFRESH_MS)
})
onBeforeUnmount(() => clearInterval(timer))
</script>

<template>
  <div class="flex flex-col gap-6">
    <nav :aria-label="t('proxmox.breadcrumb')" class="flex items-center gap-2">
      <BackLink
        :to="{ name: 'proxmox', params: { cluster } }"
        :label="`${t('nav.proxmox')} · ${cluster}`"
      />
    </nav>

    <p
      v-if="error"
      role="alert"
      class="rounded-md border border-danger px-3 py-2 text-sm text-danger"
    >
      {{ error }}
    </p>

    <template v-if="guest">
      <div class="flex flex-wrap items-center justify-between gap-4">
        <div class="flex flex-wrap items-center gap-3">
          <h1 class="text-2xl font-semibold">{{ guest.name || `#${guest.vmid}` }}</h1>
          <StatusBadge :status="statusStyle(guest.status)" :label="statusLabel(guest.status)" />
        </div>
        <div class="flex flex-wrap items-start gap-1.5">
          <WorkflowButtons
            v-if="slotContext"
            at="proxmox.guest.actions"
            :context="slotContext"
            size="md"
          />
          <GuestActions
            :cluster="cluster"
            :guest="guest"
            size="md"
            @action="act"
            @backup="askBackup"
            @snapshot="askSnapshot"
          />
          <IconButton
            v-if="showDelete"
            icon="delete"
            :label="deleteLabel"
            size="md"
            variant="danger"
            :disabled="guest.status !== 'stopped'"
            :aria-describedby="guest.status !== 'stopped' ? 'delete-hint' : undefined"
            @click="askDelete"
          />
        </div>
      </div>

      <p
        v-if="showDelete && guest.status !== 'stopped'"
        id="delete-hint"
        class="-mt-4 text-right text-sm text-fg-muted"
      >
        {{ t('proxmox.delete.stopFirst') }}
      </p>

      <div
        role="tablist"
        :aria-label="t('proxmox.tabs.label')"
        class="flex flex-wrap gap-1 border-b border-border"
        @keydown="tabKey"
      >
        <button
          v-for="x in tabs"
          :id="`guest-tab-${x}`"
          :key="x"
          type="button"
          role="tab"
          :aria-selected="tab === x"
          :aria-controls="`guest-panel-${x}`"
          :tabindex="tab === x ? 0 : -1"
          class="-mb-px rounded-t-md border px-3 py-2 text-sm font-medium focus-visible:outline-2 focus-visible:outline-focus"
          :class="
            tab === x
              ? 'border-border border-b-surface bg-surface text-fg'
              : 'border-transparent text-fg-muted hover:text-fg'
          "
          @click="selectTab(x)"
        >
          {{ t(`proxmox.tabs.${x}`) }}
        </button>
      </div>

      <div
        :id="`guest-panel-${tab}`"
        role="tabpanel"
        :aria-labelledby="`guest-tab-${tab}`"
        class="-mt-2 flex flex-col gap-6"
      >
        <template v-if="tab === 'overview'">
          <dl class="grid gap-x-6 gap-y-2 text-sm sm:grid-cols-[max-content_1fr]">
            <dt class="text-fg-muted">{{ t('proxmox.vmid') }}</dt>
            <dd>{{ guest.vmid }}</dd>
            <dt class="text-fg-muted">{{ t('proxmox.type') }}</dt>
            <dd>{{ t(`proxmox.types.${guest.type}`) }}</dd>
            <dt class="text-fg-muted">{{ t('proxmox.node') }}</dt>
            <dd>{{ guest.node }}</dd>
            <template v-if="guest.status === 'running'">
              <dt class="text-fg-muted">{{ t('proxmox.uptime') }}</dt>
              <dd>{{ t('proxmox.uptimeValue', uptimeParts(guest.uptime)) }}</dd>
            </template>
            <template v-if="guest.tags.length">
              <dt class="text-fg-muted">{{ t('proxmox.tags') }}</dt>
              <dd>{{ guest.tags.join(', ') }}</dd>
            </template>
            <template v-if="session.canAny('project', 'read')">
              <dt class="text-fg-muted">{{ t('projects.label') }}</dt>
              <dd>
                <GuestProjects
                  :cluster="cluster"
                  :type="type"
                  :vmid="vmid"
                  :projects="guest.projects"
                  :can-write="session.can(`proxmox:${cluster}:${type}/${vmid}:write`)"
                  @changed="load"
                />
              </dd>
            </template>
            <template v-if="guest.pool">
              <dt class="text-fg-muted">{{ t('proxmox.pool') }}</dt>
              <dd>{{ guest.pool }}</dd>
            </template>
            <template v-if="guest.haState">
              <dt class="text-fg-muted">{{ t('proxmox.ha') }}</dt>
              <dd>{{ guest.haState }}</dd>
            </template>
            <template v-if="guest.lock">
              <dt class="text-fg-muted">{{ t('proxmox.lock') }}</dt>
              <dd>{{ guest.lock }}</dd>
            </template>
          </dl>

          <section
            v-if="guest.status === 'running'"
            aria-labelledby="guest-usage"
            class="grid max-w-3xl gap-4 sm:grid-cols-2"
          >
            <h2 id="guest-usage" class="sr-only">{{ t('proxmox.usage') }}</h2>
            <UsageBar
              :label="t('proxmox.cpu')"
              :ratio="guest.cpu"
              :detail="t('proxmox.cores', { n: guest.maxCpu })"
            />
            <UsageBar
              :label="t('proxmox.memory')"
              :ratio="ratio(guest.mem, guest.maxMem)"
              :detail="`${bytes(guest.mem)} / ${bytes(guest.maxMem)}`"
            />
          </section>

          <HardwarePanel
            v-if="type === 'qemu' && !guest.template"
            :cluster="cluster"
            :vmid="vmid"
            :name="guest.name || String(guest.vmid)"
            :can-write="canWrite"
            :can-admin="canAdmin"
            part="devices"
            @changed="load"
          />
        </template>

        <HardwarePanel
          v-else-if="tab === 'options'"
          :cluster="cluster"
          :vmid="vmid"
          :name="guest.name || String(guest.vmid)"
          :can-write="canWrite"
          :can-admin="canAdmin"
          part="options"
          @changed="load"
        />

        <BackupsPanel
          v-else-if="tab === 'backups'"
          ref="backupsPanel"
          :cluster="cluster"
          :guest="guest"
          @changed="load"
        />

        <SnapshotsPanel
          v-else-if="tab === 'snapshots'"
          ref="snapshotsPanel"
          :cluster="cluster"
          :guest="guest"
          :can-write="session.can(`proxmox:${cluster}:${type}/${vmid}:write`)"
          @changed="load"
        />

        <section v-else aria-labelledby="guest-config" class="flex flex-col gap-3">
          <h2 id="guest-config" class="text-lg font-semibold">{{ t('proxmox.configuration') }}</h2>
          <div
            class="overflow-x-auto rounded-md border border-border"
            :style="systemStyle('proxmox')"
          >
            <table class="w-full text-left text-sm">
              <caption class="sr-only">
                {{
                  t('proxmox.configuration')
                }}
              </caption>
              <tbody>
                <tr
                  v-for="c in config"
                  :key="c.key"
                  class="sys-row border-t border-border first:border-t-0"
                >
                  <th scope="row" class="w-48 px-3 py-1.5 font-mono font-normal text-fg-muted">
                    {{ c.key }}
                  </th>
                  <td class="px-3 py-1.5 font-mono break-all whitespace-pre-wrap">{{ c.value }}</td>
                </tr>
              </tbody>
            </table>
          </div>
        </section>
      </div>
    </template>
    <p v-else-if="!error" class="text-fg-muted">{{ t('common.loading') }}</p>

    <TaskList :cluster="cluster" />
    <PowerActionDialog ref="dialog" @done="load" />
    <DeleteGuestDialog ref="deleteDialog" @deleted="deleted" />
    <BackupDialog ref="backupDialog" @done="reloadAll" />
    <SnapshotDialog ref="snapshotDialog" @done="reloadAll" />
  </div>
</template>
