// SPDX-License-Identifier: GPL-3.0-or-later
// The text box of the console (task 21.3), with noVNC and xterm.js replaced by fakes.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'

const fake = vi.hoisted(() => ({
  api: undefined as unknown,
  keys: [] as [number, string | null, boolean | undefined][],
  sent: [] as string[],
}))
vi.mock('@/api/client', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/client')>()),
  api: new Proxy({}, { get: (_, prop) => (fake.api as Record<string | symbol, unknown>)[prop] }),
}))
vi.mock('@novnc/novnc', () => ({
  default: class extends EventTarget {
    scaleViewport = false
    background = ''
    constructor() {
      super()
      setTimeout(() => this.dispatchEvent(new Event('connect')))
    }
    focus() {}
    disconnect() {}
    sendCtrlAltDel() {}
    sendKey(keysym: number, code: string | null, down?: boolean) {
      fake.keys.push([keysym, code, down])
    }
  },
}))
vi.mock('@xterm/xterm', () => ({
  Terminal: class {
    cols = 80
    rows = 24
    options = {}
    open() {}
    loadAddon() {}
    focus() {}
    write() {}
    dispose() {}
    onData() {
      return { dispose() {} }
    }
    onResize() {
      return { dispose() {} }
    }
  },
}))
vi.mock('@xterm/addon-fit', () => ({
  FitAddon: class {
    fit() {}
  },
}))
vi.mock('@xterm/xterm/css/xterm.css', () => ({}))

import ConsoleView from '../proxmox/ConsoleView.vue'
import { FakeApi } from '@/__tests__/fakeApi'
import { memoryStorage, mountWith } from '@/__tests__/helpers'

class FakeSocket {
  static OPEN = 1
  readyState = 1
  binaryType = ''
  onopen: (() => void) | null = null
  onmessage: ((ev: unknown) => void) | null = null
  onclose: (() => void) | null = null
  constructor() {
    setTimeout(() => this.onopen?.())
  }
  send(m: string) {
    fake.sent.push(m)
  }
  close() {}
}

beforeEach(() => {
  const api = new FakeApi()
  api.on('POST /api/v1/proxmox/clusters/{cluster}/guests/{type}/{vmid}/console', (_, params) => [
    200,
    { id: 't1', kind: params?.path?.type === 'qemu' ? 'vnc' : 'term', password: 'pw' },
  ])
  fake.api = api.client
  fake.keys = []
  fake.sent = []
  vi.stubGlobal('localStorage', memoryStorage())
  vi.stubGlobal('WebSocket', FakeSocket)
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      disconnect() {}
    },
  )
})
afterEach(() => vi.unstubAllGlobals())

async function setup(type: 'qemu' | 'lxc') {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      {
        path: '/proxmox/:cluster/:type/:vmid/console',
        name: 'proxmox-console',
        component: ConsoleView,
      },
      { path: '/proxmox/:cluster?', name: 'proxmox', component: ConsoleView },
      { path: '/proxmox/:cluster/:type/:vmid', name: 'proxmox-guest', component: ConsoleView },
    ],
  })
  await router.push(`/proxmox/lab/${type}/101/console`)
  const w = mountWith(ConsoleView, { attachTo: document.body, global: { plugins: [router] } })
  await vi.waitFor(() => expect(w.text()).toContain('Connected'))
  return w
}

function sendButton(w: ReturnType<typeof mountWith>) {
  return w.findAll('button').find((b) => b.text() === 'Send')!
}

describe('console text', () => {
  it('types text with escapes into a VNC console for the chosen layout', async () => {
    const w = await setup('qemu')
    const input = w.get('[data-testid="send-text"] input')
    expect(sendButton(w).attributes('disabled')).toBeDefined()
    // The layout of the guest is remembered.
    await w.get('select').setValue('de')
    expect(localStorage.getItem('dcdash.consoleLayout')).toBe('de')
    await input.setValue('yZ\\n')
    await w.get('form').trigger('submit')
    await vi.waitFor(() => expect(fake.keys).toHaveLength(8))
    expect(fake.keys).toEqual([
      // y is on the key labeled Y, which is KeyZ on a US keyboard.
      [0x79, 'KeyZ', true],
      [0x79, 'KeyZ', false],
      // Z with Shift.
      [0xffe1, 'ShiftLeft', true],
      [0x5a, 'KeyY', true],
      [0x5a, 'KeyY', false],
      [0xffe1, 'ShiftLeft', false],
      [0xff0d, 'Enter', true],
      [0xff0d, 'Enter', false],
    ])
    w.unmount()
  })

  it('rejects invalid escapes', async () => {
    const w = await setup('qemu')
    await w.get('[data-testid="send-text"] input').setValue('bad \\q')
    expect(w.text()).toContain('Invalid escape at position 5')
    expect(sendButton(w).attributes('disabled')).toBeDefined()
    w.unmount()
  })

  it('sends text with escapes to a terminal', async () => {
    const w = await setup('lxc')
    // No layout for terminals: they get the characters.
    expect(w.find('select').exists()).toBe(false)
    await w.get('[data-testid="send-text"] input').setValue('echo *&!\\x41\\n')
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(fake.sent.filter((m) => m.startsWith('0:'))).toEqual(['0:10:echo *&!A\r'])
    w.unmount()
  })
})

describe('console text hint', () => {
  it('shows the escape of a backslash with both backslashes', async () => {
    const w = await setup('qemu')
    const bs = String.fromCharCode(92)
    expect(w.text()).toContain(`${bs}e Escape, ${bs}${bs} backslash`)
    await w.get('[data-testid="send-text"] input').setValue(`x${bs}`)
    expect(w.text()).toContain(`write ${bs}${bs} for a backslash`)
    w.unmount()
  })
})
