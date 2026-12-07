<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script setup lang="ts">
import { computed, ref, useId } from 'vue'
import { useI18n } from 'vue-i18n'

import { api, unwrap } from '@/api/client'
import { errorMessage } from '@/api/errors'
import BaseButton from '@/components/ui/BaseButton.vue'
import BaseInput from '@/components/ui/BaseInput.vue'
import BaseModal from '@/components/ui/BaseModal.vue'
import { useTaskFollower, validSnapshotName } from '@/proxmox/backups'
import type { Guest } from '@/proxmox/guests'

/** Creates a snapshot of a guest; "done" is emitted when its task has finished. */
const emit = defineEmits<{ done: [] }>()

type Target = Pick<Guest, 'type' | 'vmid' | 'name' | 'status'>

const i18n = useI18n()
const { t } = i18n
const id = useId()
const follow = useTaskFollower()

const open = ref(false)
const busy = ref(false)
const error = ref('')
const cluster = ref('')
const guest = ref<Target | null>(null)
const name = ref('')
const description = ref('')
const ram = ref(false)

const nameError = computed(() =>
  name.value && !validSnapshotName(name.value) ? t('proxmox.snapshots.nameInvalid') : '',
)
const canRam = computed(() => guest.value?.type === 'qemu' && guest.value.status === 'running')

/** A default name like "snap_20261207_1030". */
function defaultName(): string {
  const d = new Date()
  const p = (n: number) => String(n).padStart(2, '0')
  return `snap_${d.getFullYear()}${p(d.getMonth() + 1)}${p(d.getDate())}_${p(d.getHours())}${p(d.getMinutes())}`
}

function ask(c: string, g: Target) {
  cluster.value = c
  guest.value = g
  name.value = defaultName()
  description.value = ''
  ram.value = false
  error.value = ''
  open.value = true
}

async function save() {
  const g = guest.value
  if (!g || !validSnapshotName(name.value)) return
  busy.value = true
  error.value = ''
  try {
    const res = await unwrap(
      api.POST('/api/v1/proxmox/clusters/{cluster}/guests/{type}/{vmid}/snapshots', {
        params: { path: { cluster: cluster.value, type: g.type, vmid: g.vmid } },
        body: { name: name.value, description: description.value, ram: canRam.value && ram.value },
      }),
    )
    open.value = false
    const label = t('proxmox.taskLabel', {
      name: `${g.name} (${g.vmid})`,
      action: t('proxmox.snapshots.taskCreate', { snapshot: name.value }),
    })
    follow(cluster.value, res.upid, label, () => emit('done'))
  } catch (e) {
    error.value = errorMessage(i18n, e)
  } finally {
    busy.value = false
  }
}

defineExpose({ ask })
</script>

<template>
  <BaseModal v-model:open="open" :title="t('proxmox.snapshots.create')">
    <form :id="`${id}-form`" class="flex flex-col gap-3" @submit.prevent="save">
      <p v-if="guest" class="text-sm text-fg-muted">
        {{ t('proxmox.snapshots.createText', { name: `${guest.name} (${guest.vmid})` }) }}
      </p>
      <BaseInput
        v-model="name"
        :label="t('proxmox.snapshots.name')"
        :error="nameError"
        :hint="t('proxmox.snapshots.nameHint')"
        autocomplete="off"
        required
      />
      <div class="flex flex-col gap-1">
        <label :for="`${id}-description`" class="text-sm font-medium">
          {{ t('proxmox.snapshots.description') }}
        </label>
        <textarea
          :id="`${id}-description`"
          v-model="description"
          rows="3"
          maxlength="8192"
          class="rounded-md border border-border bg-surface px-3 py-2 text-fg"
        />
      </div>
      <label v-if="canRam" class="flex items-center gap-2 text-sm">
        <input v-model="ram" type="checkbox" class="size-4" />
        {{ t('proxmox.snapshots.ram') }}
      </label>
      <p v-if="error" role="alert" class="text-sm text-danger">{{ error }}</p>
    </form>
    <template #footer>
      <BaseButton variant="ghost" @click="open = false">{{ t('common.cancel') }}</BaseButton>
      <BaseButton
        type="submit"
        :form="`${id}-form`"
        :loading="busy"
        :disabled="!validSnapshotName(name)"
      >
        {{ t('proxmox.snapshots.create') }}
      </BaseButton>
    </template>
  </BaseModal>
</template>
