// SPDX-License-Identifier: GPL-3.0-or-later

/**
 * Helpers of the workflow and form editors (Sprint 28): the drafts in the browser, line
 * offsets and downloads. The editors save nothing on the server.
 */

/** A draft kept in the browser. */
export interface Draft {
  name: string
  content: string
}

/** The text of a new workflow. */
export const NEW_WORKFLOW = `title: {en: New workflow, de: Neuer Workflow}
description: {en: What the workflow does., de: Was der Workflow tut.}
elements:
  - {id: start, type: startEvent, next: end}
  - {id: end, type: endEvent}
`

/** Loads a draft, or returns null if there is none or it can't be read. */
export function loadDraft(key: string): Draft | null {
  try {
    const raw = localStorage.getItem(key)
    if (!raw) return null
    const d = JSON.parse(raw) as Partial<Draft>
    if (typeof d.name !== 'string' || typeof d.content !== 'string') return null
    return { name: d.name, content: d.content }
  } catch {
    return null
  }
}

/** Keeps a draft in the browser; a full storage is ignored. */
export function saveDraft(key: string, d: Draft): void {
  try {
    localStorage.setItem(key, JSON.stringify(d))
  } catch {
    // Storage full or disabled: the draft lives as long as the page.
  }
}

/** The offsets of the start and end of a 1-based line (without its line break). */
export function lineRange(text: string, line: number): [number, number] {
  let from = 0
  for (let i = 1; i < line; i++) {
    const nl = text.indexOf('\n', from)
    if (nl < 0) return [text.length, text.length]
    from = nl + 1
  }
  const nl = text.indexOf('\n', from)
  return [from, nl < 0 ? text.length : nl]
}

/** The 1-based line of an offset. */
export function lineAt(text: string, offset: number): number {
  let line = 1
  for (let i = 0; i < offset && i < text.length; i++) {
    if (text.charCodeAt(i) === 10) line++
  }
  return line
}

/** Offers a text as a file to download. */
export function download(fileName: string, text: string, type = 'application/yaml'): void {
  const url = URL.createObjectURL(new Blob([text], { type }))
  const a = document.createElement('a')
  a.href = url
  a.download = fileName
  document.body.appendChild(a)
  a.click()
  a.remove()
  URL.revokeObjectURL(url)
}

/** Whether a name is a valid workflow or form name (the file name without extension). */
export function validName(name: string): boolean {
  return /^[a-z0-9]([a-z0-9-]{0,62}[a-z0-9])?$/.test(name)
}

/** The text of a new form. */
export const NEW_FORM = `title: {en: New form, de: Neues Formular}
elements:
  host:
    type: text
    label: {en: Host name, de: Hostname}
    rules: [required, hostname]
`

/** A problem of a file with its line, if the message names one. */
export interface LineProblem {
  line?: number
  message: string
}

/** The problems of an error message of the server: one per line of the message. */
export function problemsOf(message: string): LineProblem[] {
  return message
    .split('\n')
    .map((m) => m.trim())
    .filter(Boolean)
    .map((m) => {
      const n = /\bline (\d+)/.exec(m)
      return {
        ...(n ? { line: Number(n[1]) } : {}),
        message: m.replace(/^line \d+: /, ''),
      }
    })
}
