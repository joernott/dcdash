// SPDX-License-Identifier: GPL-3.0-or-later
import { describe, expect, it } from 'vitest'

import WorkflowTriggers from '../WorkflowTriggers.vue'
import { mountWith } from '@/__tests__/helpers'

describe('WorkflowTriggers', () => {
  it('shows a schedule with its next and last run', () => {
    const w = mountWith(WorkflowTriggers, {
      props: {
        triggers: [
          {
            kind: 'schedule',
            schedule: '0 6 * * 1-5',
            timezone: 'Europe/Berlin',
            next: '2026-12-14T05:00:00Z',
          },
          { kind: 'schedule', schedule: '@daily', overlap: true, last: '2026-12-11T00:00:00Z' },
        ],
      },
      locale: 'de',
    })
    const items = w.findAll('[data-trigger="schedule"]')
    expect(items).toHaveLength(2)
    expect(items[0]!.text()).toContain('Zeitplan 0 6 * * 1-5 (Europe/Berlin)')
    expect(items[0]!.text()).toContain('letzter Lauf nie')
    expect(items[0]!.text()).not.toContain('nächster Lauf nie')
    expect(items[1]!.text()).toContain('darf sich überschneiden')
    expect(items[1]!.text()).toContain('nächster Lauf nie')
  })
})
