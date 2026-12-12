// SPDX-License-Identifier: GPL-3.0-or-later
import { describe, it, expect } from 'vitest'

import { netboxFailure } from '../netbox'

describe('netbox helpers', () => {
  it('reports failed write-backs only', () => {
    const t = (k: string, p: Record<string, unknown>) => `${k}: ${String(p.error)}`
    expect(netboxFailure({ status: 'failed', error: 'down' }, t)).toBe(
      'netbox.writeBackFailed: down',
    )
    expect(netboxFailure({ status: 'ok' }, t)).toBeNull()
    expect(netboxFailure(undefined, t)).toBeNull()
  })
})
