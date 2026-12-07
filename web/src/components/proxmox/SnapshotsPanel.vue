<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script setup lang="ts">
import { computed, onMounted, ref, useId, useTemplateRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'

import { api, unwrap } from '@/api/client'
import { errorMessage } from '@/api/errors'
import SnapshotDialog from '@/components/proxmox/SnapshotDialog.vue'
import BaseButton from '@/components/ui/BaseButton.vue'
import BaseModal from '@/components/ui/BaseModal.vue'
import DataTable from '@/components/ui/DataTable.vue'
import IconButton from '@/components/ui/IconButton.vue'
import { useTaskFollower, type Snapshot } from '@/proxmox/backups'
import type { Guest } from '@/proxmox/guests'

/** The snapshots of a guest, with rollback and delete (write on the guest). */
const props = defineProps<{
  cluster: string
  guest: Pick<Guest, 'type' | 'vmid' | 'name' | 'status' | 'template' | 'lock'>
  canWrite: boolean
}>()
const emit = defineEmits<{ changed: [] }>()

const i18n = useI18n()
const { t, d } = i18n
const id = useId()
const follow = useTaskFollower()
const createDialog = useTemplateRef<InstanceType<typeof SnapshotDialog>>('createDialog')

const snapshots = ref<Snapshot[]>([])
const loading = ref(true)
const error = ref('')

/** The rollback or deletion to confirm. */
const pending = ref<{ kind: 'rollback' | 'delete'; snapshot: Snapshot } | null>(null)
const confirmOpen = ref(false)
const start = ref(false)
const busy = ref(false)
const confirmError = ref('')

const label = computed(() => `${props.guest.name} (${props.guest.vmid})`)
const path = computed(() => ({
  cluster: props.cluster,
  type: props.guest.type,
  vmid: props.guest.vmid,
}))

const columns = computed(() => [
  { key: 'name', label: t('proxmox.snapshots.name') },
  { key: 'time', label: t('proxmox.snapshots.time'), class: 'whitespace-nowrap' },
  { key: 'description', label: t('proxmox.snapshots.description') },
  ...(props.canWrite
    ? [{ key: 'actions', label: t('proxmox.actionsColumn'), class: 'w-px whitespace-nowrap' }]
    : []),
])

async function load() {
  try {
    const l = await unwrap(
      api.GET('/api/v1/proxmox/clusters/{cluster}/guests/{type}/{vmid}/snapshots', {
        params: { path: path.value },
      }),
    )
    // Newest first.
    snapshots.value = [...l.snapshots].reverse()
    error.value = ''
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

function ask(kind: 'rollback' | 'delete', snapshot: Snapshot) {
  pending.value = { kind, snapshot }
  start.value = false
  confirmError.value = ''
  confirmOpen.value = true
}

async function confirmed() {
  const p = pending.value
  if (!p) return
  busy.value = true
  confirmError.value = ''
  const snap = { ...path.value, snapshot: p.snapshot.name }
  try {
    const res =
      p.kind === 'rollback'
        ? await unwrap(
            api.POST(
              '/api/v1/proxmox/clusters/{cluster}/guests/{type}/{vmid}/snapshots/{snapshot}/rollback',
              { params: { path: snap }, body: { start: start.value } },
            ),
          )
        : await unwrap(
            api.DELETE(
              '/api/v1/proxmox/clusters/{cluster}/guests/{type}/{vmid}/snapshots/{snapshot}',
              { params: { path: snap } },
            ),
          )
    confirmOpen.value = false
    const action = t(
      p.kind === 'rollback' ? 'proxmox.snapshots.taskRollback' : 'proxmox.snapshots.taskDelete',
      { snapshot: p.snapshot.name },
    )
    follow(props.cluster, res.upid, t('proxmox.taskLabel', { name: label.value, action }), done)
  } catch (e) {
    confirmError.value = errorMessage(i18n, e)
  } finally {
    busy.value = false
  }
}

watch(() => [props.cluster, props.guest.type, props.guest.vmid], load)
onMounted(load)
defineExpose({ load })
</script>

<template>
  <section :aria-labelledby="`${id}-title`" class="flex flex-col gap-3">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <h2 :id="`${id}-title`" class="text-lg font-semibold">{{ t('proxmox.snapshots.title') }}</h2>
      <BaseButton
        v-if="canWrite && !guest.template"
        variant="secondary"
        size="sm"
        :disabled="!!guest.lock"
        @click="createDialog?.ask(cluster, guest)"
      >
        {{ t('proxmox.snapshots.create') }}
      </BaseButton>
    </div>
    <p
      v-if="error"
      role="alert"
      class="rounded-md border border-danger px-3 py-2 text-sm text-danger"
    >
      {{ error }}
    </p>
    <DataTable
      system="proxmox"
      :columns="columns"
      :rows="snapshots"
      :row-key="(s: Snapshot) => s.name"
      :caption="t('proxmox.snapshots.title')"
      :loading="loading"
      :empty="t('proxmox.snapshots.none')"
    >
      <template #cell-name="{ row }">
        <span class="font-mono">{{ (row as Snapshot).name }}</span>
        <span
          v-if="(row as Snapshot).current"
          class="ml-2 rounded-sm border border-border px-1.5 py-0.5 text-xs"
        >
          {{ t('proxmox.snapshots.current') }}
        </span>
        <span v-if="(row as Snapshot).ram" class="ml-2 text-xs text-fg-muted">
          {{ t('proxmox.snapshots.withRam') }}
        </span>
      </template>
      <template #cell-time="{ row }">
        {{ (row as Snapshot).time ? d(new Date((row as Snapshot).time!), 'long') : '' }}
      </template>
      <template #cell-description="{ row }">
        <span class="whitespace-pre-wrap">{{ (row as Snapshot).description }}</span>
      </template>
      <template #cell-actions="{ row }">
        <div
          class="flex gap-1.5"
          role="group"
          :aria-label="t('proxmox.hardware.actionsFor', { item: (row as Snapshot).name })"
        >
          <IconButton
            icon="restore"
            :label="t('proxmox.snapshots.rollback')"
            :disabled="!!guest.lock"
            @click="ask('rollback', row as Snapshot)"
          />
          <IconButton
            icon="delete"
            :label="t('proxmox.snapshots.delete')"
            variant="danger"
            :disabled="!!guest.lock"
            @click="ask('delete', row as Snapshot)"
          />
        </div>
      </template>
    </DataTable>

    <SnapshotDialog ref="createDialog" @done="done" />
    <BaseModal
      v-model:open="confirmOpen"
      :title="
        pending?.kind === 'rollback'
          ? t('proxmox.snapshots.rollback')
          : t('proxmox.snapshots.delete')
      "
    >
      <form :id="`${id}-confirm`" class="flex flex-col gap-3" @submit.prevent="confirmed">
        <p v-if="pending">
          {{
            t(
              pending.kind === 'rollback'
                ? 'proxmox.snapshots.rollbackText'
                : 'proxmox.snapshots.deleteText',
              { name: label, snapshot: pending.snapshot.name },
            )
          }}
        </p>
        <label
          v-if="pending?.kind === 'rollback' && !pending.snapshot.ram"
          class="flex items-center gap-2 text-sm"
        >
          <input v-model="start" type="checkbox" class="size-4" />
          {{ t('proxmox.snapshots.startAfter') }}
        </label>
        <p v-if="confirmError" role="alert" class="text-sm text-danger">{{ confirmError }}</p>
      </form>
      <template #footer>
        <BaseButton variant="ghost" @click="confirmOpen = false">{{
          t('common.cancel')
        }}</BaseButton>
        <BaseButton variant="danger" type="submit" :form="`${id}-confirm`" :loading="busy">
          {{
            pending?.kind === 'rollback'
              ? t('proxmox.snapshots.rollback')
              : t('proxmox.snapshots.delete')
          }}
        </BaseButton>
      </template>
    </BaseModal>
  </section>
</template>
