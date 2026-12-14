<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<!-- The form of a user task (ADR 0012): only the user who started the instance fills it in. -->
<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink, useRoute, useRouter } from 'vue-router'

import { api, unwrap, type Schemas } from '@/api/client'
import { errorMessage } from '@/api/errors'
import AppIcon from '@/components/ui/AppIcon.vue'
import DcForm from '@/forms/DcForm.vue'
import { fieldMessages } from '@/forms/errors'
import type { FormDefinition } from '@/forms/schema'
import { loadSourceItems } from '@/forms/sources'
import { useToastStore } from '@/stores/toast'
import { localized } from '@/workflows/workflows'

const i18n = useI18n()
const { t, locale } = i18n
const route = useRoute()
const router = useRouter()
const toast = useToastStore()

const id = computed(() => String(route.params.id))
const token = computed(() => String(route.params.token))
const task = ref<Schemas['WorkflowTaskForm'] | null>(null)
const error = ref('')
const errors = ref<Record<string, string>>({})
const busy = ref(false)

const workflowTitle = computed(() =>
  localized(task.value?.title, locale.value, task.value?.workflow ?? ''),
)
const taskName = computed(() =>
  localized(task.value?.name, locale.value, task.value?.element ?? ''),
)

async function load() {
  try {
    task.value = await unwrap(
      api.GET('/api/v1/workflow-instances/{id}/tasks/{token}', {
        params: { path: { id: id.value, token: token.value } },
      }),
    )
    error.value = ''
  } catch (e) {
    task.value = null
    error.value = errorMessage(i18n, e)
  }
}

async function submit(values: Record<string, unknown>) {
  busy.value = true
  errors.value = {}
  try {
    await unwrap(
      api.POST('/api/v1/workflow-instances/{id}/tasks/{token}', {
        params: { path: { id: id.value, token: token.value } },
        body: { values },
      }),
    )
    toast.success(t('workflows.task.completed'))
    await router.push({ name: 'workflow-instance', params: { id: id.value } })
  } catch (e) {
    errors.value = fieldMessages(i18n, e) ?? { '': errorMessage(i18n, e) }
  } finally {
    busy.value = false
  }
}

watch([id, token], () => void load(), { immediate: true })
</script>

<template>
  <div class="flex max-w-2xl flex-col gap-6">
    <nav :aria-label="t('workflows.breadcrumb')" class="flex gap-2 text-sm">
      <RouterLink
        :to="{ name: 'workflows' }"
        class="inline-flex items-center gap-1 text-primary underline"
      >
        <AppIcon name="back" />{{ t('nav.workflows') }}
      </RouterLink>
      <span aria-hidden="true">/</span>
      <RouterLink
        :to="{ name: 'workflow-instance', params: { id } }"
        class="text-primary underline"
      >
        {{ t('workflows.task.instance') }}
      </RouterLink>
    </nav>
    <p v-if="error" role="alert" class="text-danger">{{ error }}</p>
    <template v-if="task">
      <div class="flex flex-col gap-1">
        <h1 class="text-2xl font-semibold">
          {{ t('workflows.task.title', { task: taskName, workflow: workflowTitle }) }}
        </h1>
        <p v-if="task.definition.description">
          {{ localized(task.definition.description, locale) }}
        </p>
      </div>
      <DcForm
        :form="task.definition as FormDefinition"
        :values="task.values"
        :load="loadSourceItems"
        :submit-label="t('workflows.task.submit')"
        :busy="busy"
        :errors="errors"
        @submit="submit"
      />
    </template>
  </div>
</template>
