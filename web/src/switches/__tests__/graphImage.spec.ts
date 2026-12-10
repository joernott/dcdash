// SPDX-License-Identifier: GPL-3.0-or-later
import { describe, expect, it } from 'vitest'

import { imageName, imageScale, standaloneSvg } from '../graphImage'

describe('graph image', () => {
  it('inlines the styles, drops tooltips and fills the background', () => {
    document.body.innerHTML = `
      <svg viewBox="0 0 200 100" width="400" height="200">
        <g class="node"><title>details</title><circle r="5" style="fill: red" /></g>
        <text class="label" style="font-weight: 700">core</text>
      </svg>`
    const svg = document.querySelector('svg')!
    const xml = standaloneSvg(svg, 200, 100, 'rgb(1, 2, 3)')
    const doc = new DOMParser().parseFromString(xml, 'image/svg+xml')
    const root = doc.documentElement
    expect(xml.split('xmlns="http://www.w3.org/2000/svg"')).toHaveLength(2)
    expect([root.getAttribute('width'), root.getAttribute('height')]).toEqual(['200', '100'])
    expect(root.getAttribute('viewBox')).toBe('0 0 200 100')
    expect(root.firstElementChild!.tagName).toBe('rect')
    expect(root.firstElementChild!.getAttribute('fill')).toBe('rgb(1, 2, 3)')
    expect(doc.querySelector('title')).toBeNull()
    expect(doc.querySelector('[class]')).toBeNull()
    expect(doc.querySelector('circle')!.getAttribute('style')).toContain('fill: rgb(255, 0, 0)')
    expect(doc.querySelector('text')!.getAttribute('style')).toContain('font-weight: 700')
    // The page is unchanged.
    expect(svg.querySelector('title')).not.toBeNull()
  })

  it('scales the image down for huge graphs', () => {
    expect(imageScale(800, 600)).toBe(2)
    expect(imageScale(12000, 400)).toBeCloseTo(16000 / 12000)
    expect(imageScale(9000, 9000)).toBeCloseTo(Math.sqrt(100_000_000 / 81_000_000))
  })

  it('names the file with the date', () => {
    expect(imageName(new Date(2026, 0, 5))).toBe('switch-tree-2026-01-05.png')
  })
})
