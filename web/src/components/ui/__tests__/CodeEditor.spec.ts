// SPDX-License-Identifier: GPL-3.0-or-later
import { describe, expect, it } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import { nextTick } from 'vue'

import CodeEditor from '../CodeEditor.vue'
import { mountWith } from '@/__tests__/helpers'

// jsdom has no layout; CodeMirror measures text with ranges.
const rects = () => Object.assign([], { item: () => null }) as unknown as DOMRectList
Range.prototype.getClientRects = rects
Range.prototype.getBoundingClientRect = () => new DOMRect()

function mountEditor(text: string, problems: { line?: number; message: string }[] = []) {
  return mountWith(CodeEditor, {
    props: { modelValue: text, label: 'Workflow file', problems },
    attachTo: document.body,
  })
}

type Exposed = {
  select: (from: number, to: number) => void
  replace: (from: number, to: number, text: string) => void
  cursor: () => number
}

describe('CodeEditor', () => {
  it('shows the text with an accessible name and a keyboard hint', () => {
    const w = mountEditor('title: Test\nelements: []\n')
    const content = w.get('.cm-content')
    expect(content.text()).toContain('title: Test')
    expect(content.attributes('aria-label')).toBe('Workflow file')
    const hint = document.getElementById(content.attributes('aria-describedby')!)
    expect(hint?.textContent).toContain('press Escape and then Tab')
    w.unmount()
  })

  it('replaces and selects text and updates the model', async () => {
    const w = mountEditor('title: Test\n')
    const ed = w.vm as unknown as Exposed
    ed.replace(7, 11, 'Other')
    await nextTick()
    expect(w.emitted('update:modelValue')!.slice(-1)[0]).toEqual(['title: Other\n'])
    ed.select(0, 5)
    expect(ed.cursor()).toBe(5)
    expect(w.emitted('cursor')!.slice(-1)[0]).toEqual([5])
    w.unmount()
  })

  it('takes a new text from outside', async () => {
    const w = mountEditor('a: 1\n')
    await w.setProps({ modelValue: 'b: 2\n' })
    expect(w.get('.cm-content').text()).toContain('b: 2')
    w.unmount()
  })

  it('marks the lines of problems', async () => {
    const w = mountEditor('a: 1\nb: 2\nc: 3\n', [{ line: 2, message: 'b is wrong' }])
    await flushPromises()
    expect(w.findAll('.cm-lint-marker-error')).toHaveLength(1)
    await w.setProps({
      problems: [
        { line: 1, message: 'x' },
        { line: 99, message: 'y' },
      ],
    })
    await flushPromises()
    expect(w.findAll('.cm-lint-marker-error').length).toBeGreaterThanOrEqual(1)
    await w.setProps({ problems: [] })
    await flushPromises()
    expect(w.findAll('.cm-lint-marker-error')).toHaveLength(0)
    w.unmount()
  })
})
