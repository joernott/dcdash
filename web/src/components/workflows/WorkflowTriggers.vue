<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script setup lang="ts">
import { useI18n } from 'vue-i18n'

import type { Schemas } from '@/api/client'

/** The triggers of a workflow with their next and last runs (tasks 27.2, 27.4 and 27.5). */
defineProps<{ triggers: Schemas['WorkflowTrigger'][] }>()
const { t, d } = useI18n()

function when(v: string | undefined): string {
  return v ? d(new Date(v), 'short') : t('workflows.triggers.never')
}
</script>

<template>
  <ul class="flex flex-col gap-0.5 text-xs text-fg-muted" data-triggers>
    <li v-for="(tr, i) in triggers" :key="i" :data-trigger="tr.kind">
      <template v-if="tr.kind === 'schedule'">
        {{ t('workflows.triggers.schedule') }}
        <code class="font-mono text-fg">{{ tr.schedule }}</code>
        <span v-if="tr.timezone"> ({{ tr.timezone }})</span>
        <span v-if="tr.overlap">, {{ t('workflows.triggers.overlap') }}</span>
        · {{ t('workflows.triggers.next') }} {{ when(tr.next) }} ·
        {{ t('workflows.triggers.last') }}
        {{ when(tr.last) }}
      </template>
      <template v-else-if="tr.kind === 'webhook' || tr.kind === 'event'">
        {{ t(`workflows.triggers.${tr.kind}`) }}
        <code class="font-mono text-fg">{{ tr.kind === 'webhook' ? tr.webhook : tr.event }}</code>
        <span v-if="tr.when"
          >{{ ' ' + t('workflows.triggers.when') }}
          <code class="font-mono text-fg">{{ tr.when }}</code></span
        >
        · {{ t('workflows.triggers.last') }}
        {{ when(tr.last) }}
      </template>
    </li>
  </ul>
</template>
