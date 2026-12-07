<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script setup lang="ts">
import { computed, ref, useId } from 'vue'
import { useI18n } from 'vue-i18n'

import { api, unwrap } from '@/api/client'
import { errorMessage } from '@/api/errors'
import BaseButton from '@/components/ui/BaseButton.vue'
import BaseModal from '@/components/ui/BaseModal.vue'
import BaseSelect from '@/components/ui/BaseSelect.vue'
import {
  BACKUP_MODES,
  BACKUP_TASK_MS,
  DEFAULT_NOTES,
  useTaskFollower,
  validNotes,
  type BackupMode,
} from '@/proxmox/backups'
import { formatBytes, type Guest } from '@/proxmox/guests'

/** Backs up a guest; "done" is emitted when the backup task has finished. */
const emit = defineEmits<{ done: [] }>()

type Target = Pick<Guest, 'type' | 'vmid' | 'name'>

const i18n = useI18n()
const { t, locale } = i18n
const id = useId()
const follow = useTaskFollower()

const open = ref(false)
const loading = ref(false)
const busy = ref(false)
const error = ref('')
const cluster = ref('')
const guest = ref<Target | null>(null)
const storages = ref<{ name: string; avail: number; total: number }[]>([])
const storage = ref('')
const mode = ref<BackupMode>('snapshot')
const notes = ref(DEFAULT_NOTES)
const protect = ref(false)

const storageOptions = computed(() =>
  storages.value.map((s) => ({
    value: s.name,
    label: s.total
      ? t('proxmox.backups.storageFree', {
          name: s.name,
          free: formatBytes(s.avail, locale.value),
        })
      : s.name,
  })),
)
const modeOptions = computed(() =>
  BACKUP_MODES.map((m) => ({ value: m, label: t(`proxmox.backups.modes.${m}`) })),
)
const notesError = computed(() =>
  validNotes(notes.value) ? '' : t('proxmox.backups.notesInvalid'),
)

async function ask(c: string, g: Target) {
  cluster.value = c
  guest.value = g
  mode.value = 'snapshot'
  notes.value = DEFAULT_NOTES
  protect.value = false
  error.value = ''
  storages.value = []
  open.value = true
  loading.value = true
  try {
    const l = await unwrap(
      api.GET('/api/v1/proxmox/clusters/{cluster}/guests/{type}/{vmid}/backups', {
        params: { path: { cluster: c, type: g.type, vmid: g.vmid } },
      }),
    )
    storages.value = l.storages
    if (!l.storages.some((s) => s.name === storage.value)) storage.value = l.storages[0]?.name ?? ''
    if (!l.storages.length) error.value = t('proxmox.backups.noStorages')
  } catch (e) {
    error.value = errorMessage(i18n, e)
  } finally {
    loading.value = false
  }
}

async function save() {
  const g = guest.value
  if (!g || !storage.value || notesError.value) return
  busy.value = true
  error.value = ''
  try {
    const res = await unwrap(
      api.POST('/api/v1/proxmox/clusters/{cluster}/guests/{type}/{vmid}/backups', {
        params: { path: { cluster: cluster.value, type: g.type, vmid: g.vmid } },
        body: {
          storage: storage.value,
          mode: mode.value,
          notes: notes.value,
          protected: protect.value,
        },
      }),
    )
    open.value = false
    const label = t('proxmox.taskLabel', {
      name: `${g.name} (${g.vmid})`,
      action: t('proxmox.backups.taskCreate', { storage: storage.value }),
    })
    follow(cluster.value, res.upid, label, () => emit('done'), BACKUP_TASK_MS)
  } catch (e) {
    error.value = errorMessage(i18n, e)
  } finally {
    busy.value = false
  }
}

defineExpose({ ask })
</script>

<template>
  <BaseModal v-model:open="open" :title="t('proxmox.backups.create')">
    <form :id="`${id}-form`" class="flex flex-col gap-3" @submit.prevent="save">
      <p v-if="guest" class="text-sm text-fg-muted">
        {{ t('proxmox.backups.createText', { name: `${guest.name} (${guest.vmid})` }) }}
      </p>
      <p v-if="loading" class="text-sm text-fg-muted">{{ t('common.loading') }}</p>
      <template v-else-if="storages.length">
        <BaseSelect
          v-model="storage"
          :label="t('proxmox.backups.storage')"
          :options="storageOptions"
        />
        <BaseSelect v-model="mode" :label="t('proxmox.backups.mode')" :options="modeOptions" />
        <p class="-mt-2 text-xs text-fg-muted">{{ t(`proxmox.backups.modeHints.${mode}`) }}</p>
        <div class="flex flex-col gap-1">
          <label :for="`${id}-notes`" class="text-sm font-medium">
            {{ t('proxmox.backups.notes') }}
          </label>
          <textarea
            :id="`${id}-notes`"
            v-model="notes"
            rows="2"
            maxlength="1024"
            class="rounded-md border border-border bg-surface px-3 py-2 text-fg"
            :aria-invalid="!!notesError"
            :aria-describedby="`${id}-notes-hint`"
          />
          <p
            :id="`${id}-notes-hint`"
            class="text-xs"
            :class="notesError ? 'text-danger' : 'text-fg-muted'"
          >
            {{ notesError || t('proxmox.backups.notesHint') }}
          </p>
        </div>
        <label class="flex items-center gap-2 text-sm">
          <input v-model="protect" type="checkbox" class="size-4" />
          {{ t('proxmox.backups.protect') }}
        </label>
      </template>
      <p v-if="error" role="alert" class="text-sm text-danger">{{ error }}</p>
    </form>
    <template #footer>
      <BaseButton variant="ghost" @click="open = false">{{ t('common.cancel') }}</BaseButton>
      <BaseButton
        type="submit"
        :form="`${id}-form`"
        :loading="busy"
        :disabled="loading || !storage || !!notesError"
      >
        {{ t('proxmox.backups.start') }}
      </BaseButton>
    </template>
  </BaseModal>
</template>
