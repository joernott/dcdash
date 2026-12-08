// SPDX-License-Identifier: GPL-3.0-or-later
// Whether the configurations of switches are saved (task 21.2).
import { reactive } from 'vue'

import { api, unwrap } from '@/api/client'

/**
 * The state of the configurations of switches, by switch name. A switch takes seconds to
 * compare its running with its startup configuration, so the pages load the states in the
 * background, one request per switch, and show the mark when it arrives. A switch whose state
 * is unknown (not loaded yet, or an error) has no mark.
 */
export function useConfigStates() {
  const unsaved = reactive<Record<string, boolean>>({})

  /** Loads the states of the switches; fresh compares again instead of the server's cache. */
  async function check(names: string[], fresh = false) {
    await Promise.all(
      names.map(async (name) => {
        try {
          const st = await unwrap(
            api.GET('/api/v1/switches/{switch}/config/state', {
              params: { path: { switch: name }, query: fresh ? { fresh: true } : {} },
            }),
          )
          unsaved[name] = st.unsaved
        } catch {
          unsaved[name] = false
        }
      }),
    )
  }

  return { unsaved, check }
}
