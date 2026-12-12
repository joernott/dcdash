<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<!-- The buttons of the workflows in a UI slot of a page (ADR 0011, W5): each opens the start
     page of its workflow with the slot and the page's context. Nothing is shown for users
     who may start no workflow, or if no workflow has a button here. -->
<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'

import AppIcon from '@/components/ui/AppIcon.vue'
import type { IconName } from '@/components/ui/icons'
import { useSessionStore } from '@/stores/session'
import { slotButtons, startQuery, type SlotContext, type WorkflowButton } from '@/workflows/buttons'
import { localized } from '@/workflows/workflows'

/** at is the name of the slot (see GET /api/v1/workflow-slots). */
const props = defineProps<{ at: string; context: SlotContext }>()

const { locale } = useI18n()
const session = useSessionStore()
const buttons = ref<WorkflowButton[]>([])

watch(
  () => [props.at, JSON.stringify(props.context), session.canAny('workflow', 'operate')] as const,
  async () => {
    if (!session.canAny('workflow', 'operate')) {
      buttons.value = []
      return
    }
    try {
      buttons.value = await slotButtons(props.at, props.context)
    } catch {
      buttons.value = [] // the page works without them
    }
  },
  { immediate: true },
)
</script>

<template>
  <span v-if="buttons.length" class="flex flex-wrap items-center gap-1" :data-slot="at">
    <RouterLink
      v-for="b in buttons"
      :key="b.workflow"
      :to="{
        name: 'workflow-start',
        params: { name: b.workflow },
        query: startQuery(at, context),
      }"
      class="link-button inline-flex items-center gap-1"
      :title="localized(b.title, locale, b.workflow)"
    >
      <AppIcon v-if="b.icon" :name="b.icon as IconName" />
      {{ localized(b.label, locale, b.workflow) }}
    </RouterLink>
  </span>
</template>
