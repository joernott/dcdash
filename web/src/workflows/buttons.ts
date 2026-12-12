// SPDX-License-Identifier: GPL-3.0-or-later
// The buttons of workflows in the UI slots of the pages (ADR 0011, W5). The places of a page
// that ask in the same tick (the rows of a table) share one request per slot.
import { api, unwrap, type Schemas } from '@/api/client'

export type WorkflowButton = Schemas['WorkflowButton']
/** The context a page passes to a slot: the keys of the slot, with plain values. */
export type SlotContext = Record<string, string | number | boolean>

interface Waiting {
  context: SlotContext
  resolve: (b: WorkflowButton[]) => void
  reject: (e: unknown) => void
}

const pending = new Map<string, Waiting[]>()

async function flush(slot: string) {
  const waiting = pending.get(slot) ?? []
  pending.delete(slot)
  try {
    const buttons = await unwrap(
      api.POST('/api/v1/workflow-buttons', {
        body: { slot, contexts: waiting.map((w) => w.context) },
      }),
    )
    waiting.forEach((w, i) => w.resolve(buttons.filter((b) => b.contexts.includes(i))))
  } catch (e) {
    for (const w of waiting) w.reject(e)
  }
}

/** Returns the buttons of a slot for one context. */
export function slotButtons(slot: string, context: SlotContext): Promise<WorkflowButton[]> {
  return new Promise((resolve, reject) => {
    let list = pending.get(slot)
    if (!list) {
      list = []
      pending.set(slot, list)
      queueMicrotask(() => void flush(slot))
    }
    list.push({ context, resolve, reject })
  })
}

/** The query of the start page for a button: the slot and its context (JSON). */
export function startQuery(slot: string, context: SlotContext) {
  return { slot, context: JSON.stringify(context) }
}

/** Reads the slot and context of the start page's query; null if there are none or they are invalid. */
export function slotFromQuery(query: Record<string, unknown>): {
  slot: string
  context: SlotContext
} | null {
  const slot = typeof query.slot === 'string' ? query.slot : ''
  const raw = typeof query.context === 'string' ? query.context : ''
  if (!slot || !raw) return null
  try {
    const context = JSON.parse(raw) as unknown
    if (!context || typeof context !== 'object' || Array.isArray(context)) return null
    return { slot, context: context as SlotContext }
  } catch {
    return null
  }
}
