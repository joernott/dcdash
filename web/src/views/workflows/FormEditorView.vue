<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<!-- Form editor (task 28.6, replaces the form preview of task 25.8, ADR 0012): the form file
     on the left, checked by dcdash while it is typed, and the form as users will see it on the
     right, with live data sources; Check sends entered values to dcdash, which checks them as
     a workflow would. A design tool: nothing is stored on the server. -->
<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, useTemplateRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'

import { api, ApiError, unwrap, type Schemas } from '@/api/client'
import { errorMessage } from '@/api/errors'
import AppIcon from '@/components/ui/AppIcon.vue'
import BaseButton from '@/components/ui/BaseButton.vue'
import BaseInput from '@/components/ui/BaseInput.vue'
import BaseSelect from '@/components/ui/BaseSelect.vue'
import CodeEditor from '@/components/ui/CodeEditor.vue'
import DcForm from '@/forms/DcForm.vue'
import { messagesOf } from '@/forms/errors'
import type { FormDefinition } from '@/forms/schema'
import { loadSourceItems } from '@/forms/sources'
import { useToastStore } from '@/stores/toast'
import {
  download,
  lineRange,
  loadDraft,
  NEW_FORM,
  problemsOf,
  saveDraft,
  validName,
  type LineProblem,
} from '@/workflows/editor'

const DRAFT_KEY = 'dcdash.formEditor'
const CHECK_DELAY = 500

const i18n = useI18n()
const { t } = i18n
const toast = useToastStore()
const editor = useTemplateRef<InstanceType<typeof CodeEditor>>('editor')

const stored = loadDraft(DRAFT_KEY)
const name = ref(stored?.name ?? 'draft')
const content = ref(stored?.content ?? NEW_FORM)
// The form of the last version that dcdash could read: it stays while the text is broken.
const preview = ref<Schemas['WorkflowFormPreview'] | null>(null)
// Each shown version of the form is mounted anew.
const version = ref(0)
const problems = ref<LineProblem[]>([])
const checkedOnce = ref(false)
const stale = ref(false)
const checking = ref(false)
const error = ref('')
const busy = ref(false)
const errors = ref<Record<string, string>>({})
const checked = ref<Record<string, unknown> | null>(null)
const forms = ref<string[]>([])
const toOpen = ref('')

const nameError = computed(() => (validName(name.value) ? '' : t('workflows.editor.nameInvalid')))
const openOptions = computed(() => [
  { value: '', label: t('workflows.editor.choose') },
  ...forms.value.map((f) => ({ value: f, label: f })),
])

async function post(values?: Record<string, unknown>) {
  return unwrap(
    api.POST('/api/v1/workflow-forms/preview', {
      body: { content: content.value, ...(values ? { values } : {}) },
    }),
  )
}

let timer: ReturnType<typeof setTimeout> | undefined
// Only the answer to the latest check counts.
let seq = 0

async function check() {
  const mine = ++seq
  checking.value = true
  try {
    const res = await post()
    if (mine !== seq) return
    // The shown form is replaced only if it changed, so entered values stay while typing
    // elsewhere in the file.
    if (JSON.stringify(res.form) !== JSON.stringify(preview.value?.form)) {
      preview.value = res
      version.value++
      errors.value = {}
      checked.value = null
    }
    problems.value = []
    stale.value = false
    error.value = ''
  } catch (e) {
    if (mine !== seq) return
    if (e instanceof ApiError && e.code === 'invalid_form') {
      problems.value = problemsOf(e.message)
      stale.value = preview.value !== null
      error.value = ''
    } else {
      error.value = errorMessage(i18n, e)
    }
  } finally {
    if (mine === seq) {
      checking.value = false
      checkedOnce.value = true
    }
  }
}

function schedule() {
  clearTimeout(timer)
  timer = setTimeout(() => void check(), CHECK_DELAY)
}

watch([name, content], () => saveDraft(DRAFT_KEY, { name: name.value, content: content.value }))
watch(content, schedule)

async function checkValues(values: Record<string, unknown>) {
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

/** Shows the line of a problem in the editor. */
function showLine(line?: number) {
  const [from, to] = lineRange(content.value, line || 1)
  editor.value?.select(from, to)
  editor.value?.focus()
}

function newForm() {
  name.value = 'draft'
  content.value = NEW_FORM
}

async function open(form: string) {
  try {
    const f = await unwrap(
      api.GET('/api/v1/workflow-editor/forms/{name}', { params: { path: { name: form } } }),
    )
    name.value = f.name
    content.value = f.content
    error.value = ''
  } catch (e) {
    error.value = errorMessage(i18n, e)
  }
}

function openChosen() {
  if (toOpen.value) void open(toOpen.value)
  toOpen.value = ''
}

async function copy() {
  try {
    await navigator.clipboard.writeText(content.value)
    toast.success(t('workflows.editor.copied'))
  } catch {
    toast.error(t('workflows.editor.copyFailed'))
  }
}

onMounted(async () => {
  void check()
  try {
    forms.value = (await unwrap(api.GET('/api/v1/workflow-editor/catalog'))).forms
  } catch (e) {
    error.value = errorMessage(i18n, e)
  }
})
onBeforeUnmount(() => clearTimeout(timer))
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
    <div class="flex flex-col gap-1">
      <h1 class="text-2xl font-semibold">{{ t('workflows.formEditor.title') }}</h1>
      <p class="text-fg-muted">{{ t('workflows.formEditor.intro') }}</p>
    </div>

    <div class="flex flex-wrap items-end gap-3">
      <div class="w-56">
        <BaseInput
          v-model="name"
          :label="t('workflows.editor.name')"
          :error="nameError"
          :hint="t('workflows.formEditor.nameHint')"
        />
      </div>
      <BaseButton variant="secondary" @click="newForm">{{ t('workflows.editor.new') }}</BaseButton>
      <div class="flex items-end gap-2">
        <BaseSelect
          v-model="toOpen"
          :label="t('workflows.formEditor.open')"
          :options="openOptions"
        />
        <BaseButton variant="secondary" :disabled="!toOpen" @click="openChosen">
          {{ t('workflows.editor.load') }}
        </BaseButton>
      </div>
      <BaseButton
        variant="secondary"
        :disabled="!!nameError"
        @click="download(`${name}.yaml`, content)"
      >
        {{ t('workflows.editor.download') }}
      </BaseButton>
      <BaseButton variant="secondary" @click="copy">{{ t('workflows.editor.copy') }}</BaseButton>
    </div>
    <p v-if="error" role="alert" class="text-danger">{{ error }}</p>

    <div class="grid gap-6 xl:grid-cols-2">
      <section aria-labelledby="form-source" class="flex min-w-0 flex-col gap-3">
        <h2 id="form-source" class="text-lg font-semibold">
          {{ t('workflows.formEditor.source') }}
        </h2>
        <CodeEditor
          ref="editor"
          v-model="content"
          :label="t('workflows.formEditor.source')"
          :problems="problems"
          height="36rem"
        />
      </section>

      <section aria-labelledby="form-result" class="flex min-w-0 flex-col gap-3">
        <h2 id="form-result" class="text-lg font-semibold">
          {{ t('workflows.formEditor.form') }}
        </h2>
        <p role="status" data-check-status>
          <span v-if="!checkedOnce" class="text-fg-muted">{{
            t('workflows.editor.checking')
          }}</span>
          <span v-else-if="!problems.length" class="text-success">
            {{ t('workflows.editor.valid') }}
          </span>
          <span v-else class="text-danger">
            {{ t('workflows.editor.problems', problems.length) }}
          </span>
          <span v-if="checking && checkedOnce" class="ml-2 text-sm text-fg-muted">
            {{ t('workflows.editor.checking') }}
          </span>
        </p>
        <ul v-if="problems.length" class="flex max-h-48 flex-col gap-1 overflow-auto text-sm">
          <li v-for="(p, i) in problems" :key="i">
            <button
              type="button"
              class="text-left hover:underline focus-visible:outline-2 focus-visible:outline-focus"
              @click="showLine(p.line)"
            >
              <span class="font-mono text-fg-muted">
                {{ p.line ? t('workflows.editor.line', { line: p.line }) : '–' }}
              </span>
              <span class="ml-2">{{ p.message }}</span>
            </button>
          </li>
        </ul>
        <p v-if="stale" class="text-sm text-warning">{{ t('workflows.formEditor.stale') }}</p>
        <p v-if="!preview && checkedOnce" class="text-fg-muted">
          {{ t('workflows.formEditor.empty') }}
        </p>
        <template v-if="preview">
          <DcForm
            :key="version"
            :form="preview.form as FormDefinition"
            :load="loadSourceItems"
            :submit-label="t('workflows.preview.check')"
            :busy="busy"
            :errors="errors"
            @submit="checkValues"
          />
          <div v-if="checked" role="status" class="flex flex-col gap-2" data-checked>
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
