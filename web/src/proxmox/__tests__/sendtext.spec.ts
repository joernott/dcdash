// SPDX-License-Identifier: GPL-3.0-or-later
import { describe, expect, it } from 'vitest'

import { KEYSYM, keyStrokes, keysymOf, terminalText, unescapeText } from '../sendtext'

const BS = '\\'

describe('unescapeText', () => {
  it('resolves the escapes', () => {
    expect(unescapeText('ls -l\\n')).toEqual({ text: 'ls -l\n' })
    expect(unescapeText('a\\tb\\rc\\bd\\ee\\0f')).toEqual({ text: 'a\tb\rc\bd\x1be\0f' })
    expect(unescapeText(`C:${BS}${BS}temp`)).toEqual({ text: `C:${BS}temp` })
    expect(unescapeText('\\x03\\x41')).toEqual({ text: '\x03A' })
    expect(unescapeText('\\u00e4\\u{1F600}!')).toEqual({ text: 'ä😀!' })
    expect(unescapeText('no escapes: *&!')).toEqual({ text: 'no escapes: *&!' })
  })

  it('reports the position of an invalid escape', () => {
    expect(unescapeText('abc\\q')).toEqual({ error: 3 })
    expect(unescapeText('trailing\\')).toEqual({ error: 8 })
    expect(unescapeText('\\x4')).toEqual({ error: 0 })
    expect(unescapeText('ok\\u12')).toEqual({ error: 2 })
    expect(unescapeText('\\u{}')).toEqual({ error: 0 })
    expect(unescapeText('\\u{110000}')).toEqual({ error: 0 })
    expect(unescapeText('\\ud800')).toEqual({ error: 0 })
  })
})

describe('terminalText', () => {
  it('sends Enter as carriage return', () => {
    expect(terminalText('a\nb\r\nc')).toBe('a\rb\rc')
  })
})

describe('keyStrokes', () => {
  it('types US text with Shift', () => {
    const { strokes, unsupported } = keyStrokes('aZ!?@ \n', 'us')
    expect(unsupported).toEqual([])
    expect(strokes).toEqual([
      { code: 'KeyA', keysym: 0x61 },
      { code: 'KeyZ', keysym: 0x5a, shift: true },
      { code: 'Digit1', keysym: 0x21, shift: true },
      { code: 'Slash', keysym: 0x3f, shift: true },
      { code: 'Digit2', keysym: 0x40, shift: true },
      { code: 'Space', keysym: 0x20 },
      { code: 'Enter', keysym: KEYSYM.enter },
    ])
  })

  it('types German text with the keys of a QWERTZ keyboard', () => {
    const { strokes, unsupported } = keyStrokes('yz@ä?"\\|~0)', 'de')
    expect(unsupported).toEqual([])
    expect(strokes).toEqual([
      { code: 'KeyZ', keysym: 0x79 },
      { code: 'KeyY', keysym: 0x7a },
      { code: 'KeyQ', keysym: 0x40, altgr: true },
      { code: 'Quote', keysym: 0xe4 },
      { code: 'Minus', keysym: 0x3f, shift: true },
      { code: 'Digit2', keysym: 0x22, shift: true },
      { code: 'Minus', keysym: 0x5c, altgr: true },
      { code: 'IntlBackslash', keysym: 0x7c, altgr: true },
      { code: 'BracketRight', keysym: 0x7e, altgr: true },
      { code: 'Digit0', keysym: 0x30 },
      { code: 'Digit9', keysym: 0x29, shift: true },
    ])
  })

  it('types special keys and Ctrl with a letter', () => {
    const { strokes } = keyStrokes('\t\b\x1b\x03\x1a', 'de')
    expect(strokes).toEqual([
      { code: 'Tab', keysym: KEYSYM.tab },
      { code: 'Backspace', keysym: KEYSYM.backspace },
      { code: 'Escape', keysym: KEYSYM.escape },
      { code: 'KeyC', keysym: 0x63, ctrl: true },
      // Ctrl+Z is on the key labeled Z, which is KeyY on a QWERTZ keyboard.
      { code: 'KeyY', keysym: 0x7a, ctrl: true },
    ])
  })

  it('sends characters without a key as keysyms', () => {
    const { strokes, unsupported } = keyStrokes('ä€', 'us')
    expect(unsupported).toEqual(['ä', '€'])
    expect(strokes).toEqual([
      { code: '', keysym: 0xe4 },
      { code: '', keysym: 0x010020ac },
    ])
  })

  it('maps characters to keysyms', () => {
    expect(keysymOf('a')).toBe(0x61)
    expect(keysymOf('ß')).toBe(0xdf)
    expect(keysymOf('😀')).toBe(0x0101f600)
  })
})
