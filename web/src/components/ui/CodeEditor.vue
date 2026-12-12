<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<!-- A YAML code editor (CodeMirror 6, task 28.1) in the colors of dcdash, with line numbers,
     search, lint markers and an API to select and replace text. -->
<script setup lang="ts">
import { onBeforeUnmount, onMounted, useId, useTemplateRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'

import { defaultKeymap, history, historyKeymap, indentWithTab } from '@codemirror/commands'
import { yaml } from '@codemirror/lang-yaml'
import {
  bracketMatching,
  foldGutter,
  foldKeymap,
  HighlightStyle,
  indentOnInput,
  syntaxHighlighting,
} from '@codemirror/language'
import { lintGutter, setDiagnostics, type Diagnostic } from '@codemirror/lint'
import { highlightSelectionMatches, searchKeymap } from '@codemirror/search'
import { EditorSelection, EditorState } from '@codemirror/state'
import {
  drawSelection,
  EditorView,
  highlightActiveLine,
  highlightActiveLineGutter,
  keymap,
  lineNumbers,
} from '@codemirror/view'
import { tags } from '@lezer/highlight'

/** A problem of the text, shown as a lint marker on its line. */
export interface EditorProblem {
  /** 1-based line; 0 or missing marks the first line. */
  line?: number
  message: string
  severity?: 'error' | 'warning'
}

const model = defineModel<string>({ default: '' })
const props = withDefaults(
  defineProps<{
    /** The accessible name of the editor. */
    label: string
    problems?: EditorProblem[]
    readonly?: boolean
    /** CSS height of the editor. */
    height?: string
  }>(),
  { problems: () => [], readonly: false, height: '32rem' },
)
const emit = defineEmits<{
  /** The cursor moved: its offset in the text. */
  cursor: [offset: number]
}>()

const { t } = useI18n()
const hintId = useId()
const host = useTemplateRef<HTMLDivElement>('host')
let view: EditorView | null = null

// Colors come from the theme variables, so light and dark mode follow the page.
const theme = EditorView.theme({
  '&': {
    color: 'var(--dc-fg)',
    backgroundColor: 'var(--dc-surface)',
    height: '100%',
    fontSize: '0.875rem',
  },
  '&.cm-focused': { outline: '2px solid var(--dc-focus)', outlineOffset: '-2px' },
  '.cm-scroller': { fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Consolas, monospace' },
  '.cm-content': { caretColor: 'var(--dc-fg)' },
  '.cm-cursor, .cm-dropCursor': { borderLeftColor: 'var(--dc-fg)' },
  '.cm-gutters': {
    backgroundColor: 'var(--dc-surface-raised)',
    color: 'var(--dc-fg-muted)',
    borderRight: '1px solid var(--dc-border)',
  },
  '.cm-activeLine': { backgroundColor: 'color-mix(in srgb, var(--dc-primary) 7%, transparent)' },
  '.cm-activeLineGutter': {
    backgroundColor: 'color-mix(in srgb, var(--dc-primary) 12%, transparent)',
  },
  '&.cm-focused .cm-selectionBackground, .cm-selectionBackground, ::selection': {
    backgroundColor: 'color-mix(in srgb, var(--dc-primary) 30%, transparent) !important',
  },
  '.cm-searchMatch': { backgroundColor: 'color-mix(in srgb, var(--dc-warning) 30%, transparent)' },
  '.cm-panels': { backgroundColor: 'var(--dc-surface-raised)', color: 'var(--dc-fg)' },
  '.cm-panels input, .cm-panels button': { color: 'var(--dc-fg)' },
  '.cm-tooltip': {
    backgroundColor: 'var(--dc-surface-raised)',
    color: 'var(--dc-fg)',
    border: '1px solid var(--dc-border)',
  },
  '.cm-diagnostic-error': { borderLeftColor: 'var(--dc-danger)' },
  '.cm-diagnostic-warning': { borderLeftColor: 'var(--dc-warning)' },
})

const highlight = HighlightStyle.define([
  { tag: [tags.propertyName, tags.definition(tags.propertyName)], color: 'var(--dc-code-key)' },
  { tag: [tags.string, tags.special(tags.string)], color: 'var(--dc-code-string)' },
  { tag: [tags.number, tags.bool, tags.null, tags.atom], color: 'var(--dc-code-number)' },
  { tag: [tags.comment, tags.lineComment], color: 'var(--dc-fg-muted)', fontStyle: 'italic' },
  {
    tag: [tags.punctuation, tags.separator, tags.squareBracket, tags.brace],
    color: 'var(--dc-fg-muted)',
  },
])

function diagnostics(state: EditorState, problems: EditorProblem[]): Diagnostic[] {
  const lines = state.doc.lines
  return problems.map((p) => {
    const line = state.doc.line(Math.min(Math.max(p.line ?? 1, 1), lines))
    return { from: line.from, to: line.to, severity: p.severity ?? 'error', message: p.message }
  })
}

onMounted(() => {
  const state = EditorState.create({
    doc: model.value,
    extensions: [
      lineNumbers(),
      highlightActiveLineGutter(),
      foldGutter(),
      lintGutter(),
      history(),
      drawSelection(),
      indentOnInput(),
      bracketMatching(),
      highlightActiveLine(),
      highlightSelectionMatches(),
      yaml(),
      syntaxHighlighting(highlight),
      EditorState.tabSize.of(2),
      EditorState.readOnly.of(props.readonly),
      keymap.of([
        ...defaultKeymap,
        ...historyKeymap,
        ...searchKeymap,
        ...foldKeymap,
        indentWithTab,
      ]),
      // tabindex: the content is focusable anyway (contenteditable), but axe only counts
      // elements with a tabindex as focusable content of the scrolling region.
      EditorView.contentAttributes.of({
        'aria-label': props.label,
        'aria-describedby': hintId,
        tabindex: '0',
      }),
      EditorView.updateListener.of((u) => {
        if (u.docChanged) {
          const text = u.state.doc.toString()
          if (text !== model.value) model.value = text
        }
        if (u.selectionSet || u.docChanged) emit('cursor', u.state.selection.main.head)
      }),
      theme,
    ],
  })
  view = new EditorView({ state, parent: host.value! })
  view.dispatch(setDiagnostics(view.state, diagnostics(view.state, props.problems)))
})

onBeforeUnmount(() => {
  view?.destroy()
  view = null
})

// A new text from outside (a loaded file, a dialog) replaces the editor's text.
watch(model, (text) => {
  if (view && text !== view.state.doc.toString()) {
    view.dispatch({ changes: { from: 0, to: view.state.doc.length, insert: text } })
  }
})

watch(
  () => props.problems,
  (problems) => {
    if (view) view.dispatch(setDiagnostics(view.state, diagnostics(view.state, problems)))
  },
)

/** Selects the text from `from` to `to` (offsets) and scrolls it into view. */
function select(from: number, to: number) {
  if (!view) return
  const len = view.state.doc.length
  const range = EditorSelection.range(Math.min(from, len), Math.min(to, len))
  view.dispatch({ selection: range, effects: EditorView.scrollIntoView(range, { y: 'center' }) })
}

/** Replaces the text from `from` to `to` and selects the new text. */
function replace(from: number, to: number, text: string) {
  if (!view) return
  view.dispatch({
    changes: { from, to, insert: text },
    selection: EditorSelection.range(from, from + text.length),
    scrollIntoView: true,
  })
}

/** The offset of the cursor. */
function cursor(): number {
  return view?.state.selection.main.head ?? 0
}

function focus() {
  view?.focus()
}

defineExpose({ select, replace, cursor, focus })
</script>

<template>
  <div class="flex flex-col gap-1">
    <div
      ref="host"
      class="overflow-hidden rounded-md border border-border"
      :style="{ height: props.height }"
      data-code-editor
    />
    <p :id="hintId" class="text-xs text-fg-muted">{{ t('editor.keyboardHint') }}</p>
  </div>
</template>
