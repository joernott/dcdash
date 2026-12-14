<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<!-- A form of a workflow (ADR 0012), rendered by Vueform with dcdash's colors and language. -->
<script setup lang="ts">
import {
  computed,
  getCurrentInstance,
  nextTick,
  onBeforeUnmount,
  onMounted,
  ref,
  shallowRef,
  watch,
} from 'vue'
import { useI18n } from 'vue-i18n'

import BaseButton from '@/components/ui/BaseButton.vue'

import { sourceDependencies, toVueform, type FormDefinition, type ItemLoader } from './schema'
import { installVueform, type RuleMessages } from './vueform'

const props = withDefaults(
  defineProps<{
    form: FormDefinition
    load?: ItemLoader
    /** The values the form starts with, instead of its defaults. */
    values?: Record<string, unknown>
    submitLabel: string
    busy?: boolean
    /** Errors the server found: field name -> message; '' for the whole form. */
    errors?: Record<string, string>
  }>(),
  { load: undefined, values: () => ({}), busy: false, errors: () => ({}) },
)
const emit = defineEmits<{ submit: [data: Record<string, unknown>] }>()

const { t, locale } = useI18n()
const ready = ref(false)
const loadError = ref('')

interface Element$ {
  value: unknown
  updateItems?: () => Promise<void>
  messageBag?: { clear: () => void; append: (m: string) => void }
}
interface Form$ {
  el$: (name: string) => Element$ | undefined
  requestData: Record<string, unknown>
  data: Record<string, unknown>
  validate: () => Promise<void>
  invalid: boolean
}
const form$ = shallowRef<Form$ | null>(null)

const schema = computed(() =>
  toVueform(
    props.form,
    locale.value,
    props.load,
    props.values,
    (field) => form$.value?.el$(field)?.value,
  ),
)
const deps = computed(() => sourceDependencies(props.form))

function ruleMessages(): RuleMessages {
  const m = (l: 'en' | 'de') => ({
    mac: t('forms.rules.mac', {}, { locale: l }),
    cidr: t('forms.rules.cidr', {}, { locale: l }),
    hostname: t('forms.rules.hostname', {}, { locale: l }),
    vmid: t('forms.rules.vmid', {}, { locale: l }),
  })
  return { en: m('en'), de: m('de') }
}

// @vueform/multiselect (2.6) sets aria-multiselectable on its combobox input, which ARIA
// doesn't allow there (axe: aria-allowed-attr; its listbox says whether it is multiple), and
// hides its focusable clear button with aria-hidden (axe: aria-hidden-focus): the button gets
// a name instead.
const root = ref<HTMLElement | null>(null)
let observer: MutationObserver | undefined
function fixAria() {
  const r = root.value
  if (!r) return
  for (const el of r.querySelectorAll('[role="combobox"][aria-multiselectable]')) {
    el.removeAttribute('aria-multiselectable')
  }
  for (const el of r.querySelectorAll('[data-clear][aria-hidden]')) {
    el.removeAttribute('aria-hidden')
    el.removeAttribute('aria-roledescription')
    el.setAttribute('aria-label', t('forms.clear'))
  }
}
onMounted(() => {
  if (!root.value || typeof MutationObserver === 'undefined') return
  observer = new MutationObserver(fixAria)
  observer.observe(root.value, {
    subtree: true,
    childList: true,
    attributes: true,
    attributeFilter: ['aria-multiselectable', 'aria-hidden'],
  })
})
onBeforeUnmount(() => observer?.disconnect())

const app = getCurrentInstance()!.appContext.app
onMounted(async () => {
  try {
    await installVueform(app, ruleMessages())
    ready.value = true
  } catch {
    loadError.value = t('forms.loadFailed')
  }
})

// Options that depend on other fields are loaded again when one of these changes.
let last: Record<string, unknown> = {}
// The elements ask for their options while they are set up, before form$ is known: the
// options that depend on other fields are loaded once more when it is.
watch(form$, async (f) => {
  if (!f) return
  await nextTick()
  last = { ...f.data }
  for (const field of Object.keys(deps.value)) void f.el$(field)?.updateItems?.()
})
function changed(data: Record<string, unknown>) {
  for (const [field, on] of Object.entries(deps.value)) {
    if (on.some((d) => JSON.stringify(data[d]) !== JSON.stringify(last[d]))) {
      void form$.value?.el$(field)?.updateItems?.()
    }
  }
  last = { ...data }
}

// Errors from the server, shown at their fields; the rest above the button.
const formErrors = computed(() =>
  Object.entries(props.errors)
    .filter(([name]) => !(name in props.form.elements))
    .map(([, msg]) => msg),
)
watch(
  () => [props.errors, form$.value] as const,
  ([errors, f]) => {
    if (!f) return
    for (const name of Object.keys(props.form.elements)) {
      // The message bag exists once the element is set up.
      const bag = f.el$(name)?.messageBag
      if (typeof bag?.clear !== 'function') continue
      bag.clear()
      if (errors[name]) bag.append(errors[name])
    }
  },
  { deep: true },
)

async function submit() {
  const f = form$.value
  if (!f) return
  await f.validate()
  if (f.invalid) return
  emit('submit', { ...f.requestData })
}
</script>

<template>
  <div ref="root" class="flex flex-col gap-4">
    <p v-if="loadError" role="alert" class="text-danger">{{ loadError }}</p>
    <p v-else-if="!ready" class="text-fg-muted" aria-live="polite">{{ t('forms.loading') }}</p>
    <template v-else>
      <Vueform
        :ref="(c: unknown) => (form$ = c as Form$ | null)"
        :schema="schema"
        :locale="locale.startsWith('de') ? 'de' : 'en'"
        :endpoint="false"
        validate-on="change|step"
        :display-errors="false"
        @change="changed"
        @submit="submit"
      />
      <p v-for="(msg, i) in formErrors" :key="i" role="alert" class="text-sm text-danger">
        {{ msg }}
      </p>
      <div>
        <BaseButton :loading="busy" @click="submit">{{ submitLabel }}</BaseButton>
      </div>
    </template>
  </div>
</template>
