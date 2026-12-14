<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<!-- A link back to a page, as a button with only the arrow as large as the action buttons of
     a page (task 28.8.8). The label is its accessible name and its tooltip. -->
<script setup lang="ts">
import { RouterLink, type RouteLocationRaw } from 'vue-router'

import AppIcon from './AppIcon.vue'
import { buttonClasses } from './buttonClasses'

defineProps<{ to: RouteLocationRaw; label: string }>()

const classes = buttonClasses('secondary', 'md')
</script>

<template>
  <RouterLink :to="to" :class="classes" :aria-label="label" :title="label">
    <AppIcon name="back" />
  </RouterLink>
</template>
