<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<!-- The dialog of an element or trigger in the workflow editor (tasks 28.4 and 28.5): its
     properties as fields; Apply returns the object that the editor writes as YAML. -->
<script setup lang="ts">
import { computed, ref, toRaw, watch } from 'vue'
import { useI18n } from 'vue-i18n'

import type { Schemas } from '@/api/client'
import BaseButton from '@/components/ui/BaseButton.vue'
import BaseInput from '@/components/ui/BaseInput.vue'
import BaseModal from '@/components/ui/BaseModal.vue'
import BaseSelect from '@/components/ui/BaseSelect.vue'
import IconButton from '@/components/ui/IconButton.vue'
import {
  elementObject,
  elementProblems,
  FIELDS,
  TRIGGER_KINDS,
  triggerObject,
  triggerProblems,
  type ElementValues,
  type Item,
  type Row,
  type TriggerValues,
} from '@/workflows/elements'

const open = defineModel<boolean>('open', { default: false })
const props = defineProps<{
  /** The element or trigger; the dialog edits a copy. */
  item: Item | null
  catalog: Schemas['WorkflowEditorCatalog'] | null
  /** The IDs of the elements of the file, for the hints. */
  ids: string[]
  /** insert: a new item; edit: an item of the file. */
  mode: 'insert' | 'edit'
}>()
const emit = defineEmits<{
  apply: [kind: 'element' | 'trigger', object: Record<string, unknown>]
}>()

const { t, te } = useI18n()
const el = ref<ElementValues | null>(null)
const tr = ref<TriggerValues | null>(null)
const shown = ref<string[]>([])

watch(
  () => [open.value, props.item] as const,
  ([o, item]) => {
    if (!o || !item) return
    shown.value = []
    el.value = item.kind === 'element' ? structuredClone(toRaw(item.values)) : null
    tr.value = item.kind === 'trigger' ? structuredClone(toRaw(item.values)) : null
  },
  { immediate: true },
)

const has = (f: string) => !!el.value && FIELDS[el.value.type].includes(f)
const title = computed(() => {
  const what = el.value
    ? t(`workflows.diagram.types.${el.value.type}`)
    : t(`workflows.editor.dialog.kinds.${tr.value?.kind ?? 'schedule'}`)
  return t(`workflows.editor.dialog.${props.mode === 'insert' ? 'titleNew' : 'titleEdit'}`, {
    what,
  })
})
const idHint = computed(() =>
  props.ids.length ? t('workflows.editor.dialog.ids', { ids: props.ids.join(', ') }) : '',
)

function options(values: readonly string[] | undefined, optional = true) {
  return [
    ...(optional ? [{ value: '', label: t('workflows.editor.dialog.none') }] : []),
    ...(values ?? []).map((v) => ({ value: v, label: v })),
  ]
}
/** The options of a select, with the current value even if the catalog doesn't know it. */
function withCurrent(values: readonly string[] | undefined, current: string, optional = true) {
  const l = [...(values ?? [])]
  if (current && !l.includes(current)) l.unshift(current)
  return options(l, optional)
}
const idOptions = computed(() => props.ids.filter((id) => id !== el.value?.id))

const action = computed(() => props.catalog?.actions.find((a) => a.id === el.value?.action))
/** Adds the input fields of a chosen action and drops empty rows of other fields. */
watch(
  () => el.value?.action,
  (id, before) => {
    const v = el.value
    const a = props.catalog?.actions.find((x) => x.id === id)
    if (!v || !a || id === before || v.type !== 'serviceTask') return
    const names = a.input.map((f) => f.name)
    v.input = v.input.filter((r) => r.value.trim() || names.includes(r.key))
    for (const f of a.input) {
      if (!v.input.some((r) => r.key === f.name)) v.input.push({ key: f.name, value: '' })
    }
  },
)
function fieldInfo(key: string): string {
  const f = action.value?.input.find((x) => x.name === key)
  if (!f) return ''
  const parts = [f.type, t(`workflows.editor.dialog.${f.optional ? 'optional' : 'required'}`)]
  if (f.secret) parts.push(t('workflows.editor.dialog.secret'))
  return parts.join(', ')
}
const outputHint = computed(() =>
  action.value?.output.length
    ? t('workflows.editor.dialog.outputFields', {
        fields: action.value.output.map((f) => `\${result.${f.name}}`).join(', '),
      })
    : t('workflows.editor.dialog.outputHint'),
)

const problems = computed(() =>
  el.value ? elementProblems(el.value) : tr.value ? triggerProblems(tr.value) : [],
)
function error(field: string): string {
  if (!shown.value.includes(field)) return ''
  return field === 'id'
    ? t('workflows.editor.dialog.invalidId')
    : t('workflows.editor.dialog.requiredField')
}
function label(field: string): string {
  const key = `workflows.editor.dialog.fields.${field}`
  return te(key) ? t(key) : field
}

function addRow(rows: Row[]) {
  rows.push({ key: '', value: '' })
}

function apply() {
  shown.value = problems.value
  if (problems.value.length) return
  if (el.value) emit('apply', 'element', elementObject(el.value))
  else if (tr.value) emit('apply', 'trigger', triggerObject(tr.value))
  open.value = false
}
</script>

<template>
  <BaseModal v-model:open="open" :title="title" wide>
    <form
      v-if="el || tr"
      id="element-dialog"
      class="flex flex-col gap-4"
      novalidate
      @submit.prevent="apply"
    >
      <p v-if="shown.length" role="alert" class="text-sm text-danger" data-dialog-problems>
        {{ t('workflows.editor.dialog.problems', { fields: shown.map(label).join(', ') }) }}
      </p>

      <template v-if="el">
        <div class="grid gap-3 sm:grid-cols-3">
          <BaseInput
            v-model="el.id"
            :label="label('id')"
            :error="error('id')"
            required
            :hint="t('workflows.editor.dialog.idHint')"
          />
          <BaseInput v-model="el.nameEn" :label="label('nameEn')" :error="error('nameEn')" />
          <BaseInput v-model="el.nameDe" :label="label('nameDe')" />
        </div>

        <BaseSelect
          v-if="has('action')"
          v-model="el.action"
          :label="label('action')"
          :options="
            withCurrent(
              catalog?.actions.map((a) => a.id),
              el.action,
            )
          "
        />
        <p v-if="action" class="-mt-2 text-sm text-fg-muted">
          {{ action.description }}
          <span v-if="action.undo">{{
            t('workflows.editor.dialog.undo', { action: action.undo })
          }}</span>
        </p>
        <p v-if="error('action')" class="-mt-2 text-sm text-danger">{{ error('action') }}</p>

        <BaseSelect
          v-if="has('workflow')"
          v-model="el.workflow"
          :label="label('workflow')"
          :options="withCurrent(catalog?.workflows, el.workflow)"
        />
        <p v-if="error('workflow')" class="-mt-2 text-sm text-danger">{{ error('workflow') }}</p>

        <BaseSelect
          v-if="has('form')"
          v-model="el.form"
          :label="label('form')"
          :options="withCurrent(catalog?.forms, el.form)"
        />
        <p v-if="error('form')" class="-mt-2 text-sm text-danger">{{ error('form') }}</p>

        <template v-if="has('attached_to')">
          <div class="grid gap-3 sm:grid-cols-3">
            <BaseSelect
              v-model="el.attachedTo"
              :label="label('attachedTo')"
              :options="withCurrent(idOptions, el.attachedTo)"
            />
            <BaseSelect
              v-model="el.event"
              :label="label('event')"
              :options="[
                { value: 'error', label: t('workflows.editor.dialog.eventError') },
                { value: 'timer', label: t('workflows.editor.dialog.eventTimer') },
              ]"
            />
            <BaseInput
              v-if="el.event === 'error'"
              v-model="el.errorCode"
              :label="label('errorCode')"
              :hint="t('workflows.editor.dialog.errorCodeHint')"
            />
            <BaseInput
              v-else
              v-model="el.after"
              :label="label('after')"
              :hint="t('workflows.editor.dialog.durationHint')"
            />
          </div>
          <p v-if="error('attachedTo')" class="-mt-2 text-sm text-danger">
            {{ error('attachedTo') }}
          </p>
        </template>

        <BaseInput
          v-if="has('wait')"
          v-model="el.wait"
          :label="label('wait')"
          :error="error('wait')"
          :hint="t('workflows.editor.dialog.durationHint')"
        />

        <BaseSelect
          v-if="has('task')"
          v-model="el.task"
          :label="label('task')"
          :options="withCurrent(idOptions, el.task)"
        />

        <fieldset v-if="has('input')" class="flex flex-col gap-2">
          <legend class="mb-1 text-sm font-medium">{{ label('input') }}</legend>
          <p class="text-sm text-fg-muted">{{ t('workflows.editor.dialog.inputHint') }}</p>
          <div
            v-for="(r, i) in el.input"
            :key="i"
            class="grid grid-cols-[minmax(0,1fr)_minmax(0,2fr)_auto] items-end gap-2"
            data-row="input"
          >
            <BaseInput v-model="r.key" :label="label('key')" :hint="fieldInfo(r.key)" />
            <BaseInput v-model="r.value" :label="label('value')" />
            <IconButton
              icon="delete"
              :label="t('workflows.editor.dialog.removeRow', { key: r.key || i + 1 })"
              @click="el.input.splice(i, 1)"
            />
          </div>
          <div>
            <BaseButton variant="secondary" size="sm" @click="addRow(el.input)">
              {{ t('workflows.editor.dialog.addInput') }}
            </BaseButton>
          </div>
        </fieldset>

        <fieldset v-if="has('output')" class="flex flex-col gap-2">
          <legend class="mb-1 text-sm font-medium">{{ label('output') }}</legend>
          <p class="text-sm text-fg-muted">{{ outputHint }}</p>
          <div
            v-for="(r, i) in el.output"
            :key="i"
            class="grid grid-cols-[minmax(0,1fr)_minmax(0,2fr)_auto] items-end gap-2"
            data-row="output"
          >
            <BaseInput v-model="r.key" :label="label('variable')" />
            <BaseInput v-model="r.value" :label="label('expression')" />
            <IconButton
              icon="delete"
              :label="t('workflows.editor.dialog.removeRow', { key: r.key || i + 1 })"
              @click="el.output.splice(i, 1)"
            />
          </div>
          <div>
            <BaseButton variant="secondary" size="sm" @click="addRow(el.output)">
              {{ t('workflows.editor.dialog.addOutput') }}
            </BaseButton>
          </div>
        </fieldset>

        <div v-if="has('retries') || has('timeout')" class="grid gap-3 sm:grid-cols-2">
          <BaseInput
            v-if="has('retries')"
            v-model="el.retries"
            type="number"
            inputmode="numeric"
            :label="label('retries')"
            :hint="t('workflows.editor.dialog.retriesHint')"
          />
          <BaseInput
            v-if="has('timeout')"
            v-model="el.timeout"
            :label="label('timeout')"
            :hint="t('workflows.editor.dialog.durationHint')"
          />
        </div>

        <fieldset v-if="has('poll')" class="flex flex-col gap-2">
          <legend class="mb-1 text-sm font-medium">{{ label('poll') }}</legend>
          <p class="text-sm text-fg-muted">{{ t('workflows.editor.dialog.pollHint') }}</p>
          <div class="grid gap-3 sm:grid-cols-3">
            <BaseInput v-model="el.pollUntil" :label="label('pollUntil')" />
            <BaseInput v-model="el.pollEvery" :label="label('pollEvery')" />
            <BaseInput v-model="el.pollTimeout" :label="label('pollTimeout')" />
          </div>
        </fieldset>

        <BaseSelect
          v-if="has('compensation')"
          v-model="el.compensation"
          :label="label('compensation')"
          :options="withCurrent(idOptions, el.compensation)"
        />

        <label v-if="has('terminate')" class="flex items-center gap-2">
          <input v-model="el.terminate" type="checkbox" class="size-4 accent-primary" />
          {{ label('terminate') }}
        </label>

        <fieldset v-if="has('flows')" class="flex flex-col gap-2">
          <legend class="mb-1 text-sm font-medium">{{ label('flows') }}</legend>
          <p class="text-sm text-fg-muted">{{ t('workflows.editor.dialog.flowsHint') }}</p>
          <p v-if="error('flows')" class="text-sm text-danger">{{ error('flows') }}</p>
          <div
            v-for="(f, i) in el.flows"
            :key="i"
            class="grid grid-cols-[minmax(0,1fr)_minmax(0,2fr)_auto_auto] items-end gap-2"
            data-row="flow"
          >
            <BaseSelect
              v-model="f.to"
              :label="label('to')"
              :options="withCurrent(idOptions, f.to)"
            />
            <BaseInput v-model="f.when" :label="label('when')" :disabled="f.default" />
            <label class="flex items-center gap-2 pb-2 text-sm">
              <input v-model="f.default" type="checkbox" class="size-4 accent-primary" />
              {{ label('default') }}
            </label>
            <IconButton
              icon="delete"
              :label="t('workflows.editor.dialog.removeRow', { key: f.to || i + 1 })"
              @click="el.flows.splice(i, 1)"
            />
          </div>
          <div>
            <BaseButton
              variant="secondary"
              size="sm"
              @click="el.flows.push({ to: '', when: '', default: false })"
            >
              {{ t('workflows.editor.dialog.addFlow') }}
            </BaseButton>
          </div>
        </fieldset>

        <BaseInput
          v-if="has('next')"
          v-model="el.next"
          :label="label('next')"
          :error="error('next')"
          :hint="[t('workflows.editor.dialog.nextHint'), idHint].filter(Boolean).join(' ')"
        />
      </template>

      <template v-else-if="tr">
        <BaseSelect
          v-model="tr.kind"
          :label="label('kind')"
          :options="
            TRIGGER_KINDS.map((k) => ({ value: k, label: t(`workflows.editor.dialog.kinds.${k}`) }))
          "
        />
        <template v-if="tr.kind === 'schedule'">
          <BaseInput
            v-model="tr.schedule"
            :label="label('schedule')"
            :error="error('schedule')"
            :hint="t('workflows.editor.dialog.scheduleHint')"
          />
          <BaseInput
            v-model="tr.timezone"
            :label="label('timezone')"
            :hint="t('workflows.editor.dialog.timezoneHint')"
          />
          <label class="flex items-center gap-2">
            <input v-model="tr.overlap" type="checkbox" class="size-4 accent-primary" />
            {{ label('overlap') }}
          </label>
        </template>
        <template v-else>
          <BaseSelect
            v-if="tr.kind === 'webhook'"
            v-model="tr.webhook"
            :label="label('webhook')"
            :options="withCurrent(catalog?.webhooks, tr.webhook)"
          />
          <p v-if="error('webhook')" class="-mt-2 text-sm text-danger">{{ error('webhook') }}</p>
          <BaseInput
            v-if="tr.kind === 'event'"
            v-model="tr.event"
            :label="label('eventName')"
            :error="error('event')"
            :hint="t('workflows.editor.dialog.eventHint')"
          />
          <BaseInput
            v-model="tr.when"
            :label="label('when')"
            :hint="t(`workflows.editor.dialog.when.${tr.kind}`)"
          />
        </template>
        <p class="text-sm text-fg-muted">{{ t('workflows.editor.dialog.runAsHint') }}</p>
        <fieldset class="flex flex-col gap-2">
          <legend class="mb-1 text-sm font-medium">{{ label('startInput') }}</legend>
          <div
            v-for="(r, i) in tr.input"
            :key="i"
            class="grid grid-cols-[minmax(0,1fr)_minmax(0,2fr)_auto] items-end gap-2"
            data-row="input"
          >
            <BaseInput v-model="r.key" :label="label('variable')" />
            <BaseInput v-model="r.value" :label="label('value')" />
            <IconButton
              icon="delete"
              :label="t('workflows.editor.dialog.removeRow', { key: r.key || i + 1 })"
              @click="tr.input.splice(i, 1)"
            />
          </div>
          <div>
            <BaseButton variant="secondary" size="sm" @click="addRow(tr.input)">
              {{ t('workflows.editor.dialog.addInput') }}
            </BaseButton>
          </div>
        </fieldset>
      </template>
    </form>
    <template #footer>
      <BaseButton variant="secondary" @click="open = false">
        {{ t('common.cancel') }}
      </BaseButton>
      <BaseButton type="submit" form="element-dialog">
        {{ t(`workflows.editor.dialog.${mode === 'insert' ? 'insert' : 'apply'}`) }}
      </BaseButton>
    </template>
  </BaseModal>
</template>
