// SPDX-License-Identifier: GPL-3.0-or-later
// The keyring the backups are encrypted with (task 22.2).
import type { Schemas } from '@/api/client'

export type BackupKey = Schemas['BackupKeyList']['keys'][number]
export type FoundKey = Schemas['BackupKey']
export type Recipient = Schemas['BackupKeyList']['recipients'][number]

/**
 * A fingerprint in groups of four hex digits, with a wider gap in the middle like gpg prints
 * it: "3AA5 C343 7154 3F2D 9C52  8A34 1F1B 1E30 E7F0 2D07".
 */
export function formatFingerprint(fp: string): string {
  const groups = fp.match(/.{1,4}/g) ?? []
  const half = Math.ceil(groups.length / 2)
  return `${groups.slice(0, half).join(' ')}  ${groups.slice(half).join(' ')}`.trim()
}

/** The state of a key: why it can't be used to encrypt, or 'ok'. */
export function keyState(k: FoundKey): 'ok' | 'revoked' | 'expired' | 'noEncryption' {
  if (k.revoked) return 'revoked'
  if (k.expired) return 'expired'
  return k.canEncrypt ? 'ok' : 'noEncryption'
}

/** The contents of a file, base64 encoded (for the upload as JSON). */
export async function fileToBase64(file: Blob): Promise<string> {
  const bytes = new Uint8Array(await file.arrayBuffer())
  let s = ''
  for (let i = 0; i < bytes.length; i += 0x8000) {
    s += String.fromCharCode(...bytes.subarray(i, i + 0x8000))
  }
  return btoa(s)
}
