<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'

import DataTable from '@/components/ui/DataTable.vue'
import StatusBadge from '@/components/ui/StatusBadge.vue'
import { formatVlans } from '@/switches/switches'
import {
  shownDevices,
  shownPorts,
  type TopologyDevice,
  type TopologyPort,
  type TreeNode,
} from '@/switches/topology'

/**
 * A switch of the dependency tree with its ports and their devices, and below it the switches
 * connected to it. Ports with few devices, or matching the filter, are open.
 */
defineOptions({ name: 'TopologyNode' })
const props = defineProps<{ node: TreeNode; filter: string }>()
const { t } = useI18n()

/** Ports with at most this many devices are open at first. */
const OPEN_UP_TO = 5

const sw = computed(() => props.node.sw)
const ports = computed(() => shownPorts(sw.value, props.filter))

const columns = computed(() => [
  { key: 'mac', label: t('switches.mac.mac') },
  { key: 'ips', label: t('switches.tree.ips') },
  { key: 'name', label: t('switches.tree.name') },
  { key: 'vlans', label: 'VLAN' },
])

function neighborNames(p: TopologyPort): string {
  return p.neighbors.map((n) => n.systemName || n.chassisId).join(', ')
}

function device(row: unknown): TopologyDevice {
  return row as TopologyDevice
}

/** The NetBox object: "app1 (eth0), VM". */
function owner(o: NonNullable<TopologyDevice['netbox']>): string {
  const kind = o.vm ? t('switches.tree.vm') : t('switches.tree.device')
  return o.interface
    ? t('switches.tree.owner', { name: o.name, interface: o.interface, kind })
    : `${o.name}, ${kind}`
}
</script>

<template>
  <li class="flex flex-col gap-3" :data-switch="sw.name">
    <section
      class="flex flex-col gap-2 rounded-lg border border-border bg-surface-raised p-3"
      :aria-labelledby="`tree-${sw.name}`"
    >
      <div class="flex flex-wrap items-center gap-x-3 gap-y-1">
        <h2 :id="`tree-${sw.name}`" class="text-lg font-semibold">
          <RouterLink
            :to="{ name: 'switches', params: { switch: sw.name } }"
            class="text-primary underline"
            >{{ sw.name }}</RouterLink
          >
        </h2>
        <span v-if="sw.hostname && sw.hostname !== sw.name" class="text-fg-muted">{{
          sw.hostname
        }}</span>
        <StatusBadge v-if="sw.status !== 'ok'" status="error" :label="t('home.error')" />
        <span v-if="props.node.via" class="text-sm text-fg-muted" data-via>
          {{
            t('switches.tree.via', {
              port: props.node.via.port || '?',
              parent: props.node.via.switch,
              parentPort: props.node.via.peerPort || '?',
            })
          }}
        </span>
      </div>
      <p v-if="sw.error" class="text-sm text-danger">
        {{ t('switches.unavailable', { error: sw.error }) }}
      </p>
      <p v-for="a in props.node.also" :key="`${a.port}|${a.switch}`" class="text-sm" data-also>
        {{
          t('switches.tree.also', {
            port: a.port || '?',
            other: a.switch,
            otherPort: a.peerPort || '?',
          })
        }}
      </p>
      <details
        v-for="p in ports"
        :key="p.name"
        :open="!!props.filter.trim() || p.devices.length <= OPEN_UP_TO"
        class="rounded-md border border-border bg-surface"
        :data-port="p.name"
      >
        <summary class="cursor-pointer px-3 py-1.5 text-sm">
          <span class="font-mono font-medium">{{ p.name }}</span>
          <span v-if="p.description" class="ml-2">{{ p.description }}</span>
          <span v-if="p.neighbors.length" class="ml-2 text-fg-muted">
            {{ t('switches.tree.lldp', { names: neighborNames(p) }) }}
          </span>
          <span class="ml-2 text-fg-muted">
            {{ t('switches.tree.devices', p.devices.length) }}
          </span>
        </summary>
        <div class="overflow-x-auto px-3 pb-2">
          <DataTable
            :columns="columns"
            :rows="shownDevices(p, props.filter)"
            :row-key="(r) => `${device(r).mac}|${device(r).lldpName ?? ''}`"
            :caption="t('switches.tree.portCaption', { switch: sw.name, port: p.name })"
            :empty="t('switches.tree.noDevices')"
          >
            <template #cell-mac="{ row }">
              <span class="font-mono">{{ device(row).mac || '–' }}</span>
            </template>
            <template #cell-ips="{ row }">
              <span class="font-mono">{{ device(row).ips.join(', ') || '–' }}</span>
            </template>
            <template #cell-name="{ row }">
              <div v-if="device(row).netbox">{{ owner(device(row).netbox!) }}</div>
              <div v-if="device(row).lldpName" class="text-fg-muted">
                {{ t('switches.tree.lldpName', { name: device(row).lldpName }) }}
              </div>
              <span v-if="!device(row).netbox && !device(row).lldpName">–</span>
            </template>
            <template #cell-vlans="{ row }">
              {{ formatVlans(device(row).vlans) || '–' }}
            </template>
          </DataTable>
        </div>
      </details>
      <p v-if="sw.status === 'ok' && ports.length === 0" class="text-sm text-fg-muted">
        {{ props.filter.trim() ? t('switches.tree.noMatch') : t('switches.tree.noPorts') }}
      </p>
    </section>
    <ul
      v-if="props.node.children.length"
      class="ml-4 flex flex-col gap-3 border-l-2 border-border pl-4"
      :aria-label="t('switches.tree.below', { name: sw.name })"
    >
      <TopologyNode
        v-for="c in props.node.children"
        :key="c.sw.name"
        :node="c"
        :filter="props.filter"
      />
    </ul>
  </li>
</template>
