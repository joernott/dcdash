<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink, useRoute } from 'vue-router'

import { api, unwrap, type Schemas } from '@/api/client'
import { errorMessage } from '@/api/errors'
import AppIcon from '@/components/ui/AppIcon.vue'
import WorkflowDiagram from '@/components/workflows/WorkflowDiagram.vue'
import WorkflowTriggers from '@/components/workflows/WorkflowTriggers.vue'
import { localized } from '@/workflows/workflows'

/** The definition of a workflow (task 26.4): its diagram and its file, for designers. */
const i18n = useI18n()
const { t, d, locale } = i18n
const route = useRoute()

const name = computed(() => String(route.params.name))
const workflow = ref<Schemas['WorkflowDetail'] | null>(null)
const error = ref('')
const title = computed(() => localized(workflow.value?.title, locale.value, name.value))

async function load() {
  try {
    workflow.value = await unwrap(
      api.GET('/api/v1/workflows/{name}', { params: { path: { name: name.value } } }),
    )
    error.value = ''
  } catch (e) {
    workflow.value = null
    error.value = errorMessage(i18n, e)
  }
}

watch(name, () => void load(), { immediate: true })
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
    <template v-if="workflow">
      <div class="flex flex-wrap items-center gap-3">
        <h1 class="text-2xl font-semibold">{{ title }}</h1>
        <span class="font-mono text-sm text-fg-muted">{{ workflow.name }}</span>
        <RouterLink
          v-if="workflow.canStart"
          :to="{ name: 'workflow-start', params: { name } }"
          class="ml-auto inline-flex items-center gap-1.5 rounded-md bg-primary px-3 py-1.5 text-sm font-medium text-primary-fg hover:bg-primary-hover"
        >
          <AppIcon name="power" />{{ t('workflows.start') }}
        </RouterLink>
      </div>
      <p v-if="workflow.description">{{ localized(workflow.description, locale) }}</p>
      <dl class="grid grid-cols-[max-content_1fr] gap-x-6 gap-y-1 text-sm">
        <dt class="text-fg-muted">{{ t('workflows.fields.version') }}</dt>
        <dd class="font-mono" :title="workflow.version">{{ workflow.version.slice(0, 12) }}</dd>
        <dt class="text-fg-muted">{{ t('workflows.definition.modified') }}</dt>
        <dd>{{ d(new Date(workflow.modified), 'long') }}</dd>
        <template v-if="workflow.runAs">
          <dt class="text-fg-muted">{{ t('workflows.triggers.runAs') }}</dt>
          <dd class="font-mono">{{ workflow.runAs }}</dd>
        </template>
        <template v-if="workflow.triggers?.length">
          <dt class="text-fg-muted">{{ t('workflows.triggers.title') }}</dt>
          <dd><WorkflowTriggers :triggers="workflow.triggers" /></dd>
        </template>
      </dl>

      <p v-if="!workflow.diagram" class="text-fg-muted">{{ t('workflows.definition.noAccess') }}</p>
      <template v-else>
        <section aria-labelledby="wf-diagram" class="flex flex-col gap-3">
          <h2 id="wf-diagram" class="text-lg font-semibold">{{ t('workflows.diagram.title') }}</h2>
          <WorkflowDiagram :diagram="workflow.diagram" />
        </section>
        <section aria-labelledby="wf-file" class="flex flex-col gap-3">
          <div class="flex flex-wrap items-center gap-3">
            <h2 id="wf-file" class="text-lg font-semibold">
              {{ t('workflows.definition.file') }}
            </h2>
            <RouterLink
              :to="{ name: 'workflow-editor', query: { open: name } }"
              class="inline-flex items-center gap-1 text-sm text-primary underline"
            >
              <AppIcon name="workflowEditor" />{{ t('workflows.editor.openIn') }}
            </RouterLink>
          </div>
          <pre
            class="max-h-[60vh] overflow-auto rounded-lg border border-border bg-surface-sunken p-3 text-xs"
            tabindex="0"
            :aria-label="t('workflows.definition.file')"
          ><code>{{ workflow.content }}</code></pre>
        </section>
      </template>
    </template>
  </div>
</template>
