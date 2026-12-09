// SPDX-License-Identifier: GPL-3.0-or-later
// Aruba CX switches: ports, VLANs and MAC addresses.
import type { Schemas } from '@/api/client'

export type SwitchInfo = Schemas['Switch']
export type SwitchPort = Schemas['SwitchPort']
export type SwitchVlan = Schemas['SwitchVLAN']
export type MacResult = Schemas['SwitchMACResult']

/** Formats VLAN IDs compactly: [10, 20, 21, 22] -> "10, 20-22". */
export function formatVlans(ids: number[]): string {
  const sorted = [...new Set(ids)].sort((a, b) => a - b)
  const parts: string[] = []
  let i = 0
  while (i < sorted.length) {
    let j = i
    while (j + 1 < sorted.length && sorted[j + 1] === sorted[j]! + 1) j++
    parts.push(j > i + 1 ? `${sorted[i]}-${sorted[j]}` : sorted.slice(i, j + 1).join(', '))
    i = j + 1
  }
  return parts.join(', ')
}

/** Parses "10, 20-22" into sorted VLAN IDs; null if invalid (IDs 1-4094, at most 4094). */
export function parseVlans(text: string): number[] | null {
  const out = new Set<number>()
  for (const raw of text.split(/[,\s]+/)) {
    if (!raw) continue
    const m = /^(\d{1,4})(?:-(\d{1,4}))?$/.exec(raw)
    if (!m) return null
    const from = Number(m[1])
    const to = m[2] ? Number(m[2]) : from
    if (from < 1 || to > 4094 || to < from) return null
    for (let v = from; v <= to; v++) out.add(v)
  }
  return [...out].sort((a, b) => a - b)
}

/** The status of a port for the status badge. */
export function portState(p: SwitchPort): 'up' | 'down' | 'disabled' {
  if (!p.enabled) return 'disabled'
  return p.linkUp ? 'up' : 'down'
}

/** Formats a speed: 1000 -> "1 Gbit/s", 100 -> "100 Mbit/s". */
export function formatSpeed(mbps: number): string {
  if (!mbps) return ''
  return mbps >= 1000 ? `${mbps / 1000} Gbit/s` : `${mbps} Mbit/s`
}

/** The VLAN text of a port: "10" for access, "1 + 10, 20" or "1 + all" for trunks. */
export function portVlans(p: SwitchPort, all: string): string {
  if (p.mode === 'access') return String(p.vlan)
  const trunk = p.allVlans ? all : formatVlans(p.trunkVlans.filter((v) => v !== p.vlan))
  return trunk ? `${p.vlan} + ${trunk}` : String(p.vlan)
}

/** Whether a port matches a filter text (name, description, VLAN, neighbor). */
export function portMatches(p: SwitchPort, q: string): boolean {
  const s = q.trim().toLowerCase()
  if (!s) return true
  const fields = [
    p.name,
    p.description,
    String(p.vlan),
    ...p.neighbors.map((n) => n.systemName ?? ''),
  ]
  if (p.mode === 'trunk') fields.push(...p.trunkVlans.map(String))
  return fields.some((f) => f.toLowerCase().includes(s))
}

/** Whole days since a time (the uptime); null if unknown. */
export function uptimeDays(booted: string | undefined, now = Date.now()): number | null {
  if (!booted) return null
  const t = Date.parse(booted)
  return Number.isNaN(t) ? null : Math.max(0, Math.floor((now - t) / 86_400_000))
}

/**
 * Columns of the compact overview (task 22.3): first 2 for the SFP (uplink) ports, then 24 for
 * the copper ports, two per column.
 */
export const SFP_COLUMNS = 2
const COPPER_COLUMNS = 24
export const OVERVIEW_COLUMNS = SFP_COLUMNS + COPPER_COLUMNS

/** The member and port number of a port name ("1/1/5" -> [1, 5]); null for LAGs. */
function portNumber(name: string): [number, number] | null {
  const m = /^(\d+)\/\d+\/(\d+)$/.exec(name)
  return m ? [Number(m[1]), Number(m[2])] : null
}

/**
 * Lays the physical ports of a switch out like its front panel, but wider: per member (stack)
 * two rows, the SFP ports in the first two columns (25 and 26 in the first, 27 and 28 in the
 * second), then the copper ports, 1 and 2 in the first column, 3 and 4 in the second and so on
 * up to 48 ports. More ports than that take two more rows. Unused cells are null, so the
 * columns of all switches line up.
 */
export function overviewLayout(ports: SwitchPort[]): (SwitchPort | null)[][] {
  const members = new Map<number, { copper: SwitchPort[]; sfp: SwitchPort[] }>()
  for (const p of ports) {
    const n = portNumber(p.name)
    if (p.type !== 'system' || !n) continue
    const m = members.get(n[0]) ?? { copper: [], sfp: [] }
    ;(p.connector?.startsWith('SFP') ? m.sfp : m.copper).push(p)
    members.set(n[0], m)
  }
  const byNumber = (a: SwitchPort, b: SwitchPort) => portNumber(a.name)![1] - portNumber(b.name)![1]
  const perRows = 2 * COPPER_COLUMNS
  const sfpPerRows = 2 * SFP_COLUMNS
  const rows: (SwitchPort | null)[][] = []
  for (const key of [...members.keys()].sort((a, b) => a - b)) {
    const { copper, sfp } = members.get(key)!
    copper.sort(byNumber)
    sfp.sort(byNumber)
    const count = Math.max(
      2,
      2 * Math.ceil(Math.max(0, ...copper.map((p) => portNumber(p.name)![1])) / perRows),
      2 * Math.ceil(sfp.length / sfpPerRows),
    )
    const block: (SwitchPort | null)[][] = Array.from({ length: count }, () =>
      Array<SwitchPort | null>(OVERVIEW_COLUMNS).fill(null),
    )
    copper.forEach((p) => {
      // By port number, so that a missing port leaves its cell empty.
      const i = portNumber(p.name)![1] - 1
      const within = i % perRows
      block[2 * Math.floor(i / perRows) + (within % 2)]![SFP_COLUMNS + Math.floor(within / 2)] = p
    })
    sfp.forEach((p, i) => {
      block[2 * Math.floor(i / sfpPerRows) + (i % 2)]![Math.floor((i % sfpPerRows) / 2)] = p
    })
    rows.push(...block)
  }
  return rows
}
