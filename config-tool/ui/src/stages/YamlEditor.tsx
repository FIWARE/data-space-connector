/** A thin CodeMirror 6 wrapper for the Expert editor: YAML, owned-line marks and the server's line diagnostics. */
import { yaml } from '@codemirror/lang-yaml'
import { lintGutter, setDiagnostics, type Diagnostic } from '@codemirror/lint'
import { EditorState, RangeSet, RangeSetBuilder, StateField, type Text } from '@codemirror/state'
import { Decoration, EditorView, gutter, GutterMarker, type DecorationSet } from '@codemirror/view'
import { basicSetup } from 'codemirror'
import { useEffect, useRef, useState } from 'react'
import type { LineMark } from './expertMarks'
import { lineSeparator, OWNED_TOOLTIP } from './expertText'

const OWNED_LINE_CLASS = 'cm-owned-line'
const OWNED_GUTTER_CLASS = 'cm-owned-gutter'
const OWNED_MARKER_TEXT = '●'

/** The gutter dot of a line the tool writes. */
class OwnedMarker extends GutterMarker {
  override toDOM() {
    const dot = document.createElement('span')
    dot.textContent = OWNED_MARKER_TEXT
    dot.title = OWNED_TOOLTIP
    return dot
  }
}

const OWNED_MARKER = new OwnedMarker()
const OWNED_LINE = Decoration.line({ class: OWNED_LINE_CLASS, attributes: { title: OWNED_TOOLTIP } })

interface OwnedMarks {
  lines: DecorationSet
  gutter: RangeSet<GutterMarker>
}

/** The owned marks of the opened text, mapped through every edit so they stay on their lines. */
function ownedField(owned: readonly number[]) {
  return StateField.define<OwnedMarks>({
    create: (state) => {
      const lines = new RangeSetBuilder<Decoration>()
      const markers = new RangeSetBuilder<GutterMarker>()
      for (const n of owned) {
        const from = state.doc.line(n).from
        lines.add(from, from, OWNED_LINE)
        markers.add(from, from, OWNED_MARKER)
      }
      return { lines: lines.finish(), gutter: markers.finish() }
    },
    update: (marks, tr) => (tr.docChanged ? { lines: marks.lines.map(tr.changes), gutter: marks.gutter.map(tr.changes) } : marks),
    provide: (field) => EditorView.decorations.from(field, (marks) => marks.lines),
  })
}

/** CodeMirror diagnostics for marks, spanning their whole line; marks beyond the text are dropped. */
function diagnostics(doc: Text, marks: readonly LineMark[]): Diagnostic[] {
  return marks
    .filter((m) => m.line >= 1 && m.line <= doc.lines)
    .map((m) => {
      const line = doc.line(m.line)
      return { from: line.from, to: line.to, severity: m.severity, message: m.message }
    })
}

interface YamlEditorProps {
  /** The text the editor opens; remount the component (key) to open another one. */
  initial: string
  /** 1-based lines of initial the tool writes. */
  owned: readonly number[]
  marks: readonly LineMark[]
  label: string
  /** Called with the text after every edit, joined with initial's own line separator. */
  onChange: (text: string) => void
  /** A 1-based line to put the cursor on, scroll to and focus; onFocused is called once it is done or out of range. */
  focusLine?: number
  onFocused?: () => void
}

/** The YAML editor; the text keeps the opened file's line separator, so an unchanged file comes back byte for byte. */
export function YamlEditor({ initial, owned, marks, label, onChange, focusLine, onFocused }: YamlEditorProps) {
  const host = useRef<HTMLDivElement>(null)
  const view = useRef<EditorView>()
  const changed = useRef(onChange)
  // The view is created once per mount from the first props: initial and owned only describe the opened text.
  const [opening] = useState({ initial, owned, label })

  useEffect(() => {
    changed.current = onChange
  }, [onChange])

  useEffect(() => {
    const parent = host.current
    if (!parent) return
    const ownedMarks = ownedField(opening.owned)
    const v = new EditorView({
      parent,
      state: EditorState.create({
        doc: opening.initial,
        extensions: [
          basicSetup,
          yaml(),
          lintGutter(),
          EditorState.lineSeparator.of(lineSeparator(opening.initial)),
          ownedMarks,
          gutter({ class: OWNED_GUTTER_CLASS, markers: (ev) => ev.state.field(ownedMarks).gutter }),
          EditorView.contentAttributes.of({ 'aria-label': opening.label }),
          EditorView.updateListener.of((u) => u.docChanged && changed.current(u.state.sliceDoc())),
        ],
      }),
    })
    view.current = v
    return () => {
      v.destroy()
      view.current = undefined
    }
  }, [opening])

  useEffect(() => {
    const v = view.current
    if (v) v.dispatch(setDiagnostics(v.state, diagnostics(v.state.doc, marks)))
  }, [marks])

  useEffect(() => {
    const v = view.current
    if (!v || focusLine === undefined) return
    if (focusLine >= 1 && focusLine <= v.state.doc.lines) {
      const at = v.state.doc.line(focusLine).from
      v.dispatch({ selection: { anchor: at }, effects: EditorView.scrollIntoView(at, { y: 'center' }) })
      v.focus()
    }
    onFocused?.()
  }, [focusLine, onFocused, opening])

  return <div className="yaml-editor" ref={host} />
}
