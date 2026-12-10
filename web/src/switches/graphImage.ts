// SPDX-License-Identifier: GPL-3.0-or-later
// The dependency graph as a PNG image (task 23.4).

/** The style properties of the graph that the image needs, from the page's CSS. */
const PROPERTIES = [
  'fill',
  'stroke',
  'stroke-width',
  'stroke-dasharray',
  'stroke-linejoin',
  'paint-order',
  'font-family',
  'font-size',
  'font-weight',
  'text-anchor',
  'text-decoration',
  'opacity',
]

/**
 * A standalone SVG document of the graph: the styles that come from CSS classes are inlined,
 * because an image doesn't see the page's style sheets; tooltips are left out and the
 * background is filled. width and height are the size of the graph at 100 %.
 */
export function standaloneSvg(
  svg: SVGSVGElement,
  width: number,
  height: number,
  background: string,
): string {
  const copy = svg.cloneNode(true) as SVGSVGElement
  const from = [svg, ...svg.querySelectorAll('*')]
  const to = [copy, ...copy.querySelectorAll('*')]
  from.forEach((el, i) => {
    const style = getComputedStyle(el)
    const target = to[i] as SVGElement
    for (const p of PROPERTIES) {
      const v = style.getPropertyValue(p)
      if (v) target.style.setProperty(p, v)
    }
    target.removeAttribute('class')
  })
  for (const t of copy.querySelectorAll('title')) t.remove()
  copy.setAttribute('width', String(width))
  copy.setAttribute('height', String(height))
  const bg = document.createElementNS('http://www.w3.org/2000/svg', 'rect')
  bg.setAttribute('width', '100%')
  bg.setAttribute('height', '100%')
  bg.setAttribute('fill', background)
  copy.insertBefore(bg, copy.firstChild)
  return new XMLSerializer().serializeToString(copy)
}

/** The largest side and area of a canvas that browsers draw reliably. */
const MAX_SIDE = 16000
const MAX_AREA = 100_000_000

/** The scale of the image: twice the size for sharp text, smaller if the graph is huge. */
export function imageScale(width: number, height: number): number {
  return Math.min(2, MAX_SIDE / width, MAX_SIDE / height, Math.sqrt(MAX_AREA / (width * height)))
}

/** The file name of the image, with the local date: switch-tree-2026-12-10.png. */
export function imageName(now = new Date()): string {
  const pad = (n: number) => String(n).padStart(2, '0')
  return `switch-tree-${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())}.png`
}

/** Draws the graph on a canvas and downloads it as PNG. */
export async function downloadPng(
  svg: SVGSVGElement,
  width: number,
  height: number,
  background: string,
): Promise<void> {
  const xml = standaloneSvg(svg, width, height, background)
  const img = new Image()
  img.src = `data:image/svg+xml;charset=utf-8,${encodeURIComponent(xml)}`
  await img.decode()
  const scale = imageScale(width, height)
  const canvas = document.createElement('canvas')
  canvas.width = Math.ceil(width * scale)
  canvas.height = Math.ceil(height * scale)
  const ctx = canvas.getContext('2d')
  if (!ctx) throw new Error('no canvas')
  ctx.scale(scale, scale)
  ctx.drawImage(img, 0, 0, width, height)
  const blob = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, 'image/png'))
  if (!blob) throw new Error('the image is too large')
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = imageName()
  document.body.append(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
