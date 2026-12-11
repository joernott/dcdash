<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<!-- Form preview for designers (task 25.8, ADR 0012): shows a form file while it is written,
     with live data sources, and checks values on the server as a workflow would. -->
<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'

import { api, unwrap, type Schemas } from '@/api/client'
import { errorMessage } from '@/api/errors'
import BaseButton from '@/components/ui/BaseButton.vue'
import DcForm from '@/forms/DcForm.vue'
import { messagesOf } from '@/forms/errors'
import type { FormDefinition } from '@/forms/schema'
import { loadSourceItems } from '@/forms/sources'

const i18n = useI18n()
const { t } = i18n

const content = ref(`elements:
  name:
    type: text
    label: {en: Name, de: Name}
    rules: [required, hostname]
`)
const preview = ref<Schemas['WorkflowFormPreview'] | null>(null)
// Each shown version of the form is mounted anew.
const version = ref(0)
const error = ref('')
const busy = ref(false)
const errors = ref<Record<string, string>>({})
const checked = ref<Record<string, unknown> | null>(null)

async function post(values?: Record<string, unknown>) {
  return unwrap(
    api.POST('/api/v1/workflow-forms/preview', {
      body: { content: content.value, ...(values ? { values } : {}) },
    }),
  )
}

async function show() {
  busy.value = true
  errors.value = {}
  checked.value = null
  try {
    preview.value = await post()
    version.value++
    error.value = ''
  } catch (e) {
    preview.value = null
    error.value = errorMessage(i18n, e)
  } finally {
    busy.value = false
  }
}

async function check(values: Record<string, unknown>) {
  busy.value = true
  errors.value = {}
  checked.value = null
  try {
    const res = await post(values)
    if (res.errors?.length) {
      errors.value = messagesOf(i18n, res.errors)
    } else {
      checked.value = res.values ?? {}
    }
  } catch (e) {
    errors.value = { '': errorMessage(i18n, e) }
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="flex flex-col gap-6">
    <nav :aria-label="t('workflows.breadcrumb')" class="text-sm">
      <RouterLink :to="{ name: 'workflows' }" class="text-primary underline">
        {{ t('nav.workflows') }}
      </RouterLink>
    </nav>
    <div class="flex flex-col gap-1">
      <h1 class="text-2xl font-semibold">{{ t('workflows.preview.title') }}</h1>
      <p class="text-fg-muted">{{ t('workflows.preview.intro') }}</p>
    </div>
    <div class="grid gap-6 lg:grid-cols-2">
      <section aria-labelledby="preview-source" class="flex flex-col gap-3">
        <h2 id="preview-source" class="text-lg font-semibold">
          <label for="preview-content">{{ t('workflows.preview.source') }}</label>
        </h2>
        <textarea
          id="preview-content"
          v-model="content"
          rows="20"
          spellcheck="false"
          class="rounded-md border border-border bg-surface px-3 py-2 font-mono text-sm text-fg"
          :aria-invalid="error ? true : undefined"
          aria-describedby="preview-error"
        />
        <p id="preview-error" role="alert" class="text-sm whitespace-pre-wrap text-danger">
          {{ error }}
        </p>
        <div>
          <BaseButton :loading="busy" @click="show">{{ t('workflows.preview.show') }}</BaseButton>
        </div>
      </section>
      <section aria-labelledby="preview-form" class="flex flex-col gap-3">
        <h2 id="preview-form" class="text-lg font-semibold">
          {{ t('workflows.preview.form') }}
        </h2>
        <p v-if="!preview" class="text-fg-muted">{{ t('workflows.preview.empty') }}</p>
        <template v-else>
          <DcForm
            :key="version"
            :form="preview.form as FormDefinition"
            :load="loadSourceItems"
            :submit-label="t('workflows.preview.check')"
            :busy="busy"
            :errors="errors"
            @submit="check"
          />
          <div v-if="checked" role="status" class="flex flex-col gap-2">
            <p class="text-success">{{ t('workflows.preview.valid') }}</p>
            <pre
              class="overflow-x-auto rounded-md border border-border bg-surface-sunken p-3 font-mono text-sm"
              >{{ JSON.stringify(checked, null, 2) }}</pre>
          </div>
        </template>
      </section>
    </div>
  </div>
</template>
