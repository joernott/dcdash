<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script setup lang="ts">
import { computed, ref, useId } from 'vue'
import { useI18n } from 'vue-i18n'

import DataTable from '@/components/ui/DataTable.vue'
import IconButton from '@/components/ui/IconButton.vue'
import {
  EVENT_R,
  GATEWAY_R,
  layoutDiagram,
  type Diagram,
  type DiagramNode,
  type ElementState,
  type PlacedNode,
} from '@/workflows/diagram'
import { localized } from '@/workflows/workflows'

/**
 * The read-only diagram of a workflow (task 26.4, W6), optionally with the state of an
 * instance. The list shows the same as text and is the accessible alternative: screen
 * readers get the list; the drawing is an image.
 */
const props = withDefaults(
  defineProps<{
    diagram: Diagram
    states?: Map<string, ElementState>
    /** The elements can be chosen (the workflow editor, task 28.5). */
    selectable?: boolean
    /** The marked element. */
    selected?: string
  }>(),
  {
    states: undefined,
    selectable: false,
    selected: '',
  },
)
const emit = defineEmits<{ select: [id: string] }>()
const { t, locale } = useI18n()
const uid = useId()

const view = ref<'diagram' | 'list'>('diagram')
const scale = ref(1)
const box = ref<HTMLElement | null>(null)
const layout = computed(() => layoutDiagram(props.diagram))
const byId = computed(() => new Map(props.diagram.nodes.map((n) => [n.id, n])))

function name(n: DiagramNode | undefined, id = ''): string {
  return localized(n?.name, locale.value, n?.id ?? id)
}
function cut(s: string, n: number): string {
  return s.length > n ? `${s.slice(0, n - 1)}…` : s
}
function typeLabel(n: DiagramNode): string {
  return t(`workflows.diagram.types.${n.type}`)
}
function stateOf(id: string): ElementState {
  return props.states?.get(id) ?? ''
}
/** The stroke of an element by its state. */
function stroke(id: string): string {
  if (props.selected && id === props.selected) return 'stroke-primary'
  switch (stateOf(id)) {
    case 'active':
      return 'stroke-primary'
    case 'incident':
      return 'stroke-danger'
    case 'done':
      return 'stroke-success'
    case 'compensated':
      return 'stroke-warning'
    default:
      return 'stroke-fg-muted'
  }
}
function strokeWidth(p: PlacedNode): number {
  if (props.selected && p.node.id === props.selected) return 3
  const s = stateOf(p.node.id)
  if (s === 'active' || s === 'incident') return 3
  return p.node.type === 'endEvent' ? 3 : 1.5
}
/** The tooltip of an element. */
function tooltip(n: DiagramNode): string {
  const lines = [`${name(n)} (${typeLabel(n)})`]
  if (n.action) lines.push(t('workflows.diagram.action', { action: n.action }))
  if (n.workflow) lines.push(t('workflows.diagram.calls', { workflow: n.workflow }))
  if (n.type === 'boundaryEvent') lines.push(boundaryText(n))
  if (n.compensationOf) {
    lines.push(
      t('workflows.diagram.undoes', {
        task: name(byId.value.get(n.compensationOf), n.compensationOf),
      }),
    )
  }
  const s = stateOf(n.id)
  if (s) lines.push(t(`workflows.diagram.states.${s}`))
  return lines.join('\n')
}
function boundaryText(n: DiagramNode): string {
  if (n.event === 'timer') return t('workflows.diagram.onTimer')
  return n.errorCode
    ? t('workflows.diagram.onErrorCode', { code: n.errorCode })
    : t('workflows.diagram.onError')
}

/** The rows of the list: every element with its outgoing flows. */
const rows = computed(() =>
  props.diagram.nodes.map((n) => ({
    n,
    next: props.diagram.edges
      .filter((e) => e.from === n.id)
      .map((e) => {
        const to = name(byId.value.get(e.to), e.to)
        if (e.kind === 'compensation') return t('workflows.diagram.undoneBy', { task: to })
        if (e.kind === 'default') return t('workflows.diagram.otherwise', { to })
        return e.when ? t('workflows.diagram.when', { to, when: e.when }) : to
      }),
  })),
)
type Row = (typeof rows.value)[number]
const columns = computed(() => [
  { key: 'element', label: t('workflows.columns.element') },
  { key: 'type', label: t('workflows.diagram.type') },
  { key: 'next', label: t('workflows.diagram.next') },
  ...(props.states ? [{ key: 'state', label: t('workflows.columns.state') }] : []),
])

const ZOOM = [0.4, 0.5, 0.67, 0.8, 0.9, 1, 1.25, 1.5]
function zoom(dir: 1 | -1) {
  const i = ZOOM.findIndex((z) => z >= scale.value - 0.001)
  const at = i < 0 ? ZOOM.length - 1 : i
  scale.value = ZOOM[Math.min(ZOOM.length - 1, Math.max(0, at + dir))]!
}
/** Zooms so the whole diagram is as wide as the box, but not larger than 100 %. */
function fit() {
  const b = box.value
  const l = layout.value
  if (!b || !l.width) return
  scale.value = Math.max(0.2, Math.min(1, Math.floor(((b.clientWidth - 4) / l.width) * 100) / 100))
}
function choose(id: string) {
  if (props.selectable) emit('select', id)
}
function onKey(ev: KeyboardEvent, id: string) {
  if (ev.key !== 'Enter' && ev.key !== ' ') return
  ev.preventDefault()
  choose(id)
}

/** The points of a gateway's diamond. */
const diamond = `0,${-GATEWAY_R} ${GATEWAY_R},0 0,${GATEWAY_R} ${-GATEWAY_R},0`
</script>

<template>
  <div class="flex flex-col gap-2" data-diagram>
    <div class="flex flex-wrap items-center gap-2">
      <div
        class="flex rounded-md border border-border"
        role="group"
        :aria-label="t('workflows.diagram.view')"
      >
        <button
          v-for="v in ['diagram', 'list'] as const"
          :key="v"
          type="button"
          class="px-3 py-1 text-sm first:rounded-l-md last:rounded-r-md focus-visible:outline-2 focus-visible:outline-focus"
          :class="view === v ? 'bg-primary text-primary-fg' : 'hover:bg-surface-sunken'"
          :aria-pressed="view === v"
          :data-view="v"
          @click="view = v"
        >
          {{ t(`workflows.diagram.${v}`) }}
        </button>
      </div>
      <template v-if="view === 'diagram'">
        <IconButton icon="zoomOut" :label="t('workflows.diagram.zoomOut')" @click="zoom(-1)" />
        <span class="w-12 text-center text-sm tabular-nums">{{ Math.round(scale * 100) }} %</span>
        <IconButton icon="zoomIn" :label="t('workflows.diagram.zoomIn')" @click="zoom(1)" />
        <IconButton icon="fit" :label="t('workflows.diagram.fit')" @click="fit" />
      </template>
    </div>

    <div
      v-if="view === 'diagram'"
      ref="box"
      role="region"
      tabindex="0"
      :aria-label="t('workflows.diagram.title')"
      class="max-h-[70vh] overflow-auto rounded-lg border border-border bg-surface-raised focus-visible:outline-2 focus-visible:outline-focus"
    >
      <svg
        :width="layout.width * scale"
        :height="layout.height * scale"
        :viewBox="`0 0 ${layout.width} ${layout.height}`"
        :role="selectable ? 'group' : 'img'"
        data-drawing
        :aria-label="
          t(selectable ? 'workflows.diagram.labelSelectable' : 'workflows.diagram.label')
        "
        class="block text-xs select-none"
      >
        <defs>
          <marker
            :id="`${uid}-arrow`"
            viewBox="0 0 10 10"
            refX="10"
            refY="5"
            markerWidth="7"
            markerHeight="7"
            orient="auto-start-reverse"
          >
            <path d="M0,0 L10,5 L0,10 z" class="fill-fg-muted" />
          </marker>
        </defs>
        <g fill="none">
          <path
            v-for="e in layout.edges"
            :key="e.id"
            :d="e.path"
            class="stroke-fg-muted"
            stroke-width="1.25"
            :stroke-dasharray="e.edge.kind === 'compensation' ? '4 3' : undefined"
            :marker-end="`url(#${uid}-arrow)`"
            :data-edge="`${e.edge.from}>${e.edge.to}`"
          >
            <title v-if="e.edge.when">{{ e.edge.when }}</title>
            <title v-else-if="e.edge.kind === 'default'">
              {{ t('workflows.diagram.default') }}
            </title>
          </path>
        </g>
        <g
          v-for="p in layout.nodes"
          :key="p.node.id"
          :transform="`translate(${p.x},${p.y})`"
          :data-element="p.node.id"
          :data-state="stateOf(p.node.id) || undefined"
          :data-selected="selected === p.node.id || undefined"
          :role="selectable ? 'button' : undefined"
          :tabindex="selectable ? 0 : undefined"
          :aria-label="selectable ? tooltip(p.node) : undefined"
          :aria-pressed="selectable ? selected === p.node.id : undefined"
          :class="
            selectable ? 'cursor-pointer focus-visible:outline-2 focus-visible:outline-focus' : ''
          "
          @click="choose(p.node.id)"
          @keydown="onKey($event, p.node.id)"
        >
          <title>{{ tooltip(p.node) }}</title>
          <template v-if="p.shape === 'task'">
            <rect
              :x="-p.w / 2"
              :y="-p.h / 2"
              :width="p.w"
              :height="p.h"
              rx="8"
              class="fill-surface"
              :class="stroke(p.node.id)"
              :stroke-width="strokeWidth(p)"
              :stroke-dasharray="p.node.compensationOf ? '4 3' : undefined"
            />
            <text
              :y="p.node.action || p.node.workflow ? -4 : 4"
              text-anchor="middle"
              class="fill-fg"
            >
              {{ cut(name(p.node), 22) }}
            </text>
            <text
              v-if="p.node.action || p.node.workflow"
              y="13"
              text-anchor="middle"
              class="fill-fg-muted font-mono text-[10px]"
            >
              {{ cut(p.node.action || p.node.workflow || '', 26) }}
            </text>
          </template>
          <template v-else-if="p.shape === 'gateway'">
            <polygon
              :points="diamond"
              class="fill-surface"
              :class="stroke(p.node.id)"
              :stroke-width="strokeWidth(p)"
            />
            <text y="5" text-anchor="middle" class="fill-fg text-sm">
              {{ p.node.type === 'parallelGateway' ? '+' : '×' }}
            </text>
            <text :y="GATEWAY_R + 14" text-anchor="middle" class="fill-fg-muted">
              {{ cut(name(p.node), 24) }}
            </text>
          </template>
          <template v-else-if="p.shape === 'boundary'">
            <circle
              :r="p.w / 2"
              class="fill-surface"
              :class="stroke(p.node.id)"
              stroke-width="1.5"
            />
            <text y="4" text-anchor="middle" class="fill-fg text-[10px]">
              {{ p.node.event === 'timer' ? '⏱' : '!' }}
            </text>
          </template>
          <template v-else>
            <circle
              :r="EVENT_R"
              class="fill-surface"
              :class="stroke(p.node.id)"
              :stroke-width="strokeWidth(p)"
            />
            <circle
              v-if="!['startEvent', 'endEvent'].includes(p.node.type)"
              :r="EVENT_R - 4"
              fill="none"
              :class="stroke(p.node.id)"
              stroke-width="1"
            />
            <text v-if="p.node.compensate" y="4" text-anchor="middle" class="fill-fg text-[11px]">
              ↺
            </text>
            <text
              v-else-if="p.node.type === 'intermediateTimerEvent'"
              y="4"
              text-anchor="middle"
              class="fill-fg text-[11px]"
            >
              ⏱
            </text>
            <text :y="EVENT_R + 14" text-anchor="middle" class="fill-fg-muted">
              {{ cut(name(p.node), 24) }}
            </text>
          </template>
        </g>
      </svg>
    </div>

    <DataTable
      v-else
      :columns="columns"
      :rows="rows"
      :row-key="(r: Row) => r.n.id"
      :caption="t('workflows.diagram.list')"
    >
      <template #cell-element="{ row }">
        <button
          v-if="selectable"
          type="button"
          class="text-left text-primary underline focus-visible:outline-2 focus-visible:outline-focus"
          :aria-pressed="selected === (row as Row).n.id"
          @click="choose((row as Row).n.id)"
        >
          {{ name((row as Row).n) }}
        </button>
        <span v-else>{{ name((row as Row).n) }}</span>
        <span
          v-if="name((row as Row).n) !== (row as Row).n.id"
          class="ml-2 font-mono text-xs text-fg-muted"
        >
          {{ (row as Row).n.id }}
        </span>
      </template>
      <template #cell-type="{ row }">
        {{ typeLabel((row as Row).n) }}
        <span
          v-if="(row as Row).n.action || (row as Row).n.workflow"
          class="block font-mono text-xs text-fg-muted"
        >
          {{ (row as Row).n.action || (row as Row).n.workflow }}
        </span>
        <span v-if="(row as Row).n.attachedTo" class="block text-xs text-fg-muted">
          {{
            t('workflows.diagram.attachedTo', {
              task: name(byId.get((row as Row).n.attachedTo!), (row as Row).n.attachedTo),
            })
          }}, {{ boundaryText((row as Row).n) }}
        </span>
      </template>
      <template #cell-next="{ row }">
        <ul v-if="(row as Row).next.length">
          <li v-for="(x, i) in (row as Row).next" :key="i">{{ x }}</li>
        </ul>
        <span v-else class="text-fg-muted">–</span>
      </template>
      <template #cell-state="{ row }">
        {{
          stateOf((row as Row).n.id)
            ? t(`workflows.diagram.states.${stateOf((row as Row).n.id)}`)
            : '–'
        }}
      </template>
    </DataTable>
  </div>
</template>
