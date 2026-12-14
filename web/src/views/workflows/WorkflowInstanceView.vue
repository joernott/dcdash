<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink, useRoute } from 'vue-router'

import { api, unwrap, type Schemas } from '@/api/client'
import { errorMessage } from '@/api/errors'
import AppIcon from '@/components/ui/AppIcon.vue'
import BaseButton from '@/components/ui/BaseButton.vue'
import BaseModal from '@/components/ui/BaseModal.vue'
import DataTable from '@/components/ui/DataTable.vue'
import StatusBadge from '@/components/ui/StatusBadge.vue'
import WorkflowDiagram from '@/components/workflows/WorkflowDiagram.vue'
import { useSessionStore } from '@/stores/session'
import { useToastStore } from '@/stores/toast'
import { elementStates } from '@/workflows/diagram'
import { ended, localized, stateStatus } from '@/workflows/workflows'

type Detail = Schemas['WorkflowInstanceDetail']
type Token = Schemas['WorkflowToken']
type Completion = Schemas['WorkflowCompletion']
type Entry = Schemas['WorkflowHistoryEntry']

/** How often a running instance is reloaded. */
const REFRESH_MS = 3000

const i18n = useI18n()
const { t, d, locale } = i18n
const route = useRoute()
const toast = useToastStore()
const session = useSessionStore()

const id = computed(() => String(route.params.id))
const detail = ref<Detail | null>(null)
const error = ref('')
const busy = ref('')
const confirmCancel = ref(false)
let timer: ReturnType<typeof setTimeout> | undefined

const inst = computed(() => detail.value?.instance)
const title = computed(() =>
  localized(detail.value?.title, locale.value, inst.value?.workflow ?? ''),
)
const isEnded = computed(() => !!inst.value && ended(inst.value))
/** User tasks wait for the user who started the instance. */
const isMine = computed(() => inst.value?.starter.username === session.info?.user.username)
const history = computed(() => [...(detail.value?.history ?? [])].reverse())
/** The state of the elements for the diagram (task 26.4). */
const states = computed(() =>
  elementStates(detail.value?.tokens ?? [], detail.value?.history ?? []),
)

const tokenColumns = computed(() => [
  { key: 'element', label: t('workflows.columns.element') },
  { key: 'state', label: t('workflows.columns.state') },
  { key: 'detail', label: t('workflows.columns.detail') },
])
const completionColumns = computed(() => [
  { key: 'seq', label: '#', class: 'w-px' },
  { key: 'element', label: t('workflows.columns.element') },
  { key: 'action', label: t('workflows.columns.action') },
  { key: 'compensated', label: t('workflows.columns.compensated') },
])
const historyColumns = computed(() => [
  { key: 'time', label: t('workflows.columns.time') },
  { key: 'element', label: t('workflows.columns.element') },
  { key: 'event', label: t('workflows.columns.event') },
  { key: 'message', label: t('workflows.columns.message') },
])

/** The name of an element in the language of the UI; empty if it has none. */
function elementName(id: string): string {
  return localized(detail.value?.elements?.[id]?.name, locale.value)
}

function json(v: unknown): string {
  return JSON.stringify(v ?? {}, null, 2)
}

function schedule() {
  clearTimeout(timer)
  if (detail.value && !isEnded.value) timer = setTimeout(() => void load(), REFRESH_MS)
}

async function load() {
  try {
    detail.value = await unwrap(
      api.GET('/api/v1/workflow-instances/{id}', { params: { path: { id: id.value } } }),
    )
    error.value = ''
  } catch (e) {
    detail.value = null
    error.value = errorMessage(i18n, e)
  }
  schedule()
}

async function operate(op: 'retry' | 'cancel') {
  busy.value = op
  confirmCancel.value = false
  try {
    const path =
      op === 'retry'
        ? ('/api/v1/workflow-instances/{id}/retry' as const)
        : ('/api/v1/workflow-instances/{id}/cancel' as const)
    await unwrap(api.POST(path, { params: { path: { id: id.value } } }))
    toast.success(t(op === 'retry' ? 'workflows.retried' : 'workflows.canceled'))
  } catch (e) {
    toast.error(errorMessage(i18n, e))
  } finally {
    busy.value = ''
  }
  await load()
}

function tokenDetail(tok: Token): string {
  if (tok.error) return `${tok.error.code}: ${tok.error.message}`
  if (tok.progress) return tok.progress
  if (tok.due) return t('workflows.due', { time: d(new Date(tok.due), 'long') })
  return ''
}

watch(id, () => void load(), { immediate: true })
onUnmounted(() => clearTimeout(timer))
</script>

<template>
  <div class="flex flex-col gap-6">
    <nav :aria-label="t('workflows.breadcrumb')" class="text-sm">
      <RouterLink
        :to="{ name: 'workflows' }"
        class="inline-flex items-center gap-1 text-primary underline"
      >
        <AppIcon name="back" />{{ t('nav.workflows') }}
      </RouterLink>
    </nav>
    <p v-if="error" role="alert" class="text-danger">{{ error }}</p>
    <template v-if="detail && inst">
      <div class="flex flex-wrap items-center gap-3">
        <h1 class="text-2xl font-semibold">{{ title }}</h1>
        <StatusBadge
          :status="stateStatus(inst.state)"
          :label="t(`workflows.states.${inst.state}`)"
        />
        <div class="ml-auto flex gap-2">
          <BaseButton
            v-if="inst.state === 'incident'"
            :loading="busy === 'retry'"
            @click="operate('retry')"
          >
            {{ t('workflows.retry') }}
          </BaseButton>
          <BaseButton
            v-if="!isEnded"
            variant="danger"
            :loading="busy === 'cancel'"
            @click="confirmCancel = true"
          >
            {{ t('workflows.cancel') }}
          </BaseButton>
        </div>
      </div>

      <dl class="grid grid-cols-[max-content_1fr] gap-x-6 gap-y-1 text-sm">
        <dt class="text-fg-muted">{{ t('workflows.fields.id') }}</dt>
        <dd class="font-mono">{{ inst.id }}</dd>
        <dt class="text-fg-muted">{{ t('workflows.fields.starter') }}</dt>
        <dd>
          {{ inst.starter.displayName || inst.starter.username }}
          <span class="text-fg-muted">({{ inst.starter.username }})</span>
        </dd>
        <dt class="text-fg-muted">{{ t('workflows.fields.started') }}</dt>
        <dd>{{ d(new Date(inst.started), 'long') }}</dd>
        <template v-if="inst.ended">
          <dt class="text-fg-muted">{{ t('workflows.fields.ended') }}</dt>
          <dd>{{ d(new Date(inst.ended), 'long') }}</dd>
        </template>
        <template v-else>
          <dt class="text-fg-muted">{{ t('workflows.fields.deadline') }}</dt>
          <dd>{{ d(new Date(inst.deadline), 'long') }}</dd>
        </template>
        <dt class="text-fg-muted">{{ t('workflows.fields.version') }}</dt>
        <dd class="font-mono" :title="inst.version">{{ inst.version.slice(0, 12) }}</dd>
        <template v-if="inst.parent">
          <dt class="text-fg-muted">{{ t('workflows.fields.parent') }}</dt>
          <dd>
            <RouterLink
              :to="{ name: 'workflow-instance', params: { id: inst.parent } }"
              class="font-mono text-primary underline"
            >
              {{ inst.parent.slice(0, 8) }}
            </RouterLink>
          </dd>
        </template>
      </dl>

      <section v-if="detail.diagram" aria-labelledby="wf-diagram" class="flex flex-col gap-3">
        <h2 id="wf-diagram" class="text-lg font-semibold">{{ t('workflows.diagram.title') }}</h2>
        <WorkflowDiagram :diagram="detail.diagram" :states="states" />
      </section>

      <section v-if="detail.tokens.length" aria-labelledby="wf-tokens" class="flex flex-col gap-3">
        <h2 id="wf-tokens" class="text-lg font-semibold">{{ t('workflows.tokens') }}</h2>
        <DataTable
          :columns="tokenColumns"
          :rows="detail.tokens"
          :row-key="(x: Token) => x.id"
          :caption="t('workflows.tokens')"
        >
          <template #cell-element="{ row }">
            <span v-if="elementName((row as Token).element)">{{
              elementName((row as Token).element)
            }}</span>
            <span class="font-mono text-xs text-fg-muted">{{ (row as Token).element }}</span>
          </template>
          <template #cell-state="{ row }">
            <StatusBadge
              :status="(row as Token).state === 'incident' ? 'error' : 'unknown'"
              :label="t(`workflows.tokenStates.${(row as Token).state}`)"
            />
          </template>
          <template #cell-detail="{ row }">
            <RouterLink
              v-if="(row as Token).state === 'user' && isMine"
              :to="{ name: 'workflow-task', params: { id, token: (row as Token).id } }"
              class="text-primary underline"
            >
              {{ t('workflows.task.openForm') }}
            </RouterLink>
            <RouterLink
              v-if="(row as Token).child"
              :to="{ name: 'workflow-instance', params: { id: (row as Token).child } }"
              class="text-primary underline"
            >
              {{ t('workflows.child') }}
            </RouterLink>
            <span :class="(row as Token).error ? 'text-danger' : ''">{{
              tokenDetail(row as Token)
            }}</span>
          </template>
        </DataTable>
      </section>

      <section aria-labelledby="wf-variables" class="flex flex-col gap-3">
        <h2 id="wf-variables" class="text-lg font-semibold">{{ t('workflows.variables') }}</h2>
        <div class="grid gap-4 lg:grid-cols-2">
          <div class="flex flex-col gap-1">
            <h3 class="text-sm font-medium">{{ t('workflows.input') }}</h3>
            <pre
              class="overflow-x-auto rounded-md border border-border bg-surface-sunken p-3 text-xs"
              >{{ json(inst.input) }}</pre>
          </div>
          <div class="flex flex-col gap-1">
            <h3 class="text-sm font-medium">{{ t('workflows.vars') }}</h3>
            <pre
              class="overflow-x-auto rounded-md border border-border bg-surface-sunken p-3 text-xs"
              >{{ json(inst.vars) }}</pre>
          </div>
        </div>
      </section>

      <section
        v-if="detail.completions.length"
        aria-labelledby="wf-completions"
        class="flex flex-col gap-3"
      >
        <h2 id="wf-completions" class="text-lg font-semibold">{{ t('workflows.completions') }}</h2>
        <DataTable
          :columns="completionColumns"
          :rows="detail.completions"
          :row-key="(c: Completion) => String(c.seq)"
          :caption="t('workflows.completions')"
        >
          <template #cell-element="{ row }">
            <span v-if="elementName((row as Completion).element)">{{
              elementName((row as Completion).element)
            }}</span>
            <span class="font-mono text-xs text-fg-muted">{{ (row as Completion).element }}</span>
          </template>
          <template #cell-action="{ row }">
            <span class="font-mono">{{ (row as Completion).action }}</span>
          </template>
          <template #cell-compensated="{ row }">
            {{ (row as Completion).compensated ? t('workflows.yes') : '' }}
          </template>
        </DataTable>
      </section>

      <section aria-labelledby="wf-history" class="flex flex-col gap-3">
        <h2 id="wf-history" class="text-lg font-semibold">{{ t('workflows.history') }}</h2>
        <DataTable
          :columns="historyColumns"
          :rows="history"
          :row-key="(e: Entry) => `${e.time}/${e.token}/${e.element}/${e.event}`"
          :caption="t('workflows.history')"
          :empty="t('common.empty')"
        >
          <template #cell-time="{ row }">
            <span class="whitespace-nowrap">{{ d(new Date((row as Entry).time), 'long') }}</span>
          </template>
          <template #cell-element="{ row }">
            <span v-if="elementName((row as Entry).element)">{{
              elementName((row as Entry).element)
            }}</span>
            <span class="font-mono text-xs text-fg-muted">{{ (row as Entry).element }}</span>
          </template>
          <template #cell-event="{ row }">
            {{ t(`workflows.events.${(row as Entry).event}`) }}
          </template>
          <template #cell-message="{ row }">
            <span v-if="(row as Entry).code" class="font-mono">{{ (row as Entry).code }}</span>
            {{ (row as Entry).message }}
          </template>
        </DataTable>
      </section>

      <BaseModal v-if="!isEnded" v-model:open="confirmCancel" :title="t('workflows.cancelTitle')">
        <p>{{ t('workflows.cancelText') }}</p>
        <template #footer>
          <BaseButton variant="secondary" @click="confirmCancel = false">
            {{ t('common.cancel') }}
          </BaseButton>
          <BaseButton variant="danger" @click="operate('cancel')">
            {{ t('workflows.cancel') }}
          </BaseButton>
        </template>
      </BaseModal>
    </template>
  </div>
</template>
