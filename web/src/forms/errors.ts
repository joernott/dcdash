// SPDX-License-Identifier: GPL-3.0-or-later
import type { Composer } from 'vue-i18n'

import { ApiError } from '@/api/client'

/**
 * The messages of the field errors of a submitted form, by field name, or null if the
 * error has none. The server checks the values again (ADR 0012); its errors are shown at
 * the fields like the browser's own.
 */
export function fieldMessages(
  i18n: Pick<Composer, 't'>,
  err: unknown,
): Record<string, string> | null {
  if (!(err instanceof ApiError) || err.fields.length === 0) return null
  return messagesOf(i18n, err.fields)
}

/** The messages of field errors by field name. */
export function messagesOf(
  i18n: Pick<Composer, 't'>,
  fields: readonly { field: string; code: string; rule?: string; allowed?: string }[],
): Record<string, string> {
  const out: Record<string, string> = {}
  for (const f of fields) {
    out[f.field] = i18n.t(`forms.errors.${f.code}`, {
      rule: f.rule ?? '',
      field: f.field,
      allowed: f.allowed ?? '',
    })
  }
  return out
}
