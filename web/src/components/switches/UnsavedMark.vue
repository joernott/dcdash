<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<!-- An exclamation mark next to the UI and SSH buttons of a switch whose running configuration
     is not saved (task 21.2). -->
<script setup lang="ts">
import { useI18n } from 'vue-i18n'

import AppIcon from '@/components/ui/AppIcon.vue'

defineProps<{ name: string }>()

const { t } = useI18n()
</script>

<template>
  <span
    role="img"
    class="inline-flex items-center text-warning"
    :aria-label="t('switches.unsaved', { name })"
    :title="t('switches.unsaved', { name })"
    data-unsaved
  >
    <AppIcon name="unsaved" />
  </span>
</template>
