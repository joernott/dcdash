<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink, useRoute, useRouter } from 'vue-router'

import { api, unwrap, type Schemas } from '@/api/client'
import { errorMessage } from '@/api/errors'
import AppIcon from '@/components/ui/AppIcon.vue'
import BaseButton from '@/components/ui/BaseButton.vue'
import BaseInput from '@/components/ui/BaseInput.vue'
import BaseSelect from '@/components/ui/BaseSelect.vue'
import DcForm from '@/forms/DcForm.vue'
import { fieldMessages } from '@/forms/errors'
import type { FormDefinition } from '@/forms/schema'
import { loadSourceItems } from '@/forms/sources'
import { slotFromQuery } from '@/workflows/buttons'
import { FieldError, formFields, localized, startInput } from '@/workflows/workflows'

const i18n = useI18n()
const { t, locale } = i18n
const route = useRoute()
const router = useRouter()

const name = computed(() => String(route.params.name))
// Started from a button on a page: its slot and context, which prefill the fields of the
// same names and are sent with the start.
const fromSlot = computed(() => slotFromQuery(route.query))
const prefill = computed(() => {
  const ctx = fromSlot.value?.context ?? {}
  const elements = workflow.value?.startForm?.elements ?? {}
  return Object.fromEntries(Object.entries(ctx).filter(([k]) => k in elements))
})
const workflow = ref<Schemas['WorkflowDetail'] | null>(null)
const error = ref('')
const submitError = ref('')
const fieldErrors = reactive<Record<string, string>>({})
const values = reactive<Record<string, string>>({})
const busy = ref(false)
// Errors of the start form by field ('' for the whole form).
const formErrors = ref<Record<string, string>>({})

const fields = computed(() =>
  formFields(workflow.value?.input as Record<string, unknown> | undefined),
)
const title = computed(() => localized(workflow.value?.title, locale.value, name.value))

async function load() {
  try {
    workflow.value = await unwrap(
      api.GET('/api/v1/workflows/{name}', { params: { path: { name: name.value } } }),
    )
    const ctx = fromSlot.value?.context ?? {}
    for (const f of fields.value) values[f.name] = f.name in ctx ? String(ctx[f.name]) : f.initial
    error.value = ''
  } catch (e) {
    workflow.value = null
    error.value = errorMessage(i18n, e)
  }
}

/** Starts the instance; failed reports why. */
async function start(input: Record<string, unknown>, failed: (e: unknown) => void) {
  busy.value = true
  try {
    const inst = await unwrap(
      api.POST('/api/v1/workflows/{name}/instances', {
        params: { path: { name: name.value } },
        body: {
          input,
          ...(fromSlot.value ? { slot: fromSlot.value.slot, context: fromSlot.value.context } : {}),
        },
      }),
    )
    await router.push({ name: 'workflow-instance', params: { id: inst.id } })
  } catch (e) {
    failed(e)
  } finally {
    busy.value = false
  }
}

async function submit() {
  for (const k of Object.keys(fieldErrors)) delete fieldErrors[k]
  submitError.value = ''
  let input: Record<string, unknown>
  try {
    input = startInput(fields.value, values)
  } catch (e) {
    if (e instanceof FieldError) {
      fieldErrors[e.field] = t(`workflows.field.${e.reason}`)
      return
    }
    throw e
  }
  await start(input, (e) => (submitError.value = errorMessage(i18n, e)))
}

/** Submits the start form (task 25.7); the server's errors come back by field. */
async function submitForm(input: Record<string, unknown>) {
  formErrors.value = {}
  await start(input, (e) => {
    formErrors.value = fieldMessages(i18n, e) ?? { '': errorMessage(i18n, e) }
  })
}

watch(name, () => void load(), { immediate: true })
</script>

<template>
  <div class="flex max-w-2xl flex-col gap-6">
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
      <div class="flex flex-col gap-1">
        <h1 class="text-2xl font-semibold">{{ t('workflows.startTitle', { workflow: title }) }}</h1>
        <p v-if="workflow.description">{{ localized(workflow.description, locale) }}</p>
      </div>
      <p v-if="!workflow.canStart" role="alert" class="text-warning">
        {{ t('workflows.cannotStart') }}
      </p>
      <DcForm
        v-else-if="workflow.startForm"
        :form="workflow.startForm as FormDefinition"
        :values="prefill"
        :load="loadSourceItems"
        :submit-label="t('workflows.start')"
        :busy="busy"
        :errors="formErrors"
        @submit="submitForm"
      />
      <form v-else class="flex flex-col gap-4" novalidate @submit.prevent="submit">
        <p v-if="!fields.length" class="text-fg-muted">{{ t('workflows.noInput') }}</p>
        <template v-for="f in fields" :key="f.name">
          <BaseSelect
            v-if="f.kind === 'select'"
            v-model="values[f.name]"
            :label="f.label"
            :options="[
              ...(f.required ? [] : [{ value: '', label: t('workflows.field.none') }]),
              ...f.options.map((o) => ({ value: o, label: o })),
            ]"
          />
          <label v-else-if="f.kind === 'boolean'" class="flex items-center gap-2 text-sm">
            <input
              type="checkbox"
              class="size-4"
              :checked="values[f.name] === 'true'"
              @change="values[f.name] = String(($event.target as HTMLInputElement).checked)"
            />
            {{ f.label }}
            <span v-if="f.hint" class="text-fg-muted">— {{ f.hint }}</span>
          </label>
          <div v-else-if="f.kind === 'json'" class="flex flex-col gap-1">
            <label :for="`wf-field-${f.name}`" class="text-sm font-medium">{{ f.label }}</label>
            <textarea
              :id="`wf-field-${f.name}`"
              v-model="values[f.name]"
              rows="4"
              class="rounded-md border bg-surface px-3 py-2 font-mono text-sm text-fg"
              :class="fieldErrors[f.name] ? 'border-danger' : 'border-border'"
              :aria-invalid="fieldErrors[f.name] ? true : undefined"
              :aria-describedby="`wf-field-${f.name}-desc`"
            />
            <p
              :id="`wf-field-${f.name}-desc`"
              class="text-sm"
              :class="fieldErrors[f.name] ? 'text-danger' : 'text-fg-muted'"
            >
              {{ fieldErrors[f.name] || f.hint || t('workflows.field.jsonHint') }}
            </p>
          </div>
          <BaseInput
            v-else
            v-model="values[f.name]"
            :label="f.label"
            :type="f.kind === 'password' ? 'password' : 'text'"
            :inputmode="f.kind === 'integer' || f.kind === 'number' ? 'numeric' : 'text'"
            :autocomplete="f.kind === 'password' ? 'new-password' : 'off'"
            :required="f.required"
            :hint="f.hint"
            :error="fieldErrors[f.name]"
          />
        </template>
        <p v-if="submitError" role="alert" class="text-sm text-danger">{{ submitError }}</p>
        <div>
          <BaseButton type="submit" :loading="busy"
            ><AppIcon name="power" />{{ t('workflows.start') }}</BaseButton
          >
        </div>
      </form>
    </template>
  </div>
</template>
