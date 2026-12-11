// SPDX-License-Identifier: GPL-3.0-or-later
// The options of data sources of forms (ADR 0012), loaded with the permissions of the user.
import { api, unwrap } from '@/api/client'

import type { ItemLoader } from './schema'

/** Loads the options of a data source; the values of the parameters are sent as text, an
 *  empty field as "" (the server answers it with no options). */
export const loadSourceItems: ItemLoader = async (source, params) => {
  const query: Record<string, string> = {}
  for (const [k, v] of Object.entries(params)) query[k] = v == null ? '' : String(v)
  return unwrap(
    api.GET('/api/v1/form-sources/{source}', {
      params: { path: { source }, query: query as never },
    }),
  )
}
