<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<!-- A form of a workflow (ADR 0012), rendered by Vueform with dcdash's colors and language. -->
<script setup lang="ts">
import { computed, getCurrentInstance, onMounted, ref, shallowRef, watch } from 'vue'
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
  validate: () => Promise<void>
  invalid: boolean
}
const form$ = shallowRef<Form$ | null>(null)

const schema = computed(() => toVueform(props.form, locale.value, props.load, props.values))
const deps = computed(() => sourceDependencies(props.form))

function ruleMessages(): RuleMessages {
  const m = (l: 'en' | 'de') => ({
    mac: t('forms.rules.mac', {}, { locale: l }),
    cidr: t('forms.rules.cidr', {}, { locale: l }),
    hostname: t('forms.rules.hostname', {}, { locale: l }),
  })
  return { en: m('en'), de: m('de') }
}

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
  <div class="flex flex-col gap-4">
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
