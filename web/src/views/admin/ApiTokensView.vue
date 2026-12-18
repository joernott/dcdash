<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'

import { api, unwrap } from '@/api/client'
import { errorMessage } from '@/api/errors'
import type { components } from '@/api/schema'
import BaseButton from '@/components/ui/BaseButton.vue'
import BaseInput from '@/components/ui/BaseInput.vue'
import BaseModal from '@/components/ui/BaseModal.vue'
import BaseSelect from '@/components/ui/BaseSelect.vue'
import DataTable from '@/components/ui/DataTable.vue'
import IconButton from '@/components/ui/IconButton.vue'
import StatusBadge from '@/components/ui/StatusBadge.vue'
import { useToastStore } from '@/stores/toast'
import { localized } from '@/workflows/workflows'

type ApiToken = components['schemas']['APIToken']

/**
 * /admin/api-tokens (root only, tasks 27.3 and 29.1): the API tokens that use the REST API
 * and start workflows with POST /api/v1/workflows/{name}/start. Lists, creates (the secret is
 * shown once) and revokes them.
 */
const toast = useToastStore()
const i18n = useI18n()
const { t, d, locale } = i18n

const tokens = ref<ApiToken[]>([])
const roles = ref<string[]>([])
const workflows = ref<{ name: string; title: string }[]>([])
const loading = ref(false)
const error = ref('')

const columns = computed(() => [
  { key: 'name', label: t('apiTokens.name') },
  { key: 'role', label: t('apiTokens.role') },
  { key: 'api', label: t('apiTokens.api') },
  { key: 'workflows', label: t('apiTokens.workflows') },
  { key: 'expires', label: t('apiTokens.expires'), class: 'whitespace-nowrap' },
  { key: 'lastUsed', label: t('apiTokens.lastUsed'), class: 'whitespace-nowrap' },
  { key: 'state', label: t('apiTokens.state') },
  { key: 'actions', label: t('apiTokens.actions'), class: 'w-px whitespace-nowrap' },
])

async function load() {
  loading.value = true
  try {
    const [list, defs] = await Promise.all([
      unwrap(api.GET('/api/v1/admin/api-tokens')),
      unwrap(api.GET('/api/v1/workflows')),
    ])
    tokens.value = list.tokens
    roles.value = list.roles
    workflows.value = defs.map((w) => ({
      name: w.name,
      title: localized(w.title, locale.value, w.name),
    }))
    if (!role.value && roles.value.length) role.value = roles.value[0]!
    error.value = ''
  } catch (e) {
    error.value = errorMessage(i18n, e)
  } finally {
    loading.value = false
  }
}

function token(row: unknown): ApiToken {
  return row as ApiToken
}

type State = 'valid' | 'revoked' | 'expired'

function state(k: ApiToken): State {
  if (k.revoked) return 'revoked'
  return new Date(k.expires).getTime() <= Date.now() ? 'expired' : 'valid'
}

function date(s: string | undefined): string {
  return s ? d(new Date(s), 'short') : t('apiTokens.never')
}

// Create.
const name = ref('')
const role = ref('')
const chosen = ref<string[]>([])
const apiAccess = ref(false)
const days = ref('90')
const creating = ref(false)
const secret = ref('')
const secretFor = ref('')
const secretOpen = ref(false)

const roleOptions = computed(() => roles.value.map((r) => ({ value: r, label: r })))

async function create() {
  creating.value = true
  try {
    const res = await unwrap(
      api.POST('/api/v1/admin/api-tokens', {
        body: {
          name: name.value.trim(),
          role: role.value,
          workflows: chosen.value,
          api: apiAccess.value,
          days: Number(days.value) || 0,
        },
      }),
    )
    secret.value = res.secret
    secretFor.value = res.token.name
    secretOpen.value = true
    name.value = ''
    chosen.value = []
    apiAccess.value = false
    await load()
  } catch (e) {
    toast.error(errorMessage(i18n, e))
  } finally {
    creating.value = false
  }
}

async function copySecret() {
  try {
    await navigator.clipboard.writeText(secret.value)
    toast.success(t('apiTokens.copied'))
  } catch {
    toast.error(t('apiTokens.copyFailed'))
  }
}

function closeSecret() {
  secretOpen.value = false
  secret.value = ''
}

// Revoke.
const doomed = ref<ApiToken | null>(null)
const confirmOpen = ref(false)
const revoking = ref(false)

function askRevoke(row: unknown) {
  doomed.value = token(row)
  confirmOpen.value = true
}

async function revoke() {
  const k = doomed.value
  if (!k) return
  revoking.value = true
  try {
    await unwrap(api.DELETE('/api/v1/admin/api-tokens/{id}', { params: { path: { id: k.id } } }))
    toast.success(t('apiTokens.revoked', { name: k.name }))
    confirmOpen.value = false
    await load()
  } catch (e) {
    toast.error(errorMessage(i18n, e))
  } finally {
    revoking.value = false
  }
}

onMounted(load)
</script>

<template>
  <div class="flex flex-col gap-6">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <h1 class="text-2xl font-semibold">{{ t('nav.apiTokens') }}</h1>
      <IconButton
        icon="refresh"
        :label="t('home.refresh')"
        size="md"
        :loading="loading"
        @click="load"
      />
    </div>
    <p class="max-w-3xl text-sm text-fg-muted">{{ t('apiTokens.hint') }}</p>

    <p
      v-if="error"
      role="alert"
      class="rounded-md border border-danger px-3 py-2 text-sm text-danger"
    >
      {{ error }}
    </p>

    <DataTable
      :columns="columns"
      :rows="tokens"
      :row-key="(r) => token(r).id"
      :loading="loading && tokens.length === 0"
      :caption="t('nav.apiTokens')"
      :empty="t('apiTokens.empty')"
    >
      <template #cell-name="{ row }">
        <div>{{ token(row).name }}</div>
        <div class="text-xs text-fg-muted">
          {{
            t('apiTokens.createdBy', {
              user: token(row).createdBy,
              date: date(token(row).created),
            })
          }}
        </div>
      </template>
      <template #cell-api="{ row }">
        <StatusBadge v-if="token(row).api" status="ok" :label="t('apiTokens.apiYes')" />
      </template>
      <template #cell-workflows="{ row }">{{ token(row).workflows.join(', ') }}</template>
      <template #cell-expires="{ row }">{{ date(token(row).expires) }}</template>
      <template #cell-lastUsed="{ row }">{{ date(token(row).lastUsed) }}</template>
      <template #cell-state="{ row }">
        <StatusBadge
          :status="state(token(row)) === 'valid' ? 'ok' : 'error'"
          :label="t(`apiTokens.states.${state(token(row))}`)"
        />
      </template>
      <template #cell-actions="{ row }">
        <IconButton
          v-if="!token(row).revoked"
          icon="delete"
          variant="ghost"
          tone="danger"
          :label="t('apiTokens.revoke', { name: token(row).name })"
          @click="askRevoke(row)"
        />
      </template>
    </DataTable>

    <section
      class="flex flex-col gap-4 rounded-lg border border-border bg-surface-raised p-5"
      aria-labelledby="create-token"
    >
      <h2 id="create-token" class="text-lg font-semibold">{{ t('apiTokens.createTitle') }}</h2>
      <p v-if="roles.length === 0" class="text-sm text-fg-muted">{{ t('apiTokens.noRoles') }}</p>
      <form v-else class="flex flex-col gap-4" @submit.prevent="create">
        <div class="flex flex-wrap items-end gap-3">
          <BaseInput
            v-model="name"
            :label="t('apiTokens.name')"
            :hint="t('apiTokens.nameHint')"
            required
            class="min-w-60"
          />
          <BaseSelect v-model="role" :label="t('apiTokens.role')" :options="roleOptions" />
          <BaseInput
            v-model="days"
            type="number"
            inputmode="numeric"
            :label="t('apiTokens.days')"
            :hint="t('apiTokens.daysHint')"
            class="w-40"
          />
        </div>
        <label class="flex cursor-pointer items-start gap-2 text-sm" data-api>
          <input v-model="apiAccess" type="checkbox" class="mt-0.5 size-4 accent-primary" />
          <span>
            <span class="font-medium">{{ t('apiTokens.apiLabel') }}</span>
            <span class="block text-fg-muted">{{ t('apiTokens.apiHint') }}</span>
          </span>
        </label>
        <fieldset class="flex flex-col gap-1">
          <legend class="mb-1 text-sm font-medium">{{ t('apiTokens.workflows') }}</legend>
          <p v-if="workflows.length === 0" class="text-sm text-fg-muted">
            {{ t('apiTokens.noWorkflows') }}
          </p>
          <p v-else class="text-sm text-fg-muted">{{ t('apiTokens.workflowsHint') }}</p>
          <label
            v-for="w in workflows"
            :key="w.name"
            class="flex cursor-pointer items-center gap-2 rounded-md px-2 py-1 text-sm hover:bg-surface-sunken"
            data-workflow
          >
            <input v-model="chosen" type="checkbox" :value="w.name" class="size-4 accent-primary" />
            <span>{{ w.title }}</span>
            <span class="font-mono text-xs text-fg-muted">{{ w.name }}</span>
          </label>
        </fieldset>
        <div>
          <BaseButton
            type="submit"
            variant="primary"
            :loading="creating"
            :disabled="!name.trim() || (chosen.length === 0 && !apiAccess)"
          >
            {{ t('apiTokens.create') }}
          </BaseButton>
        </div>
      </form>
    </section>

    <BaseModal
      :open="secretOpen"
      :title="t('apiTokens.secretTitle', { name: secretFor })"
      @update:open="(v: boolean) => !v && closeSecret()"
    >
      <p class="text-sm text-warning">{{ t('apiTokens.secretHint') }}</p>
      <code
        class="mt-3 block rounded-md border border-border bg-surface px-3 py-2 font-mono text-sm break-all"
        data-secret
        >{{ secret }}</code
      >
      <template #footer>
        <BaseButton variant="secondary" @click="copySecret">{{ t('apiTokens.copy') }}</BaseButton>
        <BaseButton variant="primary" @click="closeSecret">{{ t('apiTokens.done') }}</BaseButton>
      </template>
    </BaseModal>

    <BaseModal v-model:open="confirmOpen" :title="t('apiTokens.revokeTitle')">
      <p>{{ t('apiTokens.revokeText', { name: doomed?.name ?? '' }) }}</p>
      <template #footer>
        <BaseButton variant="ghost" @click="confirmOpen = false">{{
          t('common.cancel')
        }}</BaseButton>
        <BaseButton variant="danger" :loading="revoking" @click="revoke">{{
          t('apiTokens.revokeButton')
        }}</BaseButton>
      </template>
    </BaseModal>
  </div>
</template>
