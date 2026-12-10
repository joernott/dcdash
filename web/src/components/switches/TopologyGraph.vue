<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'

import BaseButton from '@/components/ui/BaseButton.vue'
import IconButton from '@/components/ui/IconButton.vue'
import { useToastStore } from '@/stores/toast'
import {
  graphData,
  layoutGraph,
  portId,
  textWidth,
  type GraphDatum,
  type Placed,
} from '@/switches/graph'
import { downloadPng } from '@/switches/graphImage'
import { formatVlans } from '@/switches/switches'
import type { TopologyDevice, TopologyPort, TreeNode } from '@/switches/topology'

/**
 * The dependency tree as a graph (task 22.1): switches, their ports and the devices on them,
 * laid out from left to right with d3-hierarchy and drawn as SVG. A port opens and closes on
 * click; the graph moves by dragging and zooms with the buttons or Ctrl + mouse wheel.
 */
const props = defineProps<{ forest: TreeNode[]; filter: string }>()
const { t } = useI18n()
const router = useRouter()

/** Ports opened or closed by the user, by id. */
const expanded = reactive(new Map<string, boolean>())
const scale = ref(1)
const box = ref<HTMLElement | null>(null)
/** The display modes (task 23.3): all devices shown, and only the switches. */
const allDevices = ref(false)
const switchesOnly = ref(false)

const data = computed(() => graphData(props.forest, props.filter, expanded, switchesOnly.value))
const layout = computed(() => layoutGraph(data.value, labelWidth))
const filtering = computed(() => !!props.filter.trim())

/** Full screen and the PNG image (task 23.4). */
const root = ref<HTMLElement | null>(null)
const svgEl = ref<SVGSVGElement | null>(null)
const canFullscreen = typeof document !== 'undefined' && !!document.fullscreenEnabled
const fullscreen = ref(false)
const saving = ref(false)
const toast = useToastStore()

function onFullscreenChange() {
  fullscreen.value = !!root.value && document.fullscreenElement === root.value
}
onMounted(() => document.addEventListener('fullscreenchange', onFullscreenChange))
onBeforeUnmount(() => document.removeEventListener('fullscreenchange', onFullscreenChange))

async function toggleFullscreen() {
  try {
    if (fullscreen.value) await document.exitFullscreen()
    else await root.value?.requestFullscreen()
  } catch {
    toast.error(t('switches.tree.fullscreenFailed'))
  }
}

async function savePng() {
  const svg = svgEl.value
  const b = box.value
  if (!svg || !b) return
  saving.value = true
  try {
    await downloadPng(
      svg,
      layout.value.width,
      layout.value.height,
      getComputedStyle(b).backgroundColor,
    )
  } catch {
    toast.error(t('switches.tree.pngFailed'))
  } finally {
    saving.value = false
  }
}

/** Shortens a text to n characters. */
function cut(s: string, n = 28): string {
  return s.length > n ? `${s.slice(0, n - 1)}…` : s
}

function portText(p: TopologyPort): string {
  const names = p.neighbors.map((n) => n.systemName || n.chassisId).join(', ')
  return names || p.description || ''
}

/** The NetBox object of a device: "app1 (eth0), VM". */
function owner(o: NonNullable<TopologyDevice['netbox']>): string {
  const kind = o.vm ? t('switches.tree.vm') : t('switches.tree.device')
  return o.interface
    ? t('switches.tree.owner', { name: o.name, interface: o.interface, kind })
    : `${o.name}, ${kind}`
}

/** The name of a device: its NetBox object, or else its LLDP name. */
function deviceName(d: TopologyDevice): string {
  if (d.netbox) return owner(d.netbox)
  return d.lldpName ? t('switches.tree.lldpName', { name: d.lldpName }) : ''
}

/** The parts of a label: the main text and the muted rest. */
function parts(d: GraphDatum): [string, string, string] {
  switch (d.kind) {
    case 'switch':
      return [d.node.sw.name, '', '']
    case 'port': {
      const extra = portText(d.port)
      const count = d.devices ? t('switches.tree.devices', d.devices) : ''
      return [d.port.name, cut(extra), count]
    }
    case 'device':
      return [d.device.mac || '–', d.device.ips.join(', '), cut(deviceName(d.device), 40)]
    default:
      return ['', '', '']
  }
}

/** The width of the label of a node, as drawn in the template. */
function labelWidth(d: GraphDatum): number {
  if (d.kind === 'switch') return textWidth(d.node.sw.name, 'switch')
  const [a, b, c] = parts(d)
  const gap = d.kind === 'device' ? 8 : 6
  return (
    textWidth(a, 'mono') +
    (b ? gap + textWidth(b, d.kind === 'device' ? 'mono' : 'text') : 0) +
    (c ? gap + textWidth(c, 'text') : 0)
  )
}

/** The tooltip of a node. */
function tooltip(d: GraphDatum): string {
  switch (d.kind) {
    case 'switch': {
      const s = d.node.sw
      const lines = [s.hostname && s.hostname !== s.name ? `${s.name} (${s.hostname})` : s.name]
      const via = d.node.via
      if (via) {
        lines.push(
          t('switches.tree.via', {
            port: via.port || '?',
            parent: via.switch,
            parentPort: via.peerPort || '?',
          }),
        )
      }
      for (const a of d.node.also) {
        lines.push(
          t('switches.tree.also', {
            port: a.port || '?',
            other: a.switch,
            otherPort: a.peerPort || '?',
          }),
        )
      }
      if (s.error) lines.push(t('switches.unavailable', { error: s.error }))
      return lines.join('\n')
    }
    case 'port': {
      const p = d.port
      const lines = [`${d.sw.name} ${p.name}`]
      if (p.description) lines.push(p.description)
      const names = p.neighbors.map((n) => n.systemName || n.chassisId).join(', ')
      if (names) lines.push(t('switches.tree.lldp', { names }))
      if (d.devices) lines.push(t('switches.tree.devices', d.devices))
      return lines.join('\n')
    }
    case 'device': {
      const x = d.device
      const lines = [x.mac || '–']
      if (x.ips.length) lines.push(`${t('switches.tree.ips')}: ${x.ips.join(', ')}`)
      if (x.netbox) lines.push(`NetBox: ${owner(x.netbox)}`)
      if (x.lldpName) lines.push(t('switches.tree.lldpName', { name: x.lldpName }))
      if (x.vlans.length) lines.push(`VLAN: ${formatVlans(x.vlans)}`)
      return lines.join('\n')
    }
    default:
      return ''
  }
}

function switchHref(name: string): string {
  return router.resolve({ name: 'switches', params: { switch: name } }).href
}

function openSwitch(name: string) {
  void router.push({ name: 'switches', params: { switch: name } })
}

function toggle(n: Placed) {
  if (n.datum.kind !== 'port' || filtering.value || !n.datum.devices) return
  expanded.set(n.datum.id, n.datum.collapsed)
}

/** Switches between all devices shown and all hidden. */
function toggleDevices() {
  const open = !allDevices.value
  for (const s of props.forest.flatMap(allSwitches)) {
    for (const p of s.sw.ports) expanded.set(portId(s.sw.name, p.name), open)
  }
  allDevices.value = open
}

function allSwitches(n: TreeNode): TreeNode[] {
  return [n, ...n.children.flatMap(allSwitches)]
}

const ZOOM = [0.25, 0.4, 0.5, 0.67, 0.8, 0.9, 1, 1.25, 1.5, 2]

function zoom(dir: 1 | -1) {
  const i = ZOOM.findIndex((z) => z >= scale.value - 0.001)
  const at = i < 0 ? ZOOM.length - 1 : i
  scale.value = ZOOM[Math.min(ZOOM.length - 1, Math.max(0, at + dir))]!
}

/** Zooms so the whole graph fits, but not larger than 100 %. */
function fit() {
  const b = box.value
  const l = layout.value
  if (!b || !l.width || !l.height) return
  const s = Math.min(1, (b.clientWidth - 4) / l.width, (b.clientHeight - 4) / l.height)
  scale.value = Math.max(0.1, Math.floor(s * 100) / 100)
}

function onWheel(e: WheelEvent) {
  if (!e.ctrlKey) return
  e.preventDefault()
  zoom(e.deltaY < 0 ? 1 : -1)
}

/** Moving the graph by dragging its background. */
let drag: { x: number; y: number; left: number; top: number } | null = null

function onDown(e: PointerEvent) {
  const b = box.value
  if (!b || e.button !== 0 || (e.target as Element).closest('a, [role="button"]')) return
  drag = { x: e.clientX, y: e.clientY, left: b.scrollLeft, top: b.scrollTop }
  b.setPointerCapture?.(e.pointerId)
}

function onMove(e: PointerEvent) {
  const b = box.value
  if (!drag || !b) return
  b.scrollLeft = drag.left - (e.clientX - drag.x)
  b.scrollTop = drag.top - (e.clientY - drag.y)
}

function onUp() {
  drag = null
}
</script>

<template>
  <div
    ref="root"
    class="flex flex-col gap-2"
    :class="fullscreen ? 'h-full overflow-hidden bg-surface p-4 text-fg' : ''"
    data-graph-root
  >
    <div class="flex flex-wrap items-center gap-2">
      <IconButton icon="zoomOut" :label="t('switches.tree.zoomOut')" @click="zoom(-1)" />
      <span class="w-12 text-center text-sm tabular-nums" data-zoom>
        {{ Math.round(scale * 100) }} %
      </span>
      <IconButton icon="zoomIn" :label="t('switches.tree.zoomIn')" @click="zoom(1)" />
      <IconButton icon="fit" :label="t('switches.tree.fit')" @click="fit" />
      <IconButton
        v-if="canFullscreen"
        :icon="fullscreen ? 'exitFullscreen' : 'fullscreen'"
        :label="fullscreen ? t('switches.tree.exitFullscreen') : t('switches.tree.fullscreen')"
        data-fullscreen
        @click="toggleFullscreen"
      />
      <IconButton
        icon="download"
        :label="t('switches.tree.png')"
        :loading="saving"
        :disabled="!layout.nodes.length"
        data-png
        @click="savePng"
      />
      <BaseButton
        variant="secondary"
        size="sm"
        :disabled="filtering || switchesOnly"
        data-toggle="devices"
        @click="toggleDevices"
      >
        {{ allDevices ? t('switches.tree.collapseAll') : t('switches.tree.expandAll') }}
      </BaseButton>
      <BaseButton
        variant="secondary"
        size="sm"
        :disabled="filtering"
        data-toggle="switches"
        @click="switchesOnly = !switchesOnly"
      >
        {{ switchesOnly ? t('switches.tree.withDevices') : t('switches.tree.switchesOnly') }}
      </BaseButton>
    </div>
    <p class="text-sm text-fg-muted">{{ t('switches.tree.graphHint') }}</p>
    <div
      ref="box"
      class="min-h-48 cursor-grab touch-none overflow-auto rounded-lg border border-border bg-surface-raised active:cursor-grabbing"
      :class="fullscreen ? 'flex-1' : 'max-h-[75vh]'"
      data-graph
      @pointerdown="onDown"
      @pointermove="onMove"
      @pointerup="onUp"
      @pointercancel="onUp"
      @wheel="onWheel"
    >
      <svg
        ref="svgEl"
        :width="layout.width * scale"
        :height="layout.height * scale"
        :viewBox="`0 0 ${layout.width} ${layout.height}`"
        role="group"
        :aria-label="t('switches.tree.graphLabel')"
        class="block select-none text-xs"
      >
        <g fill="none">
          <path
            v-for="e in layout.edges"
            :key="e.id"
            :d="e.path"
            :class="e.dashed ? 'stroke-primary' : 'stroke-fg-muted/50'"
            :stroke-width="e.dashed ? 1.5 : 1"
            :stroke-dasharray="e.dashed ? '5 4' : undefined"
            :data-edge="e.dashed ? 'also' : 'tree'"
          >
            <title v-if="e.dashed && e.to.kind === 'switch'">
              {{ t('switches.tree.redundant', { name: e.to.node.sw.name }) }}
            </title>
          </path>
        </g>
        <g
          v-for="n in layout.nodes"
          :key="n.datum.id"
          :transform="`translate(${n.x},${n.y})`"
          :data-node="n.datum.id"
          :data-kind="n.datum.kind"
        >
          <title>{{ tooltip(n.datum) }}</title>
          <template v-if="n.datum.kind === 'switch'">
            <circle
              r="7"
              :class="n.datum.node.sw.status === 'ok' ? 'fill-primary' : 'fill-danger'"
            />
            <a
              :href="switchHref(n.datum.node.sw.name)"
              class="outline-none [&:focus-visible>text]:underline"
              @click.prevent="openSwitch(n.datum.node.sw.name)"
            >
              <text
                :x="n.left ? -11 : 11"
                dy="0.32em"
                :text-anchor="n.left ? 'end' : 'start'"
                class="halo text-sm font-semibold"
                :class="n.datum.node.sw.status === 'ok' ? 'fill-primary' : 'fill-danger'"
              >
                {{ n.datum.node.sw.name }}
              </text>
            </a>
          </template>
          <g
            v-else-if="n.datum.kind === 'port'"
            :role="n.datum.devices && !filtering ? 'button' : undefined"
            :tabindex="n.datum.devices && !filtering ? 0 : undefined"
            :aria-expanded="n.datum.devices && !filtering ? !n.datum.collapsed : undefined"
            :class="
              n.datum.devices && !filtering
                ? 'cursor-pointer outline-none [&:focus-visible>text]:underline'
                : ''
            "
            @click="toggle(n)"
            @keydown.enter.prevent="toggle(n)"
            @keydown.space.prevent="toggle(n)"
          >
            <circle
              r="5"
              stroke-width="1.5"
              class="stroke-primary"
              :class="n.datum.collapsed && n.datum.devices ? 'fill-primary' : 'fill-surface'"
            />
            <text
              :x="n.left ? -9 : 9"
              dy="0.32em"
              :text-anchor="n.left ? 'end' : 'start'"
              class="halo fill-fg"
            >
              <tspan class="font-mono font-medium">{{ parts(n.datum)[0] }}</tspan>
              <tspan v-if="parts(n.datum)[1]" dx="6">{{ parts(n.datum)[1] }}</tspan>
              <tspan v-if="parts(n.datum)[2]" dx="6" class="fill-fg-muted">
                {{ parts(n.datum)[2] }}
              </tspan>
            </text>
          </g>
          <template v-else-if="n.datum.kind === 'device'">
            <circle r="3.5" class="fill-fg-muted" />
            <text x="8" dy="0.32em" class="halo fill-fg">
              <tspan class="font-mono">{{ parts(n.datum)[0] }}</tspan>
              <tspan v-if="parts(n.datum)[1]" dx="8" class="font-mono">
                {{ parts(n.datum)[1] }}
              </tspan>
              <tspan v-if="parts(n.datum)[2]" dx="8" class="fill-fg-muted">
                {{ parts(n.datum)[2] }}
              </tspan>
            </text>
          </template>
        </g>
      </svg>
    </div>
  </div>
</template>

<style scoped>
/* The background color around the labels, so links don't run through them. */
.halo {
  paint-order: stroke;
  stroke: var(--color-surface-raised);
  stroke-width: 3px;
  stroke-linejoin: round;
}
</style>
