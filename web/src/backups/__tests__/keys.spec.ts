// SPDX-License-Identifier: GPL-3.0-or-later
import { describe, expect, it } from 'vitest'

import { fileToBase64, formatFingerprint, keyState } from '../keys'

describe('backup keys', () => {
  it('formats fingerprints like gpg', () => {
    expect(formatFingerprint('3AA5C34371543F2D9C528A341F1B1E30E7F02D07')).toBe(
      '3AA5 C343 7154 3F2D 9C52  8A34 1F1B 1E30 E7F0 2D07',
    )
    expect(formatFingerprint('')).toBe('')
  })

  it('names the state of a key', () => {
    const k = { revoked: false, expired: false, canEncrypt: true }
    expect(keyState(k as never)).toBe('ok')
    expect(keyState({ ...k, canEncrypt: false } as never)).toBe('noEncryption')
    expect(keyState({ ...k, expired: true } as never)).toBe('expired')
    expect(keyState({ ...k, revoked: true, expired: true } as never)).toBe('revoked')
  })

  it('encodes files as base64', async () => {
    expect(await fileToBase64(new Blob([new Uint8Array([0, 1, 254, 255])]))).toBe('AAH+/w==')
    const big = new Uint8Array(100_000).fill(65)
    expect(atob(await fileToBase64(new Blob([big])))).toHaveLength(100_000)
  })
})
