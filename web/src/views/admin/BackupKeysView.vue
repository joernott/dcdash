<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'

import { api, unwrap } from '@/api/client'
import { errorMessage } from '@/api/errors'
import { PERMISSIONS } from '@/auth/permissions'
import {
  fileToBase64,
  formatFingerprint,
  keyState,
  type BackupKey,
  type FoundKey,
  type Recipient,
} from '@/backups/keys'
import BaseButton from '@/components/ui/BaseButton.vue'
import BaseInput from '@/components/ui/BaseInput.vue'
import BaseModal from '@/components/ui/BaseModal.vue'
import DataTable from '@/components/ui/DataTable.vue'
import IconButton from '@/components/ui/IconButton.vue'
import StatusBadge from '@/components/ui/StatusBadge.vue'
import { useSessionStore } from '@/stores/session'
import { useToastStore } from '@/stores/toast'

/**
 * /admin/backup-keys: the OpenPGP keyring the backups of switches and firewalls are encrypted
 * with (task 22.2). Lists the keys and the configured recipients; adds keys from a file or the
 * keyserver and deletes them.
 */
const session = useSessionStore()
const toast = useToastStore()
const i18n = useI18n()
const { t, d } = i18n

const keys = ref<BackupKey[]>([])
const recipients = ref<Recipient[]>([])
const keyserver = ref('')
const loading = ref(false)
const error = ref('')

const canWrite = computed(() => session.can(PERMISSIONS.backupKeysWrite))
/** The recipients that can't be used: the backups of their repository fail. */
const problems = computed(() => recipients.value.filter((r) => r.problem))

const columns = computed(() => [
  { key: 'key', label: t('backupKeys.key') },
  { key: 'algorithm', label: t('backupKeys.algorithm'), class: 'whitespace-nowrap' },
  { key: 'created', label: t('backupKeys.created'), class: 'whitespace-nowrap' },
  { key: 'expires', label: t('backupKeys.expires'), class: 'whitespace-nowrap' },
  { key: 'state', label: t('backupKeys.state') },
  { key: 'usedBy', label: t('backupKeys.usedBy') },
  ...(canWrite.value
    ? [{ key: 'actions', label: t('backupKeys.actions'), class: 'w-px whitespace-nowrap' }]
    : []),
])

const foundColumns = computed(() => [
  { key: 'key', label: t('backupKeys.key') },
  { key: 'algorithm', label: t('backupKeys.algorithm'), class: 'whitespace-nowrap' },
  { key: 'expires', label: t('backupKeys.expires'), class: 'whitespace-nowrap' },
  { key: 'state', label: t('backupKeys.state') },
  { key: 'actions', label: t('backupKeys.actions'), class: 'w-px whitespace-nowrap' },
])

async function load() {
  loading.value = true
  try {
    const res = await unwrap(api.GET('/api/v1/backups/keys'))
    keys.value = res.keys
    recipients.value = res.recipients
    keyserver.value = res.keyserver
    error.value = ''
  } catch (e) {
    error.value = errorMessage(i18n, e)
  } finally {
    loading.value = false
  }
}

function key(row: unknown): FoundKey {
  return row as FoundKey
}

/** The algorithm with the key size, if it has one: "RSA 4096". */
function algorithm(k: FoundKey): string {
  return k.bits ? `${k.algorithm} ${k.bits}` : k.algorithm
}

function used(row: unknown): string {
  const k = row as BackupKey
  return k.usedBy.map((r) => t(`backupKeys.repositories.${r}`)).join(', ') || '–'
}

function badge(k: FoundKey): 'ok' | 'warning' | 'error' {
  const s = keyState(k)
  return s === 'ok' ? 'ok' : s === 'revoked' ? 'error' : 'warning'
}

function date(s: string | undefined): string {
  return s ? d(new Date(s), 'short') : t('backupKeys.never')
}

/** Toasts the added keys. */
function added(res: { added: { userIds: string[]; fingerprint: string; replaced: boolean }[] }) {
  for (const k of res.added) {
    const name = k.userIds[0] ?? formatFingerprint(k.fingerprint)
    toast.success(t(k.replaced ? 'backupKeys.replaced' : 'backupKeys.added', { name }))
  }
}

// Upload.
const fileInput = ref<HTMLInputElement | null>(null)
const uploading = ref(false)

async function upload() {
  const file = fileInput.value?.files?.[0]
  if (!file) return
  uploading.value = true
  try {
    const data = await fileToBase64(file)
    added(await unwrap(api.POST('/api/v1/backups/keys', { body: { data } })))
    if (fileInput.value) fileInput.value.value = ''
    await load()
  } catch (e) {
    toast.error(errorMessage(i18n, e))
  } finally {
    uploading.value = false
  }
}

// Keyserver.
const query = ref('')
const searching = ref(false)
const found = ref<FoundKey[] | null>(null)
const adding = ref('')

async function search() {
  if (!query.value.trim()) return
  searching.value = true
  try {
    const res = await unwrap(
      api.POST('/api/v1/backups/keys/search', { body: { query: query.value.trim() } }),
    )
    found.value = res.keys
  } catch (e) {
    found.value = null
    toast.error(errorMessage(i18n, e))
  } finally {
    searching.value = false
  }
}

async function addFound(k: FoundKey) {
  adding.value = k.fingerprint
  try {
    added(
      await unwrap(
        api.POST('/api/v1/backups/keys/keyserver', { body: { fingerprint: k.fingerprint } }),
      ),
    )
    await load()
  } catch (e) {
    toast.error(errorMessage(i18n, e))
  } finally {
    adding.value = ''
  }
}

function inKeyring(fp: string): boolean {
  return keys.value.some((k) => k.fingerprint === fp)
}

// Delete.
const doomed = ref<BackupKey | null>(null)
const confirmOpen = ref(false)
const deleting = ref(false)

function askDelete(row: unknown) {
  doomed.value = row as BackupKey
  confirmOpen.value = true
}

async function remove() {
  const k = doomed.value
  if (!k) return
  deleting.value = true
  try {
    await unwrap(
      api.DELETE('/api/v1/backups/keys/{fingerprint}', {
        params: { path: { fingerprint: k.fingerprint } },
      }),
    )
    toast.success(t('backupKeys.deleted', { name: k.userIds[0] ?? k.fingerprint }))
    confirmOpen.value = false
    await load()
  } catch (e) {
    toast.error(errorMessage(i18n, e))
  } finally {
    deleting.value = false
  }
}

onMounted(load)
</script>

<template>
  <div class="flex flex-col gap-6">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <h1 class="text-2xl font-semibold">{{ t('nav.backupKeys') }}</h1>
      <IconButton
        icon="refresh"
        :label="t('home.refresh')"
        size="md"
        :loading="loading"
        @click="load"
      />
    </div>
    <p class="max-w-3xl text-sm text-fg-muted">{{ t('backupKeys.hint') }}</p>

    <p
      v-if="error"
      role="alert"
      class="rounded-md border border-danger px-3 py-2 text-sm text-danger"
    >
      {{ error }}
    </p>

    <section
      v-if="problems.length"
      class="flex flex-col gap-1 rounded-md border border-warning px-3 py-2 text-sm"
      role="status"
      :aria-label="t('backupKeys.problemsTitle')"
    >
      <h2 class="font-semibold text-warning">{{ t('backupKeys.problemsTitle') }}</h2>
      <p v-for="r in problems" :key="`${r.repository}|${r.fingerprint}`" data-problem>
        {{
          t(`backupKeys.problems.${r.problem}`, {
            repository: t(`backupKeys.repositories.${r.repository}`),
            fingerprint: formatFingerprint(r.fingerprint),
          })
        }}
      </p>
    </section>

    <DataTable
      :columns="columns"
      :rows="keys"
      :row-key="(r) => key(r).fingerprint"
      :loading="loading && keys.length === 0"
      :caption="t('nav.backupKeys')"
      :empty="t('backupKeys.empty')"
    >
      <template #cell-key="{ row }">
        <div v-for="u in key(row).userIds" :key="u">{{ u }}</div>
        <div class="font-mono text-xs whitespace-pre text-fg-muted">
          {{ formatFingerprint(key(row).fingerprint) }}
        </div>
      </template>
      <template #cell-algorithm="{ row }">
        {{ algorithm(key(row)) }}
      </template>
      <template #cell-created="{ row }">{{ date(key(row).created) }}</template>
      <template #cell-expires="{ row }">{{ date(key(row).expires) }}</template>
      <template #cell-state="{ row }">
        <StatusBadge
          :status="badge(key(row))"
          :label="t(`backupKeys.states.${keyState(key(row))}`)"
        />
      </template>
      <template #cell-usedBy="{ row }">{{ used(row) }}</template>
      <template #cell-actions="{ row }">
        <IconButton
          icon="delete"
          variant="ghost"
          tone="danger"
          :label="t('backupKeys.delete', { name: key(row).userIds[0] ?? key(row).fingerprint })"
          :disabled="(row as BackupKey).usedBy.length > 0"
          @click="askDelete(row)"
        />
      </template>
    </DataTable>

    <section
      v-if="canWrite"
      class="flex flex-col gap-5 rounded-lg border border-border bg-surface-raised p-5"
      aria-labelledby="add-keys"
    >
      <h2 id="add-keys" class="text-lg font-semibold">{{ t('backupKeys.addTitle') }}</h2>

      <form class="flex flex-wrap items-end gap-3" @submit.prevent="upload">
        <div class="flex flex-col gap-1">
          <label for="key-file" class="text-sm font-medium">{{ t('backupKeys.file') }}</label>
          <input
            id="key-file"
            ref="fileInput"
            type="file"
            accept=".asc,.gpg,.pgp,.key,.pub,application/pgp-keys"
            aria-describedby="key-file-hint"
            class="text-sm file:mr-3 file:rounded-md file:border file:border-border file:bg-surface file:px-3 file:py-1.5 file:text-fg"
          />
          <span id="key-file-hint" class="text-xs text-fg-muted">{{
            t('backupKeys.fileHint')
          }}</span>
        </div>
        <BaseButton type="submit" variant="primary" :loading="uploading">
          {{ t('backupKeys.upload') }}
        </BaseButton>
      </form>

      <div class="flex flex-col gap-3">
        <form v-if="keyserver" class="flex flex-wrap items-end gap-3" @submit.prevent="search">
          <BaseInput
            v-model="query"
            :label="t('backupKeys.search')"
            :hint="t('backupKeys.searchHint', { keyserver })"
            class="min-w-80"
          />
          <BaseButton type="submit" variant="secondary" :loading="searching">
            {{ t('backupKeys.searchButton') }}
          </BaseButton>
        </form>
        <p v-else class="text-sm text-fg-muted">{{ t('backupKeys.noKeyserver') }}</p>
        <template v-if="found">
          <p v-if="found.length === 0" class="text-sm" role="status">
            {{ t('backupKeys.notFound') }}
          </p>
          <template v-else>
            <p class="text-sm text-warning">{{ t('backupKeys.checkFingerprint') }}</p>
            <DataTable
              :columns="foundColumns"
              :rows="found"
              :row-key="(r) => key(r).fingerprint"
              :caption="t('backupKeys.found')"
            >
              <template #cell-key="{ row }">
                <div v-for="u in key(row).userIds" :key="u">{{ u }}</div>
                <div class="font-mono text-xs whitespace-pre text-fg-muted">
                  {{ formatFingerprint(key(row).fingerprint) }}
                </div>
              </template>
              <template #cell-algorithm="{ row }">
                {{ algorithm(key(row)) }}
              </template>
              <template #cell-expires="{ row }">{{ date(key(row).expires) }}</template>
              <template #cell-state="{ row }">
                <StatusBadge
                  :status="badge(key(row))"
                  :label="t(`backupKeys.states.${keyState(key(row))}`)"
                />
              </template>
              <template #cell-actions="{ row }">
                <BaseButton
                  size="sm"
                  variant="secondary"
                  :loading="adding === key(row).fingerprint"
                  @click="addFound(key(row))"
                >
                  {{
                    inKeyring(key(row).fingerprint) ? t('backupKeys.update') : t('backupKeys.add')
                  }}
                </BaseButton>
              </template>
            </DataTable>
          </template>
        </template>
      </div>
    </section>

    <BaseModal v-model:open="confirmOpen" :title="t('backupKeys.deleteTitle')">
      <p>
        {{
          t('backupKeys.deleteText', {
            name: doomed?.userIds[0] ?? '',
            fingerprint: formatFingerprint(doomed?.fingerprint ?? ''),
          })
        }}
      </p>
      <template #footer>
        <BaseButton variant="ghost" @click="confirmOpen = false">{{
          t('common.cancel')
        }}</BaseButton>
        <BaseButton variant="danger" :loading="deleting" @click="remove">{{
          t('backupKeys.deleteButton')
        }}</BaseButton>
      </template>
    </BaseModal>
  </div>
</template>
