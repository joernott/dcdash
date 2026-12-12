<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<!-- Workflow editor (task 28.3): the file on the left, checked by dcdash while it is typed,
     and its diagram on the right. A design tool: nothing is stored on the server; the draft
     stays in the browser and is downloaded or copied. -->
<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, useTemplateRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink, useRoute, useRouter } from 'vue-router'

import { api, unwrap, type Schemas } from '@/api/client'
import { errorMessage } from '@/api/errors'
import BaseButton from '@/components/ui/BaseButton.vue'
import BaseInput from '@/components/ui/BaseInput.vue'
import BaseSelect from '@/components/ui/BaseSelect.vue'
import CodeEditor from '@/components/ui/CodeEditor.vue'
import WorkflowDiagram from '@/components/workflows/WorkflowDiagram.vue'
import { useToastStore } from '@/stores/toast'
import {
  download,
  lineRange,
  loadDraft,
  NEW_WORKFLOW,
  saveDraft,
  validName,
} from '@/workflows/editor'

const DRAFT_KEY = 'dcdash.workflowEditor'
const CHECK_DELAY = 400

const i18n = useI18n()
const { t } = i18n
const route = useRoute()
const router = useRouter()
const toast = useToastStore()
const editor = useTemplateRef<InstanceType<typeof CodeEditor>>('editor')

const stored = loadDraft(DRAFT_KEY)
const name = ref(stored?.name ?? 'draft')
const content = ref(stored?.content ?? NEW_WORKFLOW)
const result = ref<Schemas['WorkflowDraftCheck'] | null>(null)
// The diagram of the last version that dcdash could read: it stays while the text is broken.
const diagram = ref<Schemas['WorkflowDiagram'] | null>(null)
const checking = ref(false)
const error = ref('')
const catalog = ref<Schemas['WorkflowEditorCatalog'] | null>(null)
const toOpen = ref('')

const nameError = computed(() => (validName(name.value) ? '' : t('workflows.editor.nameInvalid')))
const problems = computed(() => result.value?.problems ?? [])
const stale = computed(() => result.value !== null && !result.value.diagram && !!diagram.value)
const openOptions = computed(() => [
  { value: '', label: t('workflows.editor.choose') },
  ...(catalog.value?.workflows ?? []).map((w) => ({ value: w, label: w })),
])

let timer: ReturnType<typeof setTimeout> | undefined
// Only the answer to the latest check counts.
let seq = 0

async function check() {
  if (!validName(name.value)) return
  const mine = ++seq
  checking.value = true
  try {
    const res = await unwrap(
      api.POST('/api/v1/workflow-editor/check', {
        body: { name: name.value, content: content.value },
      }),
    )
    if (mine !== seq) return
    result.value = res
    if (res.diagram) diagram.value = res.diagram
    error.value = ''
  } catch (e) {
    if (mine === seq) error.value = errorMessage(i18n, e)
  } finally {
    if (mine === seq) checking.value = false
  }
}

function schedule() {
  clearTimeout(timer)
  timer = setTimeout(() => void check(), CHECK_DELAY)
}

watch([name, content], () => {
  saveDraft(DRAFT_KEY, { name: name.value, content: content.value })
  schedule()
})

/** Shows the line of a problem in the editor. */
function showLine(line?: number) {
  const [from, to] = lineRange(content.value, line || 1)
  editor.value?.select(from, to)
  editor.value?.focus()
}

function newWorkflow() {
  name.value = 'draft'
  content.value = NEW_WORKFLOW
  diagram.value = null
}

async function open(workflow: string) {
  try {
    const w = await unwrap(
      api.GET('/api/v1/workflows/{name}', { params: { path: { name: workflow } } }),
    )
    if (w.content === undefined) {
      error.value = t('workflows.definition.noAccess')
      return
    }
    name.value = w.name
    content.value = w.content
    diagram.value = null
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
  const q = route.query.open
  if (typeof q === 'string' && q) {
    await open(q)
    void router.replace({ query: {} })
  }
  void check()
  try {
    catalog.value = await unwrap(api.GET('/api/v1/workflow-editor/catalog'))
  } catch (e) {
    error.value = errorMessage(i18n, e)
  }
})
onBeforeUnmount(() => clearTimeout(timer))
</script>

<template>
  <div class="flex flex-col gap-6">
    <nav :aria-label="t('workflows.breadcrumb')" class="text-sm">
      <RouterLink :to="{ name: 'workflows' }" class="text-primary underline">
        {{ t('nav.workflows') }}
      </RouterLink>
    </nav>
    <div class="flex flex-col gap-1">
      <h1 class="text-2xl font-semibold">{{ t('workflows.editor.title') }}</h1>
      <p class="text-fg-muted">{{ t('workflows.editor.intro') }}</p>
    </div>

    <div class="flex flex-wrap items-end gap-3">
      <div class="w-56">
        <BaseInput
          v-model="name"
          :label="t('workflows.editor.name')"
          :error="nameError"
          :hint="t('workflows.editor.nameHint')"
        />
      </div>
      <BaseButton variant="secondary" @click="newWorkflow">
        {{ t('workflows.editor.new') }}
      </BaseButton>
      <div class="flex items-end gap-2">
        <BaseSelect v-model="toOpen" :label="t('workflows.editor.open')" :options="openOptions" />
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
      <section aria-labelledby="editor-source" class="flex min-w-0 flex-col gap-3">
        <h2 id="editor-source" class="text-lg font-semibold">
          {{ t('workflows.editor.source') }}
        </h2>
        <CodeEditor
          ref="editor"
          v-model="content"
          :label="t('workflows.editor.source')"
          :problems="problems"
          height="36rem"
        />
      </section>

      <section aria-labelledby="editor-result" class="flex min-w-0 flex-col gap-3">
        <h2 id="editor-result" class="text-lg font-semibold">
          {{ t('workflows.editor.result') }}
        </h2>
        <p role="status" data-check-status>
          <span v-if="!result" class="text-fg-muted">{{ t('workflows.editor.checking') }}</span>
          <span v-else-if="result.valid" class="text-success">
            {{ t('workflows.editor.valid') }}
          </span>
          <span v-else class="text-danger">
            {{ t('workflows.editor.problems', problems.length) }}
          </span>
          <span v-if="checking && result" class="ml-2 text-sm text-fg-muted">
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
              <span v-if="p.source === 'schema'" class="ml-2 text-xs text-fg-muted">
                ({{ t('workflows.editor.schema') }})
              </span>
            </button>
          </li>
        </ul>
        <p v-if="stale" class="text-sm text-warning">{{ t('workflows.editor.stale') }}</p>
        <WorkflowDiagram v-if="diagram" :diagram="diagram" />
        <p v-else-if="result" class="text-fg-muted">{{ t('workflows.editor.noDiagram') }}</p>
      </section>
    </div>
  </div>
</template>
