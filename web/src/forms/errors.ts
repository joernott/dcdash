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
  const out: Record<string, string> = {}
  for (const f of err.fields) {
    out[f.field] = i18n.t(`forms.errors.${f.code}`, { rule: f.rule ?? '', field: f.field })
  }
  return out
}
