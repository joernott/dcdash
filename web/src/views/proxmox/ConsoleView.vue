<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, useTemplateRef } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'

import { api, unwrap, type Schemas } from '@/api/client'
import { errorMessage } from '@/api/errors'
import AppIcon from '@/components/ui/AppIcon.vue'
import BackLink from '@/components/ui/BackLink.vue'
import BaseButton from '@/components/ui/BaseButton.vue'
import BaseInput from '@/components/ui/BaseInput.vue'
import BaseSelect from '@/components/ui/BaseSelect.vue'
import IconButton from '@/components/ui/IconButton.vue'
import StatusBadge from '@/components/ui/StatusBadge.vue'
import {
  consoleSocketURL,
  inputMessage,
  PING_MESSAGE,
  resizeMessage,
  terminalTheme,
} from '@/proxmox/termproxy'
import {
  KEYSYM,
  keyStrokes,
  LAYOUTS,
  terminalText,
  unescapeText,
  type KeyboardLayout,
  type KeyStroke,
} from '@/proxmox/sendtext'

type Ticket = Schemas['ProxmoxConsoleTicket']
type State = 'connecting' | 'connected' | 'closed' | 'failed'

const PING_MS = 30_000

const i18n = useI18n()
const { t } = i18n
const route = useRoute()
const screen = useTemplateRef<HTMLDivElement>('screen')
const frame = useTemplateRef<HTMLDivElement>('frame')

const state = ref<State>('connecting')
const message = ref('')
const kind = ref<Ticket['kind'] | ''>('')

const cluster = computed(() => String(route.params.cluster))
const node = computed(() => (route.params.node ? String(route.params.node) : ''))
const title = computed(() =>
  node.value
    ? t('proxmox.shellOf', { node: node.value })
    : t('proxmox.consoleOf', { name: `${route.params.type}/${route.params.vmid}` }),
)

// Cleanup of the active console (websocket, terminal, observers, timers).
let cleanup: (() => void) | undefined
// noVNC instance, for Ctrl+Alt+Del and typing text.
let rfb:
  | {
      sendCtrlAltDel(): void
      sendKey(keysym: number, code: string | null, down?: boolean): void
      disconnect(): void
    }
  | undefined
// Sends text to the terminal (termproxy).
let sendTerminal: ((text: string) => void) | undefined

async function prepare(): Promise<Ticket> {
  if (node.value) {
    return unwrap(
      api.POST('/api/v1/proxmox/clusters/{cluster}/nodes/{node}/shell', {
        params: { path: { cluster: cluster.value, node: node.value } },
      }),
    )
  }
  return unwrap(
    api.POST('/api/v1/proxmox/clusters/{cluster}/guests/{type}/{vmid}/console', {
      params: {
        path: {
          cluster: cluster.value,
          type: String(route.params.type) as 'qemu' | 'lxc',
          vmid: Number(route.params.vmid),
        },
      },
    }),
  )
}

function closed() {
  if (state.value === 'failed') return
  state.value = state.value === 'connecting' ? 'failed' : 'closed'
}

async function startVNC(ticket: Ticket, el: HTMLElement) {
  const { default: RFB } = await import('@novnc/novnc')
  const r = new RFB(el, consoleSocketURL(ticket.id), {
    credentials: { password: ticket.password ?? '' },
    wsProtocols: ['binary'],
  })
  r.scaleViewport = true
  r.background = 'transparent'
  r.addEventListener('connect', () => {
    state.value = 'connected'
    r.focus()
  })
  r.addEventListener('disconnect', () => closed())
  r.addEventListener('securityfailure', () => {
    state.value = 'failed'
    message.value = t('proxmox.consoleAuthFailed')
  })
  rfb = r
  cleanup = () => r.disconnect()
}

async function startTerminal(ticket: Ticket, el: HTMLElement) {
  const [{ Terminal }, { FitAddon }] = await Promise.all([
    import('@xterm/xterm'),
    import('@xterm/addon-fit'),
    import('@xterm/xterm/css/xterm.css'),
  ])
  const term = new Terminal({
    cursorBlink: true,
    fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Consolas, monospace',
    fontSize: 14,
    theme: terminalTheme(),
  })
  const fit = new FitAddon()
  term.loadAddon(fit)
  term.open(el)
  fit.fit()

  const ws = new WebSocket(consoleSocketURL(ticket.id), ['binary'])
  ws.binaryType = 'arraybuffer'
  const decoder = new TextDecoder()
  const send = (m: string) => {
    if (ws.readyState === WebSocket.OPEN) ws.send(m)
  }
  ws.onopen = () => {
    state.value = 'connected'
    send(resizeMessage(term.cols, term.rows))
    term.focus()
  }
  ws.onmessage = (ev: MessageEvent<ArrayBuffer | string>) => {
    term.write(typeof ev.data === 'string' ? ev.data : decoder.decode(ev.data, { stream: true }))
  }
  ws.onclose = () => closed()
  const input = term.onData((d) => send(inputMessage(d)))
  sendTerminal = (text) => send(inputMessage(text))
  const resize = term.onResize(({ cols, rows }) => send(resizeMessage(cols, rows)))
  const ping = setInterval(() => send(PING_MESSAGE), PING_MS)

  // Follow window size and the dark/light theme.
  const resizeObserver = new ResizeObserver(() => fit.fit())
  resizeObserver.observe(el)
  const themeObserver = new MutationObserver(() => {
    term.options.theme = terminalTheme()
  })
  themeObserver.observe(document.documentElement, { attributes: true, attributeFilter: ['class'] })

  cleanup = () => {
    clearInterval(ping)
    resizeObserver.disconnect()
    themeObserver.disconnect()
    input.dispose()
    resize.dispose()
    ws.close()
    term.dispose()
  }
}

async function connect() {
  cleanup?.()
  cleanup = undefined
  rfb = undefined
  sendTerminal = undefined
  state.value = 'connecting'
  message.value = ''
  const el = screen.value
  if (!el) return
  el.replaceChildren()
  try {
    const ticket = await prepare()
    kind.value = ticket.kind
    if (ticket.kind === 'vnc') await startVNC(ticket, el)
    else await startTerminal(ticket, el)
  } catch (e) {
    state.value = 'failed'
    message.value = errorMessage(i18n, e)
  }
}

function fullscreen() {
  void frame.value?.requestFullscreen?.()
}

// Text to send (task 21.3): with backslash escapes; for VNC typed as key strokes for the
// keyboard layout of the guest, which the browser remembers.
const LAYOUT_KEY = 'dcdash.consoleLayout'
// QEMU drops keys when its PS/2 queue is full, so VNC keys go out one by one.
const KEY_DELAY_MS = 8

// vue-i18n turns \\ in a message into \, so the escape for a backslash is a parameter.
const BACKSLASHES = '\\\\'

const text = ref('')
const sending = ref(false)
const layout = ref<KeyboardLayout>(storedLayout())
const unescaped = computed(() => unescapeText(text.value))
const textError = computed(() =>
  unescaped.value.error === undefined
    ? ''
    : t('proxmox.sendText.invalid', { pos: unescaped.value.error + 1, bs: BACKSLASHES }),
)
const layoutOptions = computed(() =>
  LAYOUTS.map((l) => ({ value: l, label: t(`proxmox.sendText.layouts.${l}`) })),
)

function storedLayout(): KeyboardLayout {
  const v = localStorage.getItem(LAYOUT_KEY)
  return (LAYOUTS as readonly string[]).includes(v ?? '') ? (v as KeyboardLayout) : 'us'
}

function setLayout(v: string) {
  layout.value = v as KeyboardLayout
  localStorage.setItem(LAYOUT_KEY, v)
}

const sleep = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms))

async function typeStroke(r: NonNullable<typeof rfb>, k: KeyStroke) {
  const mods: [number, string][] = []
  if (k.ctrl) mods.push([KEYSYM.ctrl, 'ControlLeft'])
  if (k.shift) mods.push([KEYSYM.shift, 'ShiftLeft'])
  if (k.altgr) mods.push([KEYSYM.altgr, 'AltRight'])
  for (const [sym, code] of mods) r.sendKey(sym, code, true)
  r.sendKey(k.keysym, k.code || null, true)
  r.sendKey(k.keysym, k.code || null, false)
  for (const [sym, code] of mods.reverse()) r.sendKey(sym, code, false)
  await sleep(KEY_DELAY_MS)
}

async function sendText() {
  const value = unescaped.value.text
  if (!value || state.value !== 'connected' || sending.value) return
  if (kind.value !== 'vnc') {
    sendTerminal?.(terminalText(value))
    return
  }
  const { strokes, unsupported } = keyStrokes(value, layout.value)
  if (unsupported.length > 0) {
    message.value = t('proxmox.sendText.unsupported', { chars: unsupported.join(' ') })
  }
  sending.value = true
  try {
    for (const k of strokes) {
      const r = rfb
      if (!r || state.value !== 'connected') break
      await typeStroke(r, k)
    }
  } finally {
    sending.value = false
  }
}

const badge = computed(
  () => ({ connecting: 'warning', connected: 'ok', closed: 'unknown', failed: 'error' }) as const,
)

onMounted(connect)
onBeforeUnmount(() => cleanup?.())
</script>

<template>
  <div class="flex h-full flex-col gap-4">
    <!-- Back to the page the console was opened from: the guest, or the cluster (node shell). -->
    <nav :aria-label="t('proxmox.breadcrumb')" class="flex items-center gap-2">
      <BackLink
        v-if="!node"
        :to="{
          name: 'proxmox-guest',
          params: { cluster, type: route.params.type, vmid: route.params.vmid },
        }"
        :label="`${cluster} › ${route.params.type}/${route.params.vmid}`"
      />
      <BackLink
        v-else
        :to="{ name: 'proxmox', params: { cluster } }"
        :label="`${t('nav.proxmox')} · ${cluster}`"
      />
    </nav>

    <div class="flex flex-wrap items-center justify-between gap-3">
      <div class="flex items-center gap-3">
        <h1 class="text-2xl font-semibold">{{ title }}</h1>
        <StatusBadge :status="badge[state]" :label="t(`proxmox.consoleStates.${state}`)" />
      </div>
      <div class="flex flex-wrap gap-2">
        <IconButton
          v-if="kind === 'vnc' && state === 'connected'"
          icon="ctrlAltDel"
          :label="t('proxmox.ctrlAltDel')"
          @click="rfb?.sendCtrlAltDel()"
        />
        <BaseButton variant="secondary" size="sm" @click="fullscreen">
          {{ t('proxmox.fullscreen') }}
        </BaseButton>
        <BaseButton
          v-if="state === 'closed' || state === 'failed'"
          variant="primary"
          size="sm"
          @click="connect"
        >
          {{ t('proxmox.reconnect') }}
        </BaseButton>
      </div>
    </div>

    <!-- Send a text to the console (task 21.3). -->
    <form class="flex flex-wrap items-start gap-3" @submit.prevent="sendText">
      <div class="min-w-64 flex-1">
        <BaseInput
          v-model="text"
          :label="t('proxmox.sendText.label')"
          :hint="t('proxmox.sendText.hint', { bs: BACKSLASHES })"
          :error="textError"
          :disabled="state !== 'connected'"
          data-testid="send-text"
        />
      </div>
      <BaseSelect
        v-if="kind === 'vnc'"
        :model-value="layout"
        :label="t('proxmox.sendText.layout')"
        :options="layoutOptions"
        @update:model-value="setLayout"
      />
      <!-- Aligned with the fields below their labels. -->
      <div class="pt-6">
        <BaseButton
          type="submit"
          :loading="sending"
          :disabled="state !== 'connected' || !unescaped.text"
        >
          <AppIcon name="send" />
          {{ t('proxmox.sendText.send') }}
        </BaseButton>
      </div>
    </form>

    <p
      v-if="message"
      role="alert"
      class="rounded-md border border-danger px-3 py-2 text-sm text-danger"
    >
      {{ message }}
    </p>

    <div
      ref="frame"
      class="relative min-h-[60vh] flex-1 overflow-hidden rounded-lg border border-border bg-surface-sunken"
    >
      <!-- Absolute, so the screen has a definite size: noVNC sizes its canvas
           container with height: 100%, which is 0 under a min-height alone. -->
      <div
        ref="screen"
        class="absolute inset-2"
        data-testid="console-screen"
        :aria-label="title"
        role="application"
      />
    </div>
  </div>
</template>
