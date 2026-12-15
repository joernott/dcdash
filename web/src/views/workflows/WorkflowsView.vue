<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'

import { api, unwrap } from '@/api/client'
import { errorMessage } from '@/api/errors'
import AppIcon from '@/components/ui/AppIcon.vue'
import DataTable from '@/components/ui/DataTable.vue'
import StatusBadge from '@/components/ui/StatusBadge.vue'
import WorkflowTriggers from '@/components/workflows/WorkflowTriggers.vue'
import BaseButton from '@/components/ui/BaseButton.vue'
import { PERMISSIONS } from '@/auth/permissions'
import { useSessionStore } from '@/stores/session'
import {
  localized,
  stateStatus,
  type WorkflowInfo,
  type WorkflowInstance,
  type WorkflowUserTask,
} from '@/workflows/workflows'

const i18n = useI18n()
const { t, d, locale } = i18n
const session = useSessionStore()

const workflows = ref<WorkflowInfo[]>([])
const instances = ref<WorkflowInstance[]>([])
// The forms that wait for the user, so that an instance can be continued after the browser
// was closed (task 25.6).
const tasks = ref<WorkflowUserTask[]>([])
const loadingWorkflows = ref(true)
const loadingInstances = ref(true)
const error = ref('')
const activeOnly = ref(false)
const mineOnly = ref(false)

const titles = computed(
  () => new Map(workflows.value.map((w) => [w.name, localized(w.title, locale.value, w.name)])),
)

const workflowColumns = computed(() => [
  { key: 'title', label: t('workflows.columns.workflow') },
  { key: 'description', label: t('workflows.columns.description') },
  { key: 'actions', label: t('workflows.columns.actions'), class: 'w-px whitespace-nowrap' },
])
const taskColumns = computed(() => [
  { key: 'task', label: t('workflows.columns.task') },
  { key: 'workflow', label: t('workflows.columns.workflow') },
  { key: 'since', label: t('workflows.columns.waiting') },
])
const instanceColumns = computed(() => [
  { key: 'workflow', label: t('workflows.columns.workflow') },
  { key: 'state', label: t('workflows.columns.state') },
  { key: 'starter', label: t('workflows.columns.starter') },
  { key: 'started', label: t('workflows.columns.started') },
  { key: 'ended', label: t('workflows.columns.ended') },
])

async function loadWorkflows() {
  try {
    workflows.value = await unwrap(api.GET('/api/v1/workflows'))
  } catch (e) {
    error.value = errorMessage(i18n, e)
  } finally {
    loadingWorkflows.value = false
  }
}

async function loadTasks() {
  try {
    tasks.value = await unwrap(api.GET('/api/v1/workflow-tasks'))
  } catch (e) {
    error.value = errorMessage(i18n, e)
  }
}

async function loadInstances() {
  loadingInstances.value = true
  try {
    instances.value = await unwrap(
      api.GET('/api/v1/workflow-instances', {
        params: {
          query: {
            active: activeOnly.value || undefined,
            mine: mineOnly.value || undefined,
          },
        },
      }),
    )
  } catch (e) {
    error.value = errorMessage(i18n, e)
  } finally {
    loadingInstances.value = false
  }
}

function refresh() {
  void loadTasks()
  void loadInstances()
}

watch([activeOnly, mineOnly], () => void loadInstances())
onMounted(() => {
  void loadWorkflows()
  refresh()
})
</script>

<template>
  <div class="flex flex-col gap-6">
    <div class="flex flex-wrap items-center justify-between gap-4">
      <h1 class="text-2xl font-semibold">{{ t('nav.workflows') }}</h1>
      <div v-if="session.can(PERMISSIONS.workflowDefinitionsRead)" class="flex gap-4 text-sm">
        <RouterLink
          :to="{ name: 'workflow-editor' }"
          class="inline-flex items-center gap-1 text-primary underline"
        >
          <AppIcon name="workflowEditor" />{{ t('workflows.editor.link') }}
        </RouterLink>
        <RouterLink
          :to="{ name: 'workflow-form-editor' }"
          class="inline-flex items-center gap-1 text-primary underline"
        >
          <AppIcon name="formEditor" />{{ t('workflows.formEditor.link') }}
        </RouterLink>
      </div>
    </div>
    <p v-if="error" role="alert" class="text-danger">{{ error }}</p>

    <section v-if="tasks.length > 0" aria-labelledby="workflow-tasks" class="flex flex-col gap-3">
      <h2 id="workflow-tasks" class="text-lg font-semibold">{{ t('workflows.myTasks') }}</h2>
      <DataTable
        :columns="taskColumns"
        :rows="tasks"
        :row-key="(x: WorkflowUserTask) => `${x.instance}/${x.token}`"
        :caption="t('workflows.myTasks')"
      >
        <template #cell-task="{ row }">
          <RouterLink
            :to="{
              name: 'workflow-task',
              params: {
                id: (row as WorkflowUserTask).instance,
                token: (row as WorkflowUserTask).token,
              },
            }"
            class="text-primary underline"
          >
            {{
              localized((row as WorkflowUserTask).name, locale, (row as WorkflowUserTask).element)
            }}
          </RouterLink>
        </template>
        <template #cell-workflow="{ row }">
          {{
            localized((row as WorkflowUserTask).title, locale, (row as WorkflowUserTask).workflow)
          }}
          <span class="ml-2 font-mono text-xs text-fg-muted">{{
            (row as WorkflowUserTask).instance.slice(0, 8)
          }}</span>
        </template>
        <template #cell-since="{ row }">
          {{ d(new Date((row as WorkflowUserTask).since), 'short') }}
        </template>
      </DataTable>
    </section>

    <DataTable
      :columns="workflowColumns"
      :rows="workflows"
      :row-key="(w: WorkflowInfo) => w.name"
      :caption="t('workflows.definitions')"
      :loading="loadingWorkflows"
      :empty="t('workflows.none')"
    >
      <template #cell-title="{ row }">
        <span class="font-medium">{{
          localized((row as WorkflowInfo).title, locale, (row as WorkflowInfo).name)
        }}</span>
        <span class="ml-2 font-mono text-xs text-fg-muted">{{ (row as WorkflowInfo).name }}</span>
      </template>
      <template #cell-description="{ row }">
        {{ localized((row as WorkflowInfo).description, locale) }}
        <WorkflowTriggers
          v-if="(row as WorkflowInfo).triggers?.length"
          :triggers="(row as WorkflowInfo).triggers!"
          class="mt-1"
        />
      </template>
      <template #cell-actions="{ row }">
        <RouterLink
          v-if="(row as WorkflowInfo).canStart"
          :to="{ name: 'workflow-start', params: { name: (row as WorkflowInfo).name } }"
          class="inline-flex items-center gap-1.5 rounded-md bg-primary px-2.5 py-1 text-sm font-medium text-primary-fg hover:bg-primary-hover"
        >
          <AppIcon name="power" />{{ t('workflows.start') }}
        </RouterLink>
        <RouterLink
          v-if="(row as WorkflowInfo).canRead"
          :to="{ name: 'workflow-definition', params: { name: (row as WorkflowInfo).name } }"
          class="ml-2 inline-flex items-center gap-1 text-sm text-primary underline"
        >
          <AppIcon name="definition" />{{ t('workflows.definition.link') }}
        </RouterLink>
      </template>
    </DataTable>

    <section aria-labelledby="workflow-instances" class="flex flex-col gap-3">
      <div class="flex flex-wrap items-center gap-4">
        <h2 id="workflow-instances" class="text-lg font-semibold">
          {{ t('workflows.instances') }}
        </h2>
        <label class="flex items-center gap-2 text-sm">
          <input v-model="activeOnly" type="checkbox" class="size-4" />
          {{ t('workflows.activeOnly') }}
        </label>
        <label class="flex items-center gap-2 text-sm">
          <input v-model="mineOnly" type="checkbox" class="size-4" />
          {{ t('workflows.mineOnly') }}
        </label>
        <BaseButton variant="secondary" size="sm" :loading="loadingInstances" @click="refresh">
          {{ t('workflows.refresh') }}
        </BaseButton>
      </div>
      <DataTable
        :columns="instanceColumns"
        :rows="instances"
        :row-key="(i: WorkflowInstance) => i.id"
        :caption="t('workflows.instances')"
        :loading="loadingInstances"
        :empty="t('workflows.noInstances')"
      >
        <template #cell-workflow="{ row }">
          <RouterLink
            :to="{ name: 'workflow-instance', params: { id: (row as WorkflowInstance).id } }"
            class="text-primary underline"
          >
            {{
              titles.get((row as WorkflowInstance).workflow) ?? (row as WorkflowInstance).workflow
            }}
          </RouterLink>
          <span class="ml-2 font-mono text-xs text-fg-muted">{{
            (row as WorkflowInstance).id.slice(0, 8)
          }}</span>
        </template>
        <template #cell-state="{ row }">
          <StatusBadge
            :status="stateStatus((row as WorkflowInstance).state)"
            :label="t(`workflows.states.${(row as WorkflowInstance).state}`)"
          />
        </template>
        <template #cell-starter="{ row }">
          {{
            (row as WorkflowInstance).starter.displayName ||
            (row as WorkflowInstance).starter.username
          }}
        </template>
        <template #cell-started="{ row }">
          {{ d(new Date((row as WorkflowInstance).started), 'short') }}
        </template>
        <template #cell-ended="{ row }">
          {{
            (row as WorkflowInstance).ended
              ? d(new Date((row as WorkflowInstance).ended!), 'short')
              : ''
          }}
        </template>
      </DataTable>
    </section>
  </div>
</template>
