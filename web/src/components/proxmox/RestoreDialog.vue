<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script setup lang="ts">
import { computed, ref, useId } from 'vue'
import { useI18n } from 'vue-i18n'

import { api, unwrap } from '@/api/client'
import { errorMessage } from '@/api/errors'
import BaseButton from '@/components/ui/BaseButton.vue'
import BaseInput from '@/components/ui/BaseInput.vue'
import BaseModal from '@/components/ui/BaseModal.vue'
import BaseSelect from '@/components/ui/BaseSelect.vue'
import { BACKUP_TASK_MS, useTaskFollower, type Backup } from '@/proxmox/backups'
import type { Guest } from '@/proxmox/guests'

/**
 * Restores a backup over the guest (it must be stopped; the user types its name) or as a
 * new guest (with the provisioning rules of the cluster). "done" is emitted when the
 * restore task has finished.
 */
const emit = defineEmits<{ done: [] }>()

type Target = Pick<Guest, 'type' | 'vmid' | 'name' | 'status' | 'node'>

const i18n = useI18n()
const { t, d } = i18n
const id = useId()
const follow = useTaskFollower()

const open = ref(false)
const busy = ref(false)
const error = ref('')
const cluster = ref('')
const guest = ref<Target | null>(null)
const backup = ref<Backup | null>(null)
/** Whether the cluster can create guests (target "new"). */
const canCreate = ref(false)

const target = ref<'replace' | 'new'>('replace')
const confirm = ref('')
const storages = ref<string[]>([])
const storage = ref('')
const vmid = ref('')
const name = ref('')
const start = ref(false)

const guestLabel = computed(() => (guest.value ? `${guest.value.name} (${guest.value.vmid})` : ''))
const running = computed(() => guest.value?.status !== 'stopped')
const vmidError = computed(() =>
  vmid.value && !/^[1-9][0-9]{2,8}$/.test(vmid.value) ? t('proxmox.backups.vmidInvalid') : '',
)
const nameError = computed(() =>
  name.value && !/^[A-Za-z0-9]([A-Za-z0-9.-]{0,61}[A-Za-z0-9])?$/.test(name.value)
    ? t('proxmox.backups.restoreNameInvalid')
    : '',
)
const ready = computed(() =>
  target.value === 'replace'
    ? !running.value && confirm.value.trim() === guest.value?.name
    : !!storage.value && !vmidError.value && !nameError.value,
)

async function ask(c: string, g: Target, b: Backup, provisioning: boolean) {
  cluster.value = c
  guest.value = g
  backup.value = b
  canCreate.value = provisioning
  target.value = 'replace'
  confirm.value = ''
  vmid.value = ''
  name.value = ''
  start.value = false
  error.value = ''
  storages.value = []
  open.value = true
  if (!provisioning) return
  try {
    const o = await unwrap(
      api.GET('/api/v1/proxmox/clusters/{cluster}/provisioning', {
        params: { path: { cluster: c }, query: { node: g.node } },
      }),
    )
    storages.value = o.storages.map((s) => s.name)
    storage.value = storages.value.includes(o.defaults.storage)
      ? o.defaults.storage
      : (storages.value[0] ?? '')
  } catch (e) {
    error.value = errorMessage(i18n, e)
  }
}

async function save() {
  const g = guest.value
  const b = backup.value
  if (!g || !b || !ready.value) return
  busy.value = true
  error.value = ''
  try {
    const body =
      target.value === 'replace'
        ? { volume: b.volume, target: 'replace' as const, start: start.value }
        : {
            volume: b.volume,
            target: 'new' as const,
            storage: storage.value,
            vmid: vmid.value ? Number(vmid.value) : undefined,
            name: name.value || undefined,
            start: start.value,
          }
    const res = await unwrap(
      api.POST('/api/v1/proxmox/clusters/{cluster}/guests/{type}/{vmid}/backups/restore', {
        params: { path: { cluster: cluster.value, type: g.type, vmid: g.vmid } },
        body,
      }),
    )
    open.value = false
    const label = t('proxmox.taskLabel', {
      name: target.value === 'replace' ? guestLabel.value : `${name.value || g.name} (${res.vmid})`,
      action: t('proxmox.backups.taskRestore', { time: d(new Date(b.time), 'short') }),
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
  <BaseModal v-model:open="open" :title="t('proxmox.backups.restore')">
    <form :id="`${id}-form`" class="flex flex-col gap-3" @submit.prevent="save">
      <p v-if="backup">
        {{
          t('proxmox.backups.restoreText', {
            time: d(new Date(backup.time), 'long'),
            storage: backup.storage,
          })
        }}
      </p>
      <fieldset class="flex flex-col gap-2">
        <legend class="mb-1 text-sm font-medium">{{ t('proxmox.backups.restoreTarget') }}</legend>
        <label class="flex items-center gap-2 text-sm">
          <input v-model="target" type="radio" value="replace" class="size-4" />
          {{ t('proxmox.backups.targetReplace', { name: guestLabel }) }}
        </label>
        <label class="flex items-center gap-2 text-sm" :class="{ 'text-fg-muted': !canCreate }">
          <input v-model="target" type="radio" value="new" class="size-4" :disabled="!canCreate" />
          {{ t('proxmox.backups.targetNew') }}
        </label>
        <p v-if="!canCreate" class="text-xs text-fg-muted">
          {{ t('proxmox.backups.newDisabled') }}
        </p>
      </fieldset>

      <template v-if="target === 'replace'">
        <p
          role="note"
          class="rounded-md border border-danger px-3 py-2 text-sm"
          data-testid="restore-warning"
        >
          {{ t('proxmox.backups.replaceWarning', { name: guestLabel }) }}
        </p>
        <p v-if="running" class="text-sm text-danger">{{ t('proxmox.backups.stopFirst') }}</p>
        <BaseInput
          v-else
          v-model="confirm"
          :label="t('proxmox.delete.confirm', { name: guest?.name ?? '' })"
          autocomplete="off"
        />
      </template>
      <template v-else>
        <BaseSelect
          v-model="storage"
          :label="t('proxmox.backups.targetStorage')"
          :options="storages.map((s) => ({ value: s, label: s }))"
        />
        <BaseInput
          v-model="vmid"
          :label="t('proxmox.backups.newVmid')"
          :hint="t('proxmox.backups.newVmidHint')"
          :error="vmidError"
          inputmode="numeric"
          autocomplete="off"
        />
        <BaseInput
          v-model="name"
          :label="t('proxmox.backups.newName')"
          :hint="t('proxmox.backups.newNameHint')"
          :error="nameError"
          autocomplete="off"
        />
      </template>
      <label class="flex items-center gap-2 text-sm">
        <input v-model="start" type="checkbox" class="size-4" />
        {{ t('proxmox.backups.startAfter') }}
      </label>
      <p v-if="error" role="alert" class="text-sm text-danger">{{ error }}</p>
    </form>
    <template #footer>
      <BaseButton variant="ghost" @click="open = false">{{ t('common.cancel') }}</BaseButton>
      <BaseButton
        :variant="target === 'replace' ? 'danger' : 'primary'"
        type="submit"
        :form="`${id}-form`"
        :loading="busy"
        :disabled="!ready"
      >
        {{ t('proxmox.backups.restore') }}
      </BaseButton>
    </template>
  </BaseModal>
</template>
