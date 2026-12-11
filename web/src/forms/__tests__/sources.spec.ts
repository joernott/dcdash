// SPDX-License-Identifier: GPL-3.0-or-later
import { describe, it, expect, vi } from 'vitest'

const GET = vi.fn<(...a: unknown[]) => unknown>()
vi.mock('@/api/client', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/client')>()),
  api: { GET: (...a: unknown[]) => GET(...a) },
}))

import { loadSourceItems } from '../sources'

describe('loadSourceItems', () => {
  it('sends the parameters as text and returns the options', async () => {
    const options = [{ value: '1/1/1', label: '1/1/1 (uplink)' }]
    GET.mockResolvedValue({ data: options, response: new Response(null, { status: 200 }) })
    expect(await loadSourceItems('switch.ports', { switch: 'sw1', vlan: 10, empty: null })).toEqual(
      options,
    )
    expect(GET).toHaveBeenCalledWith('/api/v1/form-sources/{source}', {
      params: { path: { source: 'switch.ports' }, query: { switch: 'sw1', vlan: '10', empty: '' } },
    })
  })
})
