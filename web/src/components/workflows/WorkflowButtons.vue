<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<!-- The buttons of the workflows in a UI slot of a page (ADR 0011, W5): each opens the start
     page of its workflow with the slot and the page's context. Nothing is shown for users
     who may start no workflow, or if no workflow has a button here. -->
<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'

import AppIcon from '@/components/ui/AppIcon.vue'
import { buttonClasses } from '@/components/ui/buttonClasses'
import type { IconName } from '@/components/ui/icons'
import { useSessionStore } from '@/stores/session'
import { slotButtons, startQuery, type SlotContext, type WorkflowButton } from '@/workflows/buttons'
import { localized } from '@/workflows/workflows'

/**
 * at is the name of the slot (see GET /api/v1/workflow-slots). size is that of the buttons
 * next to them; without it, toolbars have large buttons and the actions of a row small ones.
 */
const props = defineProps<{ at: string; context: SlotContext; size?: 'sm' | 'md' }>()

const { locale } = useI18n()
const session = useSessionStore()
const buttons = ref<WorkflowButton[]>([])
// Buttons look like the icon buttons next to them (tasks 28.8.8, 28.8.9). With an icon they
// show only the icon.
const classes = computed(() =>
  buttonClasses('secondary', props.size ?? (props.at.endsWith('.toolbar') ? 'md' : 'sm')),
)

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
      :class="classes"
      :title="localized(b.title ?? b.label, locale, b.workflow)"
      :aria-label="b.icon ? localized(b.label, locale, b.workflow) : undefined"
    >
      <AppIcon v-if="b.icon" :name="b.icon as IconName" />
      <template v-else>{{ localized(b.label, locale, b.workflow) }}</template>
    </RouterLink>
  </span>
</template>
