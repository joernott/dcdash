// SPDX-License-Identifier: GPL-3.0-or-later
// Text for the console (task 21.3): backslash escapes, and for VNC the key strokes that type
// a text on a guest with a given keyboard layout.

/** The escapes of the text box; see unescapeText. */
const SIMPLE: Record<string, string> = {
  n: '\n',
  r: '\r',
  t: '\t',
  b: '\b',
  e: '\x1b',
  '0': '\0',
  '\\': '\\',
}

export type Unescaped = { text: string; error?: undefined } | { text?: undefined; error: number }

/**
 * Resolves backslash escapes: \n (Enter), \r, \t (Tab), \b (Backspace), \e (Escape), \0, \\,
 * \xHH and \uHHHH or \u{H...} (a character by its code). Returns the position of the first
 * invalid escape as error.
 */
export function unescapeText(s: string): Unescaped {
  let out = ''
  for (let i = 0; i < s.length; i++) {
    const c = s[i]!
    if (c !== '\\') {
      out += c
      continue
    }
    const next = s[i + 1]
    if (next === undefined) return { error: i }
    if (next in SIMPLE) {
      out += SIMPLE[next]
      i++
      continue
    }
    let hex: string | undefined
    let end = i
    if (next === 'x') {
      hex = /^[0-9a-fA-F]{2}/.exec(s.slice(i + 2))?.[0]
      end = i + 1 + (hex?.length ?? 0)
      if (hex?.length !== 2) return { error: i }
    } else if (next === 'u' && s[i + 2] === '{') {
      const m = /^\{([0-9a-fA-F]{1,6})\}/.exec(s.slice(i + 2))
      if (!m) return { error: i }
      hex = m[1]
      end = i + 1 + m[0].length
    } else if (next === 'u') {
      hex = /^[0-9a-fA-F]{4}/.exec(s.slice(i + 2))?.[0]
      if (hex?.length !== 4) return { error: i }
      end = i + 5
    } else {
      return { error: i }
    }
    const cp = parseInt(hex!, 16)
    if (cp > 0x10ffff || (cp >= 0xd800 && cp <= 0xdfff)) return { error: i }
    out += String.fromCodePoint(cp)
    i = end
  }
  return { text: out }
}

/** Text for a terminal (termproxy): Enter is a carriage return, as a keyboard sends it. */
export function terminalText(text: string): string {
  return text.replace(/\r?\n/g, '\r')
}

/** Keyboard layouts of a guest that dcdash can type for. */
export const LAYOUTS = ['us', 'de'] as const
export type KeyboardLayout = (typeof LAYOUTS)[number]

/**
 * A key stroke: the physical key (KeyboardEvent.code, which noVNC turns into a scancode) with
 * modifiers, and the X11 keysym of the character for VNC servers without scancodes.
 */
export interface KeyStroke {
  code: string
  keysym: number
  shift?: boolean
  altgr?: boolean
  ctrl?: boolean
}

/** X11 keysyms of the modifiers and of special keys. */
export const KEYSYM = {
  shift: 0xffe1,
  ctrl: 0xffe3,
  altgr: 0xfe03,
  enter: 0xff0d,
  tab: 0xff09,
  backspace: 0xff08,
  escape: 0xff1b,
} as const

/** The keysym of a character: Latin-1 directly, everything else as Unicode keysym. */
export function keysymOf(ch: string): number {
  const cp = ch.codePointAt(0)!
  if ((cp >= 0x20 && cp <= 0x7e) || (cp >= 0xa0 && cp <= 0xff)) return cp
  return 0x01000000 + cp
}

type Mods = Pick<KeyStroke, 'shift' | 'altgr'>
type Table = Map<string, { code: string } & Mods>

/** Adds keys: per code the character without, with Shift and with AltGr ('' for none). */
function keys(t: Table, rows: [code: string, plain: string, shift?: string, altgr?: string][]) {
  for (const [code, plain, shift, altgr] of rows) {
    if (plain) t.set(plain, { code })
    if (shift) t.set(shift, { code, shift: true })
    if (altgr) t.set(altgr, { code, altgr: true })
  }
}

function letters(t: Table, swap: Record<string, string> = {}) {
  for (let c = 97; c <= 122; c++) {
    const ch = String.fromCharCode(c)
    const code = `Key${(swap[ch] ?? ch).toUpperCase()}`
    t.set(ch, { code })
    t.set(ch.toUpperCase(), { code, shift: true })
  }
}

function digits(t: Table, shifted: string, altgr = '') {
  for (let d = 0; d <= 9; d++) {
    const i = (d + 9) % 10 // Digit1 ... Digit9, Digit0
    keys(t, [[`Digit${d}`, String(d), shifted[i], altgr[i] === ' ' ? '' : altgr[i]]])
  }
}

function us(): Table {
  const t: Table = new Map()
  letters(t)
  digits(t, '!@#$%^&*()')
  keys(t, [
    ['Space', ' '],
    ['Minus', '-', '_'],
    ['Equal', '=', '+'],
    ['BracketLeft', '[', '{'],
    ['BracketRight', ']', '}'],
    ['Backslash', '\\', '|'],
    ['Semicolon', ';', ':'],
    ['Quote', "'", '"'],
    ['Backquote', '`', '~'],
    ['Comma', ',', '<'],
    ['Period', '.', '>'],
    ['Slash', '/', '?'],
  ])
  return t
}

// German (QWERTZ, as Linux and Windows): Y and Z swapped; ´ ` and ^ are dead keys and missing,
// so these characters are sent as keysyms.
function de(): Table {
  const t: Table = new Map()
  letters(t, { y: 'z', z: 'y' })
  digits(t, '!"§$%&/()=', ' ²³   {[]}')
  keys(t, [
    ['Space', ' '],
    ['Minus', 'ß', '?', '\\'],
    ['BracketLeft', 'ü', 'Ü'],
    ['BracketRight', '+', '*', '~'],
    ['Semicolon', 'ö', 'Ö'],
    ['Quote', 'ä', 'Ä'],
    ['Backslash', '#', "'"],
    ['IntlBackslash', '<', '>', '|'],
    ['Backquote', '', '°'],
    ['Comma', ',', ';'],
    ['Period', '.', ':'],
    ['Slash', '-', '_'],
    ['KeyQ', '', '', '@'],
    ['KeyE', '', '', '€'],
    ['KeyM', '', '', 'µ'],
  ])
  return t
}

const TABLES: Record<KeyboardLayout, Table> = { us: us(), de: de() }

/**
 * The key strokes that type text on a guest with the given layout. Enter, Tab, Backspace and
 * Escape are their keys, the control characters \x01 to \x1a are Ctrl with a letter (\x03 is
 * Ctrl+C). Characters the layout has no key for are sent as keysyms only (unsupported lists
 * them): VNC servers map those with their own keymap.
 */
export function keyStrokes(
  text: string,
  layout: KeyboardLayout,
): { strokes: KeyStroke[]; unsupported: string[] } {
  const table = TABLES[layout]
  const strokes: KeyStroke[] = []
  const unsupported = new Set<string>()
  for (const ch of text.replace(/\r\n/g, '\n')) {
    const cp = ch.codePointAt(0)!
    if (ch === '\n' || ch === '\r') strokes.push({ code: 'Enter', keysym: KEYSYM.enter })
    else if (ch === '\t') strokes.push({ code: 'Tab', keysym: KEYSYM.tab })
    else if (ch === '\b') strokes.push({ code: 'Backspace', keysym: KEYSYM.backspace })
    else if (ch === '\x1b') strokes.push({ code: 'Escape', keysym: KEYSYM.escape })
    else if (cp >= 1 && cp <= 26) {
      const letter = String.fromCharCode(96 + cp)
      strokes.push({ code: table.get(letter)!.code, keysym: letter.charCodeAt(0), ctrl: true })
    } else {
      const k = table.get(ch)
      if (k) strokes.push({ ...k, keysym: keysymOf(ch) })
      else {
        strokes.push({ code: '', keysym: keysymOf(ch) })
        unsupported.add(ch)
      }
    }
  }
  return { strokes, unsupported: [...unsupported] }
}
