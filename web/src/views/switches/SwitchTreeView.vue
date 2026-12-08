<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'

import { api, unwrap } from '@/api/client'
import { errorMessage } from '@/api/errors'
import TopologyGraph from '@/components/switches/TopologyGraph.vue'
import TopologyNode from '@/components/switches/TopologyNode.vue'
import BaseInput from '@/components/ui/BaseInput.vue'
import BaseSelect from '@/components/ui/BaseSelect.vue'
import IconButton from '@/components/ui/IconButton.vue'
import { buildForest, countDevices, type Topology } from '@/switches/topology'

/**
 * /switches-tree: the dependency tree of the switches (task 21.6). The switches hang below
 * the switch they are connected to; the devices on their ports are the leaves. It shows as a
 * graph (task 22.1) or as a list of tables, which is easier to read with a screen reader.
 */
const i18n = useI18n()
const { t } = i18n

/** The root chosen by the user; '' is the server's suggestion. */
const ROOT_KEY = 'dcdash.switchTreeRoot'
/** The view chosen by the user: graph or list. */
const VIEW_KEY = 'dcdash.switchTreeView'
const VIEWS = ['graph', 'list'] as const
type View = (typeof VIEWS)[number]

const topology = ref<Topology | null>(null)
const loading = ref(false)
const error = ref('')
const filter = ref('')
const root = ref(localStorage.getItem(ROOT_KEY) ?? '')
const view = ref<View>(localStorage.getItem(VIEW_KEY) === 'list' ? 'list' : 'graph')

const rootOptions = computed(() => [
  {
    value: '',
    label: topology.value?.root
      ? t('switches.tree.autoRoot', { name: topology.value.root })
      : t('switches.tree.auto'),
  },
  ...(topology.value?.switches ?? []).map((s) => ({ value: s.name, label: s.name })),
])
const forest = computed(() => (topology.value ? buildForest(topology.value, root.value) : []))
const devices = computed(() => (topology.value ? countDevices(topology.value) : 0))

function setRoot(v: string) {
  root.value = v
  if (v) localStorage.setItem(ROOT_KEY, v)
  else localStorage.removeItem(ROOT_KEY)
}

function setView(v: View) {
  view.value = v
  localStorage.setItem(VIEW_KEY, v)
}

async function load() {
  loading.value = true
  try {
    topology.value = await unwrap(api.GET('/api/v1/switches/topology'))
    error.value = ''
  } catch (e) {
    error.value = errorMessage(i18n, e)
  } finally {
    loading.value = false
  }
}

onMounted(load)
</script>

<template>
  <div class="flex flex-col gap-6">
    <RouterLink
      :to="{ name: 'switches' }"
      class="-mb-4 self-start text-sm text-primary hover:underline"
      >← {{ t('switches.back') }}</RouterLink
    >
    <div class="flex flex-wrap items-start justify-between gap-x-6 gap-y-3">
      <h1 class="text-2xl font-semibold sm:pt-7">{{ t('switches.tree.title') }}</h1>
      <form class="flex flex-wrap items-start gap-3" role="search" @submit.prevent>
        <BaseSelect
          :model-value="root"
          :label="t('switches.tree.root')"
          :options="rootOptions"
          @update:model-value="setRoot"
        />
        <BaseInput
          v-model="filter"
          :label="t('switches.tree.filter')"
          :hint="t('switches.tree.filterHint')"
          inputmode="search"
        />
        <div class="pt-6">
          <IconButton
            icon="refresh"
            :label="t('home.refresh')"
            size="md"
            :loading="loading"
            @click="load"
          />
        </div>
      </form>
    </div>
    <p class="text-sm text-fg-muted">{{ t('switches.tree.hint') }}</p>

    <p
      v-if="error"
      role="alert"
      class="rounded-md border border-danger px-3 py-2 text-sm text-danger"
    >
      {{ error }}
    </p>
    <template v-else-if="topology">
      <p v-if="topology.switches.length === 0" class="text-fg-muted">
        {{ t('switches.none') }}
      </p>
      <template v-else>
        <p class="text-sm" data-summary>
          {{
            t('switches.tree.summary', {
              switches: t('switches.tree.switchCount', topology.switches.length),
              devices: t('switches.tree.devices', devices),
            })
          }}
          <span v-if="!topology.netbox && !topology.netboxError" class="text-fg-muted">
            {{ t('switches.tree.noNetBox') }}
          </span>
        </p>
        <p v-if="topology.netboxError" class="text-sm text-warning" role="status">
          {{ t('switches.tree.netboxFailed', { error: topology.netboxError }) }}
        </p>
        <div>
          <div
            role="tablist"
            :aria-label="t('switches.tree.views')"
            class="flex gap-1 border-b border-border"
          >
            <button
              v-for="x in VIEWS"
              :id="`tree-tab-${x}`"
              :key="x"
              type="button"
              role="tab"
              :aria-selected="view === x"
              aria-controls="tree-panel"
              class="-mb-px rounded-t-md border px-3 py-2 text-sm font-medium focus-visible:outline-2 focus-visible:outline-focus"
              :class="
                view === x
                  ? 'border-border border-b-surface bg-surface text-fg'
                  : 'border-transparent text-fg-muted hover:text-fg'
              "
              @click="setView(x)"
            >
              {{ t(`switches.tree.${x}`) }}
            </button>
          </div>
          <div id="tree-panel" role="tabpanel" :aria-labelledby="`tree-tab-${view}`" class="pt-4">
            <TopologyGraph v-if="view === 'graph'" :forest="forest" :filter="filter" />
            <ul v-else class="flex flex-col gap-6" :aria-label="t('switches.tree.title')">
              <TopologyNode v-for="n in forest" :key="n.sw.name" :node="n" :filter="filter" />
            </ul>
          </div>
        </div>
      </template>
    </template>
  </div>
</template>
