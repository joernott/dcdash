<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script setup lang="ts">
import { computed, onMounted, ref, useId, useTemplateRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'

import { api, unwrap } from '@/api/client'
import { errorMessage } from '@/api/errors'
import BackupBrowser from '@/components/proxmox/BackupBrowser.vue'
import BackupDialog from '@/components/proxmox/BackupDialog.vue'
import RestoreDialog from '@/components/proxmox/RestoreDialog.vue'
import BaseButton from '@/components/ui/BaseButton.vue'
import BaseModal from '@/components/ui/BaseModal.vue'
import DataTable from '@/components/ui/DataTable.vue'
import IconButton from '@/components/ui/IconButton.vue'
import { useTaskFollower, type Backup, type BackupList } from '@/proxmox/backups'
import { formatBytes, guestPermission, type Guest } from '@/proxmox/guests'
import { useProxmoxClustersStore } from '@/stores/proxmoxClusters'
import { useSessionStore } from '@/stores/session'
import { useToastStore } from '@/stores/toast'

/**
 * The backups of a guest: create (operate), browse and download files (console),
 * restore and delete (admin).
 */
const props = defineProps<{
  cluster: string
  guest: Pick<Guest, 'type' | 'vmid' | 'name' | 'status' | 'node' | 'lock'>
}>()
const emit = defineEmits<{ changed: [] }>()

const i18n = useI18n()
const { t, d, locale } = i18n
const id = useId()
const session = useSessionStore()
const clusters = useProxmoxClustersStore()
const toast = useToastStore()
const follow = useTaskFollower()
const createDialog = useTemplateRef<InstanceType<typeof BackupDialog>>('createDialog')
const restoreDialog = useTemplateRef<InstanceType<typeof RestoreDialog>>('restoreDialog')

const list = ref<BackupList | null>(null)
const loading = ref(true)
const error = ref('')
/** The backup whose files are shown. */
const browsing = ref<Backup | null>(null)

const deleting = ref<Backup | null>(null)
const deleteOpen = ref(false)
const deleteBusy = ref(false)
const deleteError = ref('')

const can = (action: Parameters<typeof guestPermission>[3]) =>
  session.can(guestPermission(props.cluster, props.guest.type, props.guest.vmid, action))
const canOperate = computed(() => can('operate'))
const canConsole = computed(() => can('console'))
const canAdmin = computed(() => can('admin'))
const guestRef = computed(() => ({
  cluster: props.cluster,
  type: props.guest.type,
  vmid: props.guest.vmid,
}))
const label = computed(() => `${props.guest.name} (${props.guest.vmid})`)

const columns = computed(() => [
  { key: 'time', label: t('proxmox.backups.time'), class: 'whitespace-nowrap' },
  { key: 'storage', label: t('proxmox.backups.storage') },
  { key: 'size', label: t('proxmox.backups.size'), class: 'text-right whitespace-nowrap' },
  { key: 'notes', label: t('proxmox.backups.notes') },
  { key: 'state', label: t('proxmox.backups.state') },
  ...(canAdmin.value
    ? [{ key: 'actions', label: t('proxmox.actionsColumn'), class: 'w-px whitespace-nowrap' }]
    : []),
])

async function load() {
  try {
    list.value = await unwrap(
      api.GET('/api/v1/proxmox/clusters/{cluster}/guests/{type}/{vmid}/backups', {
        params: { path: guestRef.value },
      }),
    )
    error.value = ''
    if (browsing.value && !list.value.backups.some((b) => b.volume === browsing.value?.volume)) {
      browsing.value = null
    }
  } catch (e) {
    error.value = errorMessage(i18n, e)
  } finally {
    loading.value = false
  }
}

function done() {
  void load()
  emit('changed')
}

function browse(b: Backup) {
  browsing.value = browsing.value?.volume === b.volume ? null : b
}

function askDelete(b: Backup) {
  deleting.value = b
  deleteError.value = ''
  deleteOpen.value = true
}

async function confirmDelete() {
  const b = deleting.value
  if (!b) return
  deleteBusy.value = true
  deleteError.value = ''
  try {
    // 202 with the task, or 204 if Proxmox deleted it right away.
    const data = await unwrap(
      api.DELETE('/api/v1/proxmox/clusters/{cluster}/guests/{type}/{vmid}/backups', {
        params: { path: guestRef.value, query: { volume: b.volume } },
      }),
    )
    deleteOpen.value = false
    const action = t('proxmox.backups.taskDelete', { time: d(new Date(b.time), 'short') })
    if (data?.upid) {
      follow(props.cluster, data.upid, t('proxmox.taskLabel', { name: label.value, action }), done)
    } else {
      toast.success(
        t('proxmox.taskOk', { task: t('proxmox.taskLabel', { name: label.value, action }) }),
      )
      done()
    }
  } catch (e) {
    deleteError.value = errorMessage(i18n, e)
  } finally {
    deleteBusy.value = false
  }
}

watch(
  () => [props.cluster, props.guest.type, props.guest.vmid],
  () => {
    browsing.value = null
    void load()
  },
)
onMounted(() => {
  void load()
  clusters.load(true).catch(() => {})
})
defineExpose({ load })
</script>

<template>
  <section :aria-labelledby="`${id}-title`" class="flex flex-col gap-3">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <h2 :id="`${id}-title`" class="text-lg font-semibold">{{ t('proxmox.backups.title') }}</h2>
      <div class="flex gap-1.5">
        <IconButton icon="refresh" :label="t('proxmox.backups.reload')" @click="load" />
        <BaseButton
          v-if="canOperate"
          variant="secondary"
          size="sm"
          :disabled="!!guest.lock"
          @click="createDialog?.ask(cluster, guest)"
        >
          {{ t('proxmox.backups.create') }}
        </BaseButton>
      </div>
    </div>
    <p
      v-if="error"
      role="alert"
      class="rounded-md border border-danger px-3 py-2 text-sm text-danger"
    >
      {{ error }}
    </p>
    <p
      v-for="e in list?.errors ?? []"
      :key="e.storage"
      role="alert"
      class="rounded-md border border-warning px-3 py-2 text-sm"
    >
      {{ t('proxmox.backups.storageError', { storage: e.storage, message: e.message }) }}
    </p>
    <p v-if="list && !list.storages.length" class="text-sm text-fg-muted">
      {{ t('proxmox.backups.noStorages') }}
    </p>
    <p v-if="canConsole && list?.backups.some((b) => b.browsable)" class="text-sm text-fg-muted">
      {{ t('proxmox.backups.browseHint') }}
    </p>

    <DataTable
      system="proxmox"
      :columns="columns"
      :rows="list?.backups ?? []"
      :row-key="(b: Backup) => b.volume"
      :caption="t('proxmox.backups.title')"
      :loading="loading"
      :empty="t('proxmox.backups.none')"
      :row-class="
        (b: Backup) => (browsing?.volume === b.volume ? 'sys-row font-medium' : 'sys-row')
      "
    >
      <template #cell-time="{ row }">
        <button
          v-if="canConsole && (row as Backup).browsable"
          type="button"
          class="text-primary underline"
          :aria-expanded="browsing?.volume === (row as Backup).volume"
          :title="t('proxmox.backups.browse')"
          @click="browse(row as Backup)"
        >
          {{ d(new Date((row as Backup).time), 'long') }}
        </button>
        <span v-else>{{ d(new Date((row as Backup).time), 'long') }}</span>
      </template>
      <template #cell-size="{ row }">
        <span class="tabular-nums">{{ formatBytes((row as Backup).size, locale) }}</span>
      </template>
      <template #cell-notes="{ row }">
        <span class="whitespace-pre-wrap">{{ (row as Backup).notes }}</span>
      </template>
      <template #cell-state="{ row }">
        <span class="flex flex-wrap gap-1 text-xs">
          <span
            v-if="(row as Backup).protected"
            class="rounded-sm border border-border px-1.5 py-0.5"
          >
            {{ t('proxmox.backups.protected') }}
          </span>
          <span
            v-if="(row as Backup).verification"
            class="rounded-sm border px-1.5 py-0.5"
            :class="(row as Backup).verification === 'ok' ? 'border-success' : 'border-danger'"
          >
            {{
              (row as Backup).verification === 'ok'
                ? t('proxmox.backups.verified')
                : t('proxmox.backups.verifyFailed')
            }}
          </span>
        </span>
      </template>
      <template #cell-actions="{ row }">
        <div
          class="flex gap-1.5"
          role="group"
          :aria-label="
            t('proxmox.backups.actionsFor', { time: d(new Date((row as Backup).time), 'short') })
          "
        >
          <IconButton
            icon="restore"
            :label="t('proxmox.backups.restore')"
            :disabled="!!guest.lock"
            @click="
              restoreDialog?.ask(cluster, guest, row as Backup, clusters.provisioning(cluster))
            "
          />
          <IconButton
            icon="delete"
            :label="t('proxmox.backups.delete')"
            variant="danger"
            :disabled="(row as Backup).protected"
            :title="(row as Backup).protected ? t('proxmox.backups.protectedHint') : undefined"
            @click="askDelete(row as Backup)"
          />
        </div>
      </template>
    </DataTable>

    <BackupBrowser v-if="browsing" :guest="guestRef" :backup="browsing" @close="browsing = null" />

    <BackupDialog ref="createDialog" @done="done" />
    <RestoreDialog ref="restoreDialog" @done="done" />
    <BaseModal v-model:open="deleteOpen" :title="t('proxmox.backups.delete')">
      <form :id="`${id}-delete`" class="flex flex-col gap-3" @submit.prevent="confirmDelete">
        <p v-if="deleting">
          {{
            t('proxmox.backups.deleteText', {
              name: label,
              time: d(new Date(deleting.time), 'long'),
              storage: deleting.storage,
            })
          }}
        </p>
        <p v-if="deleteError" role="alert" class="text-sm text-danger">{{ deleteError }}</p>
      </form>
      <template #footer>
        <BaseButton variant="ghost" @click="deleteOpen = false">{{
          t('common.cancel')
        }}</BaseButton>
        <BaseButton variant="danger" type="submit" :form="`${id}-delete`" :loading="deleteBusy">
          {{ t('proxmox.backups.delete') }}
        </BaseButton>
      </template>
    </BaseModal>
  </section>
</template>
