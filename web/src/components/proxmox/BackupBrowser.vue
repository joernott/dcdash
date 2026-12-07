<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script setup lang="ts">
import { computed, onMounted, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'

import { api, unwrap } from '@/api/client'
import { errorMessage } from '@/api/errors'
import AppIcon from '@/components/ui/AppIcon.vue'
import BaseButton from '@/components/ui/BaseButton.vue'
import BaseSelect from '@/components/ui/BaseSelect.vue'
import IconButton from '@/components/ui/IconButton.vue'
import {
  ARCHIVE_FORMATS,
  backupArchiveUrl,
  backupFileUrl,
  isDirectory,
  startDownload,
  type ArchiveFormat,
  type Backup,
  type BackupFile,
  type GuestRef,
} from '@/proxmox/backups'
import { formatBytes } from '@/proxmox/guests'
import { systemStyle } from '@/systems'

/**
 * The content of a backup on a Proxmox Backup Server: directories open on click, files
 * download on click, and ticked entries download as an archive (console on the guest).
 */
const props = defineProps<{ guest: GuestRef; backup: Backup }>()
const emit = defineEmits<{ close: [] }>()

const i18n = useI18n()
const { t, d, locale } = i18n
const id = useId()

/** The opened directories, from the root ("" is the list of archives). */
const trail = ref<{ path: string; name: string }[]>([])
const entries = ref<BackupFile[]>([])
const loading = ref(false)
const error = ref('')
const selected = ref<string[]>([])
const format = ref<ArchiveFormat>('tar.gz')
const MAX_SELECTED = 500

const selectable = (f: BackupFile) => f.type === 'file' || isDirectory(f)
const allSelected = computed(
  () =>
    entries.value.some(selectable) &&
    entries.value.filter(selectable).every((f) => selected.value.includes(f.path)),
)
const formatOptions = ARCHIVE_FORMATS.map((f) => ({ value: f, label: f }))

async function open(path: string, name: string, depth: number) {
  loading.value = true
  error.value = ''
  try {
    const l = await unwrap(
      api.GET('/api/v1/proxmox/clusters/{cluster}/guests/{type}/{vmid}/backups/files', {
        params: {
          path: props.guest,
          query: { volume: props.backup.volume, ...(path ? { path } : {}) },
        },
      }),
    )
    entries.value = l.entries
    trail.value = [...trail.value.slice(0, depth), { path, name }]
    selected.value = []
  } catch (e) {
    error.value = errorMessage(i18n, e)
  } finally {
    loading.value = false
  }
}

function openRoot() {
  trail.value = []
  void open('', t('proxmox.backups.browserRoot'), 0)
}

function toggleAll() {
  selected.value = allSelected.value ? [] : entries.value.filter(selectable).map((f) => f.path)
}

function downloadArchive() {
  if (!selected.value.length) return
  startDownload(backupArchiveUrl(props.guest, props.backup.volume, selected.value, format.value))
}

function typeLabel(f: BackupFile): string {
  return t(`proxmox.backups.fileTypes.${f.type}`)
}

watch(() => props.backup.volume, openRoot)
onMounted(openRoot)
</script>

<template>
  <section
    :aria-labelledby="`${id}-title`"
    class="flex flex-col gap-3 rounded-md border border-border p-3"
    data-testid="backup-browser"
  >
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h3 :id="`${id}-title`" class="font-semibold">
        {{ t('proxmox.backups.browserTitle', { time: d(new Date(backup.time), 'long') }) }}
      </h3>
      <IconButton icon="close" :label="t('proxmox.backups.browserClose')" @click="emit('close')" />
    </div>

    <nav :aria-label="t('proxmox.backups.browserPath')" class="text-sm">
      <ol class="flex flex-wrap items-center gap-1">
        <li v-for="(x, i) in trail" :key="i" class="flex items-center gap-1">
          <span v-if="i > 0" aria-hidden="true" class="text-fg-muted">/</span>
          <button
            v-if="i < trail.length - 1"
            type="button"
            class="text-primary underline"
            @click="open(x.path, x.name, i)"
          >
            {{ x.name }}
          </button>
          <span v-else aria-current="location" class="font-medium">{{ x.name }}</span>
        </li>
      </ol>
    </nav>

    <p v-if="loading" role="status" class="text-sm text-fg-muted">
      {{ t('proxmox.backups.browserLoading') }}
    </p>
    <p
      v-if="error"
      role="alert"
      class="rounded-md border border-danger px-3 py-2 text-sm text-danger"
    >
      {{ error }}
    </p>

    <div
      v-if="!loading || entries.length"
      class="overflow-x-auto rounded-md border border-border"
      :style="systemStyle('proxmox')"
    >
      <table class="w-full text-left text-sm">
        <caption class="sr-only">
          {{
            t('proxmox.backups.browserCaption', { path: trail.map((x) => x.name).join('/') })
          }}
        </caption>
        <thead class="bg-surface-sunken text-fg-muted">
          <tr>
            <th scope="col" class="w-px px-3 py-2">
              <input
                type="checkbox"
                class="size-4"
                :checked="allSelected"
                :disabled="!entries.some(selectable)"
                :aria-label="t('proxmox.backups.selectAll')"
                @change="toggleAll"
              />
            </th>
            <th scope="col" class="px-3 py-2 font-medium">{{ t('proxmox.backups.fileName') }}</th>
            <th scope="col" class="px-3 py-2 font-medium">{{ t('proxmox.backups.fileType') }}</th>
            <th scope="col" class="px-3 py-2 text-right font-medium">
              {{ t('proxmox.backups.size') }}
            </th>
            <th scope="col" class="px-3 py-2 font-medium">{{ t('proxmox.backups.modified') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-if="!entries.length && !loading">
            <td colspan="5" class="px-3 py-6 text-center text-fg-muted">
              {{ t('proxmox.backups.browserEmpty') }}
            </td>
          </tr>
          <tr v-for="f in entries" :key="f.path" class="sys-row border-t border-border">
            <td class="px-3 py-1.5">
              <input
                v-if="selectable(f)"
                v-model="selected"
                type="checkbox"
                class="size-4"
                :value="f.path"
                :aria-label="t('proxmox.backups.select', { name: f.name })"
              />
            </td>
            <td class="px-3 py-1.5">
              <button
                v-if="isDirectory(f)"
                type="button"
                class="inline-flex items-center gap-2 text-primary underline"
                @click="open(f.path, f.name, trail.length)"
              >
                <AppIcon name="folder" />{{ f.name }}
              </button>
              <a
                v-else-if="f.type === 'file'"
                :href="backupFileUrl(guest, backup.volume, f.path)"
                download
                class="inline-flex items-center gap-2 text-primary underline"
              >
                <AppIcon name="file" />{{ f.name }}
              </a>
              <span v-else class="inline-flex items-center gap-2 text-fg-muted">
                <AppIcon name="file" />{{ f.name }}
              </span>
            </td>
            <td class="px-3 py-1.5 text-fg-muted">{{ typeLabel(f) }}</td>
            <td class="px-3 py-1.5 text-right tabular-nums">
              {{ f.type === 'file' ? formatBytes(f.size, locale) : '' }}
            </td>
            <td class="px-3 py-1.5 whitespace-nowrap">
              {{ f.mtime ? d(new Date(f.mtime), 'short') : '' }}
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <div class="flex flex-wrap items-end gap-3">
      <BaseSelect
        v-model="format"
        :label="t('proxmox.backups.format')"
        :options="formatOptions"
        compact
      />
      <BaseButton
        size="sm"
        :disabled="!selected.length || selected.length > MAX_SELECTED"
        @click="downloadArchive"
      >
        {{ t('proxmox.backups.downloadSelected', { n: selected.length }) }}
      </BaseButton>
      <span v-if="selected.length > MAX_SELECTED" class="text-sm text-danger">
        {{ t('proxmox.backups.tooMany', { n: MAX_SELECTED }) }}
      </span>
    </div>
  </section>
</template>
