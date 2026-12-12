// SPDX-License-Identifier: GPL-3.0-or-later
// Results of the NetBox write-back.
import type { Schemas } from '@/api/client'

export type NetBoxInfo = Schemas['NetBoxInfo']

export type NetBoxResult = Schemas['NetBoxResult']

/**
 * The message for a change that was made but could not be written to NetBox; null if the
 * write-back succeeded or didn't happen.
 */
export function netboxFailure(
  result: NetBoxResult | null | undefined,
  t: (key: string, params: Record<string, unknown>) => string,
): string | null {
  return result?.status === 'failed'
    ? t('netbox.writeBackFailed', { error: result.error ?? '' })
    : null
}
